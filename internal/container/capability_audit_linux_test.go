//go:build linux

package container

import (
	"strings"
	"testing"
)

func TestParseLinuxCapabilityState(t *testing.T) {
	input := `Name:	boxr
CapInh:	0000000000000005
CapPrm:	000000000000000d
CapEff:	0000000000000009
CapBnd:	000000000000001d
CapAmb:	0000000000000001
`
	state, err := parseLinuxCapabilityState(strings.NewReader(input))
	if err != nil {
		t.Fatalf("parseLinuxCapabilityState(): %v", err)
	}
	if state.Inheritable != 0x5 || state.Permitted != 0xd ||
		state.Effective != 0x9 || state.Bounding != 0x1d || state.Ambient != 0x1 {
		t.Fatalf("parsed capability state = %#v", state)
	}
}

func TestParseLinuxCapabilityStateSupportsKernelsWithoutAmbientCapabilities(t *testing.T) {
	input := `CapInh: 0
CapPrm: 1
CapEff: 1
CapBnd: 3
`
	state, err := parseLinuxCapabilityState(strings.NewReader(input))
	if err != nil {
		t.Fatalf("pre-ambient capability status rejected: %v", err)
	}
	if state.Ambient != 0 {
		t.Fatalf("missing CapAmb must mean no ambient capabilities, got %#x", state.Ambient)
	}
}

func TestParseLinuxCapabilityStateRejectsMalformedOrIncompleteStatus(t *testing.T) {
	for name, input := range map[string]string{
		"missing bounding": "CapInh: 0\nCapPrm: 0\nCapEff: 0\nCapAmb: 0\n",
		"bad hex":          "CapInh: 0\nCapPrm: 0\nCapEff: xyz\nCapBnd: 0\nCapAmb: 0\n",
		"overflow":         "CapInh: 0\nCapPrm: 0\nCapEff: 0\nCapBnd: 10000000000000000\nCapAmb: 0\n",
		"duplicate":        "CapInh: 0\nCapPrm: 0\nCapEff: 0\nCapBnd: 0\nCapAmb: 0\nCapEff: 0\n",
	} {
		t.Run(name, func(t *testing.T) {
			if _, err := parseLinuxCapabilityState(strings.NewReader(input)); err == nil {
				t.Fatal("malformed capability status unexpectedly parsed")
			}
		})
	}
}

func TestVerifyDroppedCapabilityStateRequiresAllRequestedMasksToBeClear(t *testing.T) {
	clean := linuxCapabilityState{
		Inheritable: 1 << 1,
		Permitted:   1 << 2,
		Effective:   1 << 3,
		Bounding:    1 << 4,
		Ambient:     1 << 5,
	}
	for name, mutate := range map[string]func(*linuxCapabilityState){
		"effective":   func(s *linuxCapabilityState) { s.Effective |= 1 << 13 },
		"permitted":   func(s *linuxCapabilityState) { s.Permitted |= 1 << 13 },
		"inheritable": func(s *linuxCapabilityState) { s.Inheritable |= 1 << 13 },
		"bounding":    func(s *linuxCapabilityState) { s.Bounding |= 1 << 13 },
		"ambient":     func(s *linuxCapabilityState) { s.Ambient |= 1 << 13 },
	} {
		t.Run(name, func(t *testing.T) {
			state := clean
			mutate(&state)
			if err := verifyDroppedCapabilityState(state, []string{"NET_RAW"}, false); err == nil {
				t.Fatal("remaining requested capability was not detected")
			}
		})
	}
	if err := verifyDroppedCapabilityState(clean, []string{"NET_RAW"}, false); err != nil {
		t.Fatalf("clean capability state rejected: %v", err)
	}
}

func TestVerifyDroppedCapabilityStatePreservesSetUIDOnlyDuringTransition(t *testing.T) {
	state := linuxCapabilityState{
		Effective:   1 << 7,
		Permitted:   1 << 7,
		Inheritable: 1 << 7,
	}
	if err := verifyDroppedCapabilityState(state, []string{"ALL"}, true); err != nil {
		t.Fatalf("temporary CAP_SETUID transition was rejected: %v", err)
	}
	state.Ambient = 1 << 7
	if err := verifyDroppedCapabilityState(state, []string{"ALL"}, true); err == nil {
		t.Fatal("ambient CAP_SETUID was allowed to survive the transition window")
	}
	state.Ambient = 0
	state.Effective = 0
	state.Permitted = 0
	state.Inheritable = 0
	if err := verifyDroppedCapabilityState(state, []string{"ALL"}, false); err != nil {
		t.Fatalf("fully dropped capability state rejected: %v", err)
	}
}

func TestCapabilityStateDiagnosticsReportsAmbientExposure(t *testing.T) {
	state := linuxCapabilityState{
		Effective: 1<<0 | 1<<13,
		Permitted: 1<<0 | 1<<13,
		Bounding:  1<<0 | 1<<13,
		Ambient:   1 << 13,
	}
	checks := capabilityStateDiagnosticsFrom(state)
	if len(checks) != 2 {
		t.Fatalf("capability diagnostics = %#v", checks)
	}
	if checks[0].Name != "Capability sets" || checks[0].Status != DiagnosticWarn {
		t.Errorf("capability sets diagnostic = %#v, want warning when ambient capabilities are present", checks[0])
	}
	if checks[1].Name != "Ambient capabilities" || checks[1].Status != DiagnosticWarn ||
		!strings.Contains(checks[1].Detail, "1 ambient capabilities") {
		t.Errorf("ambient diagnostic = %#v, want explicit ambient exposure warning", checks[1])
	}
	if got := capabilityName(13); got != "CAP_NET_RAW" {
		t.Fatalf("capabilityName(13) = %q", got)
	}
}

func TestCapabilityStateDiagnosticsAcceptsEmptyAmbientSet(t *testing.T) {
	checks := capabilityStateDiagnosticsFrom(linuxCapabilityState{})
	if len(checks) != 2 || checks[0].Status != DiagnosticOK || checks[1].Status != DiagnosticOK {
		t.Fatalf("empty capability state diagnostics = %#v, want all OK", checks)
	}
}
