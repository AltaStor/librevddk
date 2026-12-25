# Changelog

LibreVDDK's changes since OpenVDDK 0.7.5, newest first.  
A LibreVDDK version is the date of its source in the form YY.MM.DD,  
kept in the [VERSION](VERSION) file.  
OpenVDDK's history up to 0.7.5 is in its release notes, the last being
[docs/RELEASE-NOTES-0.7.5.md](docs/RELEASE-NOTES-0.7.5.md).

## Unreleased

Only the build containers change (D-A016, proposed). The library's code is
the one of 26.12.25.

### Changes

- **The build containers also run under Docker.** `tools/container/run.sh`
  uses Podman when it is installed and Docker otherwise;
  `OPENVIX_ENGINE=podman` or `OPENVIX_ENGINE=docker` chooses one. The kits
  are the same under both.
- **A build image made later gives the same Linux library.** The EL8 image
  pins GCC, binutils, the C library headers, tar and gzip by version. Before,
  it took the newest packages on the day it was built.

### Documentation

- The contract's LibreVDDK document version is 26.12.25.1 (§82).

## v26.12.25

Programs that use NBDSSL or NBD need fewer vCenter privileges, and their
`Open` is faster (D-A013). Over these transports a write needs only Allow
disk access, and a read only Allow virtual machine download. A role made
for 26.12.24 keeps working. HotAdd and its privileges are unchanged.
`WriteMetadata`, `Shrink` and `Defragment` no longer fail with 6 on a disk
open for writing: they answer as VMware's library does (D-A015). The
exported interface (ABI), the headers, the configuration keys and every
default are unchanged. The Linux kits have new file names, which matters to
scripts that download them (D-A014). The Go version of this release is
`v0.26.1225`.

### Changes

- **Over NBDSSL and NBD the disk's ESXi host describes the disk** (D-A013).
  `Open` no longer downloads the disk's descriptors through vCenter's
  datastore file service: `GetInfo` comes from eight descriptor keys
  the host answers in the disk's NFC session, and `ReadMetadata` and
  `GetMetadataKeys` ask the host at every call, as VMware's library does.
  HotAdd is unchanged.
  - **Fewer vCenter privileges.** A write over NBDSSL or NBD needs Allow
    disk access only, as with VMware's library, and a read Allow virtual
    machine download only. Browse datastore and Low level file operations
    are no longer needed for them; HotAdd still needs both. Tested with
    users that held nothing else (NBD-A007). Keep the two in a role that
    an older LibreVDDK also uses.
  - **A complete `GetInfo` for such a user on an ESXi host.** Signed in to
    a host directly without the two Datastore privileges, versions up to
    26.12.24 open the disk with only a log line, and `GetInfo` has no UUID
    and an unknown adapter type.
  - **`Open` is faster** through vCenter: 0.09 s where 26.12.24 took 0.5 s
    for a disk without snapshots and 1.3 s for one with two. Signed in to
    an ESXi host directly the gain is 0.03 s at most (NBD-A007).
  - **The answers are the same** as 26.12.24's and as VMware VDDK 9.1's on
    every disk compared, with one exception that follows VMware's library:
    `ReadMetadata` of `longContentID` on a handle that has written answers
    the new content ID, where 26.12.24 answered the one read before the
    write.
  - vCenter logs no file download for such an `Open`.
  - Tested on vSphere 8.0.3 only. On 6.7 and 7.0 the request for the list
    of keys (`GetMetadataKeys`) has not been run.
- The open timing line of NBDSSL and NBD has the step `keys` where it had
  `descriptors`.
- **`WriteMetadata`, `Shrink` and `Defragment` answer as VMware's library**
  on a disk open for writing (D-A015), compared with VDDK 9.1 on vSphere
  8.0.3 (NBD-A008). The Windows DLL gave the Linux library's answers over
  NBDSSL and NBD.
  - **`WriteMetadata` over NBDSSL and NBD** stores the key in the disk's
    descriptor.
  - **`WriteMetadata` over HotAdd** returns 0, but the value is gone once
    the disk is closed, as with VMware's library. The log warns at every
    call. To store metadata after a HotAdd copy, open the disk again over
    NBDSSL.
  - **Keep line breaks out of metadata.** Neither library checks the text,
    and a line break in a value can leave a disk that no longer opens.
    LibreVDDK logs a warning.
  - **`Shrink` and `Defragment`** return 0 and change nothing, because they
    apply to hosted disks only. The log says so at every call.
  - On a disk opened read-only the three still return 11.
  - **The Go package has `Disk.WriteMetadata`**, with the same rules. It
    refuses a NUL byte, which C text cannot hold, with `ErrInvalidArg`.
- **The Linux kits name their platform** (D-A014), as the Windows kits do:
  `librevddk-runtime-<version>-<commit>-linux-x64.tar.gz` and
  `librevddk-devkit-<version>-<commit>-linux-x64.tar.gz`. The directory
  inside each archive has the same new name. The Windows kits keep their
  names.
  - The link to the newest Linux runtime kit is now
    `https://github.com/AltaStor/librevddk/releases/latest/download/librevddk-runtime-linux-x64.tar.gz`.
    The old one, which ends in `librevddk-runtime.tar.gz`, no longer works.
  - Earlier releases keep their files and names.

### Documentation

- NET-A004 records the NFC message for the list of a disk's descriptor
  keys and the host's answers for a snapshot chain; NBD-A007 the comparison
  with 26.12.24 and VMware VDDK 9.1, through vCenter and signed in to an
  ESXi host, and the roles with one privilege on both.
- NET-A005 records what VMware's library does in `WriteMetadata`, `Shrink`
  and `Defragment`, and NBD-A008 the comparison of both libraries.
- The runtime kit's README lists the privileges for each transport, and
  KNOWN-DIFFERENCES compares them with VMware's library.
- The contract's LibreVDDK document version is 26.12.25 (§2, §11.3, §19, §37,
  §39, §127.1, §129, §131).

## v26.12.24

A fix for programs that copy only the allocated areas of a disk (D-A012):
when the library could not ask the ESXi host which areas are in use, it
relied on changed block tracking, and with wrong tracking data such
a program could skip data without an error. An update is recommended for
everyone who uses `QueryAllocatedBlocks`, or `Disk.Allocated` of the Go
package; "Affected" below says which earlier copies to check. Where the
host cannot be asked, such a program now copies the whole disk and takes
longer; the log gives the reason. The runtime kit's README now also lists
the vCenter privileges a write needs. The exported interface (ABI), the
headers, the configuration keys and every default are unchanged. The Go
version of this release is `v0.26.1224`.

### Fixes

- **`QueryAllocatedBlocks` no longer depends on changed block tracking**
  (D-A012, OpenVDDK issue 14). When the library could not get a disk's
  allocation map from the ESXi host over NFC, it answered from vCenter's
  map, which comes from changed block tracking (CBT). Some ESXi builds
  have CBT errors that leave changed areas out (for example Broadcom
  KB 313038, ESXi 8.0 U2). For such a disk the call could report fewer
  areas than the disk holds, without an error, and a program that copies
  only the allocated areas skipped data. The call now reports the whole
  range when the host's map is not available: such a copy reads more and
  is complete.
  - **Affected:** every version up to 26.12.09, only where the host could
    not be asked over NFC (over HotAdd mostly a worker without a route to
    the host's port 902, or a role without "Allow virtual machine
    download"), CBT was on and its data was wrong.
  - **To check earlier copies,** search the logs for `the ESXi host's
    allocation map is not available over NFC`, followed by `using vCenter's
    map`. Without that line a copy is not affected.
- The log line that gives the reason now ends with `every range is reported
  as allocated`. The lines about vCenter's allocation map are gone.
- The privilege "Virtual machine > Provisioning > Allow read-only disk
  access" is no longer used for `QueryAllocatedBlocks`.

### Documentation

- **The vCenter privileges a write needs** (HOTADD-A009). They are now
  measured with a role that holds nothing else, and listed in the runtime
  kit's README. NBDSSL and NBD: Browse datastore, Low level file operations
  and Allow disk access. HotAdd: the same privileges as for reads. VMware's
  library needs other lists; KNOWN-DIFFERENCES compares them.
- Contract 26.12.23: §35. The runtime kit's README, KNOWN-DIFFERENCES.md,
  the developer guide and MESSAGES.md describe the new answer.

## v26.12.09

A Go package for Go programs (D-A011): a Go program imports
`github.com/AltaStor/librevddk/go` and has the library built in, without
cgo, a C toolchain or a library file. The C library, its interface (ABI),
the headers, the configuration keys and every default are unchanged, so
programs that use the C library, and their configuration files, need no
change. The Go version of this release is `v0.26.1209`.

### New

- **A Go package for Go programs** (D-A011): `import librevddk
  "github.com/AltaStor/librevddk/go"` builds the library into a Go
  program without cgo, a C toolchain or a library file, on Linux and
  Windows, with one Go runtime in the process. It reads and writes over
  HotAdd, NBDSSL and NBD with the rules, codes and messages of the C calls
  it follows; a disk is an `io.ReaderAt` and an `io.WriterAt`, read and
  written from several goroutines at once. Writes are switched on outside
  the program, as for a C program. Its interface is at version 0; release
  YY.MM.DD has the Go tag `v0.YY.MDD`, such as `v0.27.105` for 27.01.05.
  The C library, its interface and the kits are unchanged.
- The first log line of a program built with the Go package names
  the module version it was built with, and the next one says
  `initialized for a Go program (package librevddk)`.
- `make go-package`, part of `make check`, tests the package with cgo off
  and vets it for Windows.

### Documentation

- Contract 26.12.09: §11.3 (the Go package), §86 (its version), §108.
- The developer guide's "Go programs" offers the Go package first and
  cgo where a program must also run with VMware's library.

## v26.12.08

LibreVDDK's own names in place of OpenVDDK's, at the request of OpenVDDK's
maintainer (D-A010, LibreVDDK issue 4): the administrative program, the
pkg-config module, the Go module, the library's own log files and its NFC
client name. The exported interface (ABI), the headers, the configuration
keys and every default are unchanged, so a configuration file of 26.12.03
keeps working; scripts that run `openvddk-admin` and build lines that name
the pkg-config module `openvddk` need the new names.

### Changes

- **The administrative program is `librevddk-admin`.** The kits no longer
  carry `openvddk-admin`, so scripts that run it need the new name. Its
  commands and options are unchanged. The diagnostic bundle is
  `librevddk-bundle-<time>.tar.gz`.
- **The pkg-config module is `librevddk` only.** The developer kit no
  longer carries `openvddk.pc`; build lines that name `openvddk` need
  `librevddk`.
- **The Go module is `github.com/AltaStor/librevddk`**, no longer
  OpenVDDK's `github.com/openvddk/openvddk`. Its packages are internal, so
  no program outside the repository is affected.
- The library's own log file is
  `<temporary directory>/librevddk-<user>/librevddk-<pid>.log`. The
  diagnostic bundle also takes the log files that earlier versions wrote
  under `openvddk-<user>`.
- The library sends `librevddk` as its client name in NFC's connection
  data.
- The `OpenVDDK.` configuration keys, the `OPENVIX_` environment variables
  and the HotAdd journal directory stay, so existing configuration files,
  environments and journals keep working.

### Documentation

- The contract's LibreVDDK document version 26.12.08 holds the names
  (§14, §86, §127, §129), and D-A010 records them. The README, the kits'
  READMEs, the developer guide, ADMIN.md, MESSAGES.md, SECURITY.md and
  KNOWN-DIFFERENCES.md use the new names.

## v26.12.03

A fix for Go programs that use the library through cgo, which could hang
on Linux (D-A009, OpenVDDK issue 5), and a correction of what the docs say
about HotAdd workers without LVM. The exported interface (ABI), the
headers, the configuration keys and every default are unchanged, so a
configuration file of 26.11.29 keeps working. The Windows DLL behaves as
in 26.11.29.

### Fixes

- **Go programs no longer hang** (D-A009, OpenVDDK issue 5). On Linux the
  library's Go runtime took over SIGURG at the first call into the library
  and dropped the signals of a Go program's own runtime, so the program's
  next garbage collection could wait forever for a busy goroutine. When the
  runtime's start replaces a SIGURG handler, the library now calls both.
  A C program's own SIGURG handler gets its signals back as well. Windows
  was not affected, and a Go program that uses the DLL was tested there too.
- `make signal-test`, part of `make check`, runs a C and a Go program that
  failed with 26.11.29.

### Documentation

- A HotAdd worker without LVM passes the host check, as it always has; the
  LVM devices file or filter is required only where LVM is installed. The
  contract (§126.8, LibreVDDK document version 26.11.30), the README,
  SECURITY.md, the kit's README and KNOWN-DIFFERENCES.md, the developer
  guide and the compatibility matrix used to require it on every worker.
- The contract's LibreVDDK document version 26.12.03 holds the SIGURG chain
  (§11.2), and D-A009 records it. The developer guide's "Go programs",
  KNOWN-DIFFERENCES.md, TESTING.md and ARCHITECTURE.md describe it.

## v26.11.29

The first release since 26.11.27: fixes of the write path's review
(docs/SECURITY-REVIEW-26.11.27.md), an asynchronous `WriteAsync` over
NBDSSL and NBD, the first Windows build (D-A007), and a README that shows
how to switch writes on. A configuration file of 26.11.27 keeps working,
and on Linux the exported interface (ABI) and the headers are unchanged.
The contract and the records name 26.11.28, the source version in which
most of these changes were made; it was not released on its own.

### Windows

- **`vixDiskLib.dll` for Windows x64** (D-A007), built for Windows 10 and
  Windows Server 2016 or newer from the same source, over NBDSSL and NBD,
  reads and writes; HotAdd is not built for Windows. The DLL exports the 43
  public functions of VDDK 8.0.3 by name and nothing else, has the layout of
  VMware's Windows header, imports only Windows' own DLLs, and stays loaded
  once loaded. Programs link with `vixDiskLib.lib`.
- **Kits:** `librevddk-runtime-<version>-<commit>-windows-x64.zip` and
  `librevddk-devkit-…-windows-x64.zip` (`make runtime-windows`,
  `make devkit-windows`), built in a second pinned container
  (`tools/container/run.sh --win64`). `make repro-windows` proves the DLL
  and its import library byte-identical.
- **Tested** on Windows Server against VMware's VDDK 9.1 for Windows,
  through vCenter and on an ESXi host directly: whole-disk reads,
  allocation maps and writes identical, with nbdkit's VDDK plugin (ported
  to Windows, `tests/nbdkit/`), `vixcopy` and `vixmulti`; the offline
  conformance cases answer as on Linux (ABI-A001, ABI-A002, NBD-A006).
- Behaviour that depends on the system has its Windows form: the log
  folder's owner and access list stand for the mode bits, Windows errors
  map to the codes of their Linux counterparts, and paths are UTF-8, as
  VMware's DLL reads them.

### Writes

- **A disk shared for multi-writer access is not written** (finding 1).
  Another VM that is running may have it open; `Open` without the
  read-only flag now fails with 13 for it before any transport is tried,
  as for an independent disk. Reads of such a disk are unchanged.
- **`WriteAsync` over NBDSSL and NBD is asynchronous** (D-A008). It
  returns `VIX_ASYNC` after its checks, before anything is sent, and calls
  back from a library thread when the host has answered, as VMware's
  library does; the buffer must stay unchanged until then. A library
  thread sends the accepted writes in the order of the calls. Write
  requests of several calls, and of `Write` from several threads, are in
  flight together, up to the new key `OpenVDDK.nbd.write.inFlight`
  (default 16; `1` sends one at a time). Reads, `Flush` and `Close` wait
  for every write accepted before them, and `Wait` for every callback.
  After a refused write, `Flush` and `Close` return the refusal, not the
  14009 of the writes that were in flight with it.
  Over HotAdd `WriteAsync` is unchanged: the write is made before it
  returns, as with VMware's library.

### Security

- **A write's reply has a deadline** (finding 2). An error frame from the
  host restarts the wait for the reply of a write, but never past one reply
  timeout (`vixDiskLib.nfc.ReadTimeoutMs`) for each 64 KiB piece of the
  request. A host that sent a frame just inside every timeout could hold
  one write for up to 1024 timeouts; a 4 MiB write is now held for at most
  64.
- **HotAdd checks the SCSI address on the open device.** The open file's
  device numbers must still lead to the SCSI address the disk was verified
  at, as well as to its disk ID and size. A device that vanished after it
  was verified, and whose name went to another disk with the same ID (as
  duplicated UUIDs allow), is refused. This applies to reads and writes.
- A new fuzz target, `FuzzEngineWritesInFlight`, feeds a session with three
  writes in flight whatever a host may send.

### Documentation

- The contract's LibreVDDK document version 26.11.28 holds the review's
  fixes (§37, §126.5, §131), 26.11.28.1 the asynchronous `WriteAsync`
  (§131), and 26.11.28.2 the Windows build (D-A007: §6, §8 to §11.1, §49,
  §81, §82, §122 to §125, §127, §129). D-A008 records the asynchronous
  `WriteAsync` and amends D-A002; D-A001 and D-A002 record the review's
  fixes. NBD-A004 records the first runs of `WriteAsync` with writes in
  flight over NBDSSL, and NBD-A005 nbdkit's VDDK plugin writing through
  LibreVDDK and through VMware's library.
- SECURITY.md and the review say what was fixed. The kit's README and
  KNOWN-DIFFERENCES.md, the developer guide and ARCHITECTURE.md describe
  `WriteAsync` and the multi-writer refusal.
- The README, the user guide, KNOWN-DIFFERENCES.md, the developer guide,
  the compatibility matrix and COMPATIBILITY.md gain Windows sections;
  THIRD-PARTY-NOTICES names the mingw-w64 runtime and libgcc code inside
  the DLL, and the DLL's SBOM lists them.
- The README describes how to switch writes on, with examples: the keys
  in the file passed to `InitEx`, nbdkit's VDDK plugin with `config=`, the
  environment of one command, a systemd service and Windows, the log line
  that confirms a switch, and the calls a program makes to write. It also
  sums up what may be written and points to the user guide for the rest.
- The README names the project a Vendor Dependency Delete Kit (VDDK), and
  its lines are wrapped at 100 characters.

## v26.11.27

The first LibreVDDK version, based on OpenVDDK 0.7.5 (the tag `v0.7.5` and
the two documentation commits after it). Its release carries the runtime
kit (also as `librevddk-runtime.tar.gz`), the developer kit, the SBOM and
`SHA256SUMS`; the kits can also be built from source (`make runtime`,
`make devkit`).

Anyone with OpenVDDK 0.7.5 can move to it with the same configuration file.
Writes stay off until switched on, and until then an open without
the read-only flag answers as in 0.7.5.  
The exported interface (ABI) and the headers are unchanged.
Scripts that look for the kit's file names, or for `OpenVDDK/` in
vCenter's session list, need the new names below.

### Writes

- **Off by default, switched on per transport family** (D-A001). Writes
  over NBDSSL and NBD are switched on by `OpenVDDK.nbd.write = "true"` in
  the file passed to `InitEx` or by `OPENVIX_NBD_WRITE=1` in the
  environment; writes over HotAdd by `OpenVDDK.hotadd.write` or
  `OPENVIX_HOTADD_WRITE=1`. Either place is enough, and `InitEx` logs
  which switches are on. An open with the read-only flag stays read-only,
  and reads need no switch, so a program that opens disks writable unless
  told otherwise (nbdkit without `-r`) does not start writing after an
  upgrade.
- **What may be written.** The current disk of a powered-off VM, opened
  over a read-write connection with no snapshot named: its delta when the
  VM has snapshots, its base disk otherwise. Flat, sparse and SEsparse
  disks only. Anything else fails `Open` with 13 before any transport is
  tried: a snapshot named, a file lower in the chain, a running VM, an
  independent disk, a raw device mapping, an encrypted disk.
- **`Write`, `WriteAsync` and `Flush` over NBDSSL and NBD** (D-A002). One
  NFC session per disk, no read-ahead and one request in flight; the disk
  gets a new content ID before the first write. Errors use VMware's codes:
  8 for a full datastore, 7 for another refusal, 14009 once the host has
  ended the session. A write never moves from NBDSSL to clear-text NBD,
  and the log warns at every write open over NBD.
- **Writes over HotAdd** (D-A003). The disk is attached
  `independent_persistent` and written only when identified by its disk
  ID, so the worker needs its disk ID settings. The LVM devices file or
  filter is always required for writes, whatever
  `OpenVDDK.hotadd.hostSafety` says. Reads of a disk being written skip
  the read-ahead. `WriteAsync` completes on the calling thread, as
  VMware's library does over HotAdd. When HotAdd cannot run on this
  machine, the open moves on to the next listed transport whose switch is
  on, and says so in the log.
- **Free-space check before a HotAdd write** (D-A004). When a datastore
  fills under HotAdd, ESXi stops the worker VM with a question instead of
  failing the write. Before a thin disk or a delta is attached for writing,
  the room it may still take is therefore compared with its datastore's
  free space: `OpenVDDK.hotadd.write.spaceCheck` is `refuse` (the
  default), `warn` or `off`. When the write may not fit, the open moves on
  to NBDSSL or NBD if listed with their switch on, and fails with 8
  otherwise.
- **Flush and Close.** Only a successful `Flush` says that the data
  written before it is stored. `Close` flushes a disk open for writing
  (fdatasync over HotAdd, the flush message over NBDSSL and NBD), where
  VMware's library does not; `Flush` and `Close` return the first failed
  write. Over HotAdd, a written disk that the worker claimed after the
  device was closed is left attached for review.
- **Reads of a disk open for writing.** A read whose session the host
  ended answers 1, as reads of read-only disks do since 0.7.5; a lost
  session still answers 14009. `ReadAsync` waits for the write in flight,
  as `Read` does.
- **Not supported:** `WriteMetadata`, `Shrink` and `Defragment` fail with 6
  on a disk open for writing (11 on a read-only one, as before).
- **Change tracking.** A write over HotAdd ends the target disk's changed
  block tracking, with VMware's library too; over NBDSSL and NBD it is
  kept.
- **Reference.** VMware VDDK 9.1 is the reference for writes; VDDK 8.0.3
  stays the reference for reads (contract §49).

The kit's README ("Writing") and KNOWN-DIFFERENCES.md describe writes in
full, including where VMware's library writes and LibreVDDK refuses.

### HotAdd journal and openvddk-admin

- The journal keeps each attachment's disk mode; a record from before is
  a read-only `independent_nonpersistent` attachment, as every record of
  0.7.5 is. Detach removes a disk only in the mode its record names, and
  attachments are told from the worker's own disks by that mode or by a
  journal record. Recovery warns when a writing process did not finish.
- `openvddk-admin journal` shows each record's disk mode and whether it
  was opened for writing, and says when a record's owner is stuck in
  uninterruptible I/O, which recovery leaves alone.
- The diagnostic bundle recognises a LibreVDDK library as well as an
  OpenVDDK one.

### Names and version

- The project is LibreVDDK, a VMware Dependency Delete Kit (VDDK), forked
  from OpenVDDK. OpenVDDK's copyright line stays, and Norvitex OÜ
  (AltaStor.com) holds the copyright of LibreVDDK's changes. NOTICE names
  LibreVDDK's copyright holder and keeps OpenVDDK's notice unchanged.
- A new source file carries the copyright line of its author, or by
  default `Copyright <year> the LibreVDDK contributors`;
  `tools/stamp-headers.sh --holder NAME` names the author (contract §88).
- The build version comes from the VERSION file only; the build stops on a
  missing value or one of another form than YY.MM.DD.
- The library names itself LibreVDDK in its first log line,
  `LibreVDDK <version> (<commit>), independent implementation; …`,
  and in the client identification sent to vCenter and ESXi,
  `LibreVDDK/<version> (VixDiskLib 8.0.3 compatible) <program>`.
- The kits are `librevddk-runtime-<version>-<commit>.tar.gz` (also built as
  `librevddk-runtime.tar.gz`) and `librevddk-devkit-<version>-<commit>.tar.gz`;
  their BUILD.txt and the SBOM name LibreVDDK.
- The runtime kit holds what a program needs to run with the library: the
  library and its links, `lib64`, `openvddk-admin`, the user guide and the
  licence files (D-A006). The headers and the `read-disk` example are now
  only in the developer kit, which also gains the `lib64` link, so its
  directory works as nbdkit's `libdir` too. The headers are unchanged.
  In the source tree, the runtime kit's texts are in `runtime/` (was
  `evalkit/`) and its script is `tools/runtime.sh`; `make evalkit` still
  works.
- The developer kit's pkg-config module is `librevddk`. The kit carries the
  same file as `openvddk.pc`, so `pkg-config openvddk` keeps working.
- Log lines no longer start with `OpenVDDK: VixDiskLib: ` (D-A005). A
  line of an API call starts with the call's name
  (`VixDiskLib_OpenEx: Open disk '…'`), any other line with its text
  (`Disk IO Count: 7`); the library's own log file and the trace file
  carry the same text after the time and the level. Log searches and
  scripts that look for the prefix need to look for the function name or
  the text instead.
- Kept, so that existing setups keep working: the `OpenVDDK.`
  configuration keys, the `OPENVIX_` environment variables, the
  `openvddk-admin` program and the Go module path.

### Security and testing

- The write path was reviewed (docs/SECURITY-REVIEW-26.11.27.md): no high
  or medium finding; two low ones, each with a fix proposed for the next
  version and its limit stated in SECURITY.md. A multi-writer disk that a
  running VM also uses is left to ESXi's file locks to refuse, and a host
  that sends an error frame just inside every reply timeout can hold one
  write for up to 1024 timeouts.
- New fuzz targets for what a host sends to a session open for writing:
  `FuzzParseErrorReply`, `FuzzParseWriteReply` and `FuzzEngineWrite`.
- Problem and security reports go to the issue tracker of
  github.com/AltaStor/LibreVDDK.

### Documentation

- The contract keeps OpenVDDK's document version 0.43 and adds a LibreVDDK
  document version, the date of the revision: 26.11.24 describes writes
  (§15, §37, §49, §126, the new §131), 26.11.25 the version and the names
  (§86, §127.1, §129), 26.11.25.1 the log lines without the prefix
  (§86), 26.11.25.2 the project's name in the title and the copyright
  lines (§88, §129) and 26.11.27 the runtime kit's contents (§127, §129).
- Decisions D-A001 to D-A004 and their observations record how writes were
  designed and what VMware's library was seen to do; D-A005 records the
  log line format and D-A006 the runtime kit without headers and example.
- The compatibility matrix, the NBD qualification catalogue and the kit's
  README list AltaStor Backup & Replication v26.11 as a tested application:
  full and incremental backups and restores over NBDSSL and NBD (NBD-A003).
- The README, the kit's README and KNOWN-DIFFERENCES.md, the developer
  guide, ADMIN.md, ARCHITECTURE.md, the compatibility matrix and the HotAdd
  and NBD qualification catalogues describe writes. COMPATIBILITY.md lists
  `Write`, `WriteAsync` and `Flush` as partial.
- The documents name the library LibreVDDK where they describe it as it is
  now, and keep OpenVDDK's name for its releases, its records and the names
  kept for compatibility. The README says that writes were tested on
  vSphere 8.0.3 only, and CLEAN-ROOM.md and PROVENANCE.md point to D-A001
  and D-A002 for how writes were learned.

### Unchanged

- The exported interface (ABI) and the headers, every existing default,
  and the read path: read requests put the same bytes on the wire as in
  0.7.5.
