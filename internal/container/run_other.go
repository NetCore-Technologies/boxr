//go:build !linux

package container

import (
	"fmt"
	"os"
	"runtime"
)

// Run is present on non-Linux platforms so the CLI and release binaries build
// consistently. Namespace-based container execution is Linux-kernel specific.
func Run(command string, args []string, options Options) error {
	return RunWithHooks(command, args, options, Hooks{})
}

// RunWithHooks preserves a consistent API on non-Linux systems.
func RunWithHooks(command string, args []string, options Options, hooks Hooks) error {
	return RunWithSecrets(command, args, options, nil, hooks)
}

// RunWithSecrets keeps the cross-platform API available; descriptor-backed
// Linux secret injection cannot be emulated safely on other host platforms.
func RunWithSecrets(command string, args []string, options Options, sources []SecretSource, hooks Hooks) error {
	return fmt.Errorf("container isolation and descriptor-backed secrets require Linux; current platform is %s/%s", runtime.GOOS, runtime.GOARCH)
}

func ValidateSecretSources(mounts []SecretMount, sources []SecretSource) error {
	return fmt.Errorf("descriptor-backed secrets require Linux; current platform is %s/%s", runtime.GOOS, runtime.GOARCH)
}

func RunWithSealedSecrets(command string, args []string, options Options, files []*os.File, hooks Hooks) error {
	return fmt.Errorf("sealed secret descriptor execution requires Linux; current platform is %s/%s", runtime.GOOS, runtime.GOARCH)
}

func OpenSecretSources(mounts []SecretMount, sources []SecretSource) ([]*os.File, error) {
	return nil, fmt.Errorf("sealed secret descriptors require Linux; current platform is %s/%s", runtime.GOOS, runtime.GOARCH)
}

func OpenInheritedSecretFiles(mounts []SecretMount, firstFD int) ([]*os.File, error) {
	return nil, fmt.Errorf("inherited secret descriptors require Linux; current platform is %s/%s", runtime.GOOS, runtime.GOARCH)
}

func ValidateSealedSecretFiles(mounts []SecretMount, files []*os.File) error {
	return fmt.Errorf("sealed secret descriptor validation requires Linux; current platform is %s/%s", runtime.GOOS, runtime.GOARCH)
}

// Init is unreachable on unsupported platforms; it exists to keep the shared
// command entrypoint buildable for cross-platform help and version binaries.
func Init(args []string) error {
	return fmt.Errorf("container initialization requires Linux")
}
