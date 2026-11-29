//go:build linux

package container

import (
	"strings"
	"testing"
)

func testPrincipals() map[string]struct{} {
	return map[string]struct{}{"alice": {}, "1000": {}}
}

func TestParseSubIDRangesBuildsMultipleNonOverlappingExtents(t *testing.T) {
	data := []byte("# account:start:count\nalice:100000:65536\nbob:300000:65536\n1000:200000:4096\n")
	ranges, err := parseSubIDRanges(data, testPrincipals(), 1000)
	if err != nil {
		t.Fatalf("parseSubIDRanges(): %v", err)
	}
	if len(ranges) != 2 || ranges[0] != (subIDRange{start: 100000, size: 65536}) ||
		ranges[1] != (subIDRange{start: 200000, size: 4096}) {
		t.Fatalf("ranges = %#v, want the two matching ranges", ranges)
	}

	mappings, err := resolveSubIDMappingsFromData(data, testPrincipals(), 1000)
	if err != nil {
		t.Fatalf("resolveSubIDMappingsFromData(): %v", err)
	}
	formatted, err := formatIDMappings(mappings)
	if err != nil {
		t.Fatalf("formatIDMappings(): %v", err)
	}
	want := "0 1000 1\n1 100000 65536\n65537 200000 4096\n"
	if formatted != want {
		t.Fatalf("formatted map = %q, want %q", formatted, want)
	}
}

func TestParseSubIDRangesRejectsMalformedMatchingEntries(t *testing.T) {
	for _, data := range []string{
		"alice:not-a-number:65536\n",
		"alice:100000:0\n",
		"alice:4294967290:20\n",
		"alice:1000:10\n",
		"alice:100000:10000\nalice:105000:10000\n",
		"alice:100000:10000\nalice:200000:10000\nalice:300000:10000\nalice:400000:10000\nalice:500000:10000\n",
	} {
		t.Run(strings.ReplaceAll(data, "\n", "_"), func(t *testing.T) {
			if _, err := parseSubIDRanges([]byte(data), testPrincipals(), 1000); err == nil {
				t.Fatalf("parseSubIDRanges(%q) unexpectedly succeeded", data)
			}
		})
	}
}

func TestParseSubIDRangesIgnoresUnrelatedAccounts(t *testing.T) {
	data := []byte("bob:not-a-range\nother:0:0\n")
	ranges, err := parseSubIDRanges(data, testPrincipals(), 1000)
	if err != nil {
		t.Fatalf("unrelated entries should not affect this account: %v", err)
	}
	if len(ranges) != 0 {
		t.Fatalf("ranges = %#v, want none", ranges)
	}
}

func TestFormatIDMappingsRejectsEmptyAndOverflowingExtents(t *testing.T) {
	for _, mappings := range [][]IDMapping{
		nil,
		{{ContainerID: 0, HostID: 1000, Size: 0}},
		{{ContainerID: ^uint32(0), HostID: 1000, Size: 2}},
		{{ContainerID: 0, HostID: ^uint32(0), Size: 2}},
		make([]IDMapping, maxUserNamespaceMapExtents+1),
	} {
		if _, err := formatIDMappings(mappings); err == nil {
			t.Errorf("formatIDMappings(%#v) unexpectedly succeeded", mappings)
		}
	}
}

func TestIDMappedByProcMap(t *testing.T) {
	mapping := []byte("0 1000 1\n1 200000 65536\n65537 400000 4096\n")
	for _, id := range []uint32{0, 1, 65536, 65537, 69632} {
		mapped, err := idMappedByProcMap(mapping, id)
		if err != nil || !mapped {
			t.Errorf("ID %d mapped=%t err=%v, want true", id, mapped, err)
		}
	}
	for _, id := range []uint32{69633, 70000} {
		mapped, err := idMappedByProcMap(mapping, id)
		if err != nil || mapped {
			t.Errorf("ID %d mapped=%t err=%v, want false", id, mapped, err)
		}
	}
}

func TestIDMappedByProcMapRejectsMalformedOrOverflowingRanges(t *testing.T) {
	for _, data := range [][]byte{
		[]byte("0 1000\n"),
		[]byte("invalid 1000 1\n"),
		[]byte("4294967295 1000 2\n"),
		[]byte("0 4294967295 2\n"),
	} {
		if _, err := idMappedByProcMap(data, 0); err == nil {
			t.Errorf("idMappedByProcMap(%q) unexpectedly succeeded", data)
		}
	}
}
