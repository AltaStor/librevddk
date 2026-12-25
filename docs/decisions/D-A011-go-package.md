# D-A011 — The Go package: LibreVDDK for Go programs without cgo

- Date: 2026-12-09
- Contract: §11.3, §86, §107, §108
- Status: accepted (2026-12-09, contract 26.12.09; proposed 2026-12-09).
- Origin: the second proposal of OpenVDDK issue 5, Go packages that a Go program imports directly, which D-A009 left
  to a decision of its own.

## Context

The library is written in Go. Only `cabi/` is C and cgo: it turns the C interface into calls of the Go packages
under `internal/`, and the build makes a shared library of it with a Go runtime inside. A Go program uses that
library through cgo today, as it uses VMware's:

- it needs a C toolchain and the library at build time, and the library at run time;
- the process runs two Go runtimes, which share SIGURG (D-A009);
- message callbacks receive a `va_list`, so they are written in C;
- the buffers of `ReadAsync` and `WriteAsync` must be C memory, because cgo forbids C to keep a Go pointer.

Every package under `internal/` builds with cgo off, for Linux and for Windows. A Go program could take
the library's code as a module and build it into itself, with one runtime and no C at all. Go's rules let only
the module itself import `internal/` packages, so this needs a package of the module that is not internal.

The contract allows it: project-specific interfaces live outside the compatibility ABI (§107), and a native Go
interface is an option beside the C library, never a replacement for it (§108).

## Decision

1. **The package.** The package `librevddk` in the directory `go/` of the module is LibreVDDK's Go interface.
   A directory of its own keeps the interface's files apart from the rest of the repository. `go` cannot be the name
   of a package, so a program names the package in its import: `import librevddk
   "github.com/AltaStor/librevddk/go"`. The package calls the same internal packages as `cabi/`, with the checks
   that `cabi/` makes before it calls them. It reads and writes through the core's `ReadBytes` and `WriteBytes`,
   which take Go slices through the checks and the transport code of `Read` and `Write`, so the package has no
   `unsafe` code. It builds and passes its tests with cgo off on Linux and Windows. The C library, its ABI and its
   kits are unchanged.
2. **The C interface's rules.** Each call of the package keeps the rules of the C call it corresponds to: the same
   checks of the library, the same answers, the same configuration file and environment variables, and the same log
   messages, named after the VixDiskLib call that does the same work. A failure is an `*Error` that carries the code
   a C program gets for it (`Code`), and `errors.Is(err, librevddk.ErrFileReadOnly)` tells it by its code. Arguments
   that only Go has (a negative offset, an unknown transport name, a VM given as a `vmxSpec`) are refused with
   `ErrInvalidArg`.
3. **The calls.** `Init` and `Exit` for the process, `Connect` and `Conn.Close`, `Conn.Open` and `Disk.Close`,
   `Disk.ReadAt`, `Disk.WriteAt` and `Disk.Flush`, `Disk.Info` and `Disk.Transport`, `Disk.Allocated`,
   `Disk.MetadataKeys` and `Disk.Metadata`, `PrepareForAccess`, `EndAccess` and `Cleanup`, and `Transports`.
4. **Go's shapes.** `ReadAt` and `WriteAt` take byte offsets and make the disk an `io.ReaderAt` and
   an `io.WriterAt`. A read that reaches past the end returns the part inside the disk and `io.EOF`. A read of
   an offset or a length that is not a whole number of sectors goes through a buffer of whole sectors. A write takes
   whole sectors only, since a partial sector would need a read and a write that other writers could come between.
   `Allocated` takes and returns bytes.
5. **No asynchronous calls.** Reads and writes return when they are done; a Go program runs them from several
   goroutines, and the library already runs a disk's reads, and sends its writes, in parallel. `ReadAsync`,
   `WriteAsync` and `Wait` are not offered, and with them the rule that a handle's writes stay in one I/O mode.
6. **Writes.** Writes stay off unless a switch outside the program turns them on, as for a C program (D-A001);
   the package has no option for them. The zero values read: a connection may open disks for writing only with
   `ConnectParams.Writable`, and a disk is opened for writing only with `OpenWrite`.
7. **One library in the process.** The library's state belongs to the process, as in the C library, so `Init`
   and `Exit` are functions of the package, not methods of a value. A program that also loads the C library has
   two libraries that know nothing of each other.
8. **Left out.** The legacy `Init`, the parameter blocks and the `Free…` calls (Go memory needs none), local
   (hosted) disks, session-ID credentials, and every call that the C library only answers with
   `VIX_E_NOT_SUPPORTED` or refuses (`Create`, `Clone`, `WriteMetadata`, `Shrink` and the others).
   *Amended by D-A015 (2026-12-25): the package has `Disk.WriteMetadata`. `Shrink` and `Defragment`, which change nothing
   on a datastore's disk, stay left out.*
9. **Version.** The package is at version 0: its interface may change from one release to the next. A release
   `YY.MM.DD` has the Go tag `v0.YY.MDD` on its commit besides its tag `vYY.MM.DD`, the month and day as one number,
   because no number in a Go version may start with a zero: `v0.26.1209` for 26.12.09, `v0.27.105` for 27.01.05.
   The tag `vYY.MM.DD` cannot serve: Go takes its first number for a major version, which would then have to end
   the module path (`…/librevddk/v26`, a new path every year), and refuses a number such as `08`. A program built with
   `go build` has no version stamped by the Makefile; the library then names the module version it was built with in
   its first log line and in its client identification: `26.12.09` for `v0.26.1209`, `dev` and the commit for
   a pseudo-version.

## Observed

On vSphere 8.0.3 (vCenter 8.0.3, an ESXi host at NFC version 11), with the package of this change built into
a program with cgo off (a static executable of 21 MB, `go build` with a `replace` of the module):

- over NBDSSL, 1 GiB of vm1's disk read by four goroutines with the SHA-256 that LibreVDDK 26.12.03 and 26.12.08
  read through the C library, at 257 MiB/s; an unaligned read gave the bytes of the aligned one, and a read across
  the end of the disk returned the part inside it and `io.EOF`;
- `Allocated` answered from the host's map over NFC, 87 extents, as `QueryAllocatedBlocks` did for D-A010;
  the metadata keys and values were those of the disk's descriptor;
- an open for writing without a switch failed with 6 and the message that names the switches; with
  `OPENVIX_NBD_WRITE=1`, 1 MiB written in one call, then in eight calls from eight goroutines, read back equal each
  time, and the original data written back read back equal too; a write past the end failed with 16007;
- over HotAdd, on a worker VM of the same vCenter, the same program read the same 1 GiB with the same SHA-256 (the
  disk attached at `scsi0:1` and detached at `Close`), and with `OPENVIX_HOTADD_WRITE=1` passed the same write test.

Every message reached the program's `Log` function, starting with `initialized for a Go program (package
librevddk)`, and the lines of `Open`, the reads, `Close` and `Disconnect` were those a C program gets.

## Consequences

- §11.3 holds the rules. `make go-package`, part of `make check`, tests the package with cgo off and vets it for
  Windows; `make race` and `make fmt-check` cover it.
- The developer guide offers Go programs the package first, and cgo where a program needs the C library itself.
- Each release gets its Go tag; the kits stay as they are, since a Go program takes the package as a module.
- The interface of the package is LibreVDDK's own and may change while it is at version 0. Moving it to version 1
  is a decision of its own.
