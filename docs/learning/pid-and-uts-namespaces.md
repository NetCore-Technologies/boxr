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

Run a bounded command inside Boxr. The final \`sleep\` keeps the workload alive briefly so you can inspect it from a second host terminal:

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
  sleep 30
'
~~~

Compare the output with the host values from step 1. The container command should see the requested hostname and different PID/UTS namespace handles.

**Illustrative output** (the namespace inode and host PID vary by machine):

~~~text
Workload hostname: boxr-lab
Workload shell PID: 2
Workload PID namespace: pid:[402653xxxx]
Workload UTS namespace: uts:[402653xxxx]
NSpid: <host-workload-pid> 2
~~~

Boxr creates a private PID namespace with a small helper acting as namespace PID 1. The workload shell is a child of that helper, so do not expect the shell's \`$$\` to be \`1\`. The \`NSpid\` field shows the host-to-container PID mapping.

While the workload is sleeping, open a second terminal on the host and inspect the helper and its child:

~~~bash
sudo ps -eo pid,ppid,args | grep '[b]oxr __boxr-init'
~~~

Use the first column of the matching helper row as \`HELPER_PID\`, then list the workload process:

~~~bash
sudo ps -o pid,ppid,args --ppid HELPER_PID
~~~

Use the first column of the shell row as \`WORKLOAD_HOST_PID\` and compare the host's view:

~~~bash
sudo readlink /proc/WORKLOAD_HOST_PID/ns/pid
sudo readlink /proc/WORKLOAD_HOST_PID/ns/uts
sudo grep '^NSpid:' /proc/WORKLOAD_HOST_PID/status
~~~

The host sees the workload under its host PID, while \`NSpid\` also reports the PID inside the new namespace. The namespace handle for the workload should differ from the host handles recorded in step 1.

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
