//go:build linux

package container

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"

	"golang.org/x/sys/unix"
)

func TestLandlockFilesystemRightsAreABICompatible(t *testing.T) {
	handledV1, readV1, writeV1 := landlockFilesystemRights(1)
	if readV1 == 0 || writeV1 == 0 || handledV1 != readV1|writeV1 {
		t.Fatalf("ABI 1 filesystem rights: handled=%#x read=%#x write=%#x", handledV1, readV1, writeV1)
	}
	handledV2, _, writeV2 := landlockFilesystemRights(2)
	if handledV2&unix.LANDLOCK_ACCESS_FS_REFER == 0 || writeV2&unix.LANDLOCK_ACCESS_FS_REFER == 0 {
		t.Fatalf("ABI 2 must handle REFER for writable paths: handled=%#x write=%#x", handledV2, writeV2)
	}
	handledV3, _, writeV3 := landlockFilesystemRights(3)
	if handledV3&unix.LANDLOCK_ACCESS_FS_TRUNCATE == 0 || writeV3&unix.LANDLOCK_ACCESS_FS_TRUNCATE == 0 {
		t.Fatalf("ABI 3 must handle TRUNCATE for writable paths: handled=%#x write=%#x", handledV3, writeV3)
	}
	handledV5, _, _ := landlockFilesystemRights(5)
	if handledV5&unix.LANDLOCK_ACCESS_FS_IOCTL_DEV != 0 {
		t.Fatalf("the initial policy must not intercept device ioctls: handled=%#x", handledV5)
	}
}

func TestNormalizeLandlockWritablePaths(t *testing.T) {
	root := filepath.Join(t.TempDir(), "root")
	for _, directory := range []string{root, filepath.Join(root, "tmp"), filepath.Join(root, "var", "cache")} {
		if err := os.MkdirAll(directory, 0700); err != nil {
			t.Fatal(err)
		}
	}
	paths, err := normalizeLandlockWritablePaths(root, []string{
		filepath.Join(root, "tmp"),
		filepath.Join(root, "var", "cache"),
		filepath.Join(root, "tmp"),
	})
	if err != nil {
		t.Fatalf("normalizeLandlockWritablePaths(): %v", err)
	}
	want := []string{filepath.Join(root, "tmp"), filepath.Join(root, "var", "cache")}
	if len(paths) != len(want) || paths[0] != want[0] || paths[1] != want[1] {
		t.Fatalf("normalized paths = %#v, want %#v", paths, want)
	}
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}
	for _, unsafe := range []string{
		"relative",
		filepath.Join(root, "..", "outside"),
		filepath.Join(root, "escape"),
		root,
	} {
		if _, err := normalizeLandlockWritablePaths(root, []string{unsafe}); err == nil {
			t.Errorf("normalizeLandlockWritablePaths(%q) unexpectedly succeeded", unsafe)
		}
	}
}

func TestLandlockReadOnlyRootFSHelper(t *testing.T) {
	if os.Getenv("BOXR_LANDLOCK_HELPER") != "1" {
		return
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()

	root := os.Getenv("BOXR_LANDLOCK_ROOT")
	outside := os.Getenv("BOXR_LANDLOCK_OUTSIDE")
	writable := filepath.Join(root, "writable")
	coverageDir := filepath.Join(writable, "coverage")
	if err := os.MkdirAll(coverageDir, 0700); err != nil {
		t.Fatalf("create writable coverage directory: %v", err)
	}
	if err := applyLandlockReadOnlyRootFSAt(root, []string{writable}); err != nil {
		t.Fatalf("apply Landlock policy: %v", err)
	}
	if data, err := os.ReadFile(filepath.Join(root, "read-only.txt")); err != nil || string(data) != "readable" {
		t.Fatalf("read from rootfs failed: data=%q err=%v", data, err)
	}
	if err := os.WriteFile(filepath.Join(root, "read-only.txt"), []byte("blocked"), 0600); err == nil || (!os.IsPermission(err) && err != syscall.EACCES && err != syscall.EPERM) {
		t.Fatalf("write outside writable mount returned %v, want permission denied", err)
	}
	if err := os.WriteFile(filepath.Join(writable, "created.txt"), []byte("allowed"), 0600); err != nil {
		t.Fatalf("write to explicitly writable mount: %v", err)
	}
	if _, err := os.ReadFile(outside); err == nil || (!os.IsPermission(err) && err != syscall.EACCES && err != syscall.EPERM) {
		t.Fatalf("read outside container root returned %v, want permission denied", err)
	}
}

func TestLandlockReadOnlyRootFSConfinesWritesAndPaths(t *testing.T) {
	if os.Getenv("GOCOVERDIR") != "" {
		t.Skip("Landlock subprocess integration runs separately without Go coverage instrumentation")
	}
	if _, err := landlockABIVersion(); err != nil {
		t.Skipf("Landlock is unavailable on this kernel: %v", err)
	}
	root := t.TempDir()
	writable := filepath.Join(root, "writable")
	if err := os.Mkdir(writable, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "read-only.txt"), []byte("readable"), 0600); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "outside.txt")
	if err := os.WriteFile(outside, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}

	command := exec.Command(os.Args[0], "-test.run=^TestLandlockReadOnlyRootFSHelper$")
	env := make([]string, 0, len(os.Environ())+3)
	for _, entry := range os.Environ() {
		if strings.HasPrefix(entry, "GOCOVERDIR=") ||
			strings.HasPrefix(entry, "BOXR_LANDLOCK_HELPER=") ||
			strings.HasPrefix(entry, "BOXR_LANDLOCK_ROOT=") ||
			strings.HasPrefix(entry, "BOXR_LANDLOCK_OUTSIDE=") {
			continue
		}
		env = append(env, entry)
	}
	command.Env = append(env,
		"BOXR_LANDLOCK_HELPER=1",
		"BOXR_LANDLOCK_ROOT="+root,
		"BOXR_LANDLOCK_OUTSIDE="+outside,
	)
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("Landlock helper failed: %v\n%s", err, strings.TrimSpace(string(output)))
	}
}
