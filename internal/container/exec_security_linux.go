//go:build linux

package container

import "fmt"

// ApplyExecSecurity applies the per-process restrictions configured for the
// existing container to an additional workload process.
func ApplyExecSecurity(options Options) error {
	return ApplyExecSecurityWithUser(options, false)
}

// ApplyExecSecurityWithUser applies the container security policy while
// optionally preserving CAP_SETUID until a non-root exec user is selected.
func ApplyExecSecurityWithUser(options Options, preserveSetUID bool) error {
	if err := DropExecCapabilities(options, preserveSetUID); err != nil {
		return err
	}
	return ApplyExecRestrictions(options)
}

// DropExecCapabilities removes configured capabilities before switching the
// workload to its configured UID.
func DropExecCapabilities(options Options, preserveSetUID bool) error {
	if len(options.DropCapabilities) == 0 {
		return nil
	}
	var err error
	if preserveSetUID {
		err = dropLinuxCapabilitiesPreservingSetUID(options.DropCapabilities)
	} else {
		err = dropLinuxCapabilities(options.DropCapabilities)
	}
	if err != nil {
		return fmt.Errorf("drop capabilities: %w", err)
	}
	return nil
}

// ApplyExecRestrictions installs no-new-privileges and seccomp after any UID
// transition, so custom filters cannot accidentally block the setuid syscall.
func ApplyExecRestrictions(options Options) error {
	return ApplyExecRestrictionsWithLandlockPaths(options, landlockWritablePathTargets(options))
}

// ApplyExecRestrictionsWithLandlockPaths installs the same filesystem and
// syscall restrictions for an additional process entering an existing
// container. The caller supplies mount targets after entering/chrooting into
// the container root, so Landlock never receives host-side source paths.
func ApplyExecRestrictionsWithLandlockPaths(options Options, writablePaths []string) error {
	if options.NoNewPrivileges || len(options.DropCapabilities) > 0 || options.SeccompProfile != "" || options.Landlock {
		if err := setNoNewPrivileges(); err != nil {
			return fmt.Errorf("set no-new-privileges: %w", err)
		}
	}
	if options.Landlock {
		if !options.ReadOnlyRootFS {
			return fmt.Errorf("Landlock exec policy requires a read-only rootfs")
		}
		if err := applyLandlockReadOnlyRootFSAt("/", writablePaths); err != nil {
			return fmt.Errorf("apply Landlock filesystem policy: %w", err)
		}
	}
	if options.SeccompProfile != "" {
		if err := applySeccompOptions(options); err != nil {
			return fmt.Errorf("apply seccomp profile %q: %w", options.SeccompProfile, err)
		}
	}
	return nil
}

func landlockWritablePathTargets(options Options) []string {
	paths := make([]string, 0, len(options.BindMounts)+len(options.TmpfsMounts))
	for _, mount := range options.BindMounts {
		if !mount.ReadOnly {
			paths = append(paths, mount.Target)
		}
	}
	for _, mount := range options.TmpfsMounts {
		paths = append(paths, mount.Target)
	}
	return paths
}

// PrepareExecUser resolves an exec USER against the container root filesystem.
// The returned closure performs the final UID switch after capabilities drop.
func PrepareExecUser(spec string, userNamespace bool) (func() error, bool, error) {
	return prepareContainerUser(spec, userNamespace)
}
