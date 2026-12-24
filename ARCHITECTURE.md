# Architecture

This document maps CONTRACT.md §16 onto the code and records the cross-cutting
rules every component follows. It describes what exists and the agreed shape
of what comes next. Each layer belongs to exactly one package.

```text
consumer (a migration application, nbdkit, ...)      Go program
        │  dlopen / DT_NEEDED                         │  import, no cgo
        │  libvixDiskLib.so.8.0.3, versioned symbols  │
        ▼                                             ▼
cabi/shim.c            C ABI: 43 exports,             go/  the Go package
                       consumer memory, callbacks          (D-A011)
cabi/exports.go        cgo bridge (local symbols only)
        ▼                                             ▼
internal/lifecycle     Init/InitEx/Exit state, configuration
internal/core          connection and disk objects, handle registries, limits
internal/handles       encoded-identifier registry
internal/transport     transport registry, ordered preference, fallback policy
        ▼ (next phases)
internal/vsphere       govmomi session, snapshots, reconfigure, CBT
internal/hotadd        HotAdd transaction, journal, recovery
internal/linuxdev      SCSI/udev/sysfs device correlation, block I/O
internal/nfc           NBD/NBDSSL protocol
```

Cross-cutting packages:

- `internal/vix`: error codes and translation;
- `internal/logx`: logging and redaction;
- `internal/config`: the configuration file;
- `internal/buildinfo`: identity.

## The C/Go boundary (CONTRACT.md §7, §11, §13, §41)

- **What C owns.** Only `cabi/shim.c` defines `VixDiskLib_*`. It owns
  everything that must be exact at the C level:
  - parameter types and `const`;
  - output-parameter conventions;
  - memory returned to consumers;
  - invocation of consumer callbacks through a `va_list` trampoline.
- **What Go owns.** Go decides behavior; C never re-implements logic.
- **Memory handed to consumers.** It comes from the C heap: error text via
  `C.CString`, and `ConnectParams`/`Info`/`BlockList` via `calloc`. It is
  released by the matching `Free*` with `free`. No Go pointer is ever stored
  in C memory or returned to a consumer.
- **Symbol surface.** `cabi/libvixDiskLib.map` fixes it: the reference
  version nodes, and `local: *` for everything else, including the Go runtime
  and the `ovx_go_*` bridge functions.
- **Handles** are encoded identifiers (D-0006): validation is a lookup, never
  a dereference.
- **Runtime start (§11.1, D-0015).** Loading the library starts no threads.
  - After the link, `ovxtool defer-go-init` points the Go runtime's
    `.init_array` slot at `ovx_capture_args`, which only records the process
    arguments.
  - The first C entry point that calls into Go starts the runtime through
    the `OVX_GUARD` macros in `shim.c`.
  - So a consumer can load the library, fork, and initialize it in the
    child (nbdkit). `make fork-test` checks exactly that.
- **SIGURG (§11.2, D-A009).** When the runtime's start replaces a SIGURG
  handler, as in a Go program, `go_start` installs `urg_chain`, which calls
  the runtime's handler and then the replaced one. `make signal-test`
  checks it with a C and a Go program.
- **On Windows (D-A007).** The same `shim.c`, with Windows primitives:
  - the Go runtime starts at load, so `OVX_GUARD` is a plain call, and the
    DLL pins itself at load, as a Go runtime cannot be unloaded;
  - the callback lock is a slim reader/writer lock and the per-thread callback
    mark a TLS slot;
  - `cabi/vixDiskLib.def` is the only list of exports, and the header packs
    its structures to 4 bytes, so `shim.c` fills block lists, whose blocks sit
    at offset 4 there.
- **Per-system code.** Files named `*_linux.go` and `*_windows.go` hold what
  differs: the log folder's owner checks (mode bits, or the owner and access
  list), the process name, the journal's default and lock, the error mapping
  and the VMware VM check. `hotAddHere` in `internal/core` decides about
  HotAdd: built for this system and on a VMware VM. `internal/linuxdev`'s
  device layer and `internal/hotadd`'s host side are Linux-only.

## The Go package (CONTRACT.md §11.3, D-A011)

- **A second front end.** `go/` calls `internal/` as `cabi/exports.go` does,
  with the same checks before each call, and logs the same failure lines.
  Nothing of it reaches the C library: `cabi/` does not import it.
- **No C, no `unsafe`.** `go/` reads and writes through `core.ReadBytes` and
  `core.WriteBytes`, which take Go slices, where `cabi/` calls `Read` and
  `Write` with consumer memory. Each pair shares its checks, in the same
  order, and its transport code through the core's `buffer`, which is C
  memory or a Go slice. Messages go to `Options.Log` through `logx.SetSink`,
  without the C callbacks' rule for messages produced inside a callback.
- **Synchronous only.** Several goroutines read and write a disk at once;
  the core already runs reads in parallel and keeps writes in flight
  together, so the package needs no asynchronous calls and leaves
  the handle's I/O mode rule (A15) to the C interface.
- **Version.** `go build` stamps no version; the package's `init` sets
  `internal/buildinfo` from the module version the program was built with, so
  the first log line and the client identification name it.

## Callbacks and threads (CONTRACT.md §13, §42)

- **Registration.** `Init`/`InitEx` register the log, warn and panic
  callbacks. They are replaced by the next successful `Init`/`InitEx`; a
  failed `Init` restores the previous set.
- **Invocation.**
  - A callback runs on the thread that produced the message.
  - It runs while holding a shared lock, so `Exit` (exclusive lock) returns
    only after in-flight callbacks finish.
  - No callback runs after `Exit` returns.
- **Re-entry.** A per-thread depth counter detects it:
  - messages produced inside a callback are dropped;
  - `Init`/`InitEx` called from a callback return `VIX_E_OBJECT_IS_BUSY`;
  - `Exit` called from a callback is ignored.
- **Message buffers** belong to the library and are valid only for the
  duration of the callback.
- **Concurrency classes** (recorded per function in the ledger as
  `thread_safety`):
  - `global`: Init/InitEx/Exit/Cleanup serialize on the lifecycle lock.
  - `per-connection`: Open/Disconnect/GetConnectParams serialize per
    connection.
  - `per-disk`: Read, Write, Close and the like serialize per disk, unless
    the transport proves concurrent use is safe (§43).
  - `any`: everything else.
- **Locking.** There is no global lock around disk I/O. The registries use
  read/write locks and are covered by `go test -race`.

## Errors (CONTRACT.md §40)

Internal code returns Go errors. The boundary converts them with
`vix.ToCode`, in this order:

1. an explicit `*vix.Error` in the chain;
2. context cancellation and deadlines;
3. filesystem errors;
4. errno;
5. `VIX_E_FAIL` as the last resort.

Protocol and SOAP fault mappings are added with their transports.

## Validation order observed in the reference (LIFE-0001, ARG-0001)

The reference checks arguments in this order:

1. handle or connection validity: `VIX_E_INVALID_HANDLE` /
   `VIX_E_DISK_INVALID_CONNECTION`;
2. library initialization: `VIX_E_DISK_NOINIT`;
3. argument shape: `VIX_E_INVALID_ARG`.

Unimplemented operations then return `VIX_E_NOT_SUPPORTED`.

## Build (CONTRACT.md §81, §82)

The build is `go build -buildmode=c-shared` inside the pinned EL8 container,
with:

- `-trimpath` and an empty build ID;
- the version script and SONAME;
- `-z relro -z now -z noexecstack`.

`make repro` proves byte-identical output from independent caches.

The Windows DLL is built in a second pinned container (Debian 13, mingw-w64 for
the Universal C Runtime). The Go code is built with `-buildmode=c-archive`, and
the cross compiler links the DLL from it with Go's own DLL link flags, a fixed
image base, no timestamp and `cabi/vixDiskLib.def`; a DLL built by Go would
also export the bridge functions. `windres` adds the version resource, and
`dlltool` makes the import library from the same `.def`. `make repro-windows`
proves both byte-identical.

## HotAdd (CONTRACT.md §22–§31, §126)

The normative decisions are in CONTRACT.md §126. The evidence is in
HOTADD-0001 to HOTADD-0003.

- **Session.** `internal/vsphere` logs in lazily at the first Open, with
  thumbprint-pinned TLS (SHA-1 or SHA-256). It resolves the source VM, the
  snapshot and the disk backing at the snapshot point. `GetInfo` comes from
  the VMDK descriptor, read through the datastore file service and parsed
  by `internal/vmdk`.
- **Transaction.** `internal/hotadd` runs the attach and detach as a state
  machine (§24). Each state is journaled before the action it announces
  (write, fsync, rename, fsync of the directory). An exclusive `flock` held
  by the owning process marks a live transaction.
  - Open identifies the proxy, recovers orphans, chooses a slot under the
    cross-process slot lock, then attaches the snapshot point's disk as
    `independent_nonpersistent`, or, for a disk opened for writing,
    `independent_persistent` (§126.13).
  - It records where ESXi put the redo log, then discovers and verifies the
    guest device. The journal record carries the disk mode, so the detach
    guard and proxy identification know a writable attachment by its record.
- **Device.** `internal/linuxdev` finds the attachment by WWID (the backing
  UUID), corroborated by SCSI target, LUN and capacity. It refuses disks
  with holders or mounts, settles udev, and re-verifies the device on the
  open descriptor. The device is read-only, uses `O_DIRECT` for unbuffered
  opens, and reads with `pread` (through a bounce buffer when unaligned).
  `internal/readahead` serves sequential reads from aligned blocks fetched
  ahead in parallel (default: eight blocks of 2 MiB). Close waits for those reads before
  the device is closed (§126.5). A disk opened for writing must carry its
  WWID; its device is opened `O_RDWR` with the read-only flag cleared,
  written with `pwrite` and synced with `fdatasync`, and has no read-ahead.
- **Close.** Close releases the guest SCSI device, detaches the disk, and
  removes any redo leftovers that ESXi did not delete. Then it finishes the
  journal record. A failed step keeps the record for recovery and returns
  an error. A disk opened for writing is flushed first, and is left
  attached for review when the worker claims it once its device is closed.
- **Recovery.** Recovery runs before each HotAdd Open and in
  `VixDiskLib_Cleanup`. It reconciles orphaned records with the proxy's
  actual devices and never detaches anything the journal does not prove is
  its own.
- **Host safety.** `internal/linuxdev` checks the proxy's LVM configuration
  before attaching (SECURITY.md).
- **Access control.** PrepareForAccess and EndAccess disable and re-enable
  `RelocateVM_Task` on the source VM, through hand-built
  `DisableMethods`/`EnableMethods` calls.

## NBDSSL and NBD (CONTRACT.md §19–§21, §39)

- **Session.** `internal/vsphere` asks vCenter, or the ESXi host on a direct
  connection, for a one-time NFC ticket and finds the host's address.
  `internal/nfc` opens the session on the host's port 902, inside TLS for
  NBDSSL, and opens the disk by its path.
- **The disk's facts.** The host describes the disk in that session
  (D-A013). At Open `internal/core` asks for the eight descriptor keys
  `GetInfo` is built from, and the metadata calls ask the host for a value
  or for the list of keys at every call. No file is read through the
  datastore file service.
- **Reads.** Read requests of 1 MiB with several in flight, fetched ahead
  for a sequential reader by `internal/readahead`. With
  `OpenVDDK.nbd.sessions` above 1 the disk is open in that many sessions
  and the requests are spread over them (D-0045).

## Writes (CONTRACT.md §37, §126.13, §131)

Writes are off until a switch outside the program turns them on for a
transport family (D-A001).

- **Switches.** `internal/lifecycle` reads them at `Init`/`InitEx`, from
  the configuration file and the environment, and logs which are on.
- **Scope.** `internal/core` checks the disk against §37 after it is
  resolved and before any transport is tried, then tries only the listed
  transports whose switch is on. It moves on only from a HotAdd that cannot
  run here or whose datastore may not hold the write, and never from NBDSSL
  to NBD.
- **HotAdd** (D-A003, D-A004). `internal/core` compares the free space,
  read by `internal/vsphere`, before the attach of a disk that can grow.
  `internal/vsphere` attaches the disk `independent_persistent`;
  `internal/hotadd` journals the mode, and `internal/linuxdev` writes
  through the verified device.
- **NBDSSL and NBD** (D-A002). `internal/vsphere` asks for the write ticket
  (`NfcRandomAccessOpenDisk`). `internal/nfc` opens the file for writing
  and sends the content ID, the write pieces and the flush. It reads the
  host's error frames for those requests only; reads keep their own
  handling, and gives each request of a write open a deadline of one reply
  timeout per piece. `internal/core` keeps up to
  `OpenVDDK.nbd.write.inFlight` requests in flight per handle, sends
  asynchronous writes from a goroutine of the handle in call order (D-A008),
  makes reads, `Flush` and `Close` wait for them, and keeps the first error
  for `Flush` and `Close`.
