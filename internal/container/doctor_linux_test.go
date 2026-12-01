//go:build linux

package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEffectiveCapabilityFromReadsEffectiveMask(t *testing.T) {
	for _, test := range []struct {
		name string
		data string
		cap  uint
		want bool
	}{
		{name: "present", data: "Name:\tboxr\nCapEff:\t0000000000200000\n", cap: capSysAdmin, want: true},
		{name: "absent", data: "CapEff:\t0000000000000000\n", cap: capSysAdmin, want: false},
	} {
		t.Run(test.name, func(t *testing.T) {
			got, err := effectiveCapabilityFrom(strings.NewReader(test.data), test.cap)
			if err != nil {
				t.Fatalf("effectiveCapabilityFrom(): %v", err)
			}
			if got != test.want {
				t.Fatalf("effectiveCapabilityFrom() = %t, want %t", got, test.want)
			}
		})
	}
}

func TestEffectiveCapabilityFromRejectsInvalidStatus(t *testing.T) {
	for _, test := range []struct {
		name string
		data string
		cap  uint
	}{
		{name: "missing field", data: "Name:\tboxr\n", cap: capSysAdmin},
		{name: "invalid mask", data: "CapEff:\txyz\n", cap: capSysAdmin},
		{name: "out of range", data: "CapEff:\t0000000000000000\n", cap: 64},
	} {
		t.Run(test.name, func(t *testing.T) {
			if _, err := effectiveCapabilityFrom(strings.NewReader(test.data), test.cap); err == nil {
				t.Fatal("expected malformed capability status to fail")
			}
		})
	}
}

func TestCgroupDiagnosticsAtReportsControllerState(t *testing.T) {
	root := t.TempDir()
	write := func(name, contents string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(contents), 0600); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}

	write("cgroup.controllers", "cpu memory io pids")
	write("cgroup.subtree_control", "+cpu +memory +io +pids")
	checks := cgroupDiagnosticsAt(root)
	if len(checks) != 1 || checks[0].Status != DiagnosticOK {
		t.Fatalf("fully delegated controllers = %#v, want one OK diagnostic", checks)
	}

	write("cgroup.subtree_control", "+cpu +io +pids")
	checks = cgroupDiagnosticsAt(root)
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, "memory") {
		t.Fatalf("missing memory delegation = %#v, want warning", checks)
	}

	write("cgroup.controllers", "memory io pids")
	write("cgroup.subtree_control", "+memory +io +pids")
	checks = cgroupDiagnosticsAt(root)
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, "cpu (not available)") {
		t.Fatalf("missing CPU controller = %#v, want warning", checks)
	}

	write("cgroup.controllers", "cpu memory pids")
	write("cgroup.subtree_control", "+cpu +memory +pids")
	checks = cgroupDiagnosticsAt(root)
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, "io (not available)") {
		t.Fatalf("missing I/O controller = %#v, want warning", checks)
	}

	write("cgroup.controllers", "cpu memory io")
	write("cgroup.subtree_control", "+cpu +memory +io")
	checks = cgroupDiagnosticsAt(root)
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, "pids (not available)") {
		t.Fatalf("missing PID controller = %#v, want warning", checks)
	}
}

func TestCgroupDiagnosticsAtReportsUnavailableFilesystem(t *testing.T) {
	root := filepath.Join(t.TempDir(), "delegated-root")
	checks := cgroupDiagnosticsAt(root)
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn ||
		!strings.Contains(checks[0].Detail, root) ||
		!strings.Contains(checks[0].Detail, "--io-weight") ||
		!strings.Contains(checks[0].Detail, "--pids-limit") {
		t.Fatalf("missing cgroup files = %#v, want the selected root and affected limits in warning", checks)
	}
}

func TestDoctorIncludesPlatformAndSecurityChecks(t *testing.T) {
	checks := Doctor()
	if len(checks) < 9 {
		t.Fatalf("Doctor() returned only %d checks", len(checks))
	}
	if checks[0].Name != "Platform" || checks[0].Status != DiagnosticOK {
		t.Fatalf("platform check = %#v, want Linux OK", checks[0])
	}
	seen := make(map[string]bool, len(checks))
	for _, check := range checks {
		seen[check.Name] = true
	}
	for _, required := range []string{"User namespace", "Rootless ID mappings", "Landlock", "AppArmor", "SELinux", "Capability sets", "Ambient capabilities", "cgroup v2", "OverlayFS", "Seccomp"} {
		if !seen[required] {
			t.Errorf("Doctor() omitted the %q readiness check: %#v", required, checks)
		}
	}
	last := checks[len(checks)-1]
	if last.Name != "Security boundary" || last.Status != DiagnosticWarn {
		t.Fatalf("last check = %#v, want security warning", last)
	}
}

func TestLSMDiagnosticsAtReportsEnabledSecurityModules(t *testing.T) {
	root := t.TempDir()
	lsmPath := filepath.Join(root, "lsm")
	appArmorPath := filepath.Join(root, "apparmor-enabled")
	selinuxPath := filepath.Join(root, "selinux-enforce")
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	find := func(checks []Diagnostic, name string) Diagnostic {
		t.Helper()
		for _, check := range checks {
			if check.Name == name {
				return check
			}
		}
		t.Fatalf("missing %s diagnostic: %#v", name, checks)
		return Diagnostic{}
	}

	write(lsmPath, "landlock,apparmor,selinux,yama\n")
	write(appArmorPath, "Y\n")
	write(selinuxPath, "1\n")
	checks := lsmDiagnosticsAt(lsmPath, appArmorPath, selinuxPath)
	for _, name := range []string{"AppArmor", "SELinux"} {
		if got := find(checks, name); got.Status != DiagnosticOK {
			t.Errorf("%s enabled diagnostic = %#v, want OK", name, got)
		}
	}

	write(appArmorPath, "N\n")
	write(selinuxPath, "0\n")
	checks = lsmDiagnosticsAt(lsmPath, appArmorPath, selinuxPath)
	for _, name := range []string{"AppArmor", "SELinux"} {
		if got := find(checks, name); got.Status != DiagnosticWarn {
			t.Errorf("%s disabled/permissive diagnostic = %#v, want warning", name, got)
		}
	}
	if got := find(checks, "SELinux"); !strings.Contains(got.Detail, "permissive") {
		t.Errorf("SELinux mode detail = %q, want permissive explanation", got.Detail)
	}
}

func TestLSMDiagnosticsAtHandlesUnavailableAndUnknownInterfaces(t *testing.T) {
	root := t.TempDir()
	lsmPath := filepath.Join(root, "lsm")
	appArmorPath := filepath.Join(root, "apparmor-enabled")
	selinuxPath := filepath.Join(root, "selinux-enforce")
	write := func(path, value string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(value), 0600); err != nil {
			t.Fatalf("write %s: %v", path, err)
		}
	}
	find := func(checks []Diagnostic, name string) Diagnostic {
		t.Helper()
		for _, check := range checks {
			if check.Name == name {
				return check
			}
		}
		t.Fatalf("missing %s diagnostic: %#v", name, checks)
		return Diagnostic{}
	}

	write(lsmPath, "apparmor,selinux\n")
	checks := lsmDiagnosticsAt(lsmPath, appArmorPath, selinuxPath)
	for _, name := range []string{"AppArmor", "SELinux"} {
		if got := find(checks, name); got.Status != DiagnosticWarn {
			t.Errorf("%s without a readable mode marker = %#v, want warning", name, got)
		}
	}

	write(appArmorPath, "maybe\n")
	write(selinuxPath, "unknown\n")
	checks = lsmDiagnosticsAt(lsmPath, appArmorPath, selinuxPath)
	for _, name := range []string{"AppArmor", "SELinux"} {
		if got := find(checks, name); got.Status != DiagnosticWarn {
			t.Errorf("%s with an unknown marker = %#v, want warning", name, got)
		}
	}

	checks = lsmDiagnosticsAt(filepath.Join(root, "missing-lsm"), filepath.Join(root, "missing-apparmor"), filepath.Join(root, "missing-selinux"))
	for _, name := range []string{"AppArmor", "SELinux"} {
		if got := find(checks, name); got.Status != DiagnosticWarn {
			t.Errorf("%s with unavailable kernel interfaces = %#v, want warning", name, got)
		}
	}
}
