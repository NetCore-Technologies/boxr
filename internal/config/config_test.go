package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestLoadValidVersionedConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "boxr.json")
	contents := `{"version":1,"name":"demo","command":["/bin/sh","-c","echo ok"],"options":{"hostname":"demo","networkMode":"none","memoryLimitBytes":268435456,"pidsLimit":64,"noNewPrivileges":true}}`
	if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatalf("Load(): %v", err)
	}
	if loaded.Version != 1 || loaded.Name != "demo" || len(loaded.Command) != 3 || loaded.Options.NetworkMode != "none" || loaded.Options.MemoryLimitBytes != 268435456 || loaded.Options.PidsLimit != 64 {
		t.Fatalf("unexpected config: %#v", loaded)
	}
}

func TestLoadAcceptsEntrypointOverride(t *testing.T) {
	file := filepath.Join(t.TempDir(), "entrypoint.json")
	contents := `{"version":1,"entrypoint":["/app/start","--serve"],"command":["--port","8080"],"options":{}}`
	if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatalf("Load(entrypoint config): %v", err)
	}
	if loaded.Entrypoint == nil || !reflect.DeepEqual(*loaded.Entrypoint, []string{"/app/start", "--serve"}) {
		t.Fatalf("loaded entrypoint = %#v", loaded.Entrypoint)
	}
	if !reflect.DeepEqual(loaded.Command, []string{"--port", "8080"}) {
		t.Fatalf("loaded command = %#v", loaded.Command)
	}
}

func TestLoadPreservesExplicitEmptyEntrypointOverride(t *testing.T) {
	file := filepath.Join(t.TempDir(), "empty-entrypoint.json")
	if err := os.WriteFile(file, []byte(`{"version":1,"entrypoint":[],"options":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatalf("Load(empty entrypoint config): %v", err)
	}
	if loaded.Entrypoint == nil || len(*loaded.Entrypoint) != 0 {
		t.Fatalf("explicit empty entrypoint was lost: %#v", loaded.Entrypoint)
	}
}

func TestLoadRejectsInvalidEntrypointArguments(t *testing.T) {
	for _, value := range []string{`[""]`, `["/bin/sh","\u0000"]`} {
		contents := `{"version":1,"entrypoint":` + value + `,"options":{}}`
		file := filepath.Join(t.TempDir(), "invalid-entrypoint.json")
		if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(file); err == nil {
			t.Errorf("invalid entrypoint %s unexpectedly loaded", value)
		}
	}
}

func TestLoadAcceptsClearImageCommandFlag(t *testing.T) {
	file := filepath.Join(t.TempDir(), "clear-command.json")
	if err := os.WriteFile(file, []byte(`{"version":1,"clearImageCommand":true,"options":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatalf("Load(clear command config): %v", err)
	}
	if !loaded.ClearImageCommand {
		t.Fatal("explicit clearImageCommand flag was lost")
	}
}

func TestLoadAcceptsRestartPolicyConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "restart.json")
	contents := `{"version":1,"options":{"restartPolicy":"on-failure","restartMaxRetries":4,"restartDelayMs":1500}}`
	if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatalf("Load(restart config): %v", err)
	}
	if loaded.Options.RestartPolicy != "on-failure" || loaded.Options.RestartMaxRetries != 4 || loaded.Options.RestartDelayMS != 1500 {
		t.Fatalf("loaded restart options = %+v", loaded.Options)
	}
}

func TestLoadAcceptsPublishedPortConfiguration(t *testing.T) {
	file := filepath.Join(t.TempDir(), "ports.json")
	contents := `{"version":1,"options":{"networkMode":"bridge","networkName":"frontend","publishedPorts":[{"hostIp":"127.0.0.1","hostPort":8080,"containerPort":80,"protocol":"tcp"},{"hostPort":5353,"containerPort":53,"protocol":"udp"}]}}`
	if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatalf("Load(published ports config): %v", err)
	}
	if len(loaded.Options.PublishedPorts) != 2 ||
		loaded.Options.PublishedPorts[0].HostPort != 8080 ||
		loaded.Options.PublishedPorts[1].Protocol != "udp" {
		t.Fatalf("loaded published ports = %+v", loaded.Options.PublishedPorts)
	}
}

func TestLoadAcceptsManagedBridgeNetworkConfig(t *testing.T) {
	file := filepath.Join(t.TempDir(), "bridge.json")
	contents := `{"version":1,"name":"api","command":["/bin/sh"],"options":{"networkMode":"bridge","networkName":"frontend"}}`
	if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(file)
	if err != nil {
		t.Fatalf("Load(bridge config): %v", err)
	}
	if loaded.Options.NetworkMode != "bridge" || loaded.Options.NetworkName != "frontend" {
		t.Fatalf("loaded bridge options = %+v", loaded.Options)
	}
}

func TestLoadRejectsInvalidConfigFiles(t *testing.T) {
	tests := map[string]string{
		"unsupported version": `{"version":2,"options":{}}`,
		"unknown field":       `{"version":1,"options":{"notARealOption":true}}`,
		"bridge missing name": `{"version":1,"options":{"networkMode":"bridge"}}`,
		"relative rootfs":     `{"version":1,"options":{"rootfs":"rootfs"}}`,
		"empty command arg":   `{"version":1,"command":[""],"options":{}}`,
		"trailing json":       `{"version":1,"options":{}} {}`,
		"invalid json":        `{`,
	}
	for name, contents := range tests {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "invalid.json")
			if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
				t.Fatal(err)
			}
			if _, err := Load(file); err == nil {
				t.Fatal("invalid config unexpectedly loaded")
			}
		})
	}
}

func TestLoadEnforcesConfigSizeLimit(t *testing.T) {
	file := filepath.Join(t.TempDir(), "large.json")
	contents := `{"version":1,"options":{},"padding":"` + strings.Repeat("x", MaxConfigBytes) + `"}`
	if err := os.WriteFile(file, []byte(contents), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(file); err == nil {
		t.Fatal("oversized config unexpectedly loaded")
	}
}

func TestExampleIsLoadable(t *testing.T) {
	file := filepath.Join(t.TempDir(), "example.json")
	if err := os.WriteFile(file, []byte(Example()), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(file); err != nil {
		t.Fatalf("generated example is invalid: %v", err)
	}
}

func TestJSONSchemaIsStrictAndDescribesSecurityProfiles(t *testing.T) {
	var schema struct {
		Schema               string                     `json:"$schema"`
		Type                 string                     `json:"type"`
		Required             []string                   `json:"required"`
		AdditionalProperties bool                       `json:"additionalProperties"`
		Properties           map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(JSONSchema()), &schema); err != nil {
		t.Fatalf("JSONSchema() returned invalid JSON: %v", err)
	}
	if _, ok := schema.Properties["entrypoint"]; !ok {
		t.Fatal("schema does not describe entrypoint override")
	}
	if _, ok := schema.Properties["clearImageCommand"]; !ok {
		t.Fatal("schema does not describe clearImageCommand")
	}
	if schema.Type != "object" || schema.AdditionalProperties {
		t.Fatalf("root schema is not strict: %#v", schema)
	}
	for _, required := range []string{"version", "options"} {
		found := false
		for _, item := range schema.Required {
			if item == required {
				found = true
			}
		}
		if !found {
			t.Errorf("schema required list is missing %q", required)
		}
	}
	var options struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(schema.Properties["options"], &options); err != nil {
		t.Fatal(err)
	}
	if _, ok := options.Properties["securityProfile"]; !ok {
		t.Fatal("schema does not describe securityProfile")
	}
	var seccompProfile struct {
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(options.Properties["seccompProfile"], &seccompProfile); err != nil {
		t.Fatalf("decode seccompProfile schema: %v", err)
	}
	if !reflect.DeepEqual(seccompProfile.Enum, []string{"", "baseline", "custom"}) {
		t.Fatalf("seccompProfile schema enum = %v", seccompProfile.Enum)
	}
	var seccompPolicy struct {
		Required             []string                   `json:"required"`
		AdditionalProperties bool                       `json:"additionalProperties"`
		Properties           map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(options.Properties["seccompPolicy"], &seccompPolicy); err != nil {
		t.Fatalf("decode seccompPolicy schema: %v", err)
	}
	if seccompPolicy.AdditionalProperties {
		t.Fatal("seccompPolicy schema must reject unknown properties")
	}
	for _, name := range []string{"version", "defaultAction", "syscalls"} {
		if _, ok := seccompPolicy.Properties[name]; !ok {
			t.Errorf("seccompPolicy schema does not describe %q", name)
		}
	}

	var networkMode struct {
		Enum []string `json:"enum"`
	}
	if err := json.Unmarshal(options.Properties["networkMode"], &networkMode); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(networkMode.Enum, []string{"host", "none", "bridge"}) {
		t.Fatalf("networkMode schema enum = %v", networkMode.Enum)
	}
	if _, ok := options.Properties["networkName"]; !ok {
		t.Fatal("schema does not describe networkName")
	}
	if _, ok := options.Properties["publishedPorts"]; !ok {
		t.Fatal("schema does not describe publishedPorts")
	}
	if _, ok := options.Properties["landlock"]; !ok {
		t.Fatal("schema does not describe Landlock")
	}
	var bindMounts struct {
		Items struct {
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"items"`
	}
	if err := json.Unmarshal(options.Properties["bindMounts"], &bindMounts); err != nil {
		t.Fatalf("decode bindMounts schema: %v", err)
	}
	if _, ok := bindMounts.Items.Properties["idMapped"]; !ok {
		t.Fatal("bindMounts schema does not describe idMapped")
	}
	for _, name := range []string{"restartPolicy", "restartMaxRetries", "restartDelayMs"} {
		if _, ok := options.Properties[name]; !ok {
			t.Errorf("schema does not describe %s", name)
		}
	}
}

func TestConfigLoadsLSMExecutionLabels(t *testing.T) {
	path := filepath.Join(t.TempDir(), "lsm-run.json")
	data := []byte(`{
  "version": 1,
  "command": ["/bin/true"],
  "options": {
    "appArmorProfile": "container-default",
    "selinuxLabel": "system_u:system_r:container_t:s0:c123,c456"
  }
}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() rejected supported LSM options: %v", err)
	}
	if loaded.Options.AppArmorProfile != "container-default" ||
		loaded.Options.SELinuxLabel != "system_u:system_r:container_t:s0:c123,c456" {
		t.Fatalf("loaded LSM options = %#v", loaded.Options)
	}
}

func TestJSONSchemaDescribesLSMExecutionLabels(t *testing.T) {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(JSONSchema()), &schema); err != nil {
		t.Fatal(err)
	}
	var options struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(schema.Properties["options"], &options); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"appArmorProfile", "selinuxLabel"} {
		if _, ok := options.Properties[name]; !ok {
			t.Errorf("run configuration schema does not describe %s", name)
		}
	}
}

func TestConfigLoadsSecretNamesWithoutHostSourcePaths(t *testing.T) {
	path := filepath.Join(t.TempDir(), "secrets-run.json")
	data := []byte(`{
  "version": 1,
  "command": ["/bin/true"],
  "options": {
    "rootfs": "/tmp/rootfs",
    "secretMounts": [
      {"name": "db-password"},
      {"name": "api-token"}
    ]
  }
}`)
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(path)
	if err != nil {
		t.Fatalf("Load() rejected secret names: %v", err)
	}
	if len(loaded.Options.SecretMounts) != 2 ||
		loaded.Options.SecretMounts[0].Name != "db-password" ||
		loaded.Options.SecretMounts[1].Name != "api-token" {
		t.Fatalf("loaded secret mounts = %#v", loaded.Options.SecretMounts)
	}
	encoded, err := json.Marshal(loaded.Options)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), "sourcePath") || strings.Contains(string(encoded), "/host/secret") {
		t.Fatalf("Options unexpectedly contains a host source path: %s", encoded)
	}
}

func TestJSONSchemaDescribesSecretNamesOnly(t *testing.T) {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(JSONSchema()), &schema); err != nil {
		t.Fatal(err)
	}
	var options struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(schema.Properties["options"], &options); err != nil {
		t.Fatal(err)
	}
	var secrets struct {
		MaxItems int `json:"maxItems"`
		Items    struct {
			Required   []string                   `json:"required"`
			Properties map[string]json.RawMessage `json:"properties"`
		} `json:"items"`
	}
	if err := json.Unmarshal(options.Properties["secretMounts"], &secrets); err != nil {
		t.Fatal(err)
	}
	if secrets.MaxItems != 32 || !reflect.DeepEqual(secrets.Items.Required, []string{"name"}) {
		t.Fatalf("secret schema = %#v", secrets)
	}
	if _, ok := secrets.Items.Properties["name"]; !ok {
		t.Fatal("secret schema omits name")
	}
	if _, ok := secrets.Items.Properties["sourcePath"]; ok {
		t.Fatal("secret schema must not persist host source paths")
	}
}


func TestJSONSchemaDescribesAdmissionPolicyPath(t *testing.T) {
	var schema struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal([]byte(JSONSchema()), &schema); err != nil {
		t.Fatal(err)
	}
	var options struct {
		Properties map[string]json.RawMessage `json:"properties"`
	}
	if err := json.Unmarshal(schema.Properties["options"], &options); err != nil {
		t.Fatal(err)
	}
	if _, ok := options.Properties["admissionPolicyPath"]; !ok {
		t.Fatal("run configuration schema does not describe admissionPolicyPath")
	}
}
