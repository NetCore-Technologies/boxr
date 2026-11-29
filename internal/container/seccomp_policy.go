package container

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"runtime"
	"strings"
)

const (
	MaxSeccompPolicyBytes = 1 << 20
	maxSeccompRules       = 256
	maxSeccompNamesPerRule = 32
	maxSeccompArgumentRules = 6
)

type SeccompPolicy struct {
	Version       int                  `json:"version"`
	Architectures []string             `json:"architectures,omitempty"`
	DefaultAction string               `json:"defaultAction"`
	Syscalls      []SeccompSyscallRule `json:"syscalls"`
}

type SeccompSyscallRule struct {
	Names  []string             `json:"names"`
	Action string               `json:"action"`
	Args   []SeccompArgRule     `json:"args,omitempty"`
}

type SeccompArgRule struct {
	Index uint8  `json:"index"`
	Op    string `json:"op"`
	Value uint32 `json:"value"`
	Mask  uint32 `json:"mask,omitempty"`
}

// DecodeSeccompPolicy decodes a bounded, versioned policy and rejects unknown
// fields, trailing documents, and unsupported policy semantics.
func DecodeSeccompPolicy(data []byte) (*SeccompPolicy, error) {
	if len(data) == 0 || len(data) > MaxSeccompPolicyBytes {
		return nil, fmt.Errorf("seccomp policy must be between 1 and %d bytes", MaxSeccompPolicyBytes)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	var policy SeccompPolicy
	if err := decoder.Decode(&policy); err != nil {
		return nil, fmt.Errorf("decode seccomp policy: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		if err == nil {
			return nil, fmt.Errorf("seccomp policy contains multiple JSON documents")
		}
		return nil, fmt.Errorf("read trailing seccomp policy data: %w", err)
	}
	if err := ValidateSeccompPolicy(&policy); err != nil {
		return nil, err
	}
	return &policy, nil
}

func ValidateSeccompPolicy(policy *SeccompPolicy) error {
	if policy == nil {
		return fmt.Errorf("custom seccomp profile requires a policy document")
	}
	if policy.Version != 1 {
		return fmt.Errorf("seccomp policy version must be 1")
	}
	if !validSeccompAction(policy.DefaultAction) {
		return fmt.Errorf("seccomp defaultAction must be allow, errno, or kill")
	}
	if len(policy.Architectures) > 2 {
		return fmt.Errorf("seccomp policy supports at most two architectures")
	}
	seenArchitectures := make(map[string]struct{}, len(policy.Architectures))
	for _, architecture := range policy.Architectures {
		if architecture != "amd64" && architecture != "arm64" {
			return fmt.Errorf("unsupported seccomp architecture %q", architecture)
		}
		if _, exists := seenArchitectures[architecture]; exists {
			return fmt.Errorf("duplicate seccomp architecture %q", architecture)
		}
		seenArchitectures[architecture] = struct{}{}
	}
	if len(policy.Syscalls) > maxSeccompRules {
		return fmt.Errorf("seccomp policy has %d rules; maximum is %d", len(policy.Syscalls), maxSeccompRules)
	}
	seenPolicySyscalls := make(map[string]int)
	for ruleIndex, rule := range policy.Syscalls {
		if len(rule.Names) == 0 || len(rule.Names) > maxSeccompNamesPerRule {
			return fmt.Errorf("seccomp rule %d must contain between 1 and %d syscall names", ruleIndex+1, maxSeccompNamesPerRule)
		}
		if !validSeccompAction(rule.Action) {
			return fmt.Errorf("seccomp rule %d action must be allow, errno, or kill", ruleIndex+1)
		}
		if len(rule.Args) > maxSeccompArgumentRules {
			return fmt.Errorf("seccomp rule %d has more than six argument predicates", ruleIndex+1)
		}
		seenNames := make(map[string]struct{}, len(rule.Names))
		for _, name := range rule.Names {
			if !validSeccompSyscallName(name) {
				return fmt.Errorf("seccomp rule %d contains invalid syscall name %q", ruleIndex+1, name)
			}
			if _, exists := seenNames[name]; exists {
				return fmt.Errorf("seccomp rule %d repeats syscall name %q", ruleIndex+1, name)
			}
			seenNames[name] = struct{}{}
			if previousRule, exists := seenPolicySyscalls[name]; exists {
				return fmt.Errorf("syscall %q appears in both rule %d and rule %d", name, previousRule, ruleIndex+1)
			}
			seenPolicySyscalls[name] = ruleIndex + 1
		}
		seenIndexes := make(map[uint8]struct{}, len(rule.Args))
		for argIndex, arg := range rule.Args {
			if arg.Index > 5 {
				return fmt.Errorf("seccomp rule %d argument predicate %d index must be between 0 and 5", ruleIndex+1, argIndex+1)
			}
			if _, exists := seenIndexes[arg.Index]; exists {
				return fmt.Errorf("seccomp rule %d repeats argument index %d", ruleIndex+1, arg.Index)
			}
			seenIndexes[arg.Index] = struct{}{}
			switch arg.Op {
			case "eq", "ne", "lt", "le", "gt", "ge":
				if arg.Mask != 0 {
					return fmt.Errorf("seccomp rule %d argument predicate %d must omit mask for operator %q", ruleIndex+1, argIndex+1, arg.Op)
				}
			case "masked_eq":
				if arg.Mask == 0 || arg.Value & ^arg.Mask != 0 {
					return fmt.Errorf("seccomp rule %d argument predicate %d requires a non-zero mask containing value bits", ruleIndex+1, argIndex+1)
				}
			default:
				return fmt.Errorf("seccomp rule %d argument predicate %d has unsupported operator %q", ruleIndex+1, argIndex+1, arg.Op)
			}
		}
	}
	return nil
}

func ValidateSeccompPolicySyscalls(policy *SeccompPolicy) error {
	if err := ValidateSeccompPolicy(policy); err != nil {
		return err
	}
	for ruleIndex, rule := range policy.Syscalls {
		for _, name := range rule.Names {
			if !seccompSyscallSupported(name) {
				return fmt.Errorf("seccomp rule %d uses syscall %q, which is not available on %s/%s", ruleIndex+1, name, runtime.GOOS, runtime.GOARCH)
			}
		}
	}
	return nil
}

func validSeccompAction(action string) bool {
	switch action {
	case "allow", "errno", "kill":
		return true
	default:
		return false
	}
}

func validSeccompSyscallName(name string) bool {
	if name == "" || len(name) > 64 || strings.TrimSpace(name) != name {
		return false
	}
	for index, character := range name {
		if character >= 'a' && character <= 'z' {
			continue
		}
		if character >= '0' && character <= '9' && index > 0 {
			continue
		}
		if character == '_' && index > 0 {
			continue
		}
		return false
	}
	return true
}
