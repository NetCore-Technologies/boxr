//go:build linux

package container

import (
	"fmt"
	"os"

	"golang.org/x/sys/unix"
)

// mountIDMappedBind creates a detached clone of source, remaps its ownership
// through the current container user namespace, then atomically attaches it at
// target. The source tree is never chowned or modified on disk.
func mountIDMappedBind(source, target string, readOnly bool) error {
	userNamespace, err := os.Open("/proc/self/ns/user")
	if err != nil {
		return fmt.Errorf("open container user namespace: %w", err)
	}
	defer userNamespace.Close()

	mountFD, err := unix.OpenTree(unix.AT_FDCWD, source, uint(unix.OPEN_TREE_CLONE|unix.O_CLOEXEC|unix.AT_RECURSIVE))
	if err != nil {
		return idMappedMountError("clone source mount", err)
	}
	defer unix.Close(mountFD)

	attributes := idMappedMountAttributes(userNamespace.Fd(), readOnly)
	if err := unix.MountSetattr(mountFD, "", unix.AT_EMPTY_PATH|unix.AT_RECURSIVE, attributes); err != nil {
		return idMappedMountError("apply ownership mapping", err)
	}
	if err := unix.MoveMount(mountFD, "", unix.AT_FDCWD, target, unix.MOVE_MOUNT_F_EMPTY_PATH); err != nil {
		return idMappedMountError("attach idmapped mount", err)
	}
	return nil
}

func idMappedMountAttributes(userNamespaceFD uintptr, readOnly bool) *unix.MountAttr {
	attributes := &unix.MountAttr{
		Attr_set:  uint64(unix.MOUNT_ATTR_IDMAP),
		Userns_fd: uint64(userNamespaceFD),
	}
	if readOnly {
		attributes.Attr_set |= uint64(unix.MOUNT_ATTR_RDONLY)
	}
	return attributes
}

func idMappedMountError(operation string, err error) error {
	switch err {
	case unix.ENOSYS:
		return fmt.Errorf("%s: idmapped mounts require Linux mount API support (kernel 5.12 or newer): %w", operation, err)
	case unix.EOPNOTSUPP, unix.ENODEV:
		return fmt.Errorf("%s: the source filesystem does not support idmapped mounts: %w", operation, err)
	case unix.EPERM, unix.EACCES:
		return fmt.Errorf("%s: the process lacks the required user-namespace or mount permissions: %w", operation, err)
	default:
		return fmt.Errorf("%s: %w", operation, err)
	}
}
