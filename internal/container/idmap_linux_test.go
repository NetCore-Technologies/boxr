//go:build linux

package container

import (
	"errors"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestIDMappedMountAttributes(t *testing.T) {
	userNamespaceFD := uintptr(42)
	writable := idMappedMountAttributes(userNamespaceFD, false)
	if writable.Userns_fd != uint64(userNamespaceFD) || writable.Attr_set != uint64(unix.MOUNT_ATTR_IDMAP) {
		t.Fatalf("writable idmapped mount attributes = %+v", writable)
	}
	readOnly := idMappedMountAttributes(userNamespaceFD, true)
	want := uint64(unix.MOUNT_ATTR_IDMAP | unix.MOUNT_ATTR_RDONLY)
	if readOnly.Userns_fd != uint64(userNamespaceFD) || readOnly.Attr_set != want {
		t.Fatalf("read-only idmapped mount attributes = %+v, want Attr_set %#x", readOnly, want)
	}
}

func TestIDMappedMountErrorExplainsUnsupportedKernelAndFilesystem(t *testing.T) {
	for _, test := range []struct {
		name       string
		err        error
		wantDetail string
	}{
		{name: "old kernel", err: syscall.ENOSYS, wantDetail: "kernel 5.12 or newer"},
		{name: "unsupported filesystem", err: syscall.EOPNOTSUPP, wantDetail: "source filesystem"},
		{name: "missing privilege", err: syscall.EPERM, wantDetail: "permissions"},
	} {
		t.Run(test.name, func(t *testing.T) {
			got := idMappedMountError("apply ownership mapping", test.err)
			if !errors.Is(got, test.err) || !strings.Contains(got.Error(), test.wantDetail) {
				t.Fatalf("idMappedMountError() = %v, want wrapped %v and %q", got, test.err, test.wantDetail)
			}
		})
	}
}
