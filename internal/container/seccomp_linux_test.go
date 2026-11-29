//go:build linux && (amd64 || arm64)

package container

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
)

func TestBuildBaselineSeccompFilter(t *testing.T) {
	program, err := buildSeccompFilter("baseline")
	if err != nil {
		t.Fatal(err)
	}
	if len(program) < 8 || len(program) > 4096 {
		t.Fatalf("unexpected BPF instruction count %d", len(program))
	}
	if program[0].Code != bpfLDWABS || program[0].K != 4 {
		t.Fatalf("missing architecture load: %+v", program[0])
	}
	if program[len(program)-1].Code != bpfRETK || program[len(program)-1].K != seccompReturnAllow {
		t.Fatalf("missing final allow instruction: %+v", program[len(program)-1])
	}
	foundErrno := false
	for _, instruction := range program {
		if instruction.Code == bpfRETK && instruction.K == seccompReturnErrno|uint32(syscall.EPERM) {
			foundErrno = true
			break
		}
	}
	if !foundErrno {
		t.Fatal("filter has no EPERM deny action")
	}
	if _, err := buildSeccompFilter("made-up"); err == nil {
		t.Fatal("unknown profile unexpectedly accepted")
	}
}

func TestSeccompBaselineSubprocess(t *testing.T) {
	if os.Getenv("BOXR_TEST_SECCOMP_CHILD") == "1" {
		if err := applySeccompProfile("baseline"); err != nil {
			t.Fatalf("apply seccomp: %v", err)
		}
		_, _, ptraceErr := syscall.RawSyscall(syscall.SYS_PTRACE, 0, 0, 0)
		if ptraceErr != syscall.EPERM {
			t.Fatalf("ptrace syscall error = %v, want EPERM", ptraceErr)
		}
		if err := syscall.Exec("/bin/true", []string{"true"}, []string{"PATH=/usr/bin:/bin"}); err != nil {
			t.Fatalf("exec after seccomp: %v", err)
		}
		return
	}
	command := exec.Command(os.Args[0], "-test.run=^TestSeccompBaselineSubprocess$")
	command.Env = append(os.Environ(), "BOXR_TEST_SECCOMP_CHILD=1")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("seccomp child failed: %v\n%s", err, output)
	}
	if strings.Contains(string(output), "apply seccomp") {
		t.Fatalf("seccomp child output: %s", output)
	}
}

func TestBuildCustomSeccompPolicyFilter(t *testing.T) {
	policy := &SeccompPolicy{
		Version:       1,
		Architectures: []string{"amd64", "arm64"},
		DefaultAction: "allow",
		Syscalls: []SeccompSyscallRule{{
			Names:  []string{"socket"},
			Action: "errno",
			Args:   []SeccompArgRule{{Index: 0, Op: "eq", Value: uint32(syscall.AF_INET)}},
		}},
	}
	program, err := buildSeccompPolicyFilter(policy)
	if err != nil {
		t.Fatalf("buildSeccompPolicyFilter(): %v", err)
	}
	if len(program) > 4096 {
		t.Fatalf("compiled policy contains %d instructions", len(program))
	}
	if program[0].Code != bpfLDWABS || program[0].K != 4 ||
		program[1].Code != bpfJMPJEQ || program[1].K != seccompArchitectureAndDenylistArch() {
		t.Fatalf("custom policy is missing the architecture guard: %#v", program[:2])
	}
	if _, err := buildSeccompPolicyFilter(&SeccompPolicy{
		Version: 1, DefaultAction: "allow",
		Syscalls: []SeccompSyscallRule{{Names: []string{"not_a_real_syscall"}, Action: "errno"}},
	}); err == nil {
		t.Fatal("unknown syscall was accepted by the BPF compiler")
	}
}

func seccompArchitectureAndDenylistArch() uint32 {
	architecture, _ := seccompArchitectureAndDenylist()
	return architecture
}

func TestSeccompCustomPolicySubprocess(t *testing.T) {
	if os.Getenv("BOXR_TEST_CUSTOM_SECCOMP_CHILD") == "1" {
		runtime.LockOSThread()
		policyPath := filepath.Join("..", "..", "examples", "seccomp", "block-ipv4-sockets.json")
		policyData, err := os.ReadFile(policyPath)
		if err != nil {
			t.Fatalf("read checked-in custom seccomp example: %v", err)
		}
		policy, err := DecodeSeccompPolicy(policyData)
		if err != nil {
			t.Fatalf("decode checked-in custom seccomp example: %v", err)
		}
		if err := applySeccompOptions(Options{SeccompProfile: "custom", SeccompPolicy: policy}); err != nil {
			t.Fatalf("apply checked-in custom seccomp example: %v", err)
		}
		_, _, deniedSocketErr := syscall.RawSyscall(syscall.SYS_SOCKET, uintptr(syscall.AF_INET), uintptr(syscall.SOCK_STREAM), 0)
		if deniedSocketErr != syscall.EPERM {
			t.Fatalf("AF_INET socket error = %v, want EPERM", deniedSocketErr)
		}
		fd, _, allowedSocketErr := syscall.RawSyscall(syscall.SYS_SOCKET, uintptr(syscall.AF_UNIX), uintptr(syscall.SOCK_STREAM), 0)
		if allowedSocketErr != 0 {
			t.Fatalf("AF_UNIX socket unexpectedly denied: %v", allowedSocketErr)
		}
		if err := syscall.Close(int(fd)); err != nil {
			t.Fatalf("close allowed AF_UNIX socket: %v", err)
		}
		_, _, ptraceErr := syscall.RawSyscall(syscall.SYS_PTRACE, 0, 0, 0)
		if ptraceErr != syscall.EPERM {
			t.Fatalf("custom profile overrode mandatory ptrace deny: %v", ptraceErr)
		}
		if err := syscall.Exec("/bin/true", []string{"true"}, []string{"PATH=/usr/bin:/bin"}); err != nil {
			t.Fatalf("exec after custom seccomp: %v", err)
		}
		return
	}
	command := exec.Command(os.Args[0], "-test.run=^TestSeccompCustomPolicySubprocess$")
	command.Env = append(os.Environ(), "BOXR_TEST_CUSTOM_SECCOMP_CHILD=1")
	output, err := command.CombinedOutput()
	if err != nil {
		t.Fatalf("custom seccomp child failed: %v\n%s", err, output)
	}
	if strings.Contains(string(output), "apply custom seccomp") {
		t.Fatalf("custom seccomp child output: %s", output)
	}
}


func FuzzBuildSeccompPolicyFilter(f *testing.F) {
	f.Add(validSeccompPolicyJSON())
	f.Add([]byte(`{"version":1,"architectures":["amd64","arm64"],"defaultAction":"allow","syscalls":[{"names":["socket"],"action":"errno","args":[{"index":0,"op":"eq","value":2}]}]}`))
	f.Add([]byte(`{"version":1,"defaultAction":"kill","syscalls":[{"names":["clone"],"action":"errno","args":[{"index":0,"op":"masked_eq","value":3,"mask":3}]}]}`))
	f.Fuzz(func(t *testing.T, data []byte) {
		policy, err := DecodeSeccompPolicy(data)
		if err != nil {
			return
		}
		program, err := buildSeccompPolicyFilter(policy)
		if err != nil {
			return
		}
		if len(program) == 0 || len(program) > 4096 {
			t.Fatalf("compiled seccomp filter has invalid instruction count %d", len(program))
		}
	})
}


func TestBuildSeccompPolicyFilterCompilesMaskedArgumentPredicate(t *testing.T) {
	policy := &SeccompPolicy{
		Version:       1,
		Architectures: []string{"amd64", "arm64"},
		DefaultAction: "allow",
		Syscalls: []SeccompSyscallRule{{
			Names:  []string{"socket"},
			Action: "errno",
			Args:   []SeccompArgRule{{Index: 1, Op: "masked_eq", Value: 3, Mask: 15}},
		}},
	}
	program, err := buildSeccompPolicyFilter(policy)
	if err != nil {
		t.Fatalf("build masked seccomp policy filter: %v", err)
	}
	var argumentLoaded, maskApplied, valueCompared bool
	for _, instruction := range program {
		if instruction.Code == bpfLDWABS && instruction.K == 24 {
			argumentLoaded = true
		}
		if instruction.Code == bpfALUAND && instruction.K == 15 {
			maskApplied = true
		}
		if instruction.Code == bpfJMPJEQ && instruction.K == 3 {
			valueCompared = true
		}
	}
	if !argumentLoaded || !maskApplied || !valueCompared {
		t.Fatalf("masked argument filter is incomplete: loaded=%t masked=%t compared=%t program=%#v", argumentLoaded, maskApplied, valueCompared, program)
	}
}
