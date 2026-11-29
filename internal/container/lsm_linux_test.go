//go:build linux

package container

import (
	"bytes"
	"errors"
	"io"
	"os"
	"testing"
)

type recordingLSMAttribute struct {
	bytes.Buffer
	closeErr error
	closed   bool
}

func (attribute *recordingLSMAttribute) Close() error {
	attribute.closed = true
	return attribute.closeErr
}

func TestValidateAppArmorProfileName(t *testing.T) {
	for _, value := range []string{
		"container-default",
		"/usr/bin/example",
		"container-default//child",
		":tenant:container",
	} {
		if err := validateAppArmorProfileName(value); err != nil {
			t.Errorf("validateAppArmorProfileName(%q): %v", value, err)
		}
	}
	for _, value := range []string{"", " leading", "trailing ", "../escape\n", "profile name", "profile;exec", "bad\\name"} {
		if err := validateAppArmorProfileName(value); err == nil {
			t.Errorf("validateAppArmorProfileName(%q) unexpectedly succeeded", value)
		}
	}
}

func TestValidateSELinuxExecContext(t *testing.T) {
	for _, value := range []string{
		"system_u:system_r:container_t:s0",
		"system_u:system_r:container_t:s0:c123,c456",
		"unconfined_u:unconfined_r:unconfined_t:s0-s0:c0.c1023",
	} {
		if err := validateSELinuxExecContext(value); err != nil {
			t.Errorf("validateSELinuxExecContext(%q): %v", value, err)
		}
	}
	for _, value := range []string{"", "container_t", "user:role::s0", "user:role:type:", "user:role:type:s0\n", "user:role:type:s0;id", "user:role:type:s0 value"} {
		if err := validateSELinuxExecContext(value); err == nil {
			t.Errorf("validateSELinuxExecContext(%q) unexpectedly succeeded", value)
		}
	}
}

func TestApplyLSMExecLabelsWritesWorkloadExecTransitions(t *testing.T) {
	var paths []string
	var values []string
	var attributes []*recordingLSMAttribute
	options := Options{
		AppArmorProfile: "container-default",
		SELinuxLabel:    "system_u:system_r:container_t:s0:c123,c456",
	}
	err := applyLSMExecLabelsWith(options, func(path string) (io.WriteCloser, error) {
		paths = append(paths, path)
		attribute := &recordingLSMAttribute{}
		attributes = append(attributes, attribute)
		return attribute, nil
	})
	if err != nil {
		t.Fatalf("applyLSMExecLabelsWith(): %v", err)
	}
	if len(paths) != 2 || paths[0] != appArmorExecAttribute || paths[1] != legacyExecAttribute {
		t.Fatalf("exec attribute paths = %v", paths)
	}
	if len(values) != 0 {
		t.Fatalf("unexpected values recorded before close: %v", values)
	}
	if got := attributes[0].String(); got != "exec container-default" {
		t.Errorf("AppArmor request = %q", got)
	}
	if got := attributes[1].String(); got != options.SELinuxLabel {
		t.Errorf("SELinux request = %q", got)
	}
	for index, attribute := range attributes {
		if !attribute.closed {
			t.Errorf("attribute %d was not closed", index)
		}
	}
}

func TestApplyLSMExecLabelsUsesLegacyAppArmorAttributeOnlyWhenUnambiguous(t *testing.T) {
	var paths []string
	attribute := &recordingLSMAttribute{}
	err := applyLSMExecLabelsWith(Options{AppArmorProfile: "container-default"}, func(path string) (io.WriteCloser, error) {
		paths = append(paths, path)
		if path == appArmorExecAttribute {
			return nil, os.ErrNotExist
		}
		return attribute, nil
	})
	if err != nil {
		t.Fatalf("legacy AppArmor fallback: %v", err)
	}
	if len(paths) != 2 || paths[0] != appArmorExecAttribute || paths[1] != legacyExecAttribute {
		t.Fatalf("fallback paths = %v", paths)
	}
	if got := attribute.String(); got != "exec container-default" {
		t.Fatalf("legacy AppArmor request = %q", got)
	}

	paths = nil
	err = applyLSMExecLabelsWith(Options{
		AppArmorProfile: "container-default",
		SELinuxLabel:    "system_u:system_r:container_t:s0",
	}, func(path string) (io.WriteCloser, error) {
		paths = append(paths, path)
		return nil, os.ErrNotExist
	})
	if err == nil {
		t.Fatal("combined transitions unexpectedly used the ambiguous legacy attribute")
	}
	if len(paths) != 1 || paths[0] != appArmorExecAttribute {
		t.Fatalf("combined fallback attempted unsafe attribute paths: %v", paths)
	}
}

func TestApplyLSMExecLabelsFailsClosedOnKernelDenial(t *testing.T) {
	denied := errors.New("kernel denied profile transition")
	attribute := &recordingLSMAttribute{}
	err := applyLSMExecLabelsWith(Options{AppArmorProfile: "missing-profile"}, func(path string) (io.WriteCloser, error) {
		if path != appArmorExecAttribute {
			t.Fatalf("unexpected attribute path %q", path)
		}
		return attribute, nil
	})
	if err == nil || !errors.Is(err, nil) {
		t.Fatal("expected invalid profile request to return an error")
	}

	err = applyLSMExecLabelsWith(Options{AppArmorProfile: "container-default"}, func(string) (io.WriteCloser, error) {
		return nil, denied
	})
	if !errors.Is(err, denied) {
		t.Fatalf("kernel denial error = %v, want %v", err, denied)
	}
}

func TestApplyLSMExecLabelsDoesNothingWithoutExplicitPolicy(t *testing.T) {
	called := false
	if err := applyLSMExecLabelsWith(Options{}, func(string) (io.WriteCloser, error) {
		called = true
		return nil, errors.New("must not open")
	}); err != nil {
		t.Fatalf("no-op transition returned an error: %v", err)
	}
	if called {
		t.Fatal("no-op transition opened a kernel attribute")
	}
}
