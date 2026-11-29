# Boxr 1,000-feature product roadmap

Boxr's product goal is to become a production-grade, Docker-compatible container platform that is safer by default, faster to operate, easier to automate and more transparent to run. The target is not feature count alone: every capability must have a defined contract, secure defaults, observable behavior, automated tests and usable documentation.

## How the 1,000-feature catalogue is counted

The baseline capability catalogue contained **938 numbered entries**. This roadmap contributes **62 individually scoped capabilities** (BX-0939 through BX-1000), defining exactly **1,000 distinct product capabilities**. Delivered roadmap capabilities are mirrored into [docs/FEATURE_MATRIX.md](docs/FEATURE_MATRIX.md), rather than counted twice. On `latest/development`, BX-0947 is now recorded in the implemented inventory, which contains **947 numbered capabilities**, with **53 roadmap capabilities** still outside that inventory. The feature matrix is an inventory, not proof that every entry is production-complete. A feature is only marked delivered after its implementation, tests, security review, documentation and CI evidence are present.

## Product principles

1. **Docker compatibility without unsafe imitation.** Preserve familiar CLI, OCI image, registry, Compose and Engine API workflows while rejecting ambiguous or insecure behavior explicitly.
2. **Least privilege first.** Rootless execution, user namespaces, syscall and filesystem restrictions, safe mounts and secret isolation are product defaults.
3. **OCI-first interoperability.** Use documented OCI image, distribution, runtime and artifact specifications; avoid proprietary formats where an open standard exists.
4. **Reproducibility and provenance.** Build, pull, store, export and run the exact content identified by immutable digests and verifiable attestations.
5. **Operational transparency.** Every lifecycle action has structured events, metrics, diagnostics, clear errors and recovery guidance.
6. **Reliable automation.** Stable, versioned APIs; predictable exit codes; machine-readable output; declarative configuration; idempotent operations.
7. **Enterprise readiness.** Multi-tenancy, identity, policy, audit, backup, fleet operations and a documented support lifecycle.
8. **Evidence-based delivery.** No roadmap item is considered complete because a stub, flag or UI control exists; it must work end-to-end.

## Delivery sequence

| Phase | IDs | Priority | Exit condition |
|---|---:|---|---|
| A. Rootless execution and kernel isolation | BX-0939–BX-0948 | P0 | Rootless lifecycle, safe delegation and policy-enforced isolation pass adversarial tests |
| B. Supply-chain integrity and security | BX-0949–BX-0958 | P0 | Images and builds are verifiable; runtime drift and audit evidence are exportable |
| C. Networking and storage | BX-0959–BX-0970 | P1 | Dual-stack, policy-controlled networks and recoverable protected volumes work end-to-end |
| D. BuildKit-class workflow | BX-0971–BX-0980 | P1 | Reproducible multi-platform builds, safe secret mounts and verified caches are supported |
| E. Cluster orchestration | BX-0981–BX-0990 | P2 | HA scheduling, safe rollout, node maintenance and restore have conformance tests |
| F. Platform and governance | BX-0991–BX-1000 | P2 | Stable APIs, identity, policy and fleet integrations are production-operable |

## Roadmap features

## A. Rootless execution and kernel-level isolation

**Priority:** P0 · **Outcome:** Make least-privilege execution the default and close host-escape paths.

- **BX-0939 — Rootless container execution with delegated cgroup v2 controllers and no privileged daemon.**
- **BX-0940 — Subordinate UID/GID range management with multi-range user-namespace mappings.**
- **BX-0941 — Idmapped bind mounts for safe ownership translation without recursive chown.**
- **BX-0942 — Landlock filesystem restrictions layered over mount namespaces and seccomp.**
- **BX-0943 — Versioned custom seccomp profiles with argument-aware filters and strict schema validation.**
- **BX-0944 — AppArmor and SELinux profile detection, generation, loading and lifecycle cleanup.**
- **BX-0945 — Capability bounding-set, ambient-capability and privilege-transition auditing.**
- **BX-0946 — Secret injection through sealed memfd or inherited descriptors without environment or argv exposure.**
- **BX-0947 — Pre-exec admission policies that evaluate image identity, user, mounts and runtime privileges.**
- **BX-0948 — Kernel capability discovery with explicit safe fallbacks and actionable compatibility diagnostics.**

## B. Supply-chain integrity and continuous security

**Priority:** P0 · **Outcome:** Verify what is pulled, built and run, and make runtime changes visible.

- **BX-0949 — Cosign-compatible signature verification for OCI manifests and artifacts.**
- **BX-0950 — SPDX and CycloneDX SBOM generation with package-database enrichment.**
- **BX-0951 — SLSA provenance attestations bound to source commit, builder identity and build parameters.**
- **BX-0952 — Admission-time verification of signatures, provenance and required attestations.**
- **BX-0953 — Online and offline vulnerability scanning with configurable severity and fix-availability gates.**
- **BX-0954 — Trusted base-image allowlists with digest-only production policy and expiry controls.**
- **BX-0955 — Runtime filesystem drift detection against verified image and volume baselines.**
- **BX-0956 — Tamper-evident append-only audit journal with signed hash-chain checkpoints.**
- **BX-0957 — Reproducible privacy-filtered support bundles with explicit secret and path redaction.**
- **BX-0958 — Machine-readable security posture exports in JSON and SARIF with remediation evidence.**

## C. Advanced networking and resilient storage

**Priority:** P1 · **Outcome:** Deliver predictable multi-host networking and storage lifecycle guarantees.

- **BX-0959 — IPVLAN and MACVLAN drivers with parent-interface validation and deterministic cleanup.**
- **BX-0960 — Rootless networking backends with explicit slirp4netns or pasta capability negotiation.**
- **BX-0961 — Native dual-stack IPv4 and IPv6 bridges with RA, DHCPv6 and prefix lifecycle support.**
- **BX-0962 — Composable ingress, egress and DNS network policies enforced per workload and label.**
- **BX-0963 — Built-in service discovery with scoped DNS records, health-aware answers and cache invalidation.**
- **BX-0964 — Encrypted multi-host overlay networks using WireGuard peer rotation and replay-safe keys.**
- **BX-0965 — Per-container bandwidth guarantees, rate limits and traffic shaping through tc.**
- **BX-0966 — Least-privilege packet capture, flow tracing and exportable network diagnostics.**
- **BX-0967 — CSI-compatible volume driver contract with mount, unmount, capabilities and health probes.**
- **BX-0968 — Crash-consistent volume snapshots and clones with application quiesce hooks.**
- **BX-0969 — Envelope encryption for volume data with KMS integration and key-rotation metadata.**
- **BX-0970 — Incremental, deduplicated and client-side-encrypted backups to S3-compatible object storage.**

## D. BuildKit-class developer workflow

**Priority:** P1 · **Outcome:** Make builds portable, fast, reproducible and safe for secrets.

- **BX-0971 — Dockerfile frontend with explicit compatibility levels and full multi-stage build semantics.**
- **BX-0972 — BuildKit-compatible RUN cache mounts with per-project isolation and bounded eviction.**
- **BX-0973 — BuildKit-compatible secret mounts backed by short-lived files or descriptors.**
- **BX-0974 — BuildKit-compatible SSH forwarding that never persists private keys in layers or logs.**
- **BX-0975 — Deterministic builds with normalized metadata, pinned inputs and reproducibility verification.**
- **BX-0976 — Signed local and remote build caches with content-addressed keys and trust boundaries.**
- **BX-0977 — Native multi-platform build graphs with buildx-compatible target and output semantics.**
- **BX-0978 — Optional QEMU/binfmt emulation with verified interpreters and host-kernel capability checks.**
- **BX-0979 — Lazy-pulled image formats such as eStargz or Nydus with verified chunk indexes.**
- **BX-0980 — Registry mirror selection and peer-assisted layer distribution with digest verification.**

## E. Cluster orchestration and workload availability

**Priority:** P2 · **Outcome:** Move beyond a single-host engine without sacrificing determinism.

- **BX-0981 — CRI v1 service for Kubernetes-compatible runtime integration.**
- **BX-0982 — CNI plugin interoperability with standard network lifecycle and IPAM contracts.**
- **BX-0983 — Multi-node scheduler with resource bin-packing, affinity, anti-affinity and topology spread.**
- **BX-0984 — Highly available cluster control plane with quorum-backed state and leader election.**
- **BX-0985 — Rolling updates with readiness gates, bounded surge and automatic rollback.**
- **BX-0986 — Blue/green and canary releases with metric-based promotion and abort policies.**
- **BX-0987 — Horizontal and vertical workload autoscaling from resource and custom metrics.**
- **BX-0988 — Safe node drain, evacuation and rescheduling with storage and disruption budgets.**
- **BX-0989 — Multi-cluster federation with explicit trust, identity and policy boundaries.**
- **BX-0990 — Cluster-level backup, point-in-time recovery and tested restore orchestration.**

## F. Platform, governance and extensibility

**Priority:** P2 · **Outcome:** Provide an auditable control plane and integration surface for teams.

- **BX-0991 — Versioned gRPC control API with streaming lifecycle events and compatibility guarantees.**
- **BX-0992 — OIDC and SAML single sign-on with MFA-aware session policy and just-in-time provisioning.**
- **BX-0993 — Fine-grained RBAC and ABAC with scoped, expiring service credentials.**
- **BX-0994 — First-class organizations, projects and workspaces with quota and isolation boundaries.**
- **BX-0995 — Signed audit-event webhooks and native SIEM export with delivery replay protection.**
- **BX-0996 — Terraform and OpenTofu provider for declarative hosts, networks, volumes and workloads.**
- **BX-0997 — GitOps reconciler with drift detection, ordered rollout and safe rollback.**
- **BX-0998 — Sandboxed, signed extension SDK with capability manifests and resource limits.**
- **BX-0999 — Central fleet console with remote contexts, delegated administration and health rollups.**
- **BX-1000 — Policy-as-code admission and runtime enforcement through OPA or CEL with explainable decisions.**


## Implementation progress — P0 security foundation

This section records implementation evidence separately from the future-state feature catalogue. A feature remains in progress wherever privileged host integration, filesystem compatibility coverage, or adversarial acceptance evidence is still outstanding.

| Roadmap ID | Capability | Current implementation state | Remaining acceptance work |
|---|---|---|---|
| BX-0939 | Rootless execution and delegated cgroup v2 | Private user-namespace startup, startup barrier, caller identity mapping, and opt-in `BOXR_CGROUP_ROOT` with cgroup-v2 filesystem validation and delegated-controller activation are implemented. | Exercise rootless workload startup and lifecycle against provisioned `/etc/subuid`, `/etc/subgid`, trusted helpers, and a real delegated cgroup-v2 subtree on supported distributions. |
| BX-0940 | Subordinate UID/GID ranges | Bounded, overflow-safe, non-overlapping multi-range parsing; trusted `newuidmap`/`newgidmap` helper validation; mapping installation; and active-map identity checks are implemented and covered by unit/fuzz tests. | Add host-provisioned end-to-end mapping tests and distribution-specific helper/package diagnostics. |
| BX-0941 | Idmapped bind mounts | Linux `open_tree`, recursive `mount_setattr(MOUNT_ATTR_IDMAP)`, read-only attributes, and `move_mount` are wired to CLI, named volumes, run configuration, schema and dry-run output. Unsupported kernel/filesystem/permission cases fail explicitly without `chown` fallback. | Validate real idmapped mounts across ext4, XFS, Btrfs and other supported filesystems, with nested mounts and user-namespace mappings. |
| BX-0942 | Landlock filesystem restrictions | Implemented and verified in CI. The `untrusted` profile enables Landlock for a read-only rootfs; explicit `--landlock` grants read/execute to the rootfs and write access only to writable bind/tmpfs allowlists. Symlink escapes are rejected. | Expand kernel ABI coverage and test mount-specific behavior across supported distributions. Landlock remains defense in depth, not a complete sandbox or replacement for AppArmor/SELinux. |
| BX-0943 | Versioned argument-aware seccomp profiles | Implemented on `latest/development`: strict bounded v1 JSON decoding rejects unknown fields, duplicate/missing fields and trailing documents; validation constrains architectures, syscalls, actions and argument predicates; Linux builds compile architecture-checked classic BPF filters. CLI loading uses a bounded file read. The checked-in `examples/seccomp/block-ipv4-sockets.json` policy is loaded by a Linux subprocess test that proves AF_INET socket creation is denied while AF_UNIX remains usable and the mandatory ptrace deny remains in force. Deterministic tests cover masked argument compilation; Go 1.27 CI now fuzzes both policy decoding and BPF filter compilation. | Add native Linux/arm64 kernel enforcement CI alongside current Linux/amd64 coverage, plus broader architecture-specific syscall availability cases, before marking the item fully accepted. |
| BX-0944 | AppArmor and SELinux profile lifecycle | Partially implemented on `latest/development`: the Linux host doctor reports the LSM registry, AppArmor enablement, and SELinux enforcing/permissive state; strict validators reject malformed profile names and execution contexts; versioned run configuration and CLI flags carry explicit policy selections; dry-run output displays them; and the namespace init thread schedules AppArmor `exec PROFILE` and SELinux execution-context attributes before forking the workload. The child inherits pending exec attributes and the kernel authorizes or rejects the transition at `execve`; failures are startup errors, never silently ignored. AppArmor uses its LSM-specific proc attribute when available; a legacy shared-attribute fallback is allowed only when SELinux is not also requested. Docker Engine API `HostConfig.SecurityOpt` and Compose `security_opt` now map a shared strict subset for `apparmor=PROFILE` and `no-new-privileges=true|false`; duplicate, unconfined, seccomp, SELinux shorthand and unknown values are rejected. | Implement safe policy generation and loading/refresh with trusted paths and bounded parser invocation; managed profile ownership and cleanup; SELinux type/MCS allocation and release; host-backed AppArmor and SELinux integration tests on enforcing hosts, including rootless and no-new-privileges combinations. Add full daemon/API lifecycle and process-restart tests before declaring this capability complete. |
| BX-0945 | Capability bounding-set, ambient-capability and privilege-transition auditing | Partially implemented on `latest/development`: the Linux host doctor parses all five `/proc/self/status` capability masks and reports set counts plus ambient exposure. Explicit capability drops clear the ambient set, drop the requested bounding-set bits while `CAP_SETPCAP` is available, update effective/permitted/inheritable sets, and verify the kernel's resulting masks. When `CAP_SETUID` is temporarily retained to switch to a non-root container user, Boxr applies a second process-set drop immediately after the UID transition and verifies that the temporary bit no longer survives. | Add kernel-backed subprocess integration tests for rootful and rootless UID/GID transitions, inherited ambient capability propagation and bounding-set behaviour across older/newer kernels and Linux architectures. Extend auditing to the complete pre/post privilege transition record without exposing host-sensitive values; only mark complete when the adversarial integration matrix passes. |
| BX-0946 | Secret injection through sealed memfd or inherited descriptors without environment or argv exposure | Partially implemented on `latest/development`: native Linux `boxr run --secret NAME=ABSOLUTE_PATH` and the constrained Compose importer accept private file-backed secrets. The Compose subset resolves top-level `file:` sources relative to the Compose file and maps service short-form/long-form references to names; long form permits only a same-name target and mode `0400`, while custom UID/GID, weaker modes, external stores, alternate targets, environment secrets and configs are rejected. Compose `Service.SecretSources` is runtime-only (`json:"-"`); manifests, serialized deployment data, plans and state expose names/counts only. The attached deploy supervisor re-supplies paths to each service run process, and the runtime revalidates the source then snapshots bounded contents into fully sealed memfds. A `deploy up --dry-run` test verifies source-file permissions before startup while exposing neither source paths nor secret contents. Parent/helper transport uses inherited descriptors (fd 5 onward) and a separate bounded runtime-options pipe (fd 4); helper argv/environment contain no secret values and configured workload environment overrides are applied only to the workload. The namespace helper verifies seals/bounds, writes files to a private tmpfs at `/run/secrets`, assigns configured workload UID/GID ownership with mode `0400`, then remounts read-only/non-executable. | Add kernel-backed end-to-end namespace tests covering read-only tmpfs enforcement, rootless/userns ownership mappings and teardown; implement Docker Engine API `HostConfig.Secrets` or a correctly scoped Swarm secret API with explicit request/source semantics; exercise detached supervisor restart and failure cleanup; audit core-dump/swap exposure under hardened hosts. Do not treat memfd sealing as guaranteed secure erasure or a hardware-backed vault. |

Recent verification for this tranche includes Go 1.26 and 1.27 formatting, vet, race/coverage suites, the dedicated Landlock confinement integration test, bounded rootfs/Docker archive and subordinate-ID fuzzing, five cross-platform CLI builds, and a successful Go vulnerability scan. The Landlock integration test verifies denied writes outside the allowlist, successful writes inside an approved writable mount, and denied reads outside the container root.

## Definition of done

A roadmap feature is delivered only when all applicable checks below pass:

- **Implementation:** real code path exists; failures are handled; no placeholder command, mock-only backend or inert UI action remains.
- **Security:** threat model and trust boundaries are documented; untrusted inputs are validated; path, symlink, privilege, secret and resource-exhaustion cases are tested.
- **Compatibility:** relevant OCI, Docker CLI/Engine API, Compose, CNI, CSI or CRI contract tests pass; intentional differences are documented.
- **Quality:** unit, integration, race, fuzz/property and end-to-end tests cover normal, failure and adversarial behavior.
- **Operations:** metrics, structured events, diagnostics, upgrade behavior, recovery and rollback paths are defined.
- **Documentation:** user and operator documentation includes prerequisites, examples, limitations and migration guidance.
- **CI and security:** formatting, vet, static analysis, CodeQL, dependency/vulnerability scanning, builds and required tests are green.

## Immediate implementation order

Work begins with the P0 security foundation and verified CodeQL remediation, then continues through the highest-risk compatibility and lifecycle gaps. Dependency updates must keep the Go version matrix aligned with the module's declared minimum. The default branch is not changed by this roadmap; implementation is performed on the existing `latest/development` branch.

