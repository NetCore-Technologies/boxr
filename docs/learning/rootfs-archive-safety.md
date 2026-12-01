# Learning lab: rootfs archive safety

This lab demonstrates how Boxr packages and extracts root filesystem trees, and why archive extraction must treat every path and link as untrusted input.

## Requirements

- Go 1.26 or newer, or an existing Boxr binary.
- A POSIX-like shell with `mkdir`, `printf` and `ln`.
- No root privileges are required for this archive-only exercise.

## 1. Create a tiny root filesystem tree

~~~bash
go build -o /tmp/boxr ./cmd/boxr

mkdir -p lab-rootfs/etc lab-rootfs/usr/bin
printf 'NAME=Boxr-Lab\n' > lab-rootfs/etc/os-release
printf '#!/bin/sh\necho hello from the rootfs\n' > lab-rootfs/usr/bin/hello
chmod 0755 lab-rootfs/usr/bin/hello

# Container-absolute links are valid inside a root filesystem.
ln -s /usr/bin lab-rootfs/bin
~~~

Inspect and verify the tree:

~~~bash
/tmp/boxr rootfs inspect lab-rootfs
/tmp/boxr rootfs verify lab-rootfs
/tmp/boxr rootfs digest lab-rootfs
~~~

## 2. Pack and extract it

~~~bash
/tmp/boxr rootfs pack lab-rootfs lab-rootfs.tar.gz
/tmp/boxr rootfs unpack lab-rootfs.tar.gz unpacked-rootfs
/tmp/boxr rootfs verify unpacked-rootfs
/tmp/boxr rootfs diff lab-rootfs unpacked-rootfs
~~~

The destination must not already exist. Extraction is staged beside the destination and only renamed into place after the archive has been completely validated and extracted.

The absolute `/usr/bin` symlink is rewritten as a safe relative link in the archive tree. This preserves the container's intended path semantics without creating a host-absolute link during extraction.

## 3. Why archive paths are dangerous

A tar archive can describe more than file contents. Each entry also supplies a path, type, mode and sometimes a link target. An extractor that joins an untrusted name directly to a destination path can overwrite files outside the destination (path traversal, often called Zip Slip even when the archive is tar).

Boxr validates and constrains these inputs before writing:

- **Traversal and absolute paths:** archive names must be local relative paths. Empty, absolute, parent-traversal and invalid components are rejected.
- **Symlinks:** link targets are checked to remain within the rootfs. Container-absolute links are converted to relative links representing the same in-container target.
- **Hard links:** the target must be an existing regular file inside the extraction root. A symlink or absent target is rejected.
- **Duplicate and conflicting paths:** duplicate archive entries are rejected instead of being allowed to overwrite earlier entries.
- **Special files:** device nodes, sockets, FIFOs and other unsupported special file types are rejected.
- **Resource exhaustion:** entry count and uncompressed byte limits bound the amount of work an archive can request.
- **Filesystem confinement:** extraction uses a rooted filesystem handle and checks that parent components are real directories, not symlinks. Files are created exclusively rather than following an existing destination entry.
- **Failure cleanup:** incomplete staging directories are removed; an existing destination is never intentionally overwritten by a partial extraction.

File ownership and setuid/setgid metadata are not preserved as a promise of this archive format. Permissions are reduced to safe ordinary mode bits. Review rootfs content before running it with elevated privileges.

## 4. Reproduce the safety tests

The rootfs package has deterministic tests for traversal, symlinks, duplicate entries, unsupported types and round-trip behavior:

~~~bash
go test ./internal/rootfs
~~~

Docker archive and image-layer extraction have a separate test suite:

~~~bash
go test ./internal/image
~~~

The image-layer tests also verify that an existing symlink parent cannot redirect an extracted file outside the selected root filesystem.

These checks validate archive structure and path handling. They are **not** malware scanning, package vulnerability scanning or proof that an image is safe to execute.

## 5. Explore the implementation

- [Rootfs archive extraction and packing](../../internal/rootfs/archive.go)
- [Rootfs archive tests](../../internal/rootfs/archive_test.go)
- [Docker archive and layer extraction](../../internal/image/docker_archive.go)
- [Docker archive tests](../../internal/image/docker_archive_test.go)
- [Security policy](../../SECURITY.md)

## Cleanup

~~~bash
rm -rf lab-rootfs unpacked-rootfs lab-rootfs.tar.gz
rm -f /tmp/boxr
~~~
