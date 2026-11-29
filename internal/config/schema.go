package config

// JSONSchema returns the strict JSON Schema for version 1 Boxr run configs.
// Keeping the schema in the application lets editors and CI validate config
// files without importing Boxr's Go packages.
func JSONSchema() string {
	return `{
  "$schema": "https://json-schema.org/draft/2020-12/schema",
  "$id": "https://netcore-technologies.github.io/boxr/schemas/run-config-v1.json",
  "title": "Boxr run configuration",
  "type": "object",
  "required": ["version", "options"],
  "additionalProperties": false,
  "properties": {
    "version": {"const": 1},
    "name": {"type": "string", "maxLength": 64},
    "command": {"type": "array", "items": {"type": "string", "minLength": 1}},
    "entrypoint": {"type": "array", "items": {"type": "string", "minLength": 1}},
    "clearImageCommand": {"type": "boolean"},
    "metadata": {"type": "object", "maxProperties": 64, "additionalProperties": {"type": "string"}},
    "options": {
      "type": "object",
      "additionalProperties": false,
      "properties": {
        "securityProfile": {"enum": ["default", "baseline", "restricted", "untrusted"]},
        "admissionPolicyPath": {"type": "string", "maxLength": 4096, "pattern": "^/"},
        "resourceProfile": {"enum": ["default", "micro", "small", "medium", "large"]},
        "name": {"type": "string", "maxLength": 64},
        "labels": {"type": "object", "maxProperties": 64, "additionalProperties": {"type": "string"}},
        "autoRemove": {"type": "boolean"},
        "restartPolicy": {"enum": ["", "no", "always", "unless-stopped", "on-failure"]},
        "restartMaxRetries": {"type": "integer", "minimum": 0, "maximum": 1000},
        "restartDelayMs": {"type": "integer", "minimum": 0, "maximum": 300000},
        "hostname": {"type": "string", "maxLength": 64},
        "memoryLimitBytes": {"type": "integer", "minimum": 0},
        "memoryHighBytes": {"type": "integer", "minimum": 0},
        "memoryLowBytes": {"type": "integer", "minimum": 0},
        "memoryMinBytes": {"type": "integer", "minimum": 0},
        "memorySwapMaxBytes": {"type": "integer", "minimum": 0},
        "cpus": {"type": "number", "minimum": 0},
        "cpuWeight": {"type": "integer", "minimum": 1, "maximum": 10000},
        "ioWeight": {"type": "integer", "minimum": 1, "maximum": 10000},
        "pidsLimit": {"type": "integer", "minimum": 0},
        "memoryOOMGroup": {"type": "boolean"},
        "workdir": {"type": "string"},
        "env": {"type": "array", "items": {"type": "string", "pattern": "^[A-Za-z_][A-Za-z0-9_]*="}},
        "rootfs": {"type": "string"},
        "overlayDir": {"type": "string"},
        "readOnlyRootfs": {"type": "boolean"},
        "landlock": {"type": "boolean"},
        "appArmorProfile": {"type": "string", "maxLength": 255, "pattern": "^[A-Za-z0-9_:.\\/-]+$"},
        "selinuxLabel": {"type": "string", "maxLength": 512, "pattern": "^[A-Za-z0-9_.:,\\-]+:[A-Za-z0-9_.-]+:[A-Za-z0-9_.-]+:[A-Za-z0-9_.:,\\-]+$"},
        "mountProc": {"type": "boolean"},
        "bindMounts": {"type": "array", "items": {"type": "object", "required": ["source", "target"], "additionalProperties": false, "properties": {"source": {"type": "string"}, "target": {"type": "string"}, "readOnly": {"type": "boolean"}, "idMapped": {"type": "boolean"}}}},
        "tmpfsMounts": {"type": "array", "items": {"type": "object", "required": ["target"], "additionalProperties": false, "properties": {"target": {"type": "string"}, "sizeBytes": {"type": "integer", "minimum": 0}, "mode": {"type": "integer", "minimum": 0, "maximum": 4095}}}},
        "secretMounts": {"type": "array", "maxItems": 32, "items": {"type": "object", "required": ["name"], "additionalProperties": false, "properties": {"name": {"type": "string", "maxLength": 128, "pattern": "^[A-Za-z0-9][A-Za-z0-9_.-]{0,127}$"}}}},
        "networkMode": {"enum": ["host", "none", "bridge"]},
        "networkName": {"type": "string", "minLength": 1, "maxLength": 31, "pattern": "^[a-z0-9][a-z0-9_.-]*$"},
        "publishedPorts": {"type": "array", "maxItems": 128, "items": {"type": "object", "additionalProperties": false, "required": ["hostPort", "containerPort"], "properties": {"hostIp": {"type": "string", "format": "ipv4"}, "hostPort": {"type": "integer", "minimum": 1, "maximum": 65535}, "containerPort": {"type": "integer", "minimum": 1, "maximum": 65535}, "protocol": {"enum": ["tcp", "udp"]}}}},
        "userNamespace": {"type": "boolean"},
        "noNewPrivileges": {"type": "boolean"},
        "seccompProfile": {"enum": ["", "baseline", "custom"]},
        "seccompPolicy": {
          "type": "object",
          "required": ["version", "defaultAction", "syscalls"],
          "additionalProperties": false,
          "properties": {
            "version": {"const": 1},
            "architectures": {"type": "array", "maxItems": 2, "uniqueItems": true, "items": {"enum": ["amd64", "arm64"]}},
            "defaultAction": {"enum": ["allow", "errno", "kill"]},
            "syscalls": {
              "type": "array",
              "maxItems": 256,
              "items": {
                "type": "object",
                "required": ["names", "action"],
                "additionalProperties": false,
                "properties": {
                  "names": {"type": "array", "minItems": 1, "maxItems": 32, "uniqueItems": true, "items": {"type": "string", "maxLength": 64, "pattern": "^[a-z][a-z0-9_]*$"}},
                  "action": {"enum": ["allow", "errno", "kill"]},
                  "args": {
                    "type": "array",
                    "maxItems": 6,
                    "items": {
                      "type": "object",
                      "required": ["index", "op", "value"],
                      "additionalProperties": false,
                      "properties": {
                        "index": {"type": "integer", "minimum": 0, "maximum": 5},
                        "op": {"enum": ["eq", "ne", "lt", "le", "gt", "ge", "masked_eq"]},
                        "value": {"type": "integer", "minimum": 0, "maximum": 4294967295},
                        "mask": {"type": "integer", "minimum": 0, "maximum": 4294967295}
                      }
                    }
                  }
                }
              }
            }
          }
        },
        "dropCapabilities": {"type": "array", "items": {"type": "string"}}
      }
    }
  }
}`
}
