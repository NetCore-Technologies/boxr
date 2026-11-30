//go:build !linux

package container

import "fmt"

func applySeccompProfile(profile string) error {
	if profile == "" {
		return nil
	}
	return fmt.Errorf("seccomp profiles are only available on Linux")
}

func seccompSyscallSupported(name string) bool { return false }

func seccompProfileSupported(profile string) bool { return profile == "" }

func applySeccompOptions(options Options) error {
	return applySeccompProfile(options.SeccompProfile)
}
