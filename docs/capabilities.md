# Capability and guarantee matrix

[Documentation index](README.md) · [Repository entry](../README.md)

Capabilities report operations that an adapter can provide without hiding
unsafe emulation. `S` means supported, `C` means conditional on a negotiated
server feature, and `-` means a typed unsupported-capability error.

| Capability | Memory | Local | S3 | R2 | SFTP | FTP |
|---|---:|---:|---:|---:|---:|---:|
| Read | S | S | S | S | S | S |
| Write | S | S | S | S | S | S |
| Streaming writer | S | S | S | S | S | S |
| Delete | S | S | S | S | S | S |
| List/stat | S | S | S | S | S | S |
| Range read | S | S | S | S | S | - |
| Copy | S | S | S | S | S | - |
| Move | S | S | - | - | C | - |
| User metadata | S | - | S | S | - | - |
| Checksum | S | S | - | - | S | - |
| Temporary URL | - | - | S | S | - | - |
| Temporary upload URL | - | - | S | S | - | - |
| Visibility | S | - | - | - | - | - |
| Multipart upload | - | - | S | S | - | - |

## Semantics

| Property | Memory | Local | S3/R2 | SFTP | FTP |
|---|---|---|---|---|---|
| Write publication | Atomic under adapter lock | Temporary file plus rename/create-only link | Object PUT/multipart completion | Temporary file plus rename | Temporary upload plus rename after a preliminary absence check |
| Rename | Locked map update; equal-path overwrite is a no-op | OS rename; native exclusive rename without overwrite where available | No rename primitive | Only advertised with `posix-rename@openssh.com` | Not advertised |
| Consistency | Immediate | Host filesystem | Service contract | Server filesystem | Server filesystem |
| Retry policy | None needed | None | AWS SDK read-safe policy | One reconnect for opening read-safe operations | One reconnect for read-safe operations only |
| Returned listing cap | Caller limit; zero includes all | Caller limit; zero includes all | Adapter maximum, default 10,000 | Adapter maximum, default 10,000 | Adapter maximum, default 10,000 |
| Metadata bound | Caller-owned | Not supported | 128 entries / 64 KiB default | Not supported | Not supported |

Local Move remains advertised because overwrite-enabled rename is supported.
No-overwrite is option-specific: Linux, macOS and Windows use native exclusive
rename; other targets return a typed `ErrUnsupportedCapability`. Unavailable
kernel/filesystem primitives fail without moving either entry, returning that
classification where identifiable or the native error. Files and directories
retain native rename behavior; admitted symlink entries are renamed, not copied
or dereferenced. No check-then-rename or link/unlink fallback is used.

`OpenWriter` sends chunks through a bounded pipe to the adapter's normal
publication path. `Close` waits for the final sync/upload/rename and returns
that error; dropping a writer without closing it does not publish a successful
object. Cancellation unblocks the adapter-owned pipe; it cannot force borrowed
callbacks or backend calls to finish. Always close an abandoned writer to join
publication and cleanup.

An adapter may implement a method so a common conformance type can call it
while still omitting that capability. Such calls always return
`ErrUnsupportedCapability`; method presence is not a capability claim.

S3 and R2 share an S3-compatible transport but use distinct profiles. R2 uses
region `auto`, validates the account endpoint, does not expose ACL visibility,
and keeps its documented multipart constraints explicit.

FTP capabilities apply only to explicitly opted-in plaintext transport.
Explicit and implicit TLS configurations fail before dialing because the
pinned client cannot currently prove protected data-transfer behavior.

Choose the next guide in the [documentation index](README.md)
or return to the [repository entry](../README.md) for installation and ownership.
