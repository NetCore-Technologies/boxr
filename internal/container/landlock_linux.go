//go:build linux

package container

import (
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"unsafe"

	"golang.org/x/sys/unix"
)

func landlockABIVersion() (int, error) {
	version, _, errno := unix.Syscall(
		unix.SYS_LANDLOCK_CREATE_RULESET,
		0,
		0,
		uintptr(unix.LANDLOCK_CREATE_RULESET_VERSION),
	)
	if errno != 0 {
		return 0, fmt.Errorf("query Landlock ABI version: %w", errno)
	}
	if version < 1 {
		return 0, fmt.Errorf("kernel returned invalid Landlock ABI version %d", version)
	}
	return int(version), nil
}

func landlockFilesystemRights(abi int) (handled, read, write uint64) {
	read = unix.LANDLOCK_ACCESS_FS_EXECUTE |
		unix.LANDLOCK_ACCESS_FS_READ_FILE |
		unix.LANDLOCK_ACCESS_FS_READ_DIR

	write = unix.LANDLOCK_ACCESS_FS_WRITE_FILE |
		unix.LANDLOCK_ACCESS_FS_REMOVE_DIR |
		unix.LANDLOCK_ACCESS_FS_REMOVE_FILE |
		unix.LANDLOCK_ACCESS_FS_MAKE_CHAR |
		unix.LANDLOCK_ACCESS_FS_MAKE_DIR |
		unix.LANDLOCK_ACCESS_FS_MAKE_REG |
		unix.LANDLOCK_ACCESS_FS_MAKE_SOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_FIFO |
		unix.LANDLOCK_ACCESS_FS_MAKE_BLOCK |
		unix.LANDLOCK_ACCESS_FS_MAKE_SYM

	if abi >= 2 {
		write |= unix.LANDLOCK_ACCESS_FS_REFER
	}
	if abi >= 3 {
		write |= unix.LANDLOCK_ACCESS_FS_TRUNCATE
	}
	handled = read | write
	return handled, read, write
}

func applyLandlockReadOnlyRootFS(options Options) error {
	if !options.Landlock {
		return nil
	}
	if options.RootFS == "" || !options.ReadOnlyRootFS {
		return fmt.Errorf("Landlock rootfs policy requires --rootfs and --read-only-rootfs")
	}
	writablePaths := make([]string, 0, len(options.BindMounts)+len(options.TmpfsMounts))
	for _, mount := range options.BindMounts {
		if !mount.ReadOnly {
			writablePaths = append(writablePaths, mount.Target)
		}
	}
	for _, mount := range options.TmpfsMounts {
		writablePaths = append(writablePaths, mount.Target)
	}
	return applyLandlockReadOnlyRootFSAt("/", writablePaths)
}

// applyLandlockReadOnlyRootFSAt confines filesystem writes to an explicit set
// of paths beneath root. The root rule grants read/execute access only; each
// writable bind mount or tmpfs receives the additional write rights.
func applyLandlockReadOnlyRootFSAt(root string, writablePaths []string) error {
	abi, err := landlockABIVersion()
	if err != nil {
		return fmt.Errorf("Landlock is unavailable: %w", err)
	}
	handled, readRights, writeRights := landlockFilesystemRights(abi)
	attributes := unix.LandlockRulesetAttr{Handled_access_fs: handled}
	rulesetFD, _, errno := unix.Syscall(
		unix.SYS_LANDLOCK_CREATE_RULESET,
		uintptr(unsafe.Pointer(&attributes)),
		unsafe.Sizeof(attributes),
		0,
	)
	if errno != 0 {
		return fmt.Errorf("create Landlock filesystem ruleset (ABI %d): %w", abi, errno)
	}
	defer unix.Close(int(rulesetFD))

	if err := addLandlockPathRule(int(rulesetFD), root, readRights); err != nil {
		return fmt.Errorf("allow read-only access to container root: %w", err)
	}

	normalized, err := normalizeLandlockWritablePaths(root, writablePaths)
	if err != nil {
		return err
	}
	for _, path := range normalized {
		if err := addLandlockPathRule(int(rulesetFD), path, readRights|writeRights); err != nil {
			return fmt.Errorf("allow writable container mount %q: %w", path, err)
		}
	}
	if err := setNoNewPrivileges(); err != nil {
		return fmt.Errorf("set no-new-privileges for Landlock: %w", err)
	}
	_, _, errno = unix.Syscall(
		unix.SYS_LANDLOCK_RESTRICT_SELF,
		rulesetFD,
		0,
		0,
	)
	if errno != 0 {
		return fmt.Errorf("enforce Landlock filesystem ruleset: %w", errno)
	}
	return nil
}

func normalizeLandlockWritablePaths(root string, paths []string) ([]string, error) {
	root, err := filepath.EvalSymlinks(filepath.Clean(root))
	if err != nil {
		return nil, fmt.Errorf("resolve Landlock root %q: %w", root, err)
	}
	rootInfo, err := os.Stat(root)
	if err != nil {
		return nil, fmt.Errorf("inspect Landlock root %q: %w", root, err)
	}
	if !rootInfo.IsDir() {
		return nil, fmt.Errorf("Landlock root %q is not a directory", root)
	}

	normalized := make(map[string]struct{}, len(paths))
	for _, path := range paths {
		if !filepath.IsAbs(path) || filepath.Clean(path) != path || hasDotDot(path) {
			return nil, fmt.Errorf("Landlock writable path %q must be canonical, absolute, and contain no '..'", path)
		}
		resolved, err := filepath.EvalSymlinks(path)
		if err != nil {
			return nil, fmt.Errorf("resolve Landlock writable path %q: %w", path, err)
		}
		if resolved == root {
			return nil, fmt.Errorf("Landlock writable path %q cannot grant write access to the entire root", resolved)
		}
		if !pathWithin(root, resolved) {
			return nil, fmt.Errorf("Landlock writable path %q resolves outside root %q", resolved, root)
		}
		normalized[resolved] = struct{}{}
	}
	result := make([]string, 0, len(normalized))
	for path := range normalized {
		result = append(result, path)
	}
	sort.Strings(result)
	return result, nil
}

func addLandlockPathRule(rulesetFD int, path string, allowedAccess uint64) error {
	pathFD, err := unix.Open(path, unix.O_PATH|unix.O_CLOEXEC, 0)
	if err != nil {
		return fmt.Errorf("open path %q: %w", path, err)
	}
	defer unix.Close(pathFD)

	rule := unix.LandlockPathBeneathAttr{
		Allowed_access: allowedAccess,
		Parent_fd:      int32(pathFD),
	}
	_, _, errno := unix.Syscall6(
		unix.SYS_LANDLOCK_ADD_RULE,
		uintptr(rulesetFD),
		uintptr(unix.LANDLOCK_RULE_PATH_BENEATH),
		uintptr(unsafe.Pointer(&rule)),
		0,
		0,
		0,
	)
	if errno != 0 {
		return fmt.Errorf("add path-beneath rule for %q: %w", path, errno)
	}
	return nil
}
