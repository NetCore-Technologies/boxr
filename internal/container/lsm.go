package container

import (
	"fmt"
	"strings"
)

func validateAppArmorProfileName(name string) error {
	if name == "" || len(name) > 255 || strings.TrimSpace(name) != name {
		return fmt.Errorf("must be a non-empty profile name of at most 255 bytes")
	}
	for index, character := range name {
		valid := character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9' ||
			character == '_' || character == '.' || character == '-' ||
			character == '/' || character == ':'
		if !valid {
			return fmt.Errorf("contains an unsupported character")
		}
		if index == 0 && !(character == ':' || character == '_' || character == '/' ||
			character >= 'a' && character <= 'z' ||
			character >= 'A' && character <= 'Z' ||
			character >= '0' && character <= '9') {
			return fmt.Errorf("must start with a letter, digit, underscore, or profile-namespace marker")
		}
	}
	if strings.HasSuffix(name, "/") || strings.HasSuffix(name, ":") {
		return fmt.Errorf("must not end with a path or namespace separator")
	}
	return nil
}

func validateSELinuxExecContext(context string) error {
	if context == "" || len(context) > 512 || strings.TrimSpace(context) != context {
		return fmt.Errorf("must be a non-empty execution context of at most 512 bytes")
	}
	parts := strings.SplitN(context, ":", 4)
	if len(parts) != 4 {
		return fmt.Errorf("must use USER:ROLE:TYPE:LEVEL context syntax")
	}
	for index, part := range parts {
		if part == "" {
			return fmt.Errorf("context component %d must not be empty", index+1)
		}
		for _, character := range part {
			valid := character >= 'a' && character <= 'z' ||
				character >= 'A' && character <= 'Z' ||
				character >= '0' && character <= '9' ||
				character == '_' || character == '.' || character == '-' ||
				index == 3 && (character == ':' || character == ',')
			if !valid {
				return fmt.Errorf("context contains an unsupported character")
			}
		}
	}
	return nil
}
