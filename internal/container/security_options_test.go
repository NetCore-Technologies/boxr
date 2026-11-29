package container

import (
	"strings"
	"testing"
)

func TestApplySecurityOptionsMapsSupportedValues(t *testing.T) {
	options := Options{}
	values := []string{
		"apparmor=container-default",
		"no-new-privileges=true",
	}
	if err := ApplySecurityOptions(&options, values); err != nil {
		t.Fatalf("ApplySecurityOptions(): %v", err)
	}
	if options.AppArmorProfile != "container-default" || !options.NoNewPrivileges {
		t.Fatalf("mapped options = %#v", options)
	}

	options = Options{NoNewPrivileges: true}
	if err := ApplySecurityOptions(&options, []string{"no-new-privileges=false"}); err != nil {
		t.Fatalf("explicit no-new-privileges=false: %v", err)
	}
	if options.NoNewPrivileges {
		t.Fatal("explicit false value was not applied")
	}
}

func TestApplySecurityOptionsRejectsUnsupportedAndAmbiguousValues(t *testing.T) {
	for _, value := range []string{
		"apparmor=unconfined",
		"seccomp=unconfined",
		"seccomp=/etc/seccomp.json",
		"label=disable",
		"label=type:container_t",
		"unknown=value",
		"apparmor=",
		"apparmor=container-default\n",
		"no-new-privileges=1",
		"no-new-privileges=yes",
		"no-new-privileges=true=false",
		"invalid",
		"=value",
	} {
		t.Run(value, func(t *testing.T) {
			options := Options{}
			if err := ApplySecurityOptions(&options, []string{value}); err == nil {
				t.Fatalf("ApplySecurityOptions(%q) unexpectedly succeeded", value)
			}
			if options.AppArmorProfile != "" || options.NoNewPrivileges {
				t.Fatalf("failed parse partially modified options: %#v", options)
			}
		})
	}
}

func TestApplySecurityOptionsRejectsDuplicateKeysAndLimits(t *testing.T) {
	for _, values := range [][]string{
		{"apparmor=first", "apparmor=second"},
		{"no-new-privileges=true", "no-new-privileges=false"},
		make([]string, MaxSecurityOptions+1),
	} {
		options := Options{}
		if err := ApplySecurityOptions(&options, values); err == nil {
			t.Errorf("ApplySecurityOptions(%v) unexpectedly succeeded", values)
		}
	}
	var nilOptions *Options
	if err := ApplySecurityOptions(nilOptions, nil); err == nil {
		t.Fatal("nil Options receiver was accepted")
	}
}

func TestApplySecurityOptionsPreservesExistingValuesOnFailure(t *testing.T) {
	options := Options{AppArmorProfile: "existing", NoNewPrivileges: true}
	err := ApplySecurityOptions(&options, []string{
		"apparmor=replacement",
		"unsupported=value",
	})
	if err == nil || !strings.Contains(err.Error(), "unsupported") {
		t.Fatalf("error = %v, want unsupported option", err)
	}
	if options.AppArmorProfile != "existing" || !options.NoNewPrivileges {
		t.Fatalf("failed application changed existing options: %#v", options)
	}
}
