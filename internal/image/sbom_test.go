package image

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"
)

func TestGenerateSBOMHashesFilesAndRecordsSymlinksWithoutFollowing(t *testing.T) {
	useStore(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0755); err != nil {
		t.Fatal(err)
	}
	content := []byte("boxr filesystem inventory\n")
	if err := os.WriteFile(filepath.Join(root, "etc", "boxr.conf"), content, 0640); err != nil {
		t.Fatal(err)
	}
	outside := filepath.Join(t.TempDir(), "host-secret")
	if err := os.WriteFile(outside, []byte("must not be read"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "etc", "host-link")); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportRootFSWithConfig(root, "demo:sbom", "linux", "arm64", "v8", ImageRuntimeConfig{}); err != nil {
		t.Fatal(err)
	}
	report, err := GenerateSBOM("demo:sbom", 100)
	if err != nil {
		t.Fatalf("GenerateSBOM: %v", err)
	}
	if report.Kind != "boxr.filesystem-inventory" || report.Manifest == "" || report.Architecture != "arm64" || report.Variant != "v8" || report.FileCount != 1 || report.DirectoryCount != 1 || report.SymlinkCount != 1 {
		t.Fatalf("unexpected SBOM metadata: %+v", report)
	}
	sum := sha256.Sum256(content)
	wantHash := hex.EncodeToString(sum[:])
	foundFile, foundLink := false, false
	for _, entry := range report.Entries {
		switch entry.Path {
		case "etc/boxr.conf":
			foundFile = entry.Type == "file" && entry.SHA256 == wantHash && entry.Size == int64(len(content)) && entry.Mode == "0640"
		case "etc/host-link":
			foundLink = entry.Type == "symlink" && entry.LinkTarget != "" && entry.SHA256 == ""
		}
	}
	if !foundFile || !foundLink {
		t.Fatalf("SBOM did not inventory expected file and symlink: %+v", report.Entries)
	}
}

func TestGenerateSBOMRejectsInvalidEntryLimitAndOverflow(t *testing.T) {
	useStore(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "one"), []byte("1"), 0644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "two"), []byte("2"), 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportRootFS(root, "demo:sbom-limit"); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateSBOM("demo:sbom-limit", 0); err == nil {
		t.Fatal("zero entry limit unexpectedly accepted")
	}
	if _, err := GenerateSBOM("demo:sbom-limit", 1); err == nil {
		t.Fatal("entry limit overflow unexpectedly accepted")
	}
}

func TestGenerateSBOMRejectsMissingImage(t *testing.T) {
	useStore(t)
	if _, err := GenerateSBOM("demo:missing-sbom", 10); err == nil {
		t.Fatal("missing image unexpectedly accepted")
	}
}

package image

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGenerateSBOMEnrichesDpkgAndAPKPackages(t *testing.T) {
	useStore(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "var/lib/dpkg"), 0755); err != nil {
		t.Fatal(err)
	}
	dpkg := "Package: curl\nStatus: install ok installed\nVersion: 8.5.0-1\nArchitecture: amd64\n\n" +
		"Package: removed-package\nStatus: deinstall ok config-files\nVersion: 1.0\nArchitecture: amd64\n\n"
	if err := os.WriteFile(filepath.Join(root, "var/lib/dpkg/status"), []byte(dpkg), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "lib/apk/db"), 0755); err != nil {
		t.Fatal(err)
	}
	apk := "C:Q1\nP:musl\nV:1.2.4-r2\nA:x86_64\nL:MIT\no:musl\n\n"
	if err := os.WriteFile(filepath.Join(root, "lib/apk/db/installed"), []byte(apk), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportRootFS(root, "demo:sbom-packages"); err != nil {
		t.Fatal(err)
	}
	report, err := GenerateSBOM("demo:sbom-packages", 100)
	if err != nil {
		t.Fatalf("GenerateSBOM: %v", err)
	}
	if len(report.Packages) != 2 {
		t.Fatalf("package count = %d, want 2: %+v", len(report.Packages), report.Packages)
	}
	var sawDebian, sawAPK bool
	for _, item := range report.Packages {
		switch item.Name {
		case "curl":
			sawDebian = item.Ecosystem == "deb" && item.Version == "8.5.0-1" &&
				item.Architecture == "amd64" && strings.HasPrefix(item.PURL, "pkg:deb/curl@8.5.0-1")
		case "musl":
			sawAPK = item.Ecosystem == "apk" && item.Version == "1.2.4-r2" &&
				item.Architecture == "x86_64" && item.License == "MIT" &&
				item.Source == "musl" && strings.HasPrefix(item.PURL, "pkg:apk/alpine/musl@")
		case "removed-package":
			t.Fatal("dpkg record that is not installed was included")
		}
	}
	if !sawDebian || !sawAPK {
		t.Fatalf("missing package metadata: %+v", report.Packages)
	}
}

func TestGenerateSBOMRejectsSymlinkedPackageDatabase(t *testing.T) {
	useStore(t)
	root := t.TempDir()
	outside := filepath.Join(t.TempDir(), "status")
	if err := os.WriteFile(outside, []byte("Package: host-secret\nStatus: install ok installed\nVersion: 1.0\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "var/lib/dpkg"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "var/lib/dpkg/status")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	if _, err := ImportRootFS(root, "demo:sbom-package-symlink"); err != nil {
		t.Fatal(err)
	}
	if _, err := GenerateSBOM("demo:sbom-package-symlink", 100); err == nil || !strings.Contains(err.Error(), "regular non-symlink") {
		t.Fatalf("symlinked package database accepted: %v", err)
	}
}

func TestSBOMExportsSPDXAndCycloneDX(t *testing.T) {
	useStore(t)
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "hello.txt"), []byte("hello"), 0640); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "var/lib/dpkg"), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "var/lib/dpkg/status"), []byte(
		"Package: ca-certificates\nStatus: install ok installed\nVersion: 2024.02\nArchitecture: all\n\n"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportRootFS(root, "demo:sbom-formats"); err != nil {
		t.Fatal(err)
	}
	report, err := GenerateSBOM("demo:sbom-formats", 100)
	if err != nil {
		t.Fatal(err)
	}
	spdx := report.SPDX()
	if spdx.SPDXVersion != "SPDX-2.3" || spdx.DataLicense != "CC0-1.0" ||
		spdx.SPDXID != "SPDXRef-DOCUMENT" || len(spdx.Packages) != 1 ||
		len(spdx.Files) == 0 || len(spdx.Relationships) < 2 {
		t.Fatalf("invalid SPDX document: %+v", spdx)
	}
	foundChecksum := false
	for _, file := range spdx.Files {
		for _, checksum := range file.Checksums {
			if checksum.Algorithm == "SHA256" && checksum.ChecksumValue != "" {
				foundChecksum = true
			}
		}
	}
	if !foundChecksum {
		t.Fatal("SPDX file inventory omitted the SHA-256 checksum")
	}
	cyclone := report.CycloneDX()
	if cyclone.BOMFormat != "CycloneDX" || cyclone.SpecVersion != "1.6" ||
		cyclone.Version != 1 || len(cyclone.Components) < 2 {
		t.Fatalf("invalid CycloneDX document: %+v", cyclone)
	}
	foundPackage, foundFileHash := false, false
	for _, component := range cyclone.Components {
		if component.Type == "library" && component.PURL == "pkg:deb/ca-certificates@2024.02?arch=all" {
			foundPackage = true
		}
		if component.Type == "file" && len(component.Hashes) > 0 && component.Hashes[0].Algorithm == "SHA-256" {
			foundFileHash = true
		}
	}
	if !foundPackage || !foundFileHash {
		t.Fatalf("CycloneDX components omitted package/file evidence: %+v", cyclone.Components)
	}
}
