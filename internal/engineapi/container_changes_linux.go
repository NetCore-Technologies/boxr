//go:build linux

package engineapi

import (
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/manit6752025/boxr/internal/state"
	"golang.org/x/sys/unix"
)

const (
	maxDockerDiffEntries = 100000
	maxDockerDiffDepth   = 256
	maxDockerDiffPath    = 4096
)

type dockerFilesystemChange struct {
	Path string
	Kind int
}

func (s *Server) handleContainerChanges(writer http.ResponseWriter, request *http.Request, rawID string) {
	if request.URL.RawQuery != "" {
		writeError(writer, http.StatusBadRequest, fmt.Errorf("container changes does not accept query parameters"))
		return
	}
	id, err := decodeContainerID(rawID)
	if err != nil {
		writeError(writer, http.StatusBadRequest, err)
		return
	}
	unlock := s.containerTransitions.lock(id)
	defer unlock()
	record, err := state.Get(id)
	if err != nil {
		writeError(writer, http.StatusNotFound, err)
		return
	}
	rootFS, err := state.ManagedRootFSDir(record.ID)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, err)
		return
	}
	overlayDir, err := state.ManagedOverlayDir(record.ID)
	if err != nil {
		writeError(writer, http.StatusInternalServerError, err)
		return
	}
	if filepath.Clean(record.Options.RootFS) != filepath.Clean(rootFS) ||
		filepath.Clean(record.Options.OverlayDir) != filepath.Clean(overlayDir) {
		writeError(writer, http.StatusConflict, fmt.Errorf("filesystem changes are available only for containers with Boxr-managed image and writable layers"))
		return
	}
	changes, err := scanDockerOverlayChanges(rootFS, filepath.Join(overlayDir, "upper"))
	if err != nil {
		writeError(writer, http.StatusInternalServerError, fmt.Errorf("inspect container filesystem changes: %w", err))
		return
	}
	writeJSON(writer, http.StatusOK, changes)
}

// scanDockerOverlayChanges converts OverlayFS upper-layer entries into the
// Docker Engine filesystem-change kinds: 0 changed, 1 added, and 2 deleted.
func scanDockerOverlayChanges(lower, upper string) ([]dockerFilesystemChange, error) {
	lowerInfo, err := os.Lstat(lower)
	if err != nil {
		return nil, fmt.Errorf("inspect image rootfs: %w", err)
	}
	if lowerInfo.Mode()&os.ModeSymlink != 0 || !lowerInfo.IsDir() {
		return nil, fmt.Errorf("image rootfs must be a real directory")
	}
	upperInfo, err := os.Lstat(upper)
	if os.IsNotExist(err) {
		return []dockerFilesystemChange{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("inspect OverlayFS upper layer: %w", err)
	}
	if upperInfo.Mode()&os.ModeSymlink != 0 || !upperInfo.IsDir() {
		return nil, fmt.Errorf("OverlayFS upper layer must be a real directory")
	}

	changes := make(map[string]int)
	visited := 0
	if err := walkDockerOverlayChanges(lower, upper, "", changes, &visited, 0); err != nil {
		return nil, err
	}
	result := make([]dockerFilesystemChange, 0, len(changes))
	for path, kind := range changes {
		result = append(result, dockerFilesystemChange{Path: path, Kind: kind})
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Path < result[j].Path })
	return result, nil
}

func validDockerPathComponent(name string) bool {
	return name != "" && name != "." && name != ".." &&
		!strings.ContainsAny(name, "/\\\\\x00") && filepath.IsLocal(name) && filepath.Base(name) == name
}
func walkDockerOverlayChanges(lower, upper, relative string, changes map[string]int, visited *int, depth int) error {
	if depth > maxDockerDiffDepth {
		return fmt.Errorf("container filesystem exceeds maximum diff depth %d", maxDockerDiffDepth)
	}
	upperEntries, err := readOverlayDirectory(upper)
	if err != nil {
		return err
	}

	upperNames := make(map[string]struct{}, len(upperEntries))
	for _, entry := range upperEntries {
		name := entry.Name()
		if !validDockerPathComponent(name) {
			return fmt.Errorf("upper OverlayFS entry %q is not a local path component", name)
		}
		upperNames[name] = struct{}{}
	}
	whiteouts := make(map[string]struct{})
	opaque := overlayDirectoryOpaque(upper)
	for _, entry := range upperEntries {
		name := entry.Name()
		if !validDockerPathComponent(name) {
			return fmt.Errorf("upper OverlayFS entry %q is not a local path component", name)
		}
		upperPath := filepath.Join(upper, name)
		if name == ".wh..wh..opq" && isOverlayOpaqueMarker(entry) {
			opaque = true
			continue
		}
		info, infoErr := entry.Info()
		if infoErr != nil {
			return fmt.Errorf("inspect upper-layer entry %q: %w", name, infoErr)
		}
		whiteoutName, whiteout := overlayWhiteout(upperPath, entry, info)
		if whiteout {
			if !validDockerPathComponent(whiteoutName) {
				return fmt.Errorf("OverlayFS whiteout target %q is not a local path component", whiteoutName)
			}
			if lower != "" {
				lowerPath := filepath.Join(lower, whiteoutName)
				if _, statErr := os.Lstat(lowerPath); statErr == nil {
					path := joinDockerDiffPath(relative, whiteoutName)
					if err := addDockerDiffChange(changes, visited, path, 2); err != nil {
						return err
					}
				} else if !os.IsNotExist(statErr) {
					return fmt.Errorf("inspect whiteouted lower path %q: %w", whiteoutName, statErr)
				}
			}
			whiteouts[whiteoutName] = struct{}{}
			continue
		}

		var lowerInfo os.FileInfo
		lowerPath := ""
		lowerExists := false
		if lower != "" {
			lowerPath = filepath.Join(lower, name)
			lowerInfo, err = os.Lstat(lowerPath)
			lowerExists = err == nil
			if err != nil && !os.IsNotExist(err) {
				return fmt.Errorf("inspect lower-layer path %q: %w", name, err)
			}
		}
		kind := 1
		if lowerExists {
			kind = 0
		}
		path := joinDockerDiffPath(relative, name)
		if err := addDockerDiffChange(changes, visited, path, kind); err != nil {
			return err
		}
		if info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			childLower := lowerPath
			if !lowerExists || !lowerInfo.IsDir() || lowerInfo.Mode()&os.ModeSymlink != 0 {
				childLower = ""
			}
			if err := walkDockerOverlayChanges(childLower, upperPath, path, changes, visited, depth+1); err != nil {
				return err
			}
		}
	}

	if opaque {
		lowerEntries, err := readOverlayDirectory(lower)
		if err != nil {
			return err
		}
		for _, entry := range lowerEntries {
			name := entry.Name()
			if !validDockerPathComponent(name) {
				return fmt.Errorf("lower OverlayFS entry %q is not a local path component", name)
			}
			if _, present := upperNames[name]; present {
				continue
			}
			if _, whiteouted := whiteouts[name]; whiteouted {
				continue
			}
			lowerPath := filepath.Join(lower, name)
			path := joinDockerDiffPath(relative, name)
			if err := appendDeletedDockerTree(lowerPath, path, changes, visited, depth+1); err != nil {
				return err
			}
		}
	}
	return nil
}

func readOverlayDirectory(path string) ([]fs.DirEntry, error) {
	if path == "" {
		return nil, nil
	}
	before, err := os.Lstat(path)
	if os.IsNotExist(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if before.Mode()&os.ModeSymlink != 0 || !before.IsDir() {
		return nil, nil
	}
	directory, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open OverlayFS comparison directory %q: %w", path, err)
	}
	defer directory.Close()
	after, err := directory.Stat()
	if err != nil {
		return nil, fmt.Errorf("inspect OverlayFS comparison directory %q: %w", path, err)
	}
	if !os.SameFile(before, after) || !after.IsDir() {
		return nil, fmt.Errorf("OverlayFS comparison directory %q changed while opening", path)
	}

	entries := make([]fs.DirEntry, 0, 64)
	for {
		batch, readErr := directory.ReadDir(512)
		entries = append(entries, batch...)
		if len(entries) > maxDockerDiffEntries {
			return nil, fmt.Errorf("OverlayFS directory %q exceeds %d entries", path, maxDockerDiffEntries)
		}
		if readErr == io.EOF {
			break
		}
		if readErr != nil {
			return nil, fmt.Errorf("read OverlayFS comparison directory %q: %w", path, readErr)
		}
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Name() < entries[j].Name() })
	return entries, nil
}

func overlayWhiteout(path string, entry fs.DirEntry, info fs.FileInfo) (string, bool) {
	name := entry.Name()
	if !validDockerPathComponent(name) {
		return "", false
	}
	if strings.HasPrefix(name, ".wh.") && name != ".wh..wh..opq" &&
		info.Mode().IsRegular() && info.Size() == 0 {
		target := strings.TrimPrefix(name, ".wh.")
		if validDockerPathComponent(target) {
			return target, true
		}
	}
	if info.Mode().IsRegular() && (hasOverlayXattr(path, "trusted.overlay.whiteout") ||
		hasOverlayXattr(path, "user.overlay.whiteout")) {
		return name, true
	}
	if info.Mode()&os.ModeDevice != 0 && info.Mode()&os.ModeCharDevice != 0 {
		if stat, ok := info.Sys().(*syscall.Stat_t); ok && stat.Rdev == 0 {
			return name, true
		}
	}
	return "", false
}

func isOverlayOpaqueMarker(entry fs.DirEntry) bool {
	info, err := entry.Info()
	return err == nil && info.Mode().IsRegular() && info.Size() == 0
}

func overlayDirectoryOpaque(path string) bool {
	return path != "" && (hasOverlayXattr(path, "trusted.overlay.opaque") ||
		hasOverlayXattr(path, "user.overlay.opaque"))
}

func hasOverlayXattr(path, name string) bool {
	buffer := make([]byte, 32)
	size, err := unix.Lgetxattr(path, name, buffer)
	if err != nil {
		return false
	}
	return strings.TrimSpace(string(buffer[:size])) == "y" || size == 0
}

func joinDockerDiffPath(parent, name string) string {
	joined := filepath.ToSlash(filepath.Join(parent, name))
	return "/" + strings.TrimPrefix(joined, "/")
}

func addDockerDiffChange(changes map[string]int, visited *int, path string, kind int) error {
	if len(path) > maxDockerDiffPath {
		return fmt.Errorf("container filesystem path exceeds %d bytes", maxDockerDiffPath)
	}
	if _, exists := changes[path]; exists {
		return nil
	}
	(*visited)++
	if *visited > maxDockerDiffEntries {
		return fmt.Errorf("container filesystem diff exceeds %d entries", maxDockerDiffEntries)
	}
	changes[path] = kind
	return nil
}

func appendDeletedDockerTree(root, relative string, changes map[string]int, visited *int, baseDepth int) error {
	return filepath.WalkDir(root, func(path string, entry fs.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		relativeDepth := 0
		if rel != "." {
			if !filepath.IsLocal(rel) {
				return fmt.Errorf("deleted OverlayFS path %q is not local", rel)
			}
			relativeDepth = strings.Count(filepath.ToSlash(rel), "/") + 1
		}
		if baseDepth+relativeDepth > maxDockerDiffDepth {
			return fmt.Errorf("deleted container filesystem subtree exceeds maximum depth %d", maxDockerDiffDepth)
		}
		name := relative
		if rel != "." {
			name = joinDockerDiffPath(relative, rel)
		}
		return addDockerDiffChange(changes, visited, name, 2)
	})
}
