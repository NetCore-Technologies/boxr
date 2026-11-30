package container

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const MaxAdmissionPolicyBytes = 1 << 20
const MaxAdmissionRules = 256
const MaxAdmissionConditions = 64

var admissionNamePattern = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$")
var admissionDigestPattern = regexp.MustCompile("^sha256:[a-f0-9]{64}$")

// AdmissionPolicy is a host-side, versioned pre-exec policy.
type AdmissionPolicy struct {
	digest        string
	Version       int             `json:"version"`
	DefaultAction string          `json:"defaultAction"`
	Rules         []AdmissionRule `json:"rules"`
}

// AdmissionRule uses conjunctive conditions. Values inside each selector list
// are alternatives. A matching deny rule always takes precedence over allows.
type AdmissionRule struct {
	Name                        string   `json:"name"`
	Action                      string   `json:"action"`
	ImageReferences             []string `json:"imageReferences,omitempty"`
	ImageDigests                []string `json:"imageDigests,omitempty"`
	Users                       []string `json:"users,omitempty"`
	NetworkModes                []string `json:"networkModes,omitempty"`
	SecurityProfiles            []string `json:"securityProfiles,omitempty"`
	AllowedMountTargets         []string `json:"allowedMountTargets,omitempty"`
	RequiredCapabilitiesDropped []string `json:"requiredCapabilitiesDropped,omitempty"`
	RequireUserNamespace        bool     `json:"requireUserNamespace,omitempty"`
	RequireNoNewPrivileges      bool     `json:"requireNoNewPrivileges,omitempty"`
	RequireReadOnlyRootFS       bool     `json:"requireReadOnlyRootfs,omitempty"`
	RequireLandlock             bool     `json:"requireLandlock,omitempty"`
	RequireSeccompProfile       string   `json:"requireSeccompProfile,omitempty"`
	RequireAppArmorProfile      string   `json:"requireAppArmorProfile,omitempty"`
	RequireSELinuxLabel         bool     `json:"requireSELinuxLabel,omitempty"`
	MaxPublishedPorts           *int     `json:"maxPublishedPorts,omitempty"`
}

// AdmissionRequest binds immutable image identity and runtime options to a
// single admission decision. It never contains secret bytes or source paths.
type AdmissionRequest struct {
	ImageReference string
	ImageDigest    string
	Options        Options
}

// AdmissionDecision is safe to expose in diagnostics and dry-run output.
type AdmissionDecision struct {
	Allowed       bool   `json:"allowed"`
	PolicyVersion int    `json:"policyVersion"`
	PolicyDigest  string `json:"policyDigest"`
	DefaultAction string `json:"defaultAction"`
	MatchedRule   string `json:"matchedRule,omitempty"`
	Reason        string `json:"reason"`
}

func LoadAdmissionPolicy(path string) (AdmissionPolicy, string, error) {
	var policy AdmissionPolicy
	if path == "" || strings.TrimSpace(path) != path || admissionHasControl(path) ||
		!filepath.IsAbs(path) || filepath.Clean(path) != path {
		return policy, "", fmt.Errorf("admission policy path must be a clean absolute path")
	}
	info, err := os.Lstat(path)
	if err != nil {
		return policy, "", fmt.Errorf("inspect admission policy: %w", err)
	}
	if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
		return policy, "", fmt.Errorf("admission policy must be a regular non-symlink file")
	}
	if info.Mode().Perm()&0022 != 0 {
		return policy, "", fmt.Errorf("admission policy must not be group- or other-writable")
	}
	if info.Size() <= 0 || info.Size() > MaxAdmissionPolicyBytes {
		return policy, "", fmt.Errorf("admission policy must be between 1 and %d bytes", MaxAdmissionPolicyBytes)
	}
	file, err := os.Open(path)
	if err != nil {
		return policy, "", fmt.Errorf("open admission policy: %w", err)
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil {
		return policy, "", fmt.Errorf("inspect opened admission policy: %w", err)
	}
	current, err := os.Lstat(path)
	if err != nil {
		return policy, "", fmt.Errorf("recheck admission policy path: %w", err)
	}
	if current.Mode()&os.ModeSymlink != 0 || !opened.Mode().IsRegular() ||
		!os.SameFile(info, opened) || !os.SameFile(current, opened) {
		return policy, "", fmt.Errorf("admission policy changed or is not a regular non-symlink file")
	}
	data, err := io.ReadAll(io.LimitReader(file, MaxAdmissionPolicyBytes+1))
	if err != nil {
		return policy, "", fmt.Errorf("read admission policy: %w", err)
	}
	if len(data) > MaxAdmissionPolicyBytes {
		return policy, "", fmt.Errorf("admission policy exceeds %d bytes", MaxAdmissionPolicyBytes)
	}
	if err := rejectDuplicateAdmissionJSONKeys(data); err != nil {
		return policy, "", fmt.Errorf("admission policy JSON: %w", err)
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&policy); err != nil {
		return policy, "", fmt.Errorf("decode admission policy: %w", err)
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		if err == nil {
			return policy, "", fmt.Errorf("admission policy must contain exactly one JSON value")
		}
		return policy, "", fmt.Errorf("decode trailing admission policy data: %w", err)
	}
	if err := policy.Validate(); err != nil {
		return policy, "", err
	}
	digest := fmt.Sprintf("sha256:%x", sha256.Sum256(data))
	policy.digest = digest
	return policy, digest, nil
}

func (policy AdmissionPolicy) Validate() error {
	if policy.Version != 1 {
		return fmt.Errorf("unsupported admission policy version %d (supported: 1)", policy.Version)
	}
	if policy.DefaultAction != "allow" && policy.DefaultAction != "deny" {
		return fmt.Errorf("admission policy defaultAction must be allow or deny")
	}
	if len(policy.Rules) > MaxAdmissionRules {
		return fmt.Errorf("admission policy has more than %d rules", MaxAdmissionRules)
	}
	seen := make(map[string]struct{}, len(policy.Rules))
	for index, rule := range policy.Rules {
		if !admissionNamePattern.MatchString(rule.Name) {
			return fmt.Errorf("admission rule %d has an invalid name", index+1)
		}
		if _, exists := seen[rule.Name]; exists {
			return fmt.Errorf("admission rule name %q is duplicated", rule.Name)
		}
		seen[rule.Name] = struct{}{}
		if rule.Action != "allow" && rule.Action != "deny" {
			return fmt.Errorf("admission rule %q action must be allow or deny", rule.Name)
		}
		if policy.DefaultAction == "deny" && rule.Action == "allow" && !admissionRuleHasConditions(rule) {
			return fmt.Errorf("admission rule %q is an unconditional allow under defaultAction deny", rule.Name)
		}
		if err := validateAdmissionStringList("imageReferences", rule.ImageReferences, 256); err != nil {
			return fmt.Errorf("admission rule %q: %w", rule.Name, err)
		}
		for _, reference := range rule.ImageReferences {
			if admissionHasControlOrSpace(reference) || len(reference) > 255 {
				return fmt.Errorf("admission rule %q has an invalid image reference", rule.Name)
			}
		}
		if err := validateAdmissionStringList("imageDigests", rule.ImageDigests, 71); err != nil {
			return fmt.Errorf("admission rule %q: %w", rule.Name, err)
		}
		for _, digest := range rule.ImageDigests {
			if !admissionDigestPattern.MatchString(digest) {
				return fmt.Errorf("admission rule %q has an invalid sha256 image digest", rule.Name)
			}
		}
		if err := validateAdmissionStringList("users", rule.Users, 128); err != nil {
			return fmt.Errorf("admission rule %q: %w", rule.Name, err)
		}
		for _, user := range rule.Users {
			if admissionHasControlOrSpace(user) {
				return fmt.Errorf("admission rule %q has an invalid user selector", rule.Name)
			}
			if err := ValidateUserSpec(user); err != nil {
				return fmt.Errorf("admission rule %q has invalid user selector %q: %w", rule.Name, user, err)
			}
		}
		if err := validateAdmissionStringList("networkModes", rule.NetworkModes, 64); err != nil {
			return fmt.Errorf("admission rule %q: %w", rule.Name, err)
		}
		for _, mode := range rule.NetworkModes {
			if mode != "host" && mode != "none" && mode != "bridge" {
				return fmt.Errorf("admission rule %q uses unsupported network mode %q", rule.Name, mode)
			}
		}
		if err := validateAdmissionStringList("securityProfiles", rule.SecurityProfiles, 64); err != nil {
			return fmt.Errorf("admission rule %q: %w", rule.Name, err)
		}
		for _, profile := range rule.SecurityProfiles {
			if !slices.Contains([]string{"default", "baseline", "restricted", "untrusted"}, profile) {
				return fmt.Errorf("admission rule %q uses unsupported security profile %q", rule.Name, profile)
			}
		}
		if err := validateAdmissionStringList("allowedMountTargets", rule.AllowedMountTargets, 4096); err != nil {
			return fmt.Errorf("admission rule %q: %w", rule.Name, err)
		}
		for _, target := range rule.AllowedMountTargets {
			if !filepath.IsAbs(target) || filepath.Clean(target) != target || hasDotDot(target) ||
				admissionHasControl(target) {
				return fmt.Errorf("admission rule %q has an invalid allowed mount target", rule.Name)
			}
		}
		if err := validateAdmissionStringList("requiredCapabilitiesDropped", rule.RequiredCapabilitiesDropped, 64); err != nil {
			return fmt.Errorf("admission rule %q: %w", rule.Name, err)
		}
		for _, capability := range rule.RequiredCapabilitiesDropped {
			if _, ok := capabilityNumber(capability); !ok && !strings.EqualFold(capability, "ALL") {
				return fmt.Errorf("admission rule %q requires unknown capability %q", rule.Name, capability)
			}
		}
		if rule.RequireSeccompProfile != "" && !seccompProfileSupported(rule.RequireSeccompProfile) {
			return fmt.Errorf("admission rule %q requires unsupported seccomp profile %q", rule.Name, rule.RequireSeccompProfile)
		}
		if rule.RequireAppArmorProfile != "" {
			if err := validateAppArmorProfileName(rule.RequireAppArmorProfile); err != nil {
				return fmt.Errorf("admission rule %q AppArmor requirement: %w", rule.Name, err)
			}
		}
		if rule.MaxPublishedPorts != nil && (*rule.MaxPublishedPorts < 0 || *rule.MaxPublishedPorts > 128) {
			return fmt.Errorf("admission rule %q maxPublishedPorts must be between 0 and 128", rule.Name)
		}
	}
	return nil
}

func admissionRuleHasConditions(rule AdmissionRule) bool {
	return len(rule.ImageReferences) > 0 ||
		len(rule.ImageDigests) > 0 ||
		len(rule.Users) > 0 ||
		len(rule.NetworkModes) > 0 ||
		len(rule.SecurityProfiles) > 0 ||
		len(rule.AllowedMountTargets) > 0 ||
		len(rule.RequiredCapabilitiesDropped) > 0 ||
		rule.RequireUserNamespace ||
		rule.RequireNoNewPrivileges ||
		rule.RequireReadOnlyRootFS ||
		rule.RequireLandlock ||
		rule.RequireSeccompProfile != "" ||
		rule.RequireAppArmorProfile != "" ||
		rule.RequireSELinuxLabel ||
		rule.MaxPublishedPorts != nil
}

func validateAdmissionStringList(name string, values []string, maxLength int) error {
	if len(values) > MaxAdmissionConditions {
		return fmt.Errorf("%s contains more than %d selectors", name, MaxAdmissionConditions)
	}
	seen := make(map[string]struct{}, len(values))
	for _, value := range values {
		if value == "" || len(value) > maxLength || strings.TrimSpace(value) != value {
			return fmt.Errorf("%s contains an empty, oversized or whitespace-padded selector", name)
		}
		if _, exists := seen[value]; exists {
			return fmt.Errorf("%s repeats selector %q", name, value)
		}
		seen[value] = struct{}{}
	}
	return nil
}

func admissionHasControl(value string) bool {
	for _, character := range value {
		if character == 0 || character < 32 || character == 127 {
			return true
		}
	}
	return false
}

func admissionHasControlOrSpace(value string) bool {
	if admissionHasControl(value) {
		return true
	}
	return strings.ContainsRune(value, ' ')
}

// Evaluate returns a deterministic decision. Any matching deny wins. When
// defaultAction is deny, at least one matching allow rule is required.
func (policy AdmissionPolicy) Evaluate(request AdmissionRequest) AdmissionDecision {
	decision := AdmissionDecision{
		Allowed:       policy.DefaultAction == "allow",
		PolicyVersion: policy.Version,
		PolicyDigest:  policy.digest,
		DefaultAction: policy.DefaultAction,
		Reason:        "policy default action",
	}
	for _, rule := range policy.Rules {
		if !admissionRuleMatches(rule, request) {
			continue
		}
		if rule.Action == "deny" {
			decision.Allowed = false
			decision.MatchedRule = rule.Name
			decision.Reason = "denied by rule " + rule.Name
			return decision
		}
		decision.Allowed = true
		decision.MatchedRule = rule.Name
		decision.Reason = "allowed by rule " + rule.Name
	}
	if !decision.Allowed {
		decision.Reason = "no allow rule matched and defaultAction is deny"
	}
	return decision
}

func admissionRuleMatches(rule AdmissionRule, request AdmissionRequest) bool {
	options := request.Options
	user := options.User
	if user == "" {
		user = "0"
	}
	networkMode := options.NetworkMode
	if networkMode == "" {
		networkMode = "host"
	}
	if len(rule.ImageReferences) > 0 && !slices.Contains(rule.ImageReferences, request.ImageReference) {
		return false
	}
	if len(rule.ImageDigests) > 0 && !slices.Contains(rule.ImageDigests, request.ImageDigest) {
		return false
	}
	if len(rule.Users) > 0 && !slices.Contains(rule.Users, user) {
		return false
	}
	if len(rule.NetworkModes) > 0 && !slices.Contains(rule.NetworkModes, networkMode) {
		return false
	}
	if len(rule.SecurityProfiles) > 0 && !slices.Contains(rule.SecurityProfiles, options.SecurityProfile) {
		return false
	}
	if rule.RequireUserNamespace && !options.UserNamespace {
		return false
	}
	if rule.RequireNoNewPrivileges && !options.NoNewPrivileges {
		return false
	}
	if rule.RequireReadOnlyRootFS && !options.ReadOnlyRootFS {
		return false
	}
	if rule.RequireLandlock && !options.Landlock {
		return false
	}
	if rule.RequireSeccompProfile != "" && options.SeccompProfile != rule.RequireSeccompProfile {
		return false
	}
	if rule.RequireAppArmorProfile != "" && options.AppArmorProfile != rule.RequireAppArmorProfile {
		return false
	}
	if rule.RequireSELinuxLabel && options.SELinuxLabel == "" {
		return false
	}
	for _, capability := range rule.RequiredCapabilitiesDropped {
		requiredNumber, requiredOK := capabilityNumber(capability)
		dropped := false
		for _, candidate := range options.DropCapabilities {
			candidateNumber, candidateOK := capabilityNumber(candidate)
			if strings.EqualFold(candidate, "ALL") ||
				(requiredOK && candidateOK && requiredNumber == candidateNumber) {
				dropped = true
				break
			}
		}
		if !dropped {
			return false
		}
	}
	if len(rule.AllowedMountTargets) > 0 {
		allowed := func(target string) bool { return slices.Contains(rule.AllowedMountTargets, target) }
		for _, mount := range options.BindMounts {
			if !allowed(filepath.Clean(mount.Target)) {
				return false
			}
		}
		for _, mount := range options.TmpfsMounts {
			if !allowed(filepath.Clean(mount.Target)) {
				return false
			}
		}
		for _, mount := range options.SecretMounts {
			if !allowed(filepath.Join("/run/secrets", mount.Name)) {
				return false
			}
		}
	}
	if rule.MaxPublishedPorts != nil && len(options.PublishedPorts) > *rule.MaxPublishedPorts {
		return false
	}
	return true
}

// rejectDuplicateAdmissionJSONKeys rejects duplicate object keys because the
// standard encoding/json decoder otherwise keeps only the final occurrence.
func rejectDuplicateAdmissionJSONKeys(data []byte) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	if err := consumeAdmissionJSONValue(decoder, 0); err != nil {
		return err
	}
	if _, err := decoder.Token(); err != io.EOF {
		if err == nil {
			return fmt.Errorf("trailing JSON value")
		}
		return err
	}
	return nil
}

func consumeAdmissionJSONValue(decoder *json.Decoder, depth int) error {
	if depth > 32 {
		return fmt.Errorf("JSON nesting exceeds 32 levels")
	}
	token, err := decoder.Token()
	if err != nil {
		return err
	}
	delimiter, ok := token.(json.Delim)
	if !ok {
		return nil
	}
	switch delimiter {
	case '{':
		seen := make(map[string]struct{})
		for decoder.More() {
			keyToken, err := decoder.Token()
			if err != nil {
				return err
			}
			key, ok := keyToken.(string)
			if !ok {
				return fmt.Errorf("object key is not a string")
			}
			if _, exists := seen[key]; exists {
				return fmt.Errorf("duplicate object key %q", key)
			}
			seen[key] = struct{}{}
			if err := consumeAdmissionJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
		_, err := decoder.Token()
		return err
	case '[':
		for decoder.More() {
			if err := consumeAdmissionJSONValue(decoder, depth+1); err != nil {
				return err
			}
		}
		_, err := decoder.Token()
		return err
	default:
		return fmt.Errorf("unexpected JSON delimiter %q", delimiter)
	}
}
