# Learning lab: PID and UTS namespaces

This lab uses Boxr to observe two Linux namespace boundaries: process IDs (PID) and the hostname (UTS). It is a guided observation exercise, not a security test.

## Requirements

- A Linux host with the kernel namespace support Boxr needs.
- Go 1.26 or newer, or an already-built Boxr binary.
- Permission to create PID, UTS, mount and IPC namespaces. Root or an appropriately delegated capability setup is usually required.
- `/bin/sh`, `hostname`, `readlink` and `grep` on the host.

Container execution is Linux-only. Windows and macOS builds are CLI-only.

## 1. Build and check the host

From the repository root:

~~~bash
go build -o /tmp/boxr ./cmd/boxr
/tmp/boxr version
/tmp/boxr doctor
~~~

`boxr doctor` performs read-only host checks. A warning is a reason to inspect the relevant host prerequisite; it is not an instruction to change kernel settings blindly.

Record the host's current view:

~~~bash
printf 'Host hostname: '
hostname
printf 'Host PID namespace: '
readlink /proc/self/ns/pid
printf 'Host UTS namespace: '
readlink /proc/self/ns/uts
~~~

The namespace handles are kernel identifiers for the current process's namespaces. Their inode values are host-specific and should not be copied into tests as fixed expected values.

## 2. Observe a private hostname and PID namespace

Run a short-lived command inside Boxr:

~~~bash
sudo /tmp/boxr run --hostname boxr-lab -- /bin/sh -c '
  printf "Workload hostname: "
  hostname
  printf "Workload shell PID: %s\n" "$$"
  printf "Workload PID namespace: "
  readlink /proc/self/ns/pid
  printf "Workload UTS namespace: "
  readlink /proc/self/ns/uts
  grep "^NSpid:" /proc/self/status
'
~~~

Compare the output with the host values from step 1. The container command should see the requested hostname and different PID/UTS namespace handles.

Boxr creates a private PID namespace with a small helper acting as namespace PID 1. The workload shell is a child of that helper, so do not expect the shell's `$$` to be `1`. The `NSpid` field shows the kernel's PID mapping for the process.

Check the host hostname again:

~~~bash
hostname
~~~

It should be unchanged. The UTS namespace changes the workload's hostname view, not the host's hostname.

## 3. What is isolated—and what is not

The current run path creates PID, UTS, mount and IPC namespaces. Network and user namespaces are conditional:

- `--network none` creates a private network namespace with loopback only.
- `--network bridge` uses Boxr's managed IPv4 bridge implementation.
- `--userns` requests a private user namespace and subordinate UID/GID mapping.

The default network mode is host networking. This lab does not enable user or network namespace isolation unless you add the relevant option.

Without `--rootfs` or `--image`, the host filesystem remains visible. A namespace is not a virtual machine and does not create a separate kernel. Do not run untrusted workloads with Boxr.

## 4. Explore the implementation

- [Namespace creation and helper startup](../../internal/container/run.go)
- [Runtime option definitions](../../internal/container/options.go)
- [Host diagnostics](../../internal/container/doctor_linux.go)
- [Full runtime walkthrough](../how-it-works.md)

## Troubleshooting

**Operation not permitted:** the host denied one of the namespace operations. Check the permissions and host policy reported by `boxr doctor`; do not assume that using `sudo` bypasses every container restriction.

**The host hostname changed:** stop and check that the command actually ran through Boxr with `--hostname`. Do not use `hostname` or `sysctl` to modify the host as part of this exercise.

**A command is missing:** this no-rootfs lab uses the host filesystem, so the selected executable must exist on the host.

## Cleanup

The command above is synchronous and exits when the shell exits. It creates no persistent container record. Remove the temporary binary when finished:

~~~bash
rm -f /tmp/boxr
~~~
