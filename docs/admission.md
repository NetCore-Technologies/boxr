# Pre-exec admission policies

Boxr can enforce an administrator-managed admission policy before starting a container or an additional process with `boxr exec`. The evaluator is shared by the native CLI and the Docker Engine API exec runner.

Admission is opt-in. Supply a policy explicitly with `--admission-policy`, or set `BOXR_ADMISSION_POLICY` in the host environment of the Boxr CLI/Engine API server. A policy is evaluated before a new container state record is created, before each start/restart attempt, and before each exec process enters the container namespaces. A detached workload re-reads the host policy for every restart attempt.

## Validate a policy

```bash
boxr admission validate /etc/boxr/admission.json
```

The command reports the policy version, default action, rule count and SHA-256 digest. It does not execute a workload.

Policy files must be clean absolute paths to regular non-symlink files. The file must not be writable by group or other users and must be no larger than 1 MiB. The parser rejects duplicate JSON keys, unknown fields, malformed/trailing JSON, repeated selectors and unsupported policy versions.

## Apply a policy

For a single container:

```bash
boxr run \
  --admission-policy /etc/boxr/admission.json \
  --image registry.example/team/web:1.0 \
  --user 1000:1000 \
  --userns \
  --network none \
  --security-profile restricted \
  --read-only-rootfs \
  --landlock \
  --seccomp-profile baseline \
  -- /usr/local/bin/web
```

A policy can also be stored with a created container:

```bash
boxr create --admission-policy /etc/boxr/admission.json --image registry.example/team/web:1.0 -- /usr/local/bin/web
boxr start CONTAINER
```

For Compose and Docker Engine API starts, configure the policy in the host environment of the process running Boxr:

```bash
export BOXR_ADMISSION_POLICY=/etc/boxr/admission.json
boxr compose up compose.yaml
```

An additional process is checked against the container's stored image identity and the effective exec user. A one-off exec policy may be supplied with `boxr exec --admission-policy /etc/boxr/exec-policy.json CONTAINER COMMAND`.

The host policy path is removed from the namespace-helper and workload inherited environments. Operators may explicitly pass a variable with the same name as a workload `--env`/exec environment override, but that is separate from the host policy configuration.

## Policy format

Version 1 has a default action and an ordered list of named rules:

```json
{
  "version": 1,
  "defaultAction": "deny",
  "rules": [
    {
      "name": "approved-web-image",
      "action": "allow",
      "imageReferences": ["registry.example/team/web:1.0"],
      "imageDigests": ["sha256:aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"],
      "users": ["1000:1000"],
      "networkModes": ["none"],
      "securityProfiles": ["restricted"],
      "allowedMountTargets": ["/data"],
      "requiredCapabilitiesDropped": ["SYS_ADMIN", "SYS_MODULE", "NET_ADMIN", "NET_RAW"],
      "requireUserNamespace": true,
      "requireNoNewPrivileges": true,
      "requireReadOnlyRootfs": true,
      "requireLandlock": true,
      "requireSeccompProfile": "baseline",
      "maxPublishedPorts": 0
    },
    {
      "name": "deny-host-network",
      "action": "deny",
      "networkModes": ["host"]
    }
  ]
}
```

Every non-empty condition on a rule must match. Multiple values in a selector array are alternatives for that condition. For example, a rule with `users` and `networkModes` requires both a listed user and a listed network mode.

Supported conditions are exact image references, exact `sha256:` image digests, exact `USER[:GROUP]` selectors, network modes (`host`, `none`, `bridge`), named security profiles, exact allowed mount targets, required dropped Linux capabilities, user-namespace/NNP/read-only-rootfs/Landlock requirements, required seccomp or AppArmor profile, presence of a SELinux execution label, and a maximum number of published ports. No wildcards or regular expressions are interpreted.

With `defaultAction: deny`, a request must match at least one conditional `allow` rule. An unconditional allow rule is rejected so a misspelled/missing selector cannot silently become a global allow. Any matching `deny` rule overrides all matching allow rules, regardless of rule order. With `defaultAction: allow`, requests are allowed unless a deny rule matches; use this only when that posture is intentional.

The image digest condition is evaluated against the digest recorded by Boxr's local image store for the exact image reference. A configured digest selector does not match when the image reference or digest cannot be resolved.

## Decision visibility and failure behaviour

`boxr run --dry-run` includes the policy version, SHA-256 policy digest, default action, matched rule and decision. It never prints the host policy path. A denied request exits before container state creation or process launch. A policy that becomes unreadable, malformed or non-compliant before a restart attempt causes that attempt to fail closed.

The host policy is control-plane input; it is not copied into container options sent to the namespace helper. The decision is re-evaluated immediately before every launch attempt. Container creation without a start is not execution and is not denied; a stored policy path is checked when the container is subsequently started.

## Scope and limitations

Version 1 is a local static policy evaluator, not an OPA/Rego or CEL engine. It does not yet support signed policy bundles, remote policy distribution, tenant identity/RBAC, command/entrypoint constraints, labels/annotations, registry provenance predicates, network peer rules, mount source predicates, resource ceilings beyond published port count, admission webhooks or a dedicated immutable decision audit log. It does not dynamically attach kernel protections: it verifies that the requested runtime options satisfy the rule, while AppArmor, SELinux, seccomp, Landlock, namespaces, capabilities and cgroups remain the mechanisms enforcing the actual isolation.

Admission is an additional guardrail, not a sandbox. Do not treat an allow decision as evidence that a kernel isolation boundary is complete; retain the documented runtime security requirements and host hardening.
