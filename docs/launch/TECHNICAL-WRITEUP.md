# A container is a Linux process with a different view of the world

> Working technical draft for the Boxr project. Verify all code references and reproduce the commands before publication. This is AI-assisted draft material: do not submit it verbatim to Hacker News or r/programming, whose current rules prohibit generated/AI-written or AI-edited content. Write the final version in your own words and from your own experience.

## The useful mental model

A container is not a small virtual machine. It is a process running on the host kernel with selected parts of its view of the system changed. Linux provides the mechanisms that make this possible: namespaces change what a process can see, cgroups account for and limit resources, and filesystem operations give it a different root and mount table.

I built Boxr to make those mechanics concrete in Go. It is a learning project, not a production runtime. The interesting part is not a command that looks like Docker; it is the order in which the host prepares an isolated process and then lets it execute.

## Start with the process, not the image

The easiest place to begin reading the code is the CLI entry point in cmd/boxr/main.go. It parses the command and routes boxr run into the container launch path. A dry run is useful because it validates options and prints a plan without starting a workload or writing a container record:

~~~bash
go run ./cmd/boxr run --dry-run --name demo -- /bin/echo hello
~~~

This first step separates configuration from kernel work. Invalid options should be rejected before Boxr creates host resources.

## Namespaces change the process's view

The next step is process isolation. Linux namespaces let a process see a different view of selected resources. Boxr uses PID, UTS, mount and IPC namespaces in its normal isolation path, with network and user namespaces selected through runtime options.

A PID namespace gives the workload its own process-ID view. A UTS namespace allows a private hostname. A mount namespace gives the process a separate mount table, and an IPC namespace isolates System V IPC and POSIX message queues. A network namespace creates a separate network stack; the loopback-only --network none mode is distinct from Boxr's explicit managed bridge-network features.

The key point is that namespaces do not create a new kernel. The process still uses the host kernel, and every namespace option has host-kernel and privilege requirements.

## cgroups v2 apply resource controls

Namespaces answer "what can this process see?" They do not answer "how much can it consume?" That is the role of cgroups.

Boxr's host-side launcher creates a child cgroup and applies supported cgroup v2 controls, including memory, CPU, I/O weight and process-count limits. The helper waits at a startup barrier. The parent configures the cgroup and only then releases the helper to continue.

That ordering is important. Starting the workload first and applying resource limits afterward would leave a window in which the process could run outside the requested limits.

The implementation and its controller checks live in internal/container/cgroup.go. The exact controls available depend on the host's cgroup v2 mount, enabled controllers and delegation settings.

## Filesystem setup gives the process a root

Process and resource isolation still leave the filesystem to prepare. Boxr makes mount propagation private before applying container mounts so that mount changes are not unintentionally propagated back to the host.

When a root filesystem is supplied, Boxr prepares the requested mount layout, can use OverlayFS for a writable layer, mounts requested filesystems and changes the process root. The safe rootfs archive code stages extraction and rejects unsafe paths, escaping symlinks, duplicate entries, special files and configured archive-limit violations.

This is a good place to study the difference between "a directory that contains Linux files" and a filesystem tree that is safe to extract and mount. Rootfs handling is security-sensitive even in a learning project.

## The helper is part of the lifecycle

A container process needs supervision. The helper coordinates setup, starts the workload, forwards signals, waits for it and reaps children. The host side updates local state and lifecycle events and cleans up the cgroup.

This explains why the startup sequence has multiple steps rather than one call that simply launches a command. Correct setup order and reliable cleanup matter as much as the namespace flags.

## What Boxr does not claim

Boxr is not an OCI Runtime Specification implementation, not a drop-in Docker or Podman replacement, and not a production security boundary. It supports selected image and registry workflows and a documented subset of Docker-compatible APIs, but those features do not imply full OCI or Docker compatibility.

Container execution is Linux-only. Some operations require elevated privileges or cgroup delegation. Network, storage, mount and Engine API support are intentionally bounded. Do not run untrusted workloads with Boxr.

These limits are part of the learning objective: they make it possible to ask exactly which kernel primitive provides a property, what it does not provide, and which assumptions still belong to the host.

## A path through the source

For a focused code-reading session:

1. Read cmd/boxr/main.go to find the CLI dispatch and run entry point.
2. Follow internal/container/run.go to understand the parent/helper launch sequence.
3. Read internal/container/cgroup.go to see when resource controls are attached.
4. Read internal/container/mounts.go and internal/rootfs/archive.go for filesystem setup and safe extraction.
5. Use docs/how-it-works.md as the longer reference for the implemented lifecycle and limitations.

The image store, deployment workflows, Engine API, named volumes and managed networking are separate deep dives. They are not prerequisites for understanding the central idea: containers are ordinary Linux processes whose view of the system and resource budget have been deliberately changed.
