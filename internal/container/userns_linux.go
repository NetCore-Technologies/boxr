//go:build linux

package container

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
)

const (
	maxUserNamespaceMapExtents = 5
	maxSubIDDatabaseBytes      = 1 << 20
)

type IDMapping struct {
	ContainerID uint32 `json:"containerId"`
	HostID      uint32 `json:"hostId"`
	Size        uint32 `json:"size"`
}

type subIDRange struct {
	start uint32
	size  uint32
}

// resolveUserNamespaceMappings builds an unprivileged mapping for the current
// account. Container ID zero maps to the invoking host ID; additional ranges
// are granted only by matching /etc/subuid and /etc/subgid entries.
func resolveUserNamespaceMappings() ([]IDMapping, []IDMapping, error) {
	hostUID, err := uint32ID(os.Getuid())
	if err != nil {
		return nil, nil, fmt.Errorf("host UID: %w", err)
	}
	hostGID, err := uint32ID(os.Getgid())
	if err != nil {
		return nil, nil, fmt.Errorf("host GID: %w", err)
	}

	account, err := user.Current()
	if err != nil {
		return nil, nil, fmt.Errorf("resolve invoking account for subordinate ID maps: %w", err)
	}
	principals := map[string]struct{}{
		account.Username:                        {},
		strconv.FormatUint(uint64(hostUID), 10): {},
	}

	uids, err := resolveSubIDMappings("/etc/subuid", principals, hostUID)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve subordinate UID mappings: %w", err)
	}
	gids, err := resolveSubIDMappings("/etc/subgid", principals, hostGID)
	if err != nil {
		return nil, nil, fmt.Errorf("resolve subordinate GID mappings: %w", err)
	}
	return uids, gids, nil
}

func uint32ID(value int) (uint32, error) {
	if value < 0 || uint64(value) > uint64(^uint32(0)) {
		return 0, fmt.Errorf("value %d is outside the supported 32-bit ID range", value)
	}
	return uint32(value), nil
}

func resolveSubIDMappings(path string, principals map[string]struct{}, hostID uint32) ([]IDMapping, error) {
	data, err := readSubIDDatabase(path)
	if err != nil {
		return nil, err
	}
	return resolveSubIDMappingsFromData(data, principals, hostID)
}

func resolveSubIDMappingsFromData(data []byte, principals map[string]struct{}, hostID uint32) ([]IDMapping, error) {
	ranges, err := parseSubIDRanges(data, principals, hostID)
	if err != nil {
		return nil, err
	}
	mappings := make([]IDMapping, 0, 1+len(ranges))
	mappings = append(mappings, IDMapping{ContainerID: 0, HostID: hostID, Size: 1})
	var nextContainerID uint64 = 1
	for _, extent := range ranges {
		if nextContainerID+uint64(extent.size) > uint64(^uint32(0))+1 {
			return nil, fmt.Errorf("subordinate ranges exceed the container ID space")
		}
		mappings = append(mappings, IDMapping{
			ContainerID: uint32(nextContainerID),
			HostID:      extent.start,
			Size:        extent.size,
		})
		nextContainerID += uint64(extent.size)
	}
	return mappings, nil
}

func readSubIDDatabase(path string) ([]byte, error) {
	file, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("open database: %w", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil {
		return nil, fmt.Errorf("inspect database: %w", err)
	}
	if !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > maxSubIDDatabaseBytes {
		return nil, fmt.Errorf("database must be a regular file no larger than %d bytes", maxSubIDDatabaseBytes)
	}
	reader := bufio.NewReader(file)
	data := make([]byte, 0, int(info.Size()))
	buffer := make([]byte, 4096)
	for {
		n, readErr := reader.Read(buffer)
		if n > 0 {
			if len(data)+n > maxSubIDDatabaseBytes {
				return nil, fmt.Errorf("database exceeds %d bytes", maxSubIDDatabaseBytes)
			}
			data = append(data, buffer[:n]...)
		}
		if readErr != nil {
			if errors.Is(readErr, io.EOF) {
				break
			}
			return nil, fmt.Errorf("read database: %w", readErr)
		}
	}
	return data, nil
}

func parseSubIDRanges(data []byte, principals map[string]struct{}, hostID uint32) ([]subIDRange, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(data)))
	scanner.Buffer(make([]byte, 1024), 64*1024)
	ranges := make([]subIDRange, 0)
	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		owner, rest, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if _, matches := principals[owner]; !matches {
			continue
		}
		startText, sizeText, ok := strings.Cut(rest, ":")
		if !ok || strings.Contains(sizeText, ":") {
			return nil, fmt.Errorf("line %d has an invalid subordinate ID entry", lineNumber)
		}
		start, startErr := strconv.ParseUint(startText, 10, 32)
		size, sizeErr := strconv.ParseUint(sizeText, 10, 32)
		if startErr != nil || sizeErr != nil || start == 0 || size == 0 || start+size > uint64(^uint32(0))+1 {
			return nil, fmt.Errorf("line %d has an invalid or overflowing subordinate ID range", lineNumber)
		}
		end := start + size
		if uint64(hostID) >= start && uint64(hostID) < end {
			return nil, fmt.Errorf("line %d overlaps the invoking host ID %d", lineNumber, hostID)
		}
		for _, previous := range ranges {
			previousStart := uint64(previous.start)
			previousEnd := previousStart + uint64(previous.size)
			if start < previousEnd && previousStart < end {
				return nil, fmt.Errorf("line %d overlaps another subordinate ID range", lineNumber)
			}
		}
		if len(ranges) >= maxUserNamespaceMapExtents-1 {
			return nil, fmt.Errorf("more than %d subordinate ranges match this account; at most %d mapping extents are supported", maxUserNamespaceMapExtents-1, maxUserNamespaceMapExtents)
		}
		ranges = append(ranges, subIDRange{start: uint32(start), size: uint32(size)})
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("read subordinate ID entry: %w", err)
	}
	return ranges, nil
}

func formatIDMappings(mappings []IDMapping) (string, error) {
	if len(mappings) == 0 || len(mappings) > maxUserNamespaceMapExtents {
		return "", fmt.Errorf("user namespace requires between 1 and %d mapping extents", maxUserNamespaceMapExtents)
	}
	var output strings.Builder
	for index, mapping := range mappings {
		if mapping.Size == 0 || uint64(mapping.ContainerID)+uint64(mapping.Size) > uint64(^uint32(0))+1 ||
			uint64(mapping.HostID)+uint64(mapping.Size) > uint64(^uint32(0))+1 {
			return "", fmt.Errorf("mapping extent %d is empty or overflows the 32-bit ID space", index+1)
		}
		fmt.Fprintf(&output, "%d %d %d\n", mapping.ContainerID, mapping.HostID, mapping.Size)
	}
	return output.String(), nil
}

func verifyCurrentUserNamespaceIdentity(uid, gid uint32) error {
	uidMap, err := os.ReadFile("/proc/self/uid_map")
	if err != nil {
		return fmt.Errorf("read current uid_map: %w", err)
	}
	gidMap, err := os.ReadFile("/proc/self/gid_map")
	if err != nil {
		return fmt.Errorf("read current gid_map: %w", err)
	}
	return verifyUserNamespaceIdentityMaps(uidMap, gidMap, uid, gid)
}

func verifyUserNamespaceIdentityMaps(uidMap, gidMap []byte, uid, gid uint32) error {
	uidMapped, err := idMappedByProcMap(uidMap, uid)
	if err != nil {
		return fmt.Errorf("parse current uid_map: %w", err)
	}
	if !uidMapped {
		return fmt.Errorf("container UID %d is not covered by the active user namespace mapping", uid)
	}
	gidMapped, err := idMappedByProcMap(gidMap, gid)
	if err != nil {
		return fmt.Errorf("parse current gid_map: %w", err)
	}
	if !gidMapped {
		return fmt.Errorf("container GID %d is not covered by the active user namespace mapping", gid)
	}
	return nil
}

func installUserNamespaceIDMap(pid int, mapName, helperName string, mappings []IDMapping) error {
	mapContents, err := formatIDMappings(mappings)
	if err != nil {
		return err
	}
	procPath := filepath.Join("/proc", strconv.Itoa(pid), mapName)
	if os.Geteuid() == 0 || len(mappings) == 1 {
		if err := os.WriteFile(procPath, []byte(mapContents), 0600); err != nil {
			return fmt.Errorf("write %s: %w", mapName, err)
		}
		return nil
	}

	helper, err := findTrustedIDMapHelper(helperName)
	if err != nil {
		return err
	}
	arguments := []string{strconv.Itoa(pid)}
	for _, mapping := range mappings {
		arguments = append(arguments,
			strconv.FormatUint(uint64(mapping.ContainerID), 10),
			strconv.FormatUint(uint64(mapping.HostID), 10),
			strconv.FormatUint(uint64(mapping.Size), 10),
		)
	}
	command := exec.Command(helper, arguments...)
	output, err := command.CombinedOutput()
	if err != nil {
		message := strings.TrimSpace(string(output))
		if len(message) > 1024 {
			message = message[:1024] + "…"
		}
		if message == "" {
			return fmt.Errorf("%s rejected subordinate namespace mappings: %w", helperName, err)
		}
		return fmt.Errorf("%s rejected subordinate namespace mappings: %s: %w", helperName, message, err)
	}
	return nil
}

func findTrustedIDMapHelper(name string) (string, error) {
	candidate, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("%s is required to install subordinate user namespace mappings; install the uidmap package: %w", name, err)
	}
	canonical, err := filepath.EvalSymlinks(candidate)
	if err != nil {
		return "", fmt.Errorf("resolve %s helper: %w", name, err)
	}
	info, err := os.Stat(canonical)
	if err != nil {
		return "", fmt.Errorf("inspect %s helper: %w", name, err)
	}
	stat, ok := info.Sys().(*syscall.Stat_t)
	if !ok || stat.Uid != 0 || info.Mode()&os.ModeSetuid == 0 || info.Mode().Perm()&0022 != 0 || !info.Mode().IsRegular() {
		return "", fmt.Errorf("refusing untrusted %s helper: it must be a root-owned, setuid, non-writable regular executable", name)
	}
	if info.Mode()&0111 == 0 {
		return "", fmt.Errorf("refusing %s helper because it is not executable", name)
	}
	if err := verifyTrustedHelperDirectories(filepath.Dir(canonical)); err != nil {
		return "", fmt.Errorf("refusing %s helper path: %w", name, err)
	}
	return canonical, nil
}

func verifyTrustedHelperDirectories(directory string) error {
	current := filepath.Clean(directory)
	for {
		info, err := os.Lstat(current)
		if err != nil {
			return fmt.Errorf("inspect directory %s: %w", current, err)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("directory %s is not a real directory", current)
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		if !ok || stat.Uid != 0 || info.Mode().Perm()&0022 != 0 {
			return fmt.Errorf("directory %s must be root-owned and not writable by group or other users", current)
		}
		parent := filepath.Dir(current)
		if parent == current {
			break
		}
		current = parent
	}
	return nil
}

func idMappedByProcMap(contents []byte, id uint32) (bool, error) {
	scanner := bufio.NewScanner(strings.NewReader(string(contents)))
	scanner.Buffer(make([]byte, 256), 4096)
	for lineNumber := 1; scanner.Scan(); lineNumber++ {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 3 {
			return false, fmt.Errorf("ID map line %d must contain three fields", lineNumber)
		}
		inside, insideErr := strconv.ParseUint(fields[0], 10, 32)
		host, hostErr := strconv.ParseUint(fields[1], 10, 32)
		size, sizeErr := strconv.ParseUint(fields[2], 10, 32)
		if insideErr != nil || hostErr != nil || sizeErr != nil || size == 0 ||
			inside+size > uint64(^uint32(0))+1 || host+size > uint64(^uint32(0))+1 {
			return false, fmt.Errorf("ID map line %d contains an invalid range", lineNumber)
		}
		if uint64(id) >= inside && uint64(id) < inside+size {
			return true, nil
		}
	}
	if err := scanner.Err(); err != nil {
		return false, fmt.Errorf("read ID map: %w", err)
	}
	return false, nil
}
