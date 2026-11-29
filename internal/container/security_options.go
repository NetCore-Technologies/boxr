package container

import (
	"fmt"
	"strings"
)

const MaxSecurityOptions = 16

// ApplySecurityOptions applies the deliberately supported Docker/Compose
// SecurityOpt subset. Unsupported options fail explicitly: Boxr must never
// silently drop a requested host security policy or weaken its meaning.
func ApplySecurityOptions(options *Options, values []string) error {
	if options == nil {
		return fmt.Errorf("container options are required")
	}
	if len(values) > MaxSecurityOptions {
		return fmt.Errorf("at most %d security options are supported", MaxSecurityOptions)
	}

	candidate := *options
	seen := make(map[string]bool, len(values))
	for index, raw := range values {
		if raw == "" || len(raw) > 1024 || strings.TrimSpace(raw) != raw ||
			strings.ContainsAny(raw, "\x00\r\n\t") {
			return fmt.Errorf("security option %d is empty, oversized, or contains whitespace/control characters", index+1)
		}
		key, value, ok := strings.Cut(raw, "=")
		if !ok || key == "" || value == "" {
			return fmt.Errorf("security option %d must use KEY=VALUE syntax", index+1)
		}
		if seen[key] {
			return fmt.Errorf("security option %q is specified more than once", key)
		}
		seen[key] = true

		switch key {
		case "apparmor":
			if strings.EqualFold(value, "unconfined") {
				return fmt.Errorf("security option apparmor=unconfined is not supported; Boxr will not disable host AppArmor enforcement")
			}
			if err := validateAppArmorProfileName(value); err != nil {
				return fmt.Errorf("invalid AppArmor profile: %w", err)
			}
			candidate.AppArmorProfile = value
		case "no-new-privileges":
			switch value {
			case "true":
				candidate.NoNewPrivileges = true
			case "false":
				candidate.NoNewPrivileges = false
			default:
				return fmt.Errorf("no-new-privileges security option must be true or false")
			}
		default:
			return fmt.Errorf("security option %q is unsupported; supported options are apparmor=PROFILE and no-new-privileges=true|false", key)
		}
	}
	*options = candidate
	return nil
}
