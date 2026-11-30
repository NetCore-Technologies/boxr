//go:build linux

package container

import (
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

const (
	appArmorExecAttribute = "/proc/self/attr/apparmor/exec"
	legacyExecAttribute   = "/proc/self/attr/exec"
)

type lsmAttributeOpener func(path string) (io.WriteCloser, error)

// applyLSMExecLabels schedules AppArmor and SELinux transitions for the next
// exec performed by the workload child. The request is made on the init thread
// before it forks the workload; Linux credentials and their pending exec
// attributes are inherited by the child. The kernel validates and authorizes
// the transition at the workload exec boundary.
func applyLSMExecLabels(options Options) error {
	return applyLSMExecLabelsWith(options, func(path string) (io.WriteCloser, error) {
		return os.OpenFile(path, os.O_WRONLY, 0)
	})
}

func applyLSMExecLabelsWith(options Options, openAttribute lsmAttributeOpener) error {
	if options.AppArmorProfile == "" && options.SELinuxLabel == "" {
		return nil
	}
	if openAttribute == nil {
		return fmt.Errorf("LSM execution attribute opener is unavailable")
	}

	if options.AppArmorProfile != "" {
		file, err := openAttribute(appArmorExecAttribute)
		if errors.Is(err, os.ErrNotExist) {
			if options.SELinuxLabel != "" {
				return fmt.Errorf("cannot combine AppArmor and SELinux transitions: this kernel exposes only the legacy shared exec attribute")
			}
			file, err = openAttribute(legacyExecAttribute)
		}
		if err != nil {
			return fmt.Errorf("open AppArmor exec attribute: %w", err)
		}
		if err := writeLSMExecAttribute(file, "exec "+options.AppArmorProfile); err != nil {
			return fmt.Errorf("schedule AppArmor profile %q: %w", options.AppArmorProfile, err)
		}
	}

	if options.SELinuxLabel != "" {
		file, err := openAttribute(legacyExecAttribute)
		if err != nil {
			return fmt.Errorf("open SELinux exec attribute: %w", err)
		}
		if err := writeLSMExecAttribute(file, options.SELinuxLabel); err != nil {
			return fmt.Errorf("schedule SELinux execution context: %w", err)
		}
	}
	return nil
}

func writeLSMExecAttribute(file io.WriteCloser, value string) error {
	if file == nil {
		return fmt.Errorf("kernel exec attribute file is unavailable")
	}
	_, writeErr := io.Copy(file, strings.NewReader(value))
	closeErr := file.Close()
	if writeErr != nil {
		return errors.Join(fmt.Errorf("write kernel exec attribute: %w", writeErr), closeErr)
	}
	if closeErr != nil {
		return fmt.Errorf("close kernel exec attribute: %w", closeErr)
	}
	return nil
}
