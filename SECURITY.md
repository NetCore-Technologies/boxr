# Security policy

## Security posture

boxr is an early-stage Linux container runtime. It composes namespaces, mounts, cgroup v2 controls, a small PID-1 supervisor, optional chroot rootfs, private network/user namespaces, capability controls, a fixed seccomp baseline and versioned custom seccomp policies. These mechanisms reduce ambient visibility and resource use, but **boxr is not a hardened security boundary**.

Do not use boxr to run untrusted code, hostile multi-tenant workloads, or workloads that require Docker/containerd-level isolation guarantees. The runtime supports an optional OverlayFS writable rootfs layer and uses a symlink-resistant advisory lock for each configured upper/work directory. Its local OCI-layout image store handles a single Boxr-specific rootfs layer and can pull/push that format through OCI Distribution registries with digest verification. It does not apply arbitrary multi-layer Docker/OCI images or whiteout semantics. Registry credentials supplied through `BOXR_REGISTRY_USERNAME` and `BOXR_REGISTRY_PASSWORD` or inline Docker/Podman auth files are sent only to the registry or a trusted token host; use protected environment injection on shared systems. Auth files must be regular non-symlink files no larger than 1 MiB. Boxr never executes external credential-helper programs. The `baseline` seccomp profile is a fixed denylist for selected kernel administration, tracing and cross-process operations. Version-1 custom policies can add per-syscall allow/errno/kill actions and low-32-bit argument predicates, but Boxr's mandatory denylist always runs first and cannot be overridden. Policies reject unknown/duplicate JSON fields, unsupported syscall names, duplicate syscall rules and architecture mismatches. Only Boxr's enumerated syscall names on Linux amd64/arm64 are supported; raw BPF is never accepted. These controls do not filter devices and must not be treated as a security boundary. The runtime does not currently provide device filtering, arbitrary OCI layer application, AppArmor/SELinux profile management. An optional Landlock filesystem policy is available for read-only rootfs workloads; it grants read/execute access to the rootfs and write access only to explicitly writable bind mounts and tmpfs paths. The `untrusted` profile enables this policy automatically. Landlock support is kernel-dependent and startup fails if the requested policy cannot be installed. This is defense in depth, not a complete sandbox guarantee, or a daemonized isolation supervisor. `--network none` creates a network namespace with loopback only; it does not create a connected network.

The local container state store uses a private directory and `0600` records. Environment variable values are not written to state. Command arguments, labels and selected runtime configuration are saved for inspection; do not place secrets in command-line arguments or labels.

Explicit AppArmor and SELinux execution labels are passed to the kernel through the current process's LSM exec attributes immediately before workload fork/exec. The workload transition is authorized by the host LSM policy; Boxr does not bypass policy checks. A requested transition that the kernel cannot validate is a startup failure. These options require the target AppArmor profile or SELinux context to be provisioned by the host administrator; Boxr does not currently generate or load LSM policy files, allocate SELinux MCS categories, or provide a complete sandbox boundary. Use `boxr run --dry-run` to validate option syntax only; it cannot prove that a host profile is loaded or that the kernel will authorize the transition. Docker Engine API `HostConfig.SecurityOpt` and Compose `security_opt` accept only `apparmor=PROFILE` and `no-new-privileges=true|false`. Unsupported `seccomp=`, `label=`, `apparmor=unconfined` and unknown values are rejected; Docker SELinux shorthand is not translated because Boxr does not allocate isolated SELinux MCS labels.

Rootfs extraction rejects path traversal, unsafe symlinks, duplicate entries, special files and oversized archives. `boxr rootfs audit PATH` and `boxr image audit NAME:TAG` provide a metadata preflight for setuid/setgid objects, world-writable paths, special files and relative symlink escapes; the audit does not follow symlink targets and is not a malware scanner. Review rootfs content before running it with elevated privileges.

## Reporting a vulnerability

Please do not open a public issue containing exploit details. Use GitHub's private vulnerability reporting for this repository, or contact maintainers through the private security contact listed in the repository's GitHub Security tab.

Include the affected version/commit, Linux distribution and kernel version, required privileges, reproduction steps and potential impact. Do not include real secrets or personal data.

## Response goals

Maintainers will acknowledge reports as soon as practical, assess severity and affected versions, and coordinate a fix and disclosure timeline with the reporter. These are goals, not a guaranteed service-level agreement.


## Registry credential files

Boxr reads Docker/Podman auth files as data. It does not execute Docker credential-helper binaries or shell commands referenced by those files. Auth files must be regular non-symlink files no larger than 1 MiB. Avoid sharing auth files, and revoke credentials if an auth file is exposed.
