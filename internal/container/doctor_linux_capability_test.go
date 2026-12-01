//go:build linux

package container

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOverlayDiagnosticsAtReportsKernelRegistration(t *testing.T) {
	root := t.TempDir()
	filesystems := filepath.Join(root, "filesystems")
	if err := os.WriteFile(filesystems, []byte("nodev\tproc\nnodev\toverlay\next4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	checks := overlayDiagnosticsAt(filesystems)
	if len(checks) != 1 || checks[0].Name != "OverlayFS" || checks[0].Status != DiagnosticOK {
		t.Fatalf("registered OverlayFS diagnostic = %#v, want OK", checks)
	}
	if !strings.Contains(checks[0].Detail, "backing-filesystem compatibility") {
		t.Fatalf("OverlayFS diagnostic overstates readiness: %#v", checks[0])
	}

	if err := os.WriteFile(filesystems, []byte("nodev\tproc\next4\n"), 0600); err != nil {
		t.Fatal(err)
	}
	checks = overlayDiagnosticsAt(filesystems)
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, "loadable module") {
		t.Fatalf("unregistered OverlayFS diagnostic = %#v, want qualified warning", checks)
	}

	missing := filepath.Join(root, "missing-filesystems")
	checks = overlayDiagnosticsAt(missing)
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, missing) {
		t.Fatalf("unreadable OverlayFS diagnostic = %#v, want path-specific warning", checks)
	}
}

func TestSeccompDiagnosticsAtChecksBackendAndKernelActions(t *testing.T) {
	root := t.TempDir()
	actions := filepath.Join(root, "actions_avail")
	if err := os.WriteFile(actions, []byte("kill_process kill_thread trap errno user_notif trace log allow\n"), 0600); err != nil {
		t.Fatal(err)
	}

	checks := seccompDiagnosticsAt(actions, "amd64")
	if len(checks) != 1 || checks[0].Name != "Seccomp" || checks[0].Status != DiagnosticOK {
		t.Fatalf("supported amd64 seccomp diagnostic = %#v, want OK", checks)
	}
	checks = seccompDiagnosticsAt(actions, "arm64")
	if len(checks) != 1 || checks[0].Status != DiagnosticOK {
		t.Fatalf("supported arm64 seccomp diagnostic = %#v, want OK", checks)
	}

	if err := os.WriteFile(actions, []byte("kill_thread trap errno allow\n"), 0600); err != nil {
		t.Fatal(err)
	}
	checks = seccompDiagnosticsAt(actions, "amd64")
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, "kill_process") {
		t.Fatalf("missing seccomp action diagnostic = %#v, want missing-action warning", checks)
	}

	checks = seccompDiagnosticsAt(actions, "ppc64le")
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, "not implemented") {
		t.Fatalf("unsupported architecture diagnostic = %#v, want warning", checks)
	}

	missing := filepath.Join(root, "missing-actions")
	checks = seccompDiagnosticsAt(missing, "amd64")
	if len(checks) != 1 || checks[0].Status != DiagnosticWarn || !strings.Contains(checks[0].Detail, missing) {
		t.Fatalf("unreadable seccomp diagnostic = %#v, want path-specific warning", checks)
	}
}
