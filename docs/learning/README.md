# Boxr learning labs

These short, hands-on exercises connect the code to the Linux kernel features Boxr uses.

| Lab | What you will learn | Requirements |
|---|---|---|
| [PID and UTS namespaces](pid-and-uts-namespaces.md) | Observe separate process-ID and hostname views | Linux; namespace permissions |
| [cgroup v2 delegation](cgroup-v2-delegation.md) | Inspect controller availability and apply bounded resource limits | Linux; delegated cgroup v2 controllers |
| [Rootfs archive safety](rootfs-archive-safety.md) | Package and extract rootfs trees while preventing traversal and link escapes | Go 1.26+; no root needed |

Start with [How Boxr Works](../how-it-works.md) for the overall launch sequence.

Boxr is a learning project, not an OCI Runtime Specification implementation, a drop-in Docker replacement or a production security boundary. Do not use it to run untrusted workloads.
