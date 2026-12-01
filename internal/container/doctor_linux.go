//go:build linux

package container

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
)

const capSysAdmin = 21

// Doctor inspects the current Linux host without changing system state.
func Doctor() []Diagnostic {
	checks := make([]Diagnostic, 0, 12)
	checks = append(checks, Diagnostic{
		Name:   "Platform",
		Status: DiagnosticOK,
		Detail: "Linux kernel detected; namespace-based execution is available on this platform",
	})

	for _, namespace := range []string{"pid", "uts", "mnt", "ipc"} {
		path := "/proc/self/ns/" + namespace
		if _, err := os.Stat(path); err != nil {
			checks = append(checks, Diagnostic{
				Name:   namespace + " namespace",
				Status: DiagnosticError,
				Detail: fmt.Sprintf("cannot inspect %s: %v", path, err),
			})
			continue
		}
		checks = append(checks, Diagnostic{
			Name:   namespace + " namespace",
			Status: DiagnosticOK,
			Detail: "the current process has an inspectable namespace handle; creation of a new namespace is checked when a workload starts",
		})
	}

	hasAdmin, err := effectiveCapability(capSysAdmin)
	switch {
	case err != nil:
		checks = append(checks, Diagnostic{Name: "Namespace privilege", Status: DiagnosticWarn, Detail: "could not inspect effective Linux capabilities: " + err.Error()})
	case hasAdmin:
		checks = append(checks, Diagnostic{Name: "Namespace privilege", Status: DiagnosticOK, Detail: "CAP_SYS_ADMIN is present in the effective capability set"})
	default:
		checks = append(checks, Diagnostic{Name: "Namespace privilege", Status: DiagnosticWarn, Detail: "CAP_SYS_ADMIN is not effective; boxr run will normally be denied unless the host grants the required namespace capability"})
	}

	checks = append(checks, userNamespaceDiagnostics()...)
	checks = append(checks, landlockDiagnostics()...)
	checks = append(checks, overlayDiagnostics()...)
	checks = append(checks, seccompDiagnostics()...)
	checks = append(checks, lsmDiagnostics()...)
	checks = append(checks, capabilityStateDiagnostics()...)
	checks = append(checks, cgroupDiagnostics()...)
	checks = append(checks, Diagnostic{
		Name:   "Security boundary",
		Status: DiagnosticWarn,
		Detail: "filesystem and network are shared with the host; do not run untrusted workloads",
	})
	return checks
}

func landlockDiagnostics() []Diagnostic {
	version, err := landlockABIVersion()
	if err != nil {
		return []Diagnostic{{
			Name:   "Landlock",
			Status: DiagnosticWarn,
			Detail: "kernel Landlock support is unavailable: " + err.Error(),
		}}
	}
	return []Diagnostic{{
		Name:   "Landlock",
		Status: DiagnosticOK,
		Detail: fmt.Sprintf("kernel Landlock ABI version %d is available for optional filesystem policies", version),
	}}
}

// overlayDiagnostics reports only whether the kernel currently registers
// OverlayFS. A registration does not prove that the caller may mount it or
// that a particular backing filesystem supports the requested mount options.
func overlayDiagnostics() []Diagnostic {
	return overlayDiagnosticsAt("/proc/filesystems")
}

func overlayDiagnosticsAt(filesystemsPath string) []Diagnostic {
	data, err := os.ReadFile(filesystemsPath)
	if err != nil {
		return []Diagnostic{{
			Name:   "OverlayFS",
			Status: DiagnosticWarn,
			Detail: fmt.Sprintf("cannot inspect %s: %v; OverlayFS mount readiness cannot be confirmed", filesystemsPath, err),
		}}
	}
	for _, line := range strings.Split(string(data), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 2 && fields[1] == "overlay" {
			return []Diagnostic{{
				Name:   "OverlayFS",
				Status: DiagnosticOK,
				Detail: "the kernel currently registers OverlayFS; caller mount permissions and backing-filesystem compatibility are checked when a workload starts",
			}}
		}
	}
	return []Diagnostic{{
		Name:   "OverlayFS",
		Status: DiagnosticWarn,
		Detail: "the kernel does not currently list OverlayFS in /proc/filesystems; it may be a loadable module or disabled, so mount readiness is not established",
	}}
}

// seccompDiagnostics verifies that the current Linux architecture has a
// compiled Boxr filter backend and that the kernel advertises every action
// used by the baseline and custom filters. It never installs a filter.
func seccompDiagnostics() []Diagnostic {
	return seccompDiagnosticsAt("/proc/sys/kernel/seccomp/actions_avail", runtime.GOARCH)
}

func seccompDiagnosticsAt(actionsPath, architecture string) []Diagnostic {
	if architecture != "amd64" && architecture != "arm64" {
		return []Diagnostic{{
			Name:   "Seccomp",
			Status: DiagnosticWarn,
			Detail: fmt.Sprintf("Boxr's seccomp BPF backend is not implemented for Linux architecture %q (supported: amd64, arm64)", architecture),
		}}
	}
	data, err := os.ReadFile(actionsPath)
	if err != nil {
		return []Diagnostic{{
			Name:   "Seccomp",
			Status: DiagnosticWarn,
			Detail: fmt.Sprintf("cannot inspect kernel seccomp actions at %s: %v; filter action support cannot be confirmed", actionsPath, err),
		}}
	}
	available := make(map[string]bool)
	for _, action := range strings.Fields(string(data)) {
		available[action] = true
	}
	required := []string{"kill_process", "errno", "allow"}
	missing := make([]string, 0, len(required))
	for _, action := range required {
		if !available[action] {
			missing = append(missing, action)
		}
	}
	if len(missing) > 0 {
		return []Diagnostic{{
			Name:   "Seccomp",
			Status: DiagnosticWarn,
			Detail: "kernel seccomp action list is missing actions used by Boxr filters: " + strings.Join(missing, ", "),
		}}
	}
	return []Diagnostic{{
		Name:   "Seccomp",
		Status: DiagnosticOK,
		Detail: fmt.Sprintf("Boxr has a seccomp BPF backend for %s and the kernel advertises kill_process, errno and allow actions; filter installation is verified at workload startup", architecture),
	}}
}

func userNamespaceDiagnostics() []Diagnostic {
	checks := make([]Diagnostic, 0, 2)
	if _, err := os.Stat("/proc/self/ns/user"); err != nil {
		checks = append(checks, Diagnostic{
			Name:   "User namespace",
			Status: DiagnosticWarn,
			Detail: "the current process cannot inspect its user namespace: " + err.Error(),
		})
	} else if raw, err := os.ReadFile("/proc/sys/user/max_user_namespaces"); err != nil {
		checks = append(checks, Diagnostic{
			Name:   "User namespace",
			Status: DiagnosticWarn,
			Detail: "cannot inspect the host user namespace limit: " + err.Error(),
		})
	} else if maximum, parseErr := strconv.ParseUint(strings.TrimSpace(string(raw)), 10, 32); parseErr != nil {
		checks = append(checks, Diagnostic{
			Name:   "User namespace",
			Status: DiagnosticWarn,
			Detail: "the host user namespace limit is not a valid integer",
		})
	} else if maximum == 0 {
		checks = append(checks, Diagnostic{
			Name:   "User namespace",
			Status: DiagnosticError,
			Detail: "the host has disabled creation of new user namespaces (user.max_user_namespaces is zero)",
		})
	} else {
		checks = append(checks, Diagnostic{
			Name:   "User namespace",
			Status: DiagnosticOK,
			Detail: fmt.Sprintf("user namespace quota is non-zero (user.max_user_namespaces=%d); caller-specific kernel and LSM policy may still prevent creation", maximum),
		})
	}

	uidMappings, gidMappings, err := resolveUserNamespaceMappings()
	if err != nil {
		checks = append(checks, Diagnostic{
			Name:   "Rootless ID mappings",
			Status: DiagnosticWarn,
			Detail: "could not resolve subordinate UID/GID ranges: " + err.Error(),
		})
		return checks
	}
	if len(uidMappings) == 1 && len(gidMappings) == 1 {
		checks = append(checks, Diagnostic{
			Name:   "Rootless ID mappings",
			Status: DiagnosticWarn,
			Detail: "only the invoking UID/GID can be mapped; configure subordinate ranges for this account in /etc/subuid and /etc/subgid to run as other container users",
		})
		return checks
	}
	if os.Geteuid() != 0 {
		if _, err := findTrustedIDMapHelper("newuidmap"); err != nil {
			checks = append(checks, Diagnostic{Name: "Rootless ID mapping helpers", Status: DiagnosticWarn, Detail: err.Error()})
			return checks
		}
		if _, err := findTrustedIDMapHelper("newgidmap"); err != nil {
			checks = append(checks, Diagnostic{Name: "Rootless ID mapping helpers", Status: DiagnosticWarn, Detail: err.Error()})
			return checks
		}
	}
	checks = append(checks, Diagnostic{
		Name:   "Rootless ID mappings",
		Status: DiagnosticOK,
		Detail: fmt.Sprintf("%d UID and %d GID mapping extents are available for the invoking account", len(uidMappings), len(gidMappings)),
	})
	return checks
}

func effectiveCapability(number uint) (bool, error) {
	file, err := os.Open("/proc/self/status")
	if err != nil {
		return false, err
	}
	defer file.Close()
	return effectiveCapabilityFrom(file, number)
}

func effectiveCapabilityFrom(input io.Reader, number uint) (bool, error) {
	scanner := bufio.NewScanner(input)
	for scanner.Scan() {
		fields := strings.Fields(scanner.Text())
		if len(fields) != 2 || fields[0] != "CapEff:" {
			continue
		}
		var mask uint64
		if _, err := fmt.Sscanf(fields[1], "%x", &mask); err != nil {
			return false, fmt.Errorf("parse CapEff: %w", err)
		}
		if number >= 64 {
			return false, fmt.Errorf("capability number %d is out of range", number)
		}
		return mask&(uint64(1)<<number) != 0, nil
	}
	if err := scanner.Err(); err != nil {
		return false, err
	}
	return false, fmt.Errorf("CapEff field not found in /proc/self/status")
}

func cgroupDiagnostics() []Diagnostic {
	root, err := resolveCgroupRoot(os.Getenv("BOXR_CGROUP_ROOT"))
	if err != nil {
		return []Diagnostic{{Name: "cgroup v2", Status: DiagnosticWarn, Detail: err.Error()}}
	}
	return cgroupDiagnosticsAt(root)
}

func cgroupDiagnosticsAt(root string) []Diagnostic {
	controllersPath := filepath.Join(root, "cgroup.controllers")
	controllersBytes, err := os.ReadFile(controllersPath)
	if err != nil {
		return []Diagnostic{{
			Name:   "cgroup v2",
			Status: DiagnosticWarn,
			Detail: fmt.Sprintf("cannot inspect cgroup v2 controllers at %s: %v; --memory, --cpus, --io-weight and --pids-limit cannot be verified", root, err),
		}}
	}
	available := make(map[string]bool)
	for _, controller := range strings.Fields(string(controllersBytes)) {
		available[controller] = true
	}

	enabledBytes, err := os.ReadFile(filepath.Join(root, "cgroup.subtree_control"))
	if err != nil {
		return []Diagnostic{{Name: "cgroup v2", Status: DiagnosticWarn, Detail: "cannot read the root cgroup subtree controller delegation: " + err.Error()}}
	}
	enabled := make(map[string]bool)
	for _, controller := range strings.Fields(string(enabledBytes)) {
		enabled[strings.TrimPrefix(controller, "+")] = true
	}

	// Report every controller used by Boxr's resource-limit and statistics
	// paths. A unified hierarchy alone does not imply that all four
	// controllers are available or enabled for child cgroups.
	controllers := []string{"cpu", "memory", "io", "pids"}
	missing := make([]string, 0, len(controllers))
	for _, controller := range controllers {
		switch {
		case !available[controller]:
			missing = append(missing, controller+" (not available)")
		case !enabled[controller]:
			missing = append(missing, controller+" (not delegated to child cgroups)")
		}
	}
	if len(missing) > 0 {
		return []Diagnostic{{Name: "cgroup v2", Status: DiagnosticWarn, Detail: "resource controls may be unavailable: " + strings.Join(missing, ", ")}}
	}
	return []Diagnostic{{Name: "cgroup v2", Status: DiagnosticOK, Detail: "CPU, memory, I/O and PID controllers are available and delegated at the selected cgroup root"}}
}

// lsmDiagnostics reports host-level Linux Security Module availability without
// changing policy, loading modules, or attaching profiles to any process.
func lsmDiagnostics() []Diagnostic {
	return lsmDiagnosticsAt(
		"/sys/kernel/security/lsm",
		"/sys/module/apparmor/parameters/enabled",
		"/sys/fs/selinux/enforce",
	)
}

// lsmDiagnosticsAt keeps kernel interface paths injectable so detection can be
// tested without depending on the host kernel or mounting securityfs.
func lsmDiagnosticsAt(lsmPath, appArmorEnabledPath, selinuxEnforcePath string) []Diagnostic {
	registered := make(map[string]bool)
	if data, err := os.ReadFile(lsmPath); err == nil {
		for _, name := range strings.Split(string(data), ",") {
			name = strings.ToLower(strings.TrimSpace(name))
			if name != "" {
				registered[name] = true
			}
		}
	}

	return []Diagnostic{
		appArmorDiagnostic(registered["apparmor"], appArmorEnabledPath),
		selinuxDiagnostic(registered["selinux"], selinuxEnforcePath),
	}
}

func appArmorDiagnostic(registered bool, enabledPath string) Diagnostic {
	data, err := os.ReadFile(enabledPath)
	if err == nil {
		switch strings.ToUpper(strings.TrimSpace(string(data))) {
		case "Y":
			return Diagnostic{
				Name:   "AppArmor",
				Status: DiagnosticOK,
				Detail: "the kernel AppArmor LSM is enabled; Boxr does not yet generate, load, or attach AppArmor profiles",
			}
		case "N":
			return Diagnostic{
				Name:   "AppArmor",
				Status: DiagnosticWarn,
				Detail: "the kernel AppArmor LSM is present but disabled",
			}
		default:
			return Diagnostic{
				Name:   "AppArmor",
				Status: DiagnosticWarn,
				Detail: "the kernel AppArmor enablement marker contains an unrecognized value",
			}
		}
	}
	if registered {
		return Diagnostic{
			Name:   "AppArmor",
			Status: DiagnosticWarn,
			Detail: "AppArmor is registered as a kernel LSM, but its enablement marker is unavailable; active enforcement cannot be confirmed",
		}
	}
	return Diagnostic{
		Name:   "AppArmor",
		Status: DiagnosticWarn,
		Detail: "AppArmor was not reported by the kernel LSM registry or module marker; Boxr does not load AppArmor profiles",
	}
}

func selinuxDiagnostic(registered bool, enforcePath string) Diagnostic {
	data, err := os.ReadFile(enforcePath)
	if err == nil {
		switch strings.TrimSpace(string(data)) {
		case "1":
			return Diagnostic{
				Name:   "SELinux",
				Status: DiagnosticOK,
				Detail: "SELinux is in enforcing mode on the host; Boxr does not yet generate, load, or attach SELinux policies",
			}
		case "0":
			return Diagnostic{
				Name:   "SELinux",
				Status: DiagnosticWarn,
				Detail: "SELinux is in permissive mode on the host and is not enforcing policy",
			}
		default:
			return Diagnostic{
				Name:   "SELinux",
				Status: DiagnosticWarn,
				Detail: "the SELinux enforcement interface contains an unrecognized value",
			}
		}
	}
	if registered {
		return Diagnostic{
			Name:   "SELinux",
			Status: DiagnosticWarn,
			Detail: "SELinux is registered as a kernel LSM, but its enforcement state is unavailable",
		}
	}
	return Diagnostic{
		Name:   "SELinux",
		Status: DiagnosticWarn,
		Detail: "SELinux enforcement was not detected through the kernel LSM registry or enforcement interface",
	}
}
