package container

import (
	"strings"
	"testing"
)

func validSeccompPolicyJSON() []byte {
	return []byte(`{
		"version": 1,
		"architectures": ["amd64", "arm64"],
		"defaultAction": "allow",
		"syscalls": [
			{
				"names": ["socket"],
				"action": "errno",
				"args": [{"index": 0, "op": "eq", "value": 2}]
			}
		]
	}`)
}

func TestDecodeSeccompPolicyVersion1(t *testing.T) {
	policy, err := DecodeSeccompPolicy(validSeccompPolicyJSON())
	if err != nil {
		t.Fatalf("DecodeSeccompPolicy(): %v", err)
	}
	if policy.Version != 1 || policy.DefaultAction != "allow" ||
		len(policy.Architectures) != 2 || len(policy.Syscalls) != 1 ||
		policy.Syscalls[0].Names[0] != "socket" || policy.Syscalls[0].Args[0].Value != 2 {
		t.Fatalf("decoded policy = %#v", policy)
	}
}

func TestDecodeSeccompPolicyRejectsMalformedDocuments(t *testing.T) {
	tests := map[string]string{
		"empty":             "",
		"unknown field":     `{"version":1,"defaultAction":"allow","syscalls":[],"rawBPF":[]}`,
		"trailing document": string(validSeccompPolicyJSON()) + `{}`,
		"invalid JSON":      `{"version":`,
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeSeccompPolicy([]byte(input)); err == nil {
				t.Fatal("invalid policy document was accepted")
			}
		})
	}
	if _, err := DecodeSeccompPolicy(make([]byte, MaxSeccompPolicyBytes+1)); err == nil {
		t.Fatal("oversized seccomp policy was accepted")
	}
}

func TestDecodeSeccompPolicyRejectsDuplicateAndMissingFields(t *testing.T) {
	tests := map[string]string{
		"duplicate top-level key": `{"version":1,"version":1,"defaultAction":"allow","syscalls":[]}`,
		"missing syscall array":   `{"version":1,"defaultAction":"allow"}`,
		"duplicate argument key":  `{"version":1,"defaultAction":"allow","syscalls":[{"names":["socket"],"action":"errno","args":[{"index":0,"op":"eq","value":2,"value":3}]}]}`,
		"missing argument value":  `{"version":1,"defaultAction":"allow","syscalls":[{"names":["socket"],"action":"errno","args":[{"index":0,"op":"eq"}]}]}`,
		"unknown argument field":  `{"version":1,"defaultAction":"allow","syscalls":[{"names":["socket"],"action":"errno","args":[{"index":0,"op":"eq","value":2,"rawBPF":true}]}]}`,
	}
	for name, input := range tests {
		t.Run(name, func(t *testing.T) {
			if _, err := DecodeSeccompPolicy([]byte(input)); err == nil {
				t.Fatal("ambiguous or incomplete policy was accepted")
			}
		})
	}
}

func TestValidateSeccompPolicyRejectsUnsafeOrAmbiguousRules(t *testing.T) {
	tests := map[string]*SeccompPolicy{
		"unsupported version":      {Version: 2, DefaultAction: "allow"},
		"invalid default action":   {Version: 1, DefaultAction: "trace"},
		"unsupported architecture": {Version: 1, Architectures: []string{"386"}, DefaultAction: "allow"},
		"duplicate architecture":   {Version: 1, Architectures: []string{"amd64", "amd64"}, DefaultAction: "allow"},
		"duplicate syscall across rules": {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{
			{Names: []string{"socket"}, Action: "errno"},
			{Names: []string{"socket"}, Action: "allow"},
		}},
		"empty names":                 {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Action: "errno"}}},
		"invalid syscall name":        {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Names: []string{"socket()"}, Action: "errno"}}},
		"invalid action":              {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Names: []string{"socket"}, Action: "trace"}}},
		"argument index out of range": {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Names: []string{"socket"}, Action: "errno", Args: []SeccompArgRule{{Index: 6, Op: "eq"}}}}},
		"duplicate argument index":    {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Names: []string{"socket"}, Action: "errno", Args: []SeccompArgRule{{Index: 0, Op: "eq"}, {Index: 0, Op: "ne"}}}}},
		"invalid operator":            {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Names: []string{"socket"}, Action: "errno", Args: []SeccompArgRule{{Index: 0, Op: "contains"}}}}},
		"mask omitted":                {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Names: []string{"clone"}, Action: "errno", Args: []SeccompArgRule{{Index: 0, Op: "masked_eq", Value: 1}}}}},
		"value outside mask":          {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Names: []string{"clone"}, Action: "errno", Args: []SeccompArgRule{{Index: 0, Op: "masked_eq", Value: 3, Mask: 1}}}}},
		"mask on equality":            {Version: 1, DefaultAction: "allow", Syscalls: []SeccompSyscallRule{{Names: []string{"clone"}, Action: "errno", Args: []SeccompArgRule{{Index: 0, Op: "eq", Value: 1, Mask: 1}}}}},
	}
	for name, policy := range tests {
		t.Run(name, func(t *testing.T) {
			if err := ValidateSeccompPolicy(policy); err == nil {
				t.Fatal("invalid policy was accepted")
			}
		})
	}
}

func TestValidateSeccompPolicyBoundsRuleAndArgumentCounts(t *testing.T) {
	tooManyRules := &SeccompPolicy{Version: 1, DefaultAction: "allow", Syscalls: make([]SeccompSyscallRule, maxSeccompRules+1)}
	if err := ValidateSeccompPolicy(tooManyRules); err == nil {
		t.Fatal("too many rules were accepted")
	}
	tooManyArgs := &SeccompPolicy{
		Version: 1, DefaultAction: "allow",
		Syscalls: []SeccompSyscallRule{{Names: []string{"socket"}, Action: "errno", Args: make([]SeccompArgRule, maxSeccompArgumentRules+1)}},
	}
	if err := ValidateSeccompPolicy(tooManyArgs); err == nil {
		t.Fatal("too many argument predicates were accepted")
	}
}

func TestSeccompSyscallNamesAreStrictLowercaseIdentifiers(t *testing.T) {
	for _, name := range []string{"socket", "openat2", "landlock_restrict_self"} {
		if !validSeccompSyscallName(name) {
			t.Errorf("valid syscall name %q was rejected", name)
		}
	}
	for _, name := range []string{"", "Socket", "socket()", "bad-name", "two names", "_private"} {
		if validSeccompSyscallName(name) {
			t.Errorf("invalid syscall name %q was accepted", name)
		}
	}
	if !strings.Contains(string(validSeccompPolicyJSON()), "defaultAction") {
		t.Fatal("test policy fixture unexpectedly changed")
	}
}

func FuzzDecodeSeccompPolicy(f *testing.F) {
	f.Add(validSeccompPolicyJSON())
	f.Add([]byte(`{"version":1,"defaultAction":"allow","syscalls":[]}`))
	f.Add([]byte(`{"version":1,"version":1,"defaultAction":"allow","syscalls":[]}`))
	f.Add([]byte(`{"version":1,"defaultAction":"allow","syscalls":[{"names":["socket"],"action":"errno","args":[{"index":0,"op":"masked_eq","value":3,"mask":1}]}]}`))
	f.Add([]byte(`{"version":2,"defaultAction":"trace","syscalls":null}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		policy, err := DecodeSeccompPolicy(data)
		if err != nil {
			return
		}
		if err := ValidateSeccompPolicy(policy); err != nil {
			t.Fatalf("decoder returned an invalid policy: %v", err)
		}
	})
}
