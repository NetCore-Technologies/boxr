package image

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
)

type dockerTestEntry struct {
	name string
	kind byte
	data []byte
	link string
}

func dockerTestLayer(t *testing.T, entries ...dockerTestEntry) ([]byte, string) {
	t.Helper()
	var buffer bytes.Buffer
	writer := tar.NewWriter(&buffer)
	for _, entry := range entries {
		kind := entry.kind
		if kind == 0 {
			kind = tar.TypeReg
		}
		header := &tar.Header{Name: entry.name, Typeflag: kind, Mode: 0644, Size: int64(len(entry.data)), Linkname: entry.link}
		if kind == tar.TypeDir {
			header.Mode = 0755
			header.Size = 0
		}
		if kind == tar.TypeSymlink || kind == tar.TypeLink {
			header.Size = 0
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if len(entry.data) > 0 {
			if _, err := writer.Write(entry.data); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := writer.Close(); err != nil {
		t.Fatal(err)
	}
	data := buffer.Bytes()
	sum := sha256.Sum256(data)
	return append([]byte(nil), data...), "sha256:" + hex.EncodeToString(sum[:])
}

func FuzzCleanDockerArchivePath(f *testing.F) {
	for _, seed := range []string{
		"etc/passwd", "usr/bin/tool", "./etc/os-release", ".", "./",
		"", "/", "/etc/passwd", "../escape", "etc/../../host",
		"nested/../escape", "a//b", "a:b", "a\\b", "nul\x00byte",
	} {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, name string) {
		clean, err := cleanDockerArchivePath(name)
		if err != nil {
			return
		}
		if clean == "." {
			// Normalized root paths are safe; the caller decides whether the
			// archive root itself is a valid entry for the current operation.
			return
		}
		if clean == "" || !filepath.IsLocal(filepath.FromSlash(clean)) {
			t.Fatalf("accepted Docker archive path is not local: input=%q clean=%q", name, clean)
		}
		if filepath.ToSlash(filepath.Clean(filepath.FromSlash(clean))) != clean {
			t.Fatalf("accepted Docker archive path is not canonical: input=%q clean=%q", name, clean)
		}
		for _, component := range strings.Split(clean, "/") {
			if component == "" || component == "." || component == ".." || strings.ContainsAny(component, ":\\\x00") {
				t.Fatalf("accepted Docker archive path has unsafe component: input=%q clean=%q component=%q", name, clean, component)
			}
		}
	})
}

func TestApplyLayerArchiveRejectsHardLinkToSymlink(t *testing.T) {
	root := t.TempDir()
	layer, _ := dockerTestLayer(t,
		dockerTestEntry{name: "real", data: []byte("regular file")},
		dockerTestEntry{name: "alias", kind: tar.TypeSymlink, link: "real"},
		dockerTestEntry{name: "copy", kind: tar.TypeLink, link: "alias"},
	)
	archive := filepath.Join(t.TempDir(), "hardlink-to-symlink.tar")
	if err := os.WriteFile(archive, layer, 0600); err != nil {
		t.Fatal(err)
	}
	if err := ApplyLayerArchive(root, archive); err == nil {
		t.Fatal("Docker layer hard link to a symlink was accepted")
	}
	if _, err := os.Lstat(filepath.Join(root, "copy")); !os.IsNotExist(err) {
		t.Fatalf("rejected hard link created a destination path: %v", err)
	}
	data, err := os.ReadFile(filepath.Join(root, "real"))
	if err != nil || string(data) != "regular file" {
		t.Fatalf("previous regular entry changed after rejection: data=%q err=%v", data, err)
	}
}

func TestApplyLayerArchiveSupportsZstandard(t *testing.T) {
	plain, _ := dockerTestLayer(t, dockerTestEntry{name: "usr/share/boxr-zstd", data: []byte("zstandard layer\n")})
	var encoded bytes.Buffer
	writer, err := zstd.NewWriter(&encoded, zstd.WithEncoderConcurrency(1))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := writer.Write(plain); err != nil {
		t.Fatal(err)
	}
	writer.Close()

	archive := filepath.Join(t.TempDir(), "layer.tar.zst")
	if err := os.WriteFile(archive, encoded.Bytes(), 0600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	if err := ApplyLayerArchive(root, archive); err != nil {
		t.Fatalf("apply Zstandard layer: %v", err)
	}
	got, err := os.ReadFile(filepath.Join(root, "usr/share/boxr-zstd"))
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "zstandard layer\n" {
		t.Fatalf("layer content = %q", got)
	}
}

func writeDockerFixture(t *testing.T, pathname string, compressOuter, corruptDiff bool, firstLayerPath string) {
	t.Helper()
	layerOne, diffOne := dockerTestLayer(t,
		dockerTestEntry{name: "etc/motd", data: []byte("old message\n")},
		dockerTestEntry{name: "opt/app", data: []byte("application\n")},
		dockerTestEntry{name: "var/cache/old", data: []byte("old cache\n")},
	)
	layerTwo, diffTwo := dockerTestLayer(t,
		dockerTestEntry{name: "etc/.wh.motd"},
		dockerTestEntry{name: "etc/new", data: []byte("new message\n")},
		dockerTestEntry{name: "var/cache/.wh..wh..opq"},
		dockerTestEntry{name: "var/cache/new", data: []byte("new cache\n")},
	)
	if firstLayerPath != "" {
		layerOne, diffOne = dockerTestLayer(t, dockerTestEntry{name: firstLayerPath, data: []byte("bad path\n")})
	}
	if corruptDiff {
		diffTwo = "sha256:" + strings.Repeat("0", 64)
	}
	config, err := json.Marshal(map[string]any{
		"created":      "2026-11-20T00:00:00Z",
		"architecture": "amd64",
		"os":           "linux",
		"config": ImageRuntimeConfig{
			Env:        []string{"APP_ENV=production"},
			Entrypoint: []string{"/usr/bin/app"},
			Cmd:        []string{"--serve"},
			WorkingDir: "/srv/app",
			Labels:     map[string]string{"org.example.name": "demo"},
		},
		"rootfs": map[string]any{"type": "layers", "diff_ids": []string{diffOne, diffTwo}},
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := json.Marshal([]dockerManifestEntry{{
		Config:   "config.json",
		RepoTags: []string{"demo:latest", "demo:stable"},
		Layers:   []string{"layer-one/layer.tar", "layer-two/layer.tar"},
	}})
	if err != nil {
		t.Fatal(err)
	}

	file, err := os.Create(pathname)
	if err != nil {
		t.Fatal(err)
	}
	var output = file
	var compressed *gzip.Writer
	if compressOuter {
		compressed = gzip.NewWriter(file)
		output = nil
	}
	var tarOutput *tar.Writer
	if compressed != nil {
		tarOutput = tar.NewWriter(compressed)
	} else {
		tarOutput = tar.NewWriter(output)
	}
	writeFile := func(name string, data []byte) {
		t.Helper()
		if err := tarOutput.WriteHeader(&tar.Header{Name: name, Typeflag: tar.TypeReg, Mode: 0600, Size: int64(len(data))}); err != nil {
			t.Fatal(err)
		}
		if _, err := tarOutput.Write(data); err != nil {
			t.Fatal(err)
		}
	}
	writeFile("manifest.json", manifest)
	writeFile("config.json", config)
	writeFile("layer-one/layer.tar", layerOne)
	writeFile("layer-two/layer.tar", layerTwo)
	if err := tarOutput.Close(); err != nil {
		t.Fatal(err)
	}
	if compressed != nil {
		if err := compressed.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestLoadDockerSaveArchiveAppliesLayersAndWhiteouts(t *testing.T) {
	for _, compressed := range []bool{false, true} {
		name := "plain-tar"
		if compressed {
			name = "gzip-tar"
		}
		t.Run(name, func(t *testing.T) {
			useStore(t)
			archive := filepath.Join(t.TempDir(), "docker-save.tar")
			writeDockerFixture(t, archive, compressed, false, "")
			loaded, err := Load(archive)
			if err != nil {
				t.Fatalf("Load Docker save archive: %v", err)
			}
			if len(loaded) != 2 || loaded[0].Reference != "demo:latest" || loaded[1].Reference != "demo:stable" {
				t.Fatalf("unexpected imported tags: %+v", loaded)
			}
			inspected, err := Inspect("demo:latest")
			if err != nil {
				t.Fatal(err)
			}
			if inspected.Arch != "amd64" || inspected.OS != "linux" ||
				len(inspected.RuntimeConfig.Cmd) != 1 || inspected.RuntimeConfig.Cmd[0] != "--serve" ||
				inspected.RuntimeConfig.WorkingDir != "/srv/app" {
				t.Fatalf("runtime metadata was not preserved: %+v", inspected)
			}

			destination := filepath.Join(t.TempDir(), "rootfs")
			if _, err := Unpack("demo:latest", destination); err != nil {
				t.Fatal(err)
			}
			for _, removed := range []string{"etc/motd", "var/cache/old"} {
				if _, err := os.Lstat(filepath.Join(destination, filepath.FromSlash(removed))); !os.IsNotExist(err) {
					t.Errorf("whiteout did not remove %s (error %v)", removed, err)
				}
			}
			for name, expected := range map[string]string{
				"etc/new":       "new message\n",
				"opt/app":       "application\n",
				"var/cache/new": "new cache\n",
			} {
				actual, err := os.ReadFile(filepath.Join(destination, filepath.FromSlash(name)))
				if err != nil {
					t.Errorf("read %s: %v", name, err)
					continue
				}
				if string(actual) != expected {
					t.Errorf("%s = %q, want %q", name, actual, expected)
				}
			}
		})
	}
}

func TestLoadDockerSaveRejectsLayerTraversalBeforePublishing(t *testing.T) {
	useStore(t)
	archive := filepath.Join(t.TempDir(), "malicious.tar")
	writeDockerFixture(t, archive, false, false, "../escape")
	if _, err := Load(archive); err == nil {
		t.Fatal("layer path traversal was accepted")
	}
	items, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("failed import published image tags: %+v", items)
	}
}

func TestLoadDockerSaveRejectsDiffIDMismatchBeforePublishing(t *testing.T) {
	useStore(t)
	archive := filepath.Join(t.TempDir(), "corrupt.tar")
	writeDockerFixture(t, archive, false, true, "")
	if _, err := Load(archive); err == nil || !strings.Contains(err.Error(), "diff_id mismatch") {
		t.Fatalf("expected diff_id mismatch, got %v", err)
	}
	items, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 0 {
		t.Fatalf("corrupt import published image tags: %+v", items)
	}
}

func TestApplyLayerArchiveDoesNotFollowExistingSymlinkParents(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	sentinel := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(sentinel, []byte("outside stays untouched"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "pivot")); err != nil {
		t.Skipf("symlinks are unavailable: %v", err)
	}

	layer, _ := dockerTestLayer(t, dockerTestEntry{
		name: "pivot/payload",
		data: []byte("confined to rootfs"),
	})
	archive := filepath.Join(t.TempDir(), "layer.tar")
	if err := os.WriteFile(archive, layer, 0600); err != nil {
		t.Fatal(err)
	}
	if err := ApplyLayerArchive(root, archive); err != nil {
		t.Fatalf("apply layer with a symlink parent: %v", err)
	}
	if data, err := os.ReadFile(sentinel); err != nil || string(data) != "outside stays untouched" {
		t.Fatalf("symlink parent changed an external file: %q, %v", data, err)
	}
	info, err := os.Lstat(filepath.Join(root, "pivot"))
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		t.Fatalf("symlink parent was not safely replaced by a directory: info=%v err=%v", info, err)
	}
	payload, err := os.ReadFile(filepath.Join(root, "pivot", "payload"))
	if err != nil || string(payload) != "confined to rootfs" {
		t.Fatalf("payload was not created inside rootfs: %q, %v", payload, err)
	}
}

func TestApplyLayerArchivePreservesContainerAbsoluteSymlinks(t *testing.T) {
	root := t.TempDir()
	layer, _ := dockerTestLayer(t,
		dockerTestEntry{name: "usr/bin/", kind: tar.TypeDir},
		dockerTestEntry{name: "bin", kind: tar.TypeSymlink, link: "/usr/bin"},
		dockerTestEntry{name: "bin/tool", data: []byte("container path resolved safely")},
	)
	archive := filepath.Join(t.TempDir(), "absolute-symlink.tar")
	if err := os.WriteFile(archive, layer, 0600); err != nil {
		t.Fatal(err)
	}
	if err := ApplyLayerArchive(root, archive); err != nil {
		t.Fatalf("apply layer containing an absolute container symlink: %v", err)
	}
	info, err := os.Lstat(filepath.Join(root, "bin"))
	if err != nil || info.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("container symlink was not preserved: info=%v err=%v", info, err)
	}
	target, err := os.Readlink(filepath.Join(root, "bin"))
	if err != nil || target != "usr/bin" {
		t.Fatalf("absolute container symlink target = %q, %v", target, err)
	}
	payload, err := os.ReadFile(filepath.Join(root, "usr", "bin", "tool"))
	if err != nil || string(payload) != "container path resolved safely" {
		t.Fatalf("layer file was not written to the resolved in-root target: %q, %v", payload, err)
	}
}

func TestExtractDockerArchiveRejectsSymlinksAndTraversal(t *testing.T) {
	for _, entry := range []dockerTestEntry{
		{name: "../escape", data: []byte("no")},
		{name: "link", kind: tar.TypeSymlink, link: "../../outside"},
	} {
		archive := filepath.Join(t.TempDir(), "unsafe.tar")
		file, err := os.Create(archive)
		if err != nil {
			t.Fatal(err)
		}
		writer := tar.NewWriter(file)
		if err := writer.WriteHeader(&tar.Header{Name: "manifest.json", Typeflag: tar.TypeReg, Mode: 0600, Size: 2}); err != nil {
			t.Fatal(err)
		}
		_, _ = writer.Write([]byte("[]"))
		header := &tar.Header{Name: entry.name, Typeflag: entry.kind, Mode: 0600, Size: int64(len(entry.data)), Linkname: entry.link}
		if entry.kind == 0 {
			header.Typeflag = tar.TypeReg
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if len(entry.data) > 0 {
			_, _ = writer.Write(entry.data)
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
		if err := extractDockerArchive(archive, t.TempDir()); err == nil {
			t.Errorf("unsafe outer archive entry %q was accepted", entry.name)
		}
	}
}

func TestDockerArchiveTagsPreflightsManifestWithoutImport(t *testing.T) {
	for _, compressOuter := range []bool{false, true} {
		name := "tar"
		if compressOuter {
			name = "gzip"
		}
		t.Run(name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "docker-save.tar")
			writeDockerFixture(t, archivePath, compressOuter, false, "")
			tags, err := DockerArchiveTags(archivePath)
			if err != nil {
				t.Fatalf("preflight Docker archive tags: %v", err)
			}
			if len(tags) != 2 || tags[0] != "demo:latest" || tags[1] != "demo:stable" {
				t.Fatalf("Docker archive tags = %v", tags)
			}
		})
	}
}

func TestDockerArchiveTagsRejectsUnsafeAndDuplicateManifests(t *testing.T) {
	writeArchive := func(t *testing.T, pathname, memberName string, kind byte, manifest []byte) {
		t.Helper()
		file, err := os.Create(pathname)
		if err != nil {
			t.Fatal(err)
		}
		writer := tar.NewWriter(file)
		header := &tar.Header{
			Name: memberName, Mode: 0600, Size: int64(len(manifest)),
			Typeflag: kind,
		}
		if kind == tar.TypeSymlink {
			header.Size = 0
			header.Linkname = "elsewhere"
		}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatal(err)
		}
		if kind != tar.TypeSymlink {
			if _, err := writer.Write(manifest); err != nil {
				t.Fatal(err)
			}
		}
		if err := writer.Close(); err != nil {
			t.Fatal(err)
		}
		if err := file.Close(); err != nil {
			t.Fatal(err)
		}
	}

	duplicateManifest, err := json.Marshal([]dockerManifestEntry{
		{Config: "one.json", RepoTags: []string{"demo:latest"}},
		{Config: "two.json", RepoTags: []string{"demo:latest"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	invalidTagManifest, err := json.Marshal([]dockerManifestEntry{
		{Config: "one.json", RepoTags: []string{"bad reference"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name       string
		memberName string
		kind       byte
		manifest   []byte
	}{
		{name: "duplicate tags", memberName: "manifest.json", kind: tar.TypeReg, manifest: duplicateManifest},
		{name: "invalid tag", memberName: "manifest.json", kind: tar.TypeReg, manifest: invalidTagManifest},
		{name: "manifest symlink", memberName: "manifest.json", kind: tar.TypeSymlink},
		{name: "traversal manifest", memberName: "../manifest.json", kind: tar.TypeReg, manifest: invalidTagManifest},
	} {
		t.Run(test.name, func(t *testing.T) {
			archivePath := filepath.Join(t.TempDir(), "unsafe.tar")
			writeArchive(t, archivePath, test.memberName, test.kind, test.manifest)
			if _, err := DockerArchiveTags(archivePath); err == nil {
				t.Fatal("unsafe or invalid Docker archive manifest was accepted")
			}
		})
	}
}
