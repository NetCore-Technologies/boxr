package image

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"sort"
	"strings"
	"time"
)

const (
	maxSBOMPackageDatabaseBytes = 16 << 20
	maxSBOMPackages             = 100000
)

type SBOMPackage struct {
	Ecosystem    string `json:"ecosystem"`
	Name         string `json:"name"`
	Version      string `json:"version"`
	Architecture string `json:"architecture,omitempty"`
	License      string `json:"license,omitempty"`
	Source       string `json:"source,omitempty"`
	Database     string `json:"database"`
	PURL         string `json:"purl"`
}

func readImagePackages(root *os.Root) ([]SBOMPackage, error) {
	packages := make([]SBOMPackage, 0)
	seen := make(map[string]struct{})
	for _, database := range []struct {
		path      string
		ecosystem string
		parser    func([]byte) []SBOMPackage
	}{
		{path: "var/lib/dpkg/status", ecosystem: "deb", parser: parseDpkgStatus},
		{path: "lib/apk/db/installed", ecosystem: "apk", parser: parseAPKInstalled},
		{path: "usr/lib/apk/db/installed", ecosystem: "apk", parser: parseAPKInstalled},
	} {
		data, exists, err := readPackageDatabase(root, database.path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", database.path, err)
		}
		if !exists {
			continue
		}
		for _, item := range database.parser(data) {
			item.Ecosystem = database.ecosystem
			item.Database = database.path
			item.PURL = packagePURL(item)
			if _, exists := seen[item.PURL]; exists {
				continue
			}
			seen[item.PURL] = struct{}{}
			packages = append(packages, item)
			if len(packages) > maxSBOMPackages {
				return nil, fmt.Errorf("image package databases exceed the %d-package limit", maxSBOMPackages)
			}
		}
	}
	sort.Slice(packages, func(i, j int) bool {
		left, right := packages[i], packages[j]
		if left.Ecosystem != right.Ecosystem {
			return left.Ecosystem < right.Ecosystem
		}
		if left.Name != right.Name {
			return left.Name < right.Name
		}
		if left.Version != right.Version {
			return left.Version < right.Version
		}
		return left.Architecture < right.Architecture
	})
	return packages, nil
}

func readPackageDatabase(root *os.Root, name string) ([]byte, bool, error) {
	info, err := root.Lstat(name)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil, false, nil
		}
		return nil, false, err
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return nil, true, fmt.Errorf("package database must be a regular non-symlink file")
	}
	if info.Size() < 0 || info.Size() > maxSBOMPackageDatabaseBytes {
		return nil, true, fmt.Errorf("package database exceeds the %d-byte limit", maxSBOMPackageDatabaseBytes)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, true, err
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return nil, true, err
	}
	if !opened.Mode().IsRegular() || !os.SameFile(info, opened) || opened.Size() != info.Size() {
		return nil, true, fmt.Errorf("package database changed while opening")
	}
	data, err := io.ReadAll(io.LimitReader(file, maxSBOMPackageDatabaseBytes+1))
	if err != nil {
		return nil, true, err
	}
	if int64(len(data)) > maxSBOMPackageDatabaseBytes || int64(len(data)) != info.Size() {
		return nil, true, fmt.Errorf("package database size changed or exceeds the %d-byte limit", maxSBOMPackageDatabaseBytes)
	}
	after, err := file.Stat()
	if err != nil {
		return nil, true, err
	}
	if !os.SameFile(opened, after) || after.Size() != opened.Size() || after.ModTime() != opened.ModTime() {
		return nil, true, fmt.Errorf("package database changed while reading")
	}
	return data, true, nil
}

func parseDpkgStatus(data []byte) []SBOMPackage {
	packages := make([]SBOMPackage, 0)
	fields := make(map[string]string)
	flush := func() {
		if fields["Status"] == "install ok installed" {
			name, version := fields["Package"], fields["Version"]
			if validPackageField(name) && validPackageField(version) {
				packages = append(packages, SBOMPackage{
					Name: name, Version: version, Architecture: fields["Architecture"], Source: fields["Source"],
				})
			}
		}
		clear(fields)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(line) == "" {
			flush()
			continue
		}
		if strings.HasPrefix(line, " ") || strings.HasPrefix(line, "\t") {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		if _, exists := fields[key]; !exists {
			fields[key] = strings.TrimSpace(value)
		}
	}
	flush()
	return packages
}

func parseAPKInstalled(data []byte) []SBOMPackage {
	packages := make([]SBOMPackage, 0)
	fields := make(map[byte]string)
	flush := func() {
		name, version := fields['P'], fields['V']
		if validPackageField(name) && validPackageField(version) {
			packages = append(packages, SBOMPackage{
				Name: name, Version: version, Architecture: fields['A'],
				License: fields['L'], Source: fields['o'],
			})
		}
		clear(fields)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if line == "" {
			flush()
			continue
		}
		if len(line) < 2 || line[1] != ':' {
			continue
		}
		if _, exists := fields[line[0]]; !exists {
			fields[line[0]] = line[2:]
		}
	}
	flush()
	return packages
}

func validPackageField(value string) bool {
	return value != "" && len(value) <= 512 && strings.TrimSpace(value) == value &&
		!strings.ContainsAny(value, "\x00\r\n\t ")
}

func packagePURL(item SBOMPackage) string {
	name := url.PathEscape(item.Name)
	version := url.PathEscape(item.Version)
	prefix := "pkg:deb/"
	if item.Ecosystem == "apk" {
		prefix = "pkg:apk/alpine/"
	}
	result := prefix + name
	if version != "" {
		result += "@" + version
	}
	query := url.Values{}
	if item.Architecture != "" {
		query.Set("arch", item.Architecture)
	}
	if encoded := query.Encode(); encoded != "" {
		result += "?" + encoded
	}
	return result
}

type SPDXDocument struct {
	SPDXVersion       string             `json:"spdxVersion"`
	DataLicense       string             `json:"dataLicense"`
	SPDXID            string             `json:"SPDXID"`
	Name              string             `json:"name"`
	DocumentNamespace string             `json:"documentNamespace"`
	CreationInfo      SPDXCreationInfo   `json:"creationInfo"`
	Packages          []SPDXPackage      `json:"packages"`
	Files             []SPDXFile         `json:"files"`
	Relationships     []SPDXRelationship `json:"relationships"`
	Comment           string             `json:"comment,omitempty"`
}

type SPDXCreationInfo struct {
	Created  string   `json:"created"`
	Creators []string `json:"creators"`
}

type SPDXPackage struct {
	SPDXID           string                  `json:"SPDXID"`
	Name             string                  `json:"name"`
	VersionInfo      string                  `json:"versionInfo,omitempty"`
	DownloadLocation string                  `json:"downloadLocation"`
	FilesAnalyzed    bool                    `json:"filesAnalyzed"`
	LicenseConcluded string                  `json:"licenseConcluded"`
	LicenseDeclared  string                  `json:"licenseDeclared"`
	CopyrightText    string                  `json:"copyrightText"`
	ExternalRefs     []SPDXExternalReference `json:"externalRefs,omitempty"`
}

type SPDXExternalReference struct {
	ReferenceCategory string `json:"referenceCategory"`
	ReferenceType     string `json:"referenceType"`
	ReferenceLocator  string `json:"referenceLocator"`
}

type SPDXFile struct {
	SPDXID             string         `json:"SPDXID"`
	FileName           string         `json:"fileName"`
	FileTypes          []string       `json:"fileTypes"`
	Checksums          []SPDXChecksum `json:"checksums,omitempty"`
	LicenseConcluded   string         `json:"licenseConcluded"`
	LicenseInfoInFiles []string       `json:"licenseInfoInFiles"`
	CopyrightText      string         `json:"copyrightText"`
}

type SPDXChecksum struct {
	Algorithm     string `json:"algorithm"`
	ChecksumValue string `json:"checksumValue"`
}

type SPDXRelationship struct {
	SPDXElementID      string `json:"spdxElementId"`
	RelationshipType   string `json:"relationshipType"`
	RelatedSPDXElement string `json:"relatedSpdxElement"`
}

func (report SBOM) SPDX() SPDXDocument {
	document := SPDXDocument{
		SPDXVersion:       "SPDX-2.3",
		DataLicense:       "CC0-1.0",
		SPDXID:            "SPDXRef-DOCUMENT",
		Name:              "Boxr image " + report.Reference,
		DocumentNamespace: "https://boxr.dev/spdx/" + strings.TrimPrefix(report.Manifest, "sha256:"),
		CreationInfo: SPDXCreationInfo{
			Created:  time.Now().UTC().Format("2006-01-02T15:04:05Z"),
			Creators: []string{"Tool: Boxr"},
		},
		Packages:      make([]SPDXPackage, 0, len(report.Packages)),
		Files:         make([]SPDXFile, 0, len(report.Entries)),
		Relationships: make([]SPDXRelationship, 0, len(report.Packages)+len(report.Entries)),
		Comment:       "Filesystem and installed-package inventory for a verified Boxr image; package-to-file ownership and vulnerability status are not asserted.",
	}
	for index, item := range report.Packages {
		id := fmt.Sprintf("SPDXRef-Package-%06d", index+1)
		document.Packages = append(document.Packages, SPDXPackage{
			SPDXID: id, Name: item.Name, VersionInfo: item.Version,
			DownloadLocation: "NOASSERTION", FilesAnalyzed: false,
			LicenseConcluded:   "NOASSERTION", LicenseDeclared: "NOASSERTION",
			CopyrightText:      "NOASSERTION",
			ExternalRefs: []SPDXExternalReference{{
				ReferenceCategory: "PACKAGE-MANAGER",
				ReferenceType:     "purl",
				ReferenceLocator:  item.PURL,
			}},
		})
		document.Relationships = append(document.Relationships, SPDXRelationship{
			SPDXElementID:      "SPDXRef-DOCUMENT",
			RelationshipType:   "DESCRIBES",
			RelatedSPDXElement: id,
		})
	}
	fileIndex := 0
	for _, item := range report.Entries {
		if item.Type != "file" && item.Type != "symlink" {
			continue
		}
		fileIndex++
		file := SPDXFile{
			SPDXID:             fmt.Sprintf("SPDXRef-File-%06d", fileIndex),
			FileName:           "./" + item.Path,
			FileTypes:          []string{"OTHER"},
			LicenseConcluded:   "NOASSERTION",
			LicenseInfoInFiles: []string{"NOASSERTION"},
			CopyrightText:      "NOASSERTION",
		}
		if item.SHA256 != "" {
			file.Checksums = []SPDXChecksum{{Algorithm: "SHA256", ChecksumValue: item.SHA256}}
		}
		document.Files = append(document.Files, file)
		document.Relationships = append(document.Relationships, SPDXRelationship{
			SPDXElementID:      "SPDXRef-DOCUMENT",
			RelationshipType:   "DESCRIBES",
			RelatedSPDXElement: file.SPDXID,
		})
	}
	return document
}

type CycloneDXDocument struct {
	BOMFormat   string               `json:"bomFormat"`
	SpecVersion string               `json:"specVersion"`
	Version     int                  `json:"version"`
	Metadata    CycloneDXMetadata    `json:"metadata"`
	Components  []CycloneDXComponent `json:"components"`
}

type CycloneDXMetadata struct {
	Timestamp string         `json:"timestamp"`
	Tools     CycloneDXTools `json:"tools"`
}

type CycloneDXTools struct {
	Components []CycloneDXTool `json:"components"`
}

type CycloneDXTool struct {
	Type string `json:"type"`
	Name string `json:"name"`
}

type CycloneDXComponent struct {
	Type       string              `json:"type"`
	BOMRef     string              `json:"bom-ref"`
	Name       string              `json:"name"`
	Version    string              `json:"version,omitempty"`
	PURL       string              `json:"purl,omitempty"`
	Hashes     []CycloneDXHash     `json:"hashes,omitempty"`
	Properties []CycloneDXProperty `json:"properties,omitempty"`
}

type CycloneDXHash struct {
	Algorithm string `json:"alg"`
	Content   string `json:"content"`
}

type CycloneDXProperty struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

func (report SBOM) CycloneDX() CycloneDXDocument {
	document := CycloneDXDocument{
		BOMFormat:   "CycloneDX",
		SpecVersion: "1.7",
		Version:     1,
		Metadata: CycloneDXMetadata{
			Timestamp: time.Now().UTC().Format(time.RFC3339),
			Tools:     CycloneDXTools{Components: []CycloneDXTool{{Type: "application", Name: "Boxr"}}},
		},
		Components: make([]CycloneDXComponent, 0, len(report.Packages)+len(report.Entries)),
	}
	for _, item := range report.Packages {
		properties := []CycloneDXProperty{
			{Name: "boxr:ecosystem", Value: item.Ecosystem},
			{Name: "boxr:architecture", Value: item.Architecture},
			{Name: "boxr:package-database", Value: item.Database},
		}
		if item.License != "" {
			properties = append(properties, CycloneDXProperty{Name: "boxr:license", Value: item.License})
		}
		document.Components = append(document.Components, CycloneDXComponent{
			Type: "library", BOMRef: item.PURL, Name: item.Name, Version: item.Version,
			PURL: item.PURL, Properties: properties,
		})
	}
	for _, item := range report.Entries {
		if item.Type != "file" && item.Type != "symlink" {
			continue
		}
		sum := sha256.Sum256([]byte(item.Path))
		component := CycloneDXComponent{
			Type:       "file",
			BOMRef:     "urn:boxr:file:" + hex.EncodeToString(sum[:]),
			Name:       item.Path,
			Properties: []CycloneDXProperty{{Name: "boxr:mode", Value: item.Mode}},
		}
		if item.SHA256 != "" {
			component.Hashes = []CycloneDXHash{{Algorithm: "SHA-256", Content: item.SHA256}}
		}
		if item.LinkTarget != "" {
			component.Properties = append(component.Properties, CycloneDXProperty{Name: "boxr:link-target", Value: item.LinkTarget})
		}
		document.Components = append(document.Components, component)
	}
	sort.Slice(document.Components, func(i, j int) bool {
		return document.Components[i].BOMRef < document.Components[j].BOMRef
	})
	return document
}
