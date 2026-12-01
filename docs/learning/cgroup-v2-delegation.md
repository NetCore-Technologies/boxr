# Learning lab: cgroup v2 delegation

This guide explains how Boxr applies CPU, memory and process-count limits through the unified cgroup v2 hierarchy. It focuses on read-only inspection and a short, bounded workload.

## Requirements

- A Linux host using the unified cgroup v2 hierarchy.
- Go 1.26 or newer, or an existing Boxr binary.
- Permission to create a child cgroup and write the requested controller files. Root or a properly delegated subtree is usually required.
- The `cpu`, `memory` and `pids` controllers for the example below.

A cgroup v2 mount alone does not mean that every controller is available or delegated to the current process.

## 1. Inspect the host without changing it

Build Boxr and run its read-only diagnostics:

~~~bash
go build -o /tmp/boxr ./cmd/boxr
/tmp/boxr doctor
/tmp/boxr doctor --json
~~~

Inspect the unified hierarchy:

~~~bash
stat -fc %T /sys/fs/cgroup
cat /proc/self/cgroup
cat /sys/fs/cgroup/cgroup.controllers
cat /sys/fs/cgroup/cgroup.subtree_control
~~~

On a unified cgroup v2 host, the filesystem type is normally reported as `cgroup2fs`. The exact controller list depends on the kernel and host service manager.

Boxr's read-only doctor checks four controller families used by its limits and stats paths: `cpu`, `memory`, `io` and `pids`. It reports both controller availability and whether each is enabled for child cgroups at the selected root. A clean cgroup v2 mount with only some controllers delegated is not a fully ready resource-control environment.

- `cgroup.controllers` lists controllers available to be enabled for child cgroups at that location.
- `cgroup.subtree_control` lists controllers currently enabled for child cgroups.
- `/proc/self/cgroup` shows the calling process's cgroup membership.

Controllers must be delegated along the hierarchy. A controller visible at the mount root may still be unavailable in a deeper subtree.

## 2. Run a bounded example

Start a short-lived detached process with explicit limits:

~~~bash
sudo /tmp/boxr run --detach --name cgroup-lab \
  --memory 256m --cpus 0.5 --pids-limit 64 \
  -- /bin/sleep 120
~~~

Inspect its live resource counters:

~~~bash
sudo /tmp/boxr stats cgroup-lab
sudo /tmp/boxr inspect cgroup-lab
~~~

Stop and remove the example:

~~~bash
sudo /tmp/boxr stop --time 5s cgroup-lab
sudo /tmp/boxr rm cgroup-lab
~~~

The host-side launcher creates the cgroup and attaches the namespace helper before releasing the startup barrier. The requested workload therefore does not start before its configured cgroup limits have been applied.

In this example:

- `--memory 256m` sets the hard memory maximum through `memory.max`.
- `--cpus 0.5` sets a CPU quota through `cpu.max`.
- `--pids-limit 64` caps the number of tasks through `pids.max`.

Other supported controls include memory high/low/minimum and swap limits, CPU and I/O weights, and group OOM handling. See the [run options](../how-it-works.md) and CLI help for the exact flags.

## 3. Understand delegated subtrees

Boxr normally uses `/sys/fs/cgroup`. For an unprivileged service or user, the host administrator can delegate a dedicated cgroup v2 subtree and set `BOXR_CGROUP_ROOT` to that existing directory.

~~~bash
export BOXR_CGROUP_ROOT=/absolute/path/to/the/delegated/subtree
sudo --preserve-env=BOXR_CGROUP_ROOT /tmp/boxr doctor
~~~

The path must already exist, be a canonical absolute path on a cgroup v2 filesystem, and be delegated to the caller. When Boxr is given an explicit delegated root, it checks the controller files and enables requested controllers only at that delegation boundary. It expects the delegated root to be empty before enabling child controllers.

Do not substitute an arbitrary directory, point this variable at a non-delegated parent, or move unrelated processes to make a test pass. Ask the host administrator to provision and delegate a dedicated subtree.

## 4. Common failures

| Symptom | What it means | Safe next step |
|---|---|---|
| `cgroup v2 is not available` | The unified hierarchy is not mounted at the selected root. | Inspect `stat -fc %T /sys/fs/cgroup` and the host's cgroup configuration. |
| Controller is not available | The kernel or host configuration does not expose that controller at the selected location. | Inspect `cgroup.controllers`; do not assume a controller can be enabled. |
| Controller is not delegated | An ancestor has not enabled the controller for this subtree. | Ask the administrator to delegate the required controller at each parent level. |
| Permission denied writing controller files | The process does not have permission in the selected delegated subtree. | Check the ownership and delegation assigned by the host service manager. |
| Delegated root must be empty | Boxr needs an empty delegated boundary before enabling child controllers. | Use a dedicated empty subtree; do not move unrelated host processes. |
| A requested controller is unavailable | Boxr cannot enforce the requested limit. | Remove the unsupported limit only when the workload's owner accepts that change; otherwise do not launch it. |

Boxr fails closed when an explicitly requested resource controller cannot be configured. It does not silently claim that a requested hard limit is active.

## 5. Explore the implementation

- [cgroup v2 setup and rollback](../../internal/container/cgroup.go)
- [cgroup v2 host diagnostics](../../internal/container/doctor_linux.go)
- [Process startup barrier](../../internal/container/run.go)
- [Runtime walkthrough](../how-it-works.md)

## Cleanup

The example uses a detached supervisor. Always stop and remove the workload before ending the lab. If startup failed, inspect `sudo /tmp/boxr ps --all` and the diagnostic message before attempting any manual host cgroup cleanup.
