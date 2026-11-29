# Runtime secret files

Boxr supports file-based secrets for Linux workloads that use a root filesystem. The native CLI accepts repeatable `--secret NAME=ABSOLUTE_PATH`; the constrained Compose importer accepts top-level `secrets` definitions with `file:` sources and service-level references. A secret is supplied by the operator at run time and made available inside the workload at `/run/secrets/NAME`.

## CLI

Create a private source file on the host and restrict its permissions:

```sh
install -m 0600 /dev/null /secure/db-password
# Write the secret using your approved secret-management workflow.
```

Run the workload with a file-backed secret:

```sh
boxr run \
  --rootfs /srv/boxr/rootfs/my-service \
  --user service \
  --secret db-password=/secure/db-password \
  -- /usr/local/bin/service
```

The workload reads /run/secrets/db-password. Secret values are not added to the workload environment. The name may contain letters, digits, dots, underscores and hyphens, and must start with a letter or digit.

Repeat --secret NAME=ABSOLUTE_PATH for additional files. The current limits are 32 secret files, 1 MiB per file, and 4 MiB total. Source files must be regular, non-symlink files with no group or other permission bits; use mode 0600 or stricter. Boxr validates those conditions before creating the container state record and snapshots the file again immediately before execution.

## Compose service declarations

A Compose file may declare private host files at the top level and reference them from a service:

```yaml
services:
  api:
    image: example/api:1.0
    network_mode: none
    secrets:
      - db-password
secrets:
  db-password:
    file: ./secrets/db-password
```

The file path is relative to the Compose file, not the process working directory. Boxr checks the source on deployment preflight and rechecks it immediately before each service run. The serialized deployment manifest and plan contain only secret names and counts, never source paths or values. See [deployment manifests](deployments.md#file-backed-compose-secrets) for the full supported mapping and limitations.

## Runtime handling

The parent process opens each source without following symlinks, verifies that the opened file is the same regular file that was inspected, and copies its bounded contents into a Linux memfd. Boxr applies the kernel's write, shrink, grow and seal seals before passing the descriptor to the namespace helper through an inherited file descriptor. Secret bytes are not placed in the helper's command-line arguments or environment. Runtime Options JSON is sent over a separate size-limited anonymous pipe inherited as file descriptor 4; sealed secret memfds start at descriptor 5. Configured workload `--env` values remain in the private Options pipe and are applied only by the PID-1 helper when it constructs the workload's environment. They are not copied into the helper's own process environment or command line.

The helper verifies the seals, reads the bounded contents, and writes them into a private tmpfs mounted at /run/secrets. Each file is owned by the configured container user (root when no --user is supplied) and has mode 0400. The directory is mode 0711, so a process can traverse to a known filename but cannot list the directory. After the files are written, Boxr remounts the secret tmpfs read-only and non-executable before starting the workload. The helper does not pass the secret descriptors to the workload process.

Host source paths and secret values are not stored in Options, container records, the run configuration, inspect output or dry-run output. A dry-run reports only the number and names of configured secrets. Secret names may be stored in a versioned run configuration; host file paths and values are supplied at execution time.

## Lifecycle and limitations

- Secret injection requires --rootfs or an image that Boxr unpacks to a rootfs.
- boxr create does not retain open descriptors or secret source paths. It rejects descriptor-backed secrets; supply them when starting with boxr run.
- Re-supply the source files on each restart. Boxr does not persist their paths or values for automatic restart.
- The files are readable only by the configured workload UID/GID and root within the container. Select the workload user deliberately.
- Secret values pass through process memory and tmpfs. The implementation zeroes the temporary Go byte slices after use, but garbage-collected memory, kernel shmem, swap and crash dumps are not a hardware-backed secret vault or a guaranteed secure-erasure boundary. Protect host swap, crash dumps and source files according to your operating environment.
- The native CLI/run path and constrained Compose `file:` secret sources are supported. Compose paths are resolved from the Compose file directory and re-supplied at service startup. Short-form secret names and long-form `source`, same-name `target`, and mode `0400` are accepted; custom `uid`/`gid`, alternate targets, weaker modes and external secret stores are rejected.
- Docker Engine API supports a Boxr-specific `HostConfig.Secrets` extension using `{Name, Source}` file references. It snapshots files into sealed memfds at create, stores names only, and retains descriptors in the running daemon for start/restart. After daemon restart, a secret-enabled created/stopped container must be recreated with its source declarations; the API fails closed with HTTP 409. This is not Docker Swarm secret compatibility.
- Compose configs, environment-backed secrets, external secret providers and custom target ownership remain unsupported; unsupported fields are not silently translated.
- Boxr remains an early-stage runtime, not a hardened multi-tenant security boundary. Do not use it as the sole control for hostile workloads.

For unattended deployments, provision the source file from a dedicated secret manager with restrictive ownership and permissions, and ensure the host-side file is removed or rotated by your secret-management workflow.

See [Engine API secret extension](engine-api.md#boxr-file-backed-secret-extension) for the create/start/restart contract and daemon-restart behavior.
