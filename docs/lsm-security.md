# AppArmor and SELinux workload execution labels

Boxr can request a host-managed AppArmor profile or SELinux execution context for a workload. These options use the kernel's LSM exec attributes; they do not create policy or grant permissions.

## Prerequisites

The host administrator must already have loaded the requested AppArmor profile or installed the SELinux policy and context. The current Boxr process must be authorized by the host policy to request the transition. Kernel LSM configuration, namespaces, capabilities, and distribution policy determine whether the transition is allowed.

Boxr does not currently generate or load AppArmor profiles, generate SELinux policy, allocate unique SELinux MCS categories, or manage the lifetime of host policy files. A syntactically valid name is not proof that a profile exists or that the kernel will authorize it.

## CLI

Request an already-loaded AppArmor profile:

```bash
sudo boxr run --apparmor-profile container-default -- /usr/bin/my-service
```

Request a complete SELinux execution context:

```bash
sudo boxr run \
  --selinux-label system_u:system_r:container_t:s0:c123,c456 \
  -- /usr/bin/my-service
```

Both options can be used together on hosts that expose the AppArmor-specific exec attribute:

```bash
sudo boxr run \
  --apparmor-profile container-default \
  --selinux-label system_u:system_r:container_t:s0:c123,c456 \
  -- /usr/bin/my-service
```

SELinux contexts use `USER:ROLE:TYPE:LEVEL` syntax. The level may include MLS/MCS categories, for example `s0:c123,c456`. Boxr validates the shape and allowed characters, but the host policy remains authoritative.

## Versioned run configuration

The same options can be persisted in a strict version-1 run configuration:

```json
{
  "version": 1,
  "command": ["/usr/bin/my-service"],
  "options": {
    "appArmorProfile": "container-default",
    "selinuxLabel": "system_u:system_r:container_t:s0:c123,c456",
    "noNewPrivileges": true,
    "seccompProfile": "baseline"
  }
}
```

Use `boxr run --config ./run.json --dry-run` to validate the option syntax and inspect the planned policy selections without starting a process or writing a container record.

## Runtime behaviour and failure handling

The namespace init process requests the AppArmor `exec PROFILE` operation through the AppArmor-specific `/proc/self/attr/apparmor/exec` interface when available. It writes the requested SELinux context to `/proc/self/attr/exec`. These pending execution attributes are set before Boxr applies no-new-privileges, drops capabilities, installs Landlock, or installs seccomp, and before the workload child is forked. The kernel evaluates the requested transitions at the workload's next `execve`.

The kernel can reject a request because the LSM is unavailable, the profile or context is unknown, the current subject is not allowed to request the transition, or the transition is incompatible with host policy. Boxr treats such errors as workload startup failures; it does not continue without the requested policy.

On kernels exposing only AppArmor's legacy shared exec attribute, AppArmor-only selection may use that interface. Boxr refuses to combine AppArmor and SELinux requests through that ambiguous legacy path.

## Security limitations

An LSM transition is only as restrictive as the administrator-provided policy. Boxr does not audit the policy's rules or prove that the selected profile prevents all host access. A permissive SELinux mode does not enforce policy. AppArmor/SELinux, seccomp, capabilities, user namespaces and Landlock are defence-in-depth layers, not a claim that Boxr is a hardened multi-tenant sandbox.

The host doctor reports whether AppArmor and SELinux are present/enabled or enforcing/permissive where the kernel interfaces are readable. That host report is informational and does not prove that a particular workload transition will succeed.


## Docker Engine API and Compose

Docker Engine API container creation accepts the safe subset through `HostConfig.SecurityOpt`:

```json
{
  "Image": "example/api:1.0",
  "HostConfig": {
    "SecurityOpt": [
      "apparmor=container-default",
      "no-new-privileges=true"
    ]
  }
}
```

Compose services can use the same subset:

```yaml
services:
  api:
    image: example/api:1.0
    security_opt:
      - apparmor=container-default
      - no-new-privileges=true
```

The shared parser accepts only `apparmor=PROFILE` and `no-new-privileges=true|false`, rejects duplicate keys and applies changes atomically. Unsupported `seccomp=` and `label=` values, `apparmor=unconfined`, and unknown security options are rejected. Docker's SELinux `label=` shorthand is not mapped to a Boxr SELinux context because automatic type/MCS allocation and lifecycle management are not implemented. Supply a complete SELinux context through Boxr's native CLI or versioned run config instead.
