//go:build linux

package container

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"golang.org/x/sys/unix"
)

const (
	secretDescriptorStart = 5
	maxSecretBytes        = 1 << 20
	maxTotalSecretBytes   = 4 << 20
	secretFileMode        = 0400
	secretDirectoryMode   = 0711
)

type secretPayload struct {
	Name string
	Data []byte
}

// ValidateSecretSources checks that every configured secret can be snapshotted
// into a sealed memfd. It is used by --dry-run to validate the host-side inputs
// without starting a namespace or exposing any source bytes.
func ValidateSecretSources(mounts []SecretMount, sources []SecretSource) error {
	files, err := openSecretSources(mounts, sources)
	if err != nil {
		return err
	}
	for _, file := range files {
		_ = file.Close()
	}
	return nil
}

// OpenSecretSources snapshots host-side files into fully sealed memfds. The
// caller owns the returned descriptors and must close them after use.
func OpenSecretSources(mounts []SecretMount, sources []SecretSource) ([]*os.File, error) {
	return openSecretSources(mounts, sources)
}

// OpenInheritedSecretFiles wraps already-inherited sealed memfds beginning at
// firstFD and validates their names/order against the persisted mount list.
// The returned files are owned by the caller.
func OpenInheritedSecretFiles(mounts []SecretMount, firstFD int) ([]*os.File, error) {
	if firstFD < 3 {
		return nil, fmt.Errorf("secret descriptor base must be at least 3")
	}
	if len(mounts) > MaxSecretMounts {
		return nil, fmt.Errorf("at most %d secret files are supported", MaxSecretMounts)
	}
	files := make([]*os.File, 0, len(mounts))
	for index, mount := range mounts {
		file := os.NewFile(uintptr(firstFD+index), fmt.Sprintf("boxr-secret-%s", mount.Name))
		if file == nil {
			for _, opened := range files {
				_ = opened.Close()
			}
			return nil, fmt.Errorf("inherited secret descriptor %d is unavailable", firstFD+index)
		}
		files = append(files, file)
	}
	if err := ValidateSealedSecretFiles(mounts, files); err != nil {
		for _, file := range files {
			_ = file.Close()
		}
		return nil, err
	}
	return files, nil
}

// ValidateSealedSecretFiles verifies that each descriptor is a bounded,
// fully-sealed memfd in the same order as the requested secret names. It does
// not read secret bytes or close caller-owned descriptors.
func ValidateSealedSecretFiles(mounts []SecretMount, files []*os.File) error {
	if len(mounts) != len(files) {
		return fmt.Errorf("configured %d secret names but received %d sealed descriptors", len(mounts), len(files))
	}
	if len(mounts) > MaxSecretMounts {
		return fmt.Errorf("at most %d secret files are supported", MaxSecretMounts)
	}
	seen := make(map[string]struct{}, len(mounts))
	var totalBytes int64
	for index, mount := range mounts {
		if err := validateSecretName(mount.Name); err != nil {
			return fmt.Errorf("secret %d: %w", index+1, err)
		}
		if _, exists := seen[mount.Name]; exists {
			return fmt.Errorf("secret name %q is duplicated", mount.Name)
		}
		seen[mount.Name] = struct{}{}
		file := files[index]
		if file == nil {
			return fmt.Errorf("sealed descriptor for secret %q is unavailable", mount.Name)
		}
		info, statErr := file.Stat()
		seals, sealErr := unix.FcntlInt(file.Fd(), unix.F_GET_SEALS, 0)
		requiredSeals := unix.F_SEAL_WRITE | unix.F_SEAL_SHRINK | unix.F_SEAL_GROW | unix.F_SEAL_SEAL
		if statErr != nil || !info.Mode().IsRegular() || info.Size() < 0 || info.Size() > maxSecretBytes ||
			sealErr != nil || seals&requiredSeals != requiredSeals {
			return fmt.Errorf("descriptor for secret %q is not a bounded, fully sealed memfd", mount.Name)
		}
		totalBytes += info.Size()
		if totalBytes > maxTotalSecretBytes {
			return fmt.Errorf("combined secrets exceed the %d-byte limit", maxTotalSecretBytes)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			return fmt.Errorf("rewind sealed descriptor for secret %q: %w", mount.Name, err)
		}
	}
	return nil
}

// openSecretSources snapshots host files into sealed memfds. The source paths
// remain in the parent process only; only the sealed descriptors cross exec.
func openSecretSources(mounts []SecretMount, sources []SecretSource) ([]*os.File, error) {
	if len(mounts) != len(sources) {
		return nil, fmt.Errorf("configured %d secret names but received %d secret sources", len(mounts), len(sources))
	}
	if len(mounts) > MaxSecretMounts {
		return nil, fmt.Errorf("at most %d secret files are supported", MaxSecretMounts)
	}

	files := make([]*os.File, 0, len(sources))
	var totalBytes int64
	closeFiles := func() {
		for _, file := range files {
			_ = file.Close()
		}
	}
	for index, source := range sources {
		if source.Name != mounts[index].Name {
			closeFiles()
			return nil, fmt.Errorf("secret source %d does not match configured secret name %q", index+1, mounts[index].Name)
		}
		if err := validateSecretName(source.Name); err != nil {
			closeFiles()
			return nil, fmt.Errorf("secret source %d: %w", index+1, err)
		}
		if source.Path == "" || strings.TrimSpace(source.Path) != source.Path ||
			strings.ContainsRune(source.Path, '\x00') || !filepath.IsAbs(source.Path) || filepath.Clean(source.Path) != source.Path {
			closeFiles()
			return nil, fmt.Errorf("secret %q source path must be an absolute, clean path without surrounding whitespace or NUL", source.Name)
		}
		sourceFile, err := openSecretSourceNoSymlinks(source.Path)
		if err != nil {
			closeFiles()
			return nil, fmt.Errorf("open secret %q through no-follow path traversal: %w", source.Name, err)
		}
		opened, statErr := sourceFile.Stat()
		if statErr != nil || !opened.Mode().IsRegular() {
			_ = sourceFile.Close()
			closeFiles()
			return nil, fmt.Errorf("secret %q source must be a regular non-symlink file", source.Name)
		}
		if opened.Mode().Perm()&0077 != 0 {
			_ = sourceFile.Close()
			closeFiles()
			return nil, fmt.Errorf("secret %q source permissions must not grant group or other access (use chmod 0600 or stricter)", source.Name)
		}
		if opened.Size() < 0 || opened.Size() > maxSecretBytes {
			_ = sourceFile.Close()
			closeFiles()
			return nil, fmt.Errorf("secret %q exceeds the %d-byte limit", source.Name, maxSecretBytes)
		}
		data, readErr := io.ReadAll(io.LimitReader(sourceFile, maxSecretBytes+1))
		closeErr := sourceFile.Close()
		if readErr != nil || closeErr != nil {
			wipeSecretBytes(data)
			closeFiles()
			return nil, fmt.Errorf("read secret %q source: %w", source.Name, errorsJoin(readErr, closeErr))
		}
		if len(data) > maxSecretBytes || int64(len(data)) != opened.Size() {
			wipeSecretBytes(data)
			closeFiles()
			return nil, fmt.Errorf("secret %q changed size or exceeds the %d-byte limit", source.Name, maxSecretBytes)
		}
		totalBytes += int64(len(data))
		if totalBytes > maxTotalSecretBytes {
			wipeSecretBytes(data)
			closeFiles()
			return nil, fmt.Errorf("combined secrets exceed the %d-byte limit", maxTotalSecretBytes)
		}
		memfd, err := createSealedSecretMemfd(source.Name, data)
		wipeSecretBytes(data)
		if err != nil {
			closeFiles()
			return nil, fmt.Errorf("snapshot secret %q into a sealed memfd: %w", source.Name, err)
		}
		files = append(files, memfd)
	}
	return files, nil
}

// openSecretSourceNoSymlinks walks an absolute path from / using openat and
// O_NOFOLLOW on every component, so a parent-directory symlink cannot redirect
// secret access outside the path that was validated.
func openSecretSourceNoSymlinks(sourcePath string) (*os.File, error) {
	if sourcePath == "" || !filepath.IsAbs(sourcePath) || filepath.Clean(sourcePath) != sourcePath ||
		strings.TrimSpace(sourcePath) != sourcePath || strings.ContainsRune(sourcePath, '\x00') {
		return nil, fmt.Errorf("secret source path must be absolute and clean")
	}
	relative := strings.TrimPrefix(sourcePath, string(filepath.Separator))
	if relative == "" || !filepath.IsLocal(relative) {
		return nil, fmt.Errorf("secret source path must identify a local file below the filesystem root")
	}
	components := strings.Split(relative, string(filepath.Separator))
	fd, err := unix.Open(string(filepath.Separator), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open filesystem root: %w", err)
	}
	for index, component := range components {
		if component == "" || component == "." || component == ".." || !filepath.IsLocal(component) || filepath.Base(component) != component {
			_ = unix.Close(fd)
			return nil, fmt.Errorf("secret path contains a non-local component")
		}
		flags := unix.O_RDONLY | unix.O_CLOEXEC | unix.O_NOFOLLOW | unix.O_NONBLOCK
		if index != len(components)-1 {
			flags |= unix.O_DIRECTORY
		}
		next, openErr := unix.Openat(fd, component, flags, 0)
		_ = unix.Close(fd)
		if openErr != nil {
			switch {
			case errors.Is(openErr, unix.ELOOP):
				return nil, fmt.Errorf("secret source must be a regular non-symlink file (component %q): %w", component, openErr)
			case errors.Is(openErr, unix.ENOENT):
				return nil, fmt.Errorf("inspect secret source component %q: %w", component, openErr)
			default:
				return nil, fmt.Errorf("open secret path component %q without following symlinks: %w", component, openErr)
			}
		}
		fd = next
	}
	file := os.NewFile(uintptr(fd), "boxr-secret-source")
	if file == nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("wrap secret source descriptor")
	}
	return file, nil
}

func createSealedSecretMemfd(_ string, data []byte) (*os.File, error) {
	fd, err := unix.MemfdCreate("boxr-secret", unix.MFD_CLOEXEC|unix.MFD_ALLOW_SEALING)
	if err != nil {
		return nil, fmt.Errorf("memfd_create: %w", err)
	}
	file := os.NewFile(uintptr(fd), "boxr-secret")
	if file == nil {
		_ = unix.Close(fd)
		return nil, fmt.Errorf("wrap memfd descriptor")
	}
	fail := func(err error) (*os.File, error) {
		_ = file.Close()
		return nil, err
	}
	written, err := file.Write(data)
	if err != nil {
		return fail(fmt.Errorf("write memfd: %w", err))
	}
	if written != len(data) {
		return fail(io.ErrShortWrite)
	}
	seals := unix.F_SEAL_WRITE | unix.F_SEAL_SHRINK | unix.F_SEAL_GROW | unix.F_SEAL_SEAL
	if _, err := unix.FcntlInt(file.Fd(), unix.F_ADD_SEALS, seals); err != nil {
		return fail(fmt.Errorf("seal memfd: %w", err))
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return fail(fmt.Errorf("rewind sealed memfd: %w", err))
	}
	return file, nil
}

func readInheritedSecrets(mounts []SecretMount) ([]secretPayload, error) {
	return readSecretDescriptors(mounts, func(index int) (*os.File, error) {
		fd := uintptr(secretDescriptorStart + index)
		file := os.NewFile(fd, fmt.Sprintf("boxr-secret-%s", mounts[index].Name))
		if file == nil {
			return nil, fmt.Errorf("inherited descriptor %d is unavailable", fd)
		}
		return file, nil
	})
}

func readSecretDescriptors(mounts []SecretMount, open func(int) (*os.File, error)) ([]secretPayload, error) {
	if len(mounts) > MaxSecretMounts {
		return nil, fmt.Errorf("at most %d secret files are supported", MaxSecretMounts)
	}
	if len(mounts) > 0 && open == nil {
		return nil, fmt.Errorf("secret descriptor reader is unavailable")
	}
	payloads := make([]secretPayload, 0, len(mounts))
	var totalBytes int64
	for index, mount := range mounts {
		if err := validateSecretName(mount.Name); err != nil {
			wipeSecretPayloads(payloads)
			return nil, fmt.Errorf("secret %d: %w", index+1, err)
		}
		file, err := open(index)
		if err != nil {
			wipeSecretPayloads(payloads)
			return nil, fmt.Errorf("open inherited secret %q: %w", mount.Name, err)
		}
		if file == nil {
			wipeSecretPayloads(payloads)
			return nil, fmt.Errorf("inherited secret %q descriptor is unavailable", mount.Name)
		}
		info, statErr := file.Stat()
		seals, sealErr := unix.FcntlInt(file.Fd(), unix.F_GET_SEALS, 0)
		requiredSeals := unix.F_SEAL_WRITE | unix.F_SEAL_SHRINK | unix.F_SEAL_GROW | unix.F_SEAL_SEAL
		if statErr != nil || !info.Mode().IsRegular() || info.Size() > maxSecretBytes ||
			sealErr != nil || seals&requiredSeals != requiredSeals {
			_ = file.Close()
			wipeSecretPayloads(payloads)
			return nil, fmt.Errorf("inherited secret %q is not a bounded, fully sealed memfd", mount.Name)
		}
		if _, err := file.Seek(0, io.SeekStart); err != nil {
			_ = file.Close()
			wipeSecretPayloads(payloads)
			return nil, fmt.Errorf("rewind inherited secret %q: %w", mount.Name, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(file, maxSecretBytes+1))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil {
			wipeSecretBytes(data)
			wipeSecretPayloads(payloads)
			return nil, fmt.Errorf("read inherited secret %q: %w", mount.Name, errorsJoin(readErr, closeErr))
		}
		if len(data) > maxSecretBytes {
			wipeSecretBytes(data)
			wipeSecretPayloads(payloads)
			return nil, fmt.Errorf("inherited secret %q exceeds the %d-byte limit", mount.Name, maxSecretBytes)
		}
		totalBytes += int64(len(data))
		if totalBytes > maxTotalSecretBytes {
			wipeSecretBytes(data)
			wipeSecretPayloads(payloads)
			return nil, fmt.Errorf("combined secrets exceed the %d-byte limit", maxTotalSecretBytes)
		}
		payloads = append(payloads, secretPayload{Name: mount.Name, Data: data})
	}
	return payloads, nil
}

func mountSecretTmpfs(root string) error {
	target, err := PrepareRootPath(root, "/run/secrets", true)
	if err != nil {
		return fmt.Errorf("prepare private secret directory: %w", err)
	}
	data := fmt.Sprintf("mode=%o,size=%d", secretDirectoryMode, maxTotalSecretBytes)
	if err := syscall.Mount("tmpfs", target, "tmpfs", syscall.MS_NOSUID|syscall.MS_NODEV|syscall.MS_NOEXEC, data); err != nil {
		return fmt.Errorf("mount private secret tmpfs: %w", err)
	}
	return nil
}

func writeSecretFiles(payloads []secretPayload, userSpec string) error {
	if len(payloads) == 0 {
		return nil
	}
	identity, err := resolveContainerUserAt("/", userSpec)
	if err != nil {
		return fmt.Errorf("resolve secret owner %q: %w", userSpec, err)
	}
	if err := writeSecretFilesAt("/run/secrets", payloads, identity.uid, identity.gid); err != nil {
		return err
	}
	flags := uintptr(syscall.MS_BIND | syscall.MS_REMOUNT | syscall.MS_RDONLY |
		syscall.MS_NOSUID | syscall.MS_NODEV | syscall.MS_NOEXEC)
	if err := syscall.Mount("", "/run/secrets", "", flags, ""); err != nil {
		return fmt.Errorf("make secret tmpfs read-only: %w", err)
	}
	return nil
}

func writeSecretFilesAt(directory string, payloads []secretPayload, uid, gid int) error {
	info, err := os.Lstat(directory)
	if err != nil {
		return fmt.Errorf("inspect secret directory: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.IsDir() {
		return fmt.Errorf("secret directory must be a real directory")
	}
	dir, err := os.Open(directory)
	if err != nil {
		return fmt.Errorf("open secret directory: %w", err)
	}
	defer dir.Close()

	seen := make(map[string]struct{}, len(payloads))
	for _, payload := range payloads {
		if err := validateSecretName(payload.Name); err != nil {
			return err
		}
		if len(payload.Data) > maxSecretBytes {
			return fmt.Errorf("secret %q exceeds the %d-byte limit", payload.Name, maxSecretBytes)
		}
		if _, exists := seen[payload.Name]; exists {
			return fmt.Errorf("secret name %q is duplicated", payload.Name)
		}
		seen[payload.Name] = struct{}{}
		fd, err := unix.Openat(int(dir.Fd()), payload.Name,
			unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_CLOEXEC|unix.O_NOFOLLOW, secretFileMode)
		if err != nil {
			return fmt.Errorf("create secret file %q: %w", payload.Name, err)
		}
		file := os.NewFile(uintptr(fd), payload.Name)
		if file == nil {
			_ = unix.Close(fd)
			_ = unix.Unlinkat(int(dir.Fd()), payload.Name, 0)
			return fmt.Errorf("wrap secret file %q descriptor", payload.Name)
		}
		written, writeErr := file.Write(payload.Data)
		if writeErr == nil && written != len(payload.Data) {
			writeErr = io.ErrShortWrite
		}
		chownErr := file.Chown(uid, gid)
		chmodErr := file.Chmod(secretFileMode)
		closeErr := file.Close()
		if writeErr != nil || chownErr != nil || chmodErr != nil || closeErr != nil {
			_ = unix.Unlinkat(int(dir.Fd()), payload.Name, 0)
			return fmt.Errorf("write secret file %q: %w", payload.Name, errorsJoin(writeErr, chownErr, chmodErr, closeErr))
		}
	}
	return nil
}

func wipeSecretPayloads(payloads []secretPayload) {
	for index := range payloads {
		wipeSecretBytes(payloads[index].Data)
		payloads[index].Data = nil
	}
}

func wipeSecretBytes(data []byte) {
	for index := range data {
		data[index] = 0
	}
}

// errorsJoin is a small wrapper so the Linux secret transport can retain every
// close/write failure without exposing any secret contents.
func errorsJoin(errs ...error) error {
	var joined error
	for _, err := range errs {
		if err != nil {
			if joined == nil {
				joined = err
			} else {
				joined = fmt.Errorf("%v; %w", joined, err)
			}
		}
	}
	return joined
}
