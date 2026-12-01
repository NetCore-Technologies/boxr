//go:build linux

package container

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"golang.org/x/sys/unix"
)

func TestOpenSecretSourcesCreatesSealedMemfdSnapshots(t *testing.T) {
	directory := t.TempDir()
	path := filepath.Join(directory, "service-token")
	const value = "sensitive-value-that-must-not-enter-argv-or-environment"
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	mounts := []SecretMount{{Name: "service-token"}}
	files, err := openSecretSources(mounts, []SecretSource{{Name: "service-token", Path: path}})
	if err != nil {
		t.Fatalf("openSecretSources(): %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("opened %d descriptors, want 1", len(files))
	}

	seals, err := unix.FcntlInt(files[0].Fd(), unix.F_GET_SEALS, 0)
	if err != nil {
		_ = files[0].Close()
		t.Fatalf("F_GET_SEALS: %v", err)
	}
	required := unix.F_SEAL_WRITE | unix.F_SEAL_SHRINK | unix.F_SEAL_GROW | unix.F_SEAL_SEAL
	if seals&required != required {
		_ = files[0].Close()
		t.Fatalf("memfd seals = %#x, want %#x", seals, required)
	}
	if _, err := files[0].WriteAt([]byte("x"), 0); err == nil {
		_ = files[0].Close()
		t.Fatal("sealed secret memfd unexpectedly allowed mutation")
	}

	payloads, err := readSecretDescriptors(mounts, func(index int) (*os.File, error) {
		return files[index], nil
	})
	if err != nil {
		t.Fatalf("readSecretDescriptors(): %v", err)
	}
	defer wipeSecretPayloads(payloads)
	if len(payloads) != 1 || payloads[0].Name != "service-token" || string(payloads[0].Data) != value {
		t.Fatalf("secret payload = %#v", payloads)
	}
}

func TestOpenSecretSourcesRejectsUnsafeFiles(t *testing.T) {
	directory := t.TempDir()
	privatePath := filepath.Join(directory, "private")
	if err := os.WriteFile(privatePath, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	symlinkPath := filepath.Join(directory, "symlink")
	if err := os.Symlink(privatePath, symlinkPath); err != nil {
		t.Fatal(err)
	}
	loosePath := filepath.Join(directory, "loose")
	if err := os.WriteFile(loosePath, []byte("not private"), 0644); err != nil {
		t.Fatal(err)
	}
	largePath := filepath.Join(directory, "large")
	if err := os.WriteFile(largePath, make([]byte, maxSecretBytes+1), 0600); err != nil {
		t.Fatal(err)
	}

	for name, source := range map[string]SecretSource{
		"symlink":       {Name: "payload", Path: symlinkPath},
		"loose mode":    {Name: "payload", Path: loosePath},
		"oversized":     {Name: "payload", Path: largePath},
		"directory":     {Name: "payload", Path: directory},
		"relative path": {Name: "payload", Path: "relative-secret"},
		"unclean path":  {Name: "payload", Path: directory + string(filepath.Separator) + "." + string(filepath.Separator) + "private"},
		"empty path":    {Name: "payload", Path: ""},
	} {
		t.Run(name, func(t *testing.T) {
			files, err := openSecretSources([]SecretMount{{Name: "payload"}}, []SecretSource{source})
			for _, file := range files {
				_ = file.Close()
			}
			if err == nil {
				t.Fatal("unsafe secret source was accepted")
			}
		})
	}
	if _, err := openSecretSources([]SecretMount{{Name: "expected"}}, []SecretSource{{Name: "different", Path: privatePath}}); err == nil {
		t.Fatal("mismatched source name was accepted")
	}
}

func TestOpenSecretSourceNoSymlinksRejectsParentDirectorySymlink(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	secret := filepath.Join(outside, "token")
	if err := os.WriteFile(secret, []byte("must-not-be-read"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "linked")); err != nil {
		t.Skipf("symlink unavailable: %v", err)
	}
	file, err := openSecretSourceNoSymlinks(filepath.Join(root, "linked", "token"))
	if err == nil {
		_ = file.Close()
		t.Fatal("secret source traversal followed a symlinked parent directory")
	}
}

func TestOpenSecretSourceNoSymlinksOpensPrivateRegularFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "token")
	if err := os.WriteFile(path, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	file, err := openSecretSourceNoSymlinks(path)
	if err != nil {
		t.Fatalf("open private secret: %v", err)
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		t.Fatalf("opened secret is not private and regular: %v %v", info, err)
	}
	data, err := io.ReadAll(file)
	if err != nil || string(data) != "secret" {
		t.Fatalf("secret content = %q, %v", data, err)
	}
}

func TestReadSecretDescriptorsRejectsUnsealedAndOversizedDescriptors(t *testing.T) {
	unsealed, err := os.CreateTemp(t.TempDir(), "unsealed")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := unsealed.WriteString("not sealed"); err != nil {
		t.Fatal(err)
	}
	if _, err := unsealed.Seek(0, 0); err != nil {
		t.Fatal(err)
	}
	if _, err := readSecretDescriptors([]SecretMount{{Name: "plain"}}, func(int) (*os.File, error) {
		return unsealed, nil
	}); err == nil {
		t.Fatal("ordinary file descriptor was accepted as a secret memfd")
	}

	oversized, err := createSealedSecretMemfd("large", make([]byte, maxSecretBytes+1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := readSecretDescriptors([]SecretMount{{Name: "large"}}, func(int) (*os.File, error) {
		return oversized, nil
	}); err == nil {
		t.Fatal("oversized sealed memfd was accepted")
	}
}

func TestWriteSecretFilesAtCreatesNonWritableReadOnlyFiles(t *testing.T) {
	directory := t.TempDir()
	payloads := []secretPayload{
		{Name: "db-password", Data: []byte("database-secret")},
		{Name: "api-token", Data: []byte("api-secret")},
	}
	if err := writeSecretFilesAt(directory, payloads, os.Getuid(), os.Getgid()); err != nil {
		t.Fatalf("writeSecretFilesAt(): %v", err)
	}
	for _, payload := range payloads {
		path := filepath.Join(directory, payload.Name)
		got, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != string(payload.Data) {
			t.Errorf("%s contents = %q, want %q", payload.Name, got, payload.Data)
		}
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != secretFileMode {
			t.Errorf("%s mode = %04o, want %04o", payload.Name, info.Mode().Perm(), secretFileMode)
		}
	}
	if err := writeSecretFilesAt(directory, []secretPayload{{Name: "db-password", Data: []byte("replacement")}}, os.Getuid(), os.Getgid()); err == nil {
		t.Fatal("existing secret file was overwritten")
	}
	got, err := os.ReadFile(filepath.Join(directory, "db-password"))
	if err != nil || string(got) != "database-secret" {
		t.Fatalf("existing secret changed after duplicate create: %q, %v", got, err)
	}
}

func TestWriteSecretFilesAtRejectsSymlinkDirectoryAndInvalidNames(t *testing.T) {
	directory := t.TempDir()
	link := filepath.Join(t.TempDir(), "secrets-link")
	if err := os.Symlink(directory, link); err != nil {
		t.Fatal(err)
	}
	if err := writeSecretFilesAt(link, []secretPayload{{Name: "token", Data: []byte("x")}}, os.Getuid(), os.Getgid()); err == nil {
		t.Fatal("symlink secret directory was accepted")
	}
	for _, name := range []string{"", ".", "..", "../escape", "nested/name", "with space", "secret\n"} {
		if err := writeSecretFilesAt(directory, []secretPayload{{Name: name, Data: []byte("x")}}, os.Getuid(), os.Getgid()); err == nil {
			t.Errorf("invalid secret name %q was accepted", name)
		}
	}
}

func TestReadSecretDescriptorsEnforcesAggregateByteLimit(t *testing.T) {
	mounts := make([]SecretMount, 5)
	files := make([]*os.File, 5)
	for index := range mounts {
		name := "secret-" + strconv.Itoa(index)
		mounts[index] = SecretMount{Name: name}
		file, err := createSealedSecretMemfd(name, make([]byte, maxSecretBytes))
		if err != nil {
			for _, opened := range files {
				if opened != nil {
					_ = opened.Close()
				}
			}
			t.Fatal(err)
		}
		files[index] = file
	}
	if _, err := readSecretDescriptors(mounts, func(index int) (*os.File, error) {
		return files[index], nil
	}); err == nil || !strings.Contains(err.Error(), "combined secrets") {
		t.Fatalf("aggregate secret limit error = %v", err)
	}
}
