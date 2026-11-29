package container

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func admissionFixture() AdmissionPolicy {
	maxPorts := 2
	return AdmissionPolicy{
		Version:       1,
		DefaultAction: "deny",
		Rules:         []AdmissionRule{{
			Name:                        "approved-web",
			Action:                      "allow",
			ImageReferences:             []string{"registry.example/team/web:1.0"},
			ImageDigests:                []string{"sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"},
			Users:                       []string{"1000:1000"},
			NetworkModes:                []string{"none"},
			SecurityProfiles:            []string{"untrusted"},
			AllowedMountTargets:         []string{"/data", "/run/secrets/db-password"},
			RequiredCapabilitiesDropped: []string{"SYS_ADMIN", "NET_RAW"},
			RequireUserNamespace:        true,
			RequireNoNewPrivileges:      true,
			RequireReadOnlyRootFS:       true,
			RequireLandlock:             true,
			RequireSeccompProfile:       "baseline",
			RequireAppArmorProfile:      "container-default",
			RequireSELinuxLabel:         true,
			MaxPublishedPorts:           &maxPorts,
		}},
	}
}

func admissionRequestFixture() AdmissionRequest {
	return AdmissionRequest{
		ImageReference: "registry.example/team/web:1.0",
		ImageDigest:    "sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
		Options:        Options{
			User:             "1000:1000",
			NetworkMode:      "none",
			SecurityProfile:  "untrusted",
			UserNamespace:    true,
			NoNewPrivileges:  true,
			ReadOnlyRootFS:   true,
			Landlock:         true,
			SeccompProfile:   "baseline",
			AppArmorProfile:  "container-default",
			SELinuxLabel:     "system_u:system_r:container_t:s0",
			DropCapabilities: []string{"CAP_SYS_ADMIN", "NET_RAW"},
			BindMounts:       []BindMount{{Source: "/srv/data", Target: "/data"}},
			SecretMounts:     []SecretMount{{Name: "db-password"}},
		},
	}
}

func TestAdmissionPolicyEvaluateMatchesImageUserMountsAndPrivilegeRequirements(t *testing.T) {
	policy := admissionFixture()
	if err := policy.Validate(); err != nil {
		t.Fatalf("Validate(): %v", err)
	}
	decision := policy.Evaluate(admissionRequestFixture())
	if !decision.Allowed || decision.MatchedRule != "approved-web" {
		t.Fatalf("decision = %#v, want allow by approved-web", decision)
	}
	if decision.PolicyVersion != 1 || decision.DefaultAction != "deny" {
		t.Fatalf("decision metadata = %#v", decision)
	}
}

func TestAdmissionPolicyDefaultDenyAndDenyPrecedence(t *testing.T) {
	policy := admissionFixture()
	request := admissionRequestFixture()
	request.ImageDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"
	decision := policy.Evaluate(request)
	if decision.Allowed || !strings.Contains(decision.Reason, "defaultAction") {
		t.Fatalf("unmatched image decision = %#v, want default deny", decision)
	}
	policy.Rules = append(policy.Rules, AdmissionRule{Name: "block-user", Action: "deny", Users: []string{"1000:1000"}})
	decision = policy.Evaluate(admissionRequestFixture())
	if decision.Allowed || decision.MatchedRule != "block-user" {
		t.Fatalf("deny precedence decision = %#v, want block-user denial", decision)
	}
}

func TestAdmissionPolicyDefaultAllowAndMatchingDeny(t *testing.T) {
	policy := AdmissionPolicy{
		Version:       1,
		DefaultAction: "allow",
		Rules:         []AdmissionRule{{Name: "block-host-network", Action: "deny", NetworkModes: []string{"host"}}},
	}
	request := AdmissionRequest{Options: Options{NetworkMode: "none"}}
	if decision := policy.Evaluate(request); !decision.Allowed {
		t.Fatalf("default allow decision = %#v", decision)
	}
	request.Options.NetworkMode = "host"
	if decision := policy.Evaluate(request); decision.Allowed || decision.MatchedRule != "block-host-network" {
		t.Fatalf("host network decision = %#v, want explicit deny", decision)
	}
}

func TestAdmissionPolicyConditionsFailClosed(t *testing.T) {
	tests := map[string]func(*AdmissionRequest){
		"wrong user":                func(r *AdmissionRequest) { r.Options.User = "0" },
		"wrong network":             func(r *AdmissionRequest) { r.Options.NetworkMode = "bridge" },
		"missing user namespace":    func(r *AdmissionRequest) { r.Options.UserNamespace = false },
		"missing no-new-privileges": func(r *AdmissionRequest) { r.Options.NoNewPrivileges = false },
		"writable rootfs":           func(r *AdmissionRequest) { r.Options.ReadOnlyRootFS = false },
		"missing Landlock":          func(r *AdmissionRequest) { r.Options.Landlock = false },
		"wrong seccomp":             func(r *AdmissionRequest) { r.Options.SeccompProfile = "" },
		"missing AppArmor":          func(r *AdmissionRequest) { r.Options.AppArmorProfile = "" },
		"missing SELinux":           func(r *AdmissionRequest) { r.Options.SELinuxLabel = "" },
		"extra mount":               func(r *AdmissionRequest) { r.Options.TmpfsMounts = []TmpfsMount{{Target: "/tmp"}} },
		"missing capability drop":   func(r *AdmissionRequest) { r.Options.DropCapabilities = []string{"NET_RAW"} },
		"too many ports":            func(r *AdmissionRequest) { r.Options.PublishedPorts = []PortMapping{{HostPort: 8080, ContainerPort: 80}, {HostPort: 8443, ContainerPort: 443}, {HostPort: 9000, ContainerPort: 9000}} },
		"wrong digest":              func(r *AdmissionRequest) { r.ImageDigest = "sha256:bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb" },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			request := admissionRequestFixture()
			mutate(&request)
			if decision := admissionFixture().Evaluate(request); decision.Allowed {
				t.Fatalf("policy allowed request after %s mutation: %#v", name, decision)
			}
		})
	}
}

func TestAdmissionPolicyValidateRejectsUnsafeRules(t *testing.T) {
	tests := map[string]AdmissionPolicy{
		"unsupported version":            {Version: 2, DefaultAction: "deny"},
		"bad default action":             {Version: 1, DefaultAction: "permit"},
		"unconditional allow under deny": {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "allow-all", Action: "allow"}}},
		"unsupported network mode":       {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "deny", NetworkModes: []string{"macvlan"}}}},
		"bad rule name":                  {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "../bad", Action: "deny"}}},
		"duplicate rule name":            {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "allow"}, {Name: "one", Action: "deny"}}},
		"bad rule action":                {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "audit"}}},
		"bad digest":                     {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "allow", ImageDigests: []string{"sha256:xyz"}}}},
		"bad user selector":              {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "allow", Users: []string{"root user"}}}},
		"bad mount target":               {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "allow", AllowedMountTargets: []string{"/tmp/../etc"}}}},
		"bad capability":                 {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "allow", RequiredCapabilitiesDropped: []string{"NOT_A_CAP"}}}},
		"bad seccomp":                    {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "allow", RequireSeccompProfile: "unconfined"}}},
		"bad port maximum":               {Version: 1, DefaultAction: "deny", Rules: []AdmissionRule{{Name: "one", Action: "allow", MaxPublishedPorts: intPointer(-1)}}},
		"too many rules":                 {Version: 1, DefaultAction: "deny", Rules: make([]AdmissionRule, MaxAdmissionRules+1)},
	}
	for name, policy := range tests {
		t.Run(name, func(t *testing.T) {
			if err := policy.Validate(); err == nil {
				t.Fatalf("unsafe policy %#v was accepted", policy)
			}
		})
	}
}

func intPointer(value int) *int { return &value }

func TestLoadAdmissionPolicyRejectsSymlinkWritableAndMalformedFiles(t *testing.T) {
	directory := t.TempDir()
	validJSON, err := json.Marshal(admissionFixture())
	if err != nil {
		t.Fatal(err)
	}
	validPath := filepath.Join(directory, "policy.json")
	if err := os.WriteFile(validPath, validJSON, 0600); err != nil {
		t.Fatal(err)
	}
	policy, digest, err := LoadAdmissionPolicy(validPath)
	if err != nil {
		t.Fatalf("LoadAdmissionPolicy(valid): %v", err)
	}
	if policy.digest != digest || !strings.HasPrefix(digest, "sha256:") || len(digest) != 71 {
		t.Fatalf("policy digest = %q / %q", policy.digest, digest)
	}

	symlinkPath := filepath.Join(directory, "policy-link.json")
	if err := os.Symlink(validPath, symlinkPath); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadAdmissionPolicy(symlinkPath); err == nil {
		t.Fatal("symlinked admission policy was accepted")
	}

	writablePath := filepath.Join(directory, "writable.json")
	if err := os.WriteFile(writablePath, validJSON, 0600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(writablePath, 0666); err != nil {
		t.Fatal(err)
	}
	if _, _, err := LoadAdmissionPolicy(writablePath); err == nil {
		t.Fatal("group/other-writable admission policy was accepted")
	}

	for name, data := range map[string][]byte{
		"duplicate key":  []byte("{\"version\":1,\"version\":1,\"defaultAction\":\"deny\",\"rules\":[]}"),
		"unknown field":  []byte("{\"version\":1,\"defaultAction\":\"deny\",\"rules\":[],\"unsafe\":true}"),
		"trailing value": []byte("{\"version\":1,\"defaultAction\":\"deny\",\"rules\":[]} {}"),
		"invalid json":   []byte("{\"version\":"),
	} {
		t.Run(name, func(t *testing.T) {
			path := filepath.Join(directory, strings.ReplaceAll(name, " ", "-")+".json")
			if err := os.WriteFile(path, data, 0600); err != nil {
				t.Fatal(err)
			}
			if _, _, err := LoadAdmissionPolicy(path); err == nil {
				t.Fatal("malformed admission policy was accepted")
			}
		})
	}
}

func TestLoadAdmissionPolicyRequiresCleanAbsolutePath(t *testing.T) {
	for _, path := range []string{"", "relative.json", "/tmp/../policy.json", "/tmp/policy\x00.json"} {
		if _, _, err := LoadAdmissionPolicy(path); err == nil {
			t.Errorf("unsafe policy path %q was accepted", path)
		}
	}
}
