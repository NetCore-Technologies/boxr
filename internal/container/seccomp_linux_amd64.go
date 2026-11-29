//go:build linux && amd64

package container

import "golang.org/x/sys/unix"

func seccompSyscallNumber(name string) (uint32, bool) {
	numbers := map[string]uint32{
		"read": unix.SYS_READ, "write": unix.SYS_WRITE, "close": unix.SYS_CLOSE,
		"openat": unix.SYS_OPENAT, "socket": unix.SYS_SOCKET, "socketpair": unix.SYS_SOCKETPAIR,
		"connect": unix.SYS_CONNECT, "bind": unix.SYS_BIND, "listen": unix.SYS_LISTEN,
		"sendto": unix.SYS_SENDTO, "recvfrom": unix.SYS_RECVFROM, "shutdown": unix.SYS_SHUTDOWN,
		"accept4": unix.SYS_ACCEPT4, "mount": unix.SYS_MOUNT, "umount2": unix.SYS_UMOUNT2,
		"pivot_root": unix.SYS_PIVOT_ROOT, "chroot": unix.SYS_CHROOT, "unshare": unix.SYS_UNSHARE,
		"setns": unix.SYS_SETNS, "ptrace": unix.SYS_PTRACE, "bpf": unix.SYS_BPF,
		"perf_event_open": unix.SYS_PERF_EVENT_OPEN, "userfaultfd": unix.SYS_USERFAULTFD,
		"keyctl": unix.SYS_KEYCTL, "init_module": unix.SYS_INIT_MODULE, "finit_module": unix.SYS_FINIT_MODULE,
		"delete_module": unix.SYS_DELETE_MODULE, "reboot": unix.SYS_REBOOT, "kexec_load": unix.SYS_KEXEC_LOAD,
		"process_vm_readv": unix.SYS_PROCESS_VM_READV, "process_vm_writev": unix.SYS_PROCESS_VM_WRITEV,
		"io_uring_setup": unix.SYS_IO_URING_SETUP, "clone": unix.SYS_CLONE, "clone3": unix.SYS_CLONE3,
		"openat2": unix.SYS_OPENAT2, "memfd_create": unix.SYS_MEMFD_CREATE,
		"execve": unix.SYS_EXECVE, "execveat": unix.SYS_EXECVEAT,
		"landlock_create_ruleset": unix.SYS_LANDLOCK_CREATE_RULESET,
		"landlock_add_rule":       unix.SYS_LANDLOCK_ADD_RULE, "landlock_restrict_self": unix.SYS_LANDLOCK_RESTRICT_SELF,
		"mmap": unix.SYS_MMAP, "mprotect": unix.SYS_MPROTECT, "futex": unix.SYS_FUTEX,
		"ioctl": unix.SYS_IOCTL, "prctl": unix.SYS_PRCTL, "fcntl": unix.SYS_FCNTL,
	}
	number, ok := numbers[name]
	return number, ok
}

func seccompSyscallSupported(name string) bool {
	_, ok := seccompSyscallNumber(name)
	return ok
}

func seccompArchitectureAndDenylist() (uint32, []uint32) {
	return 0xc000003e, []uint32{
		101, 155, 165, 166, 167, 168, 169, 175, 176, 179,
		246, 248, 249, 250, 272, 298, 304, 308, 310, 311, 313, 321, 323,
	}
}
