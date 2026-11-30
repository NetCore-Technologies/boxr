//go:build linux

package container

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
)

// linuxCapabilityState mirrors the five Linux capability masks exposed by
// /proc/self/status. The masks are read after a transition, not inferred from
// the PR_CAPBSET_DROP/CAPSET return codes.
type linuxCapabilityState struct {
	Inheritable uint64
	Permitted   uint64
	Effective   uint64
	Bounding    uint64
	Ambient     uint64
}

func readLinuxCapabilityState() (linuxCapabilityState, error) {
	file, err := os.Open("/proc/self/status")
	if err != nil {
		return linuxCapabilityState{}, fmt.Errorf("open process status for capability audit: %w", err)
	}
	defer file.Close()
	return parseLinuxCapabilityState(file)
}

func parseLinuxCapabilityState(input io.Reader) (linuxCapabilityState, error) {
	var state linuxCapabilityState
	seen := make(map[string]bool, 5)
	scanner := bufio.NewScanner(input)
	scanner.Buffer(make([]byte, 1024), 64*1024)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 {
			continue
		}
		name := strings.TrimSuffix(fields[0], ":")
		var target *uint64
		switch name {
		case "CapInh":
			target = &state.Inheritable
		case "CapPrm":
			target = &state.Permitted
		case "CapEff":
			target = &state.Effective
		case "CapBnd":
			target = &state.Bounding
		case "CapAmb":
			target = &state.Ambient
		default:
			continue
		}
		if seen[name] {
			return linuxCapabilityState{}, fmt.Errorf("process status contains duplicate %s field", name)
		}
		value, err := strconv.ParseUint(fields[1], 16, 64)
		if err != nil {
			return linuxCapabilityState{}, fmt.Errorf("parse %s capability mask: %w", name, err)
		}
		*target = value
		seen[name] = true
	}
	if err := scanner.Err(); err != nil {
		return linuxCapabilityState{}, fmt.Errorf("read process capability status: %w", err)
	}
	// CapAmb was added with ambient capabilities in Linux 4.3. On older
	// kernels the field is absent and ambient capabilities cannot exist.
	for _, name := range []string{"CapInh", "CapPrm", "CapEff", "CapBnd"} {
		if !seen[name] {
			return linuxCapabilityState{}, fmt.Errorf("process status is missing %s capability field", name)
		}
	}
	return state, nil
}

func requestedCapabilityNumbers(values []string) ([]int, error) {
	numbers, _ := normalizedCapabilities(values)
	for _, value := range values {
		if strings.EqualFold(strings.TrimSpace(value), "ALL") {
			continue
		}
		if _, ok := capabilityNumber(value); !ok {
			return nil, fmt.Errorf("unknown Linux capability %q", value)
		}
	}
	for _, number := range numbers {
		if number < 0 || number >= 64 {
			return nil, fmt.Errorf("Linux capability number %d cannot be represented in proc status masks", number)
		}
	}
	return numbers, nil
}

// verifyDroppedCapabilityState confirms the kernel's resulting capability
// masks. CAP_SETUID may remain in the three process sets only during the
// deliberate UID-transition window; it must still be absent from the bounding
// set and is removed again after the identity change.
func verifyDroppedCapabilityState(state linuxCapabilityState, values []string, preserveSetUID bool) error {
	numbers, err := requestedCapabilityNumbers(values)
	if err != nil {
		return err
	}
	for _, number := range numbers {
		mask := uint64(1) << uint(number)
		name := capabilityName(number)
		if state.Bounding&mask != 0 {
			return fmt.Errorf("%s remains in CapBnd after the requested drop", name)
		}
		if state.Ambient&mask != 0 {
			return fmt.Errorf("%s remains in CapAmb after the requested drop", name)
		}
		preserve := preserveSetUID && number == 7
		if !preserve && state.Effective&mask != 0 {
			return fmt.Errorf("%s remains in CapEff after the requested drop", name)
		}
		if !preserve && state.Permitted&mask != 0 {
			return fmt.Errorf("%s remains in CapPrm after the requested drop", name)
		}
		if !preserve && state.Inheritable&mask != 0 {
			return fmt.Errorf("%s remains in CapInh after the requested drop", name)
		}
	}
	return nil
}

func capabilityName(number int) string {
	for name, value := range linuxCapabilities {
		if value == number {
			return "CAP_" + name
		}
	}
	return fmt.Sprintf("CAP_%d", number)
}

func capabilityMaskCount(mask uint64) int {
	count := 0
	for mask != 0 {
		mask &= mask - 1
		count++
	}
	return count
}

func capabilityStateDiagnostics() []Diagnostic {
	state, err := readLinuxCapabilityState()
	if err != nil {
		return []Diagnostic{{
			Name:   "Capability sets",
			Status: DiagnosticWarn,
			Detail: "could not audit effective, permitted, inheritable, bounding and ambient capability sets: " + err.Error(),
		}}
	}
	return capabilityStateDiagnosticsFrom(state)
}

func capabilityStateDiagnosticsFrom(state linuxCapabilityState) []Diagnostic {
	status := DiagnosticOK
	detail := fmt.Sprintf(
		"kernel capability masks: effective=%d, permitted=%d, inheritable=%d, bounding=%d, ambient=%d",
		capabilityMaskCount(state.Effective),
		capabilityMaskCount(state.Permitted),
		capabilityMaskCount(state.Inheritable),
		capabilityMaskCount(state.Bounding),
		capabilityMaskCount(state.Ambient),
	)
	ambientDetail := "the current process has no ambient capabilities"
	ambientStatus := DiagnosticOK
	if state.Ambient != 0 {
		ambientStatus = DiagnosticWarn
		ambientDetail = fmt.Sprintf(
			"the current process carries %d ambient capabilities that may be inherited across exec; use an explicit capability drop/security profile when isolation is required",
			capabilityMaskCount(state.Ambient),
		)
		status = DiagnosticWarn
	}
	return []Diagnostic{
		{Name: "Capability sets", Status: status, Detail: detail},
		{Name: "Ambient capabilities", Status: ambientStatus, Detail: ambientDetail},
	}
}
