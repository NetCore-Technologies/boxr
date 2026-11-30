//go:build linux && (amd64 || arm64)

package container

import (
	"fmt"
	"runtime"
	"syscall"
	"unsafe"
)

const (
	bpfLDWABS          = 0x20
	bpfJMPJEQ          = 0x15
	bpfJMPJGT          = 0x25
	bpfJMPJGE          = 0x35
	bpfALUAND          = 0x54
	bpfRETK            = 0x06
	seccompReturnKill  = 0x80000000
	seccompReturnErrno = 0x00050000
	seccompReturnAllow = 0x7fff0000
	prSetNoNewPrivs    = 38
	prSetSeccomp       = 22
	seccompModeFilter  = 2
)

func applySeccompProfile(profile string) error {
	program, err := buildSeccompFilter(profile)
	if err != nil {
		return err
	}
	return installSeccompFilter(program)
}

func installSeccompFilter(program []syscall.SockFilter) error {
	if len(program) == 0 || len(program) > 4096 {
		return fmt.Errorf("seccomp BPF program must contain between 1 and 4096 instructions")
	}
	if err := setNoNewPrivileges(); err != nil {
		return err
	}
	filter := syscall.SockFprog{Len: uint16(len(program)), Filter: &program[0]}
	_, _, errno := syscall.RawSyscall(syscall.SYS_PRCTL, prSetSeccomp, seccompModeFilter, uintptr(unsafe.Pointer(&filter)))
	runtime.KeepAlive(program)
	runtime.KeepAlive(&filter)
	if errno != 0 {
		return errno
	}
	return nil
}

func buildSeccompFilter(profile string) ([]syscall.SockFilter, error) {
	if profile != "baseline" {
		return nil, fmt.Errorf("unsupported profile %q", profile)
	}
	arch, denied := seccompArchitectureAndDenylist()
	program := make([]syscall.SockFilter, 0, 4+len(denied)*2)
	// Refuse a syscall ABI mismatch rather than applying an architecture-specific
	// syscall list to a different ABI.
	program = append(program,
		syscall.SockFilter{Code: bpfLDWABS, K: 4},
		syscall.SockFilter{Code: bpfJMPJEQ, Jt: 1, Jf: 0, K: arch},
		syscall.SockFilter{Code: bpfRETK, K: seccompReturnKill},
		syscall.SockFilter{Code: bpfLDWABS, K: 0},
	)
	for _, number := range denied {
		program = append(program,
			syscall.SockFilter{Code: bpfJMPJEQ, Jt: 0, Jf: 1, K: number},
			syscall.SockFilter{Code: bpfRETK, K: seccompReturnErrno | uint32(syscall.EPERM)},
		)
	}
	program = append(program, syscall.SockFilter{Code: bpfRETK, K: seccompReturnAllow})
	return program, nil
}

func buildSeccompPolicyFilter(policy *SeccompPolicy) ([]syscall.SockFilter, error) {
	if err := ValidateSeccompPolicy(policy); err != nil {
		return nil, err
	}
	if len(policy.Architectures) > 0 {
		architectureAllowed := false
		for _, architecture := range policy.Architectures {
			if architecture == runtime.GOARCH {
				architectureAllowed = true
				break
			}
		}
		if !architectureAllowed {
			return nil, fmt.Errorf("seccomp policy does not include the current architecture %q", runtime.GOARCH)
		}
	}

	arch, denied := seccompArchitectureAndDenylist()
	program := make([]syscall.SockFilter, 0, 8+len(denied)*2+len(policy.Syscalls)*4)
	program = append(program,
		syscall.SockFilter{Code: bpfLDWABS, K: 4},
		syscall.SockFilter{Code: bpfJMPJEQ, Jt: 1, Jf: 0, K: arch},
		syscall.SockFilter{Code: bpfRETK, K: seccompReturnKill},
		syscall.SockFilter{Code: bpfLDWABS, K: 0},
	)
	// These deny rules are mandatory and precede custom policy rules. A
	// custom "allow" rule can never re-enable a syscall in this baseline set.
	for _, number := range denied {
		program = append(program,
			syscall.SockFilter{Code: bpfJMPJEQ, Jt: 0, Jf: 1, K: number},
			syscall.SockFilter{Code: bpfRETK, K: seccompReturnErrno | uint32(syscall.EPERM)},
		)
	}

	for ruleIndex, rule := range policy.Syscalls {
		argumentInstructions := seccompArgumentInstructionCount(rule.Args)
		skipRule := argumentInstructions + 1 // argument checks plus the action RET
		if skipRule > 255 {
			return nil, fmt.Errorf("seccomp rule %d exceeds classic BPF jump limits", ruleIndex+1)
		}
		for _, name := range rule.Names {
			number, ok := seccompSyscallNumber(name)
			if !ok {
				return nil, fmt.Errorf("seccomp rule %d uses unsupported syscall name %q on %s", ruleIndex+1, name, runtime.GOARCH)
			}
			program = append(program, syscall.SockFilter{
				Code: bpfJMPJEQ,
				Jt:   0,
				Jf:   uint8(skipRule),
				K:    number,
			})
			for argIndex, predicate := range rule.Args {
				remaining := seccompArgumentInstructionCount(rule.Args[argIndex+1:]) + 1 // remaining checks plus action RET
				if remaining > 255 {
					return nil, fmt.Errorf("seccomp rule %d argument jump exceeds classic BPF limits", ruleIndex+1)
				}
				program = append(program, syscall.SockFilter{
					Code: bpfLDWABS,
					K:    16 + uint32(predicate.Index)*8,
				})
				if predicate.Op == "masked_eq" {
					program = append(program, syscall.SockFilter{Code: bpfALUAND, K: predicate.Mask})
				}
				jump, err := seccompArgumentComparison(predicate, uint8(remaining))
				if err != nil {
					return nil, fmt.Errorf("seccomp rule %d argument %d: %w", ruleIndex+1, argIndex+1, err)
				}
				program = append(program, jump)
			}
			program = append(program, syscall.SockFilter{Code: bpfRETK, K: seccompAction(rule.Action)})
		}
	}
	program = append(program, syscall.SockFilter{Code: bpfRETK, K: seccompAction(policy.DefaultAction)})
	if len(program) > 4096 {
		return nil, fmt.Errorf("compiled seccomp policy has %d BPF instructions; maximum is 4096", len(program))
	}
	return program, nil
}

func seccompArgumentInstructionCount(arguments []SeccompArgRule) int {
	count := 0
	for _, argument := range arguments {
		count += 2 // load the argument and compare it
		if argument.Op == "masked_eq" {
			count++
		}
	}
	return count
}

func seccompArgumentComparison(argument SeccompArgRule, skip uint8) (syscall.SockFilter, error) {
	jump := syscall.SockFilter{K: argument.Value}
	switch argument.Op {
	case "eq", "masked_eq":
		jump.Code = bpfJMPJEQ
		jump.Jf = skip
	case "ne":
		jump.Code = bpfJMPJEQ
		jump.Jt = skip
	case "lt":
		jump.Code = bpfJMPJGE
		jump.Jt = skip
	case "le":
		jump.Code = bpfJMPJGT
		jump.Jt = skip
	case "gt":
		jump.Code = bpfJMPJGT
		jump.Jf = skip
	case "ge":
		jump.Code = bpfJMPJGE
		jump.Jf = skip
	default:
		return syscall.SockFilter{}, fmt.Errorf("unsupported argument operator %q", argument.Op)
	}
	return jump, nil
}

func seccompAction(action string) uint32 {
	switch action {
	case "allow":
		return seccompReturnAllow
	case "kill":
		return seccompReturnKill
	default:
		return seccompReturnErrno | uint32(syscall.EPERM)
	}
}

func seccompProfileSupported(profile string) bool {
	return profile == "" || profile == "baseline" || profile == "custom"
}

func applySeccompOptions(options Options) error {
	switch options.SeccompProfile {
	case "", "baseline":
		return applySeccompProfile(options.SeccompProfile)
	case "custom":
		program, err := buildSeccompPolicyFilter(options.SeccompPolicy)
		if err != nil {
			return err
		}
		return installSeccompFilter(program)
	default:
		return fmt.Errorf("unsupported seccomp profile %q", options.SeccompProfile)
	}
}
