# Known differences from VMware's VixDiskLib 8.0.3

LibreVDDK returns the same error codes as VMware's library in every case
tested so far, except where this list says otherwise. Each difference is
deliberate and has a reason. Reads are compared with VMware's VDDK 8.0.3;
writes with VMware's VDDK 9.1 (see "Writing").

## Scope

- **Transports.** `ListTransportModes` returns `hotadd:nbdssl:nbd`, the
  order of VMware's library, which lists `file:san:hotadd:nbdssl:nbd`. SAN
  is not implemented, and local file access (a connection without a
  vCenter or ESXi server) is not supported. A transport list is read as
  VMware's library reads it: names count only when written exactly
  (`hotadd`, `nbdssl`, `nbd`, lower case, no spaces); `file`, `san` and
  names it does not know are skipped; a list with nothing usable, an empty
  string included, fails at `ConnectEx` with `VIX_E_INVALID_ARG`, as with
  VMware's library (NBD-0019, NBD-0021).
- **No silent fallback.** The library uses only the transports the
  application listed, in its order. When HotAdd cannot be used for a disk,
  the next listed transport is tried and the log line gives the reason;
  with `hotadd` alone, `Open` fails with `VIX_E_FILE_ACCESS_ERROR` (13).
  On a machine that is not a VMware virtual machine HotAdd cannot work:
  as with VMware's library, it is skipped for the next listed transport
  (from 0.7.5 with a note on the log callback, not a warning, since
  nbdkit prints warnings as errors; VMware's library logs nothing),
  and a list whose only transport is `hotadd` fails at `ConnectEx` with
  `VIX_E_INVALID_ARG` (NBD-0021).
  NBDSSL is replaced by clear-text NBD only when the host refuses TLS for
  the data stream and `nbd` is listed after `nbdssl`, with a warning in the
  log. VMware's library may instead switch transports without being asked:
  to NBD when only HotAdd was asked for and two processes open the same
  disk, and to clear-text NBD when only NBDSSL was asked for and a second
  process reads the same VM, or when an earlier run on the same machine
  left its per-VM folder under `/tmp/vmware-root/` (an NBD run does, and so
  does a run that was killed).
- **`hotadd` alone on a reader that is not a VM of the server.** The
  reader is a VMware virtual machine, but not one the server it signs in
  to knows: a VM of another vCenter, or not on the ESXi host signed in to.
  In that case VMware's library fails `ConnectEx` with
  `VIX_E_INVALID_ARG` (3). It looks for its own VM by BIOS UUID while
  connecting. LibreVDDK connects and fails `Open` with
  `VIX_E_FILE_ACCESS_ERROR` (13). Observed through vCenter 7.0 and directly
  on ESXi 6.7 and 7.0 (NBD-0031). 0.7.4 does not change the code behind
  this answer. With `hotadd:nbdssl`, the combination real
  callers use, both libraries go on to NBDSSL and read the same data.
  Matching VMware's stage and code is a candidate for a later version.
- **HotAdd on a direct connection to an ESXi host** (the application signs
  in to the host itself, from 0.7.4). LibreVDDK does not use HotAdd on
  such a connection: `Open` goes on to the next listed transport, and
  the log says why. With `hotadd` alone, `Open` fails with
  `VIX_E_FILE_ACCESS_ERROR` (13).

  VMware's library does use HotAdd there when the worker VM runs on the
  host it signs in to. It attaches the disk through the host itself (NET-0005, observed on an
  ESXi 6.7 host that a vCenter manages; a host without vCenter was not
  tried). So with `hotadd:nbdssl` VMware's library reads over HotAdd and
  LibreVDDK over NBDSSL; the data is the same. On a direct ESXi connection,
  use NBD or NBDSSL (D-0052).

  NBDSSL and NBD on such a connection read as VMware's library reads, and
  `PrepareForAccess` and `EndAccess` fail with 20 in both libraries.
- **Allocated blocks when the host cannot be reached over NFC.**
  `QueryAllocatedBlocks` asks the ESXi host over NFC, as VMware's library
  does, and gives the same answer: on VMFS the areas in use, on NFS the
  whole disk. This needs the worker to reach the host's port 902 (or the
  host's vSphere Backup NFC address) and the privilege "Allow virtual
  machine download" (README.md). When either is missing, VMware's library
  fails the call, and LibreVDDK reports the whole range as allocated and
  logs the reason. A copier that skips unallocated blocks then reads more;
  the data is the same. Up to 26.12.09 LibreVDDK answered from vCenter's
  map instead, which comes from changed block tracking and can miss data
  (D-A012).
- **Writes are off unless switched on.** VMware's library writes whenever
  a disk is opened without `VIXDISKLIB_FLAG_OPEN_READ_ONLY`. LibreVDDK
  writes only once `OpenVDDK.hotadd.write` or `OpenVDDK.nbd.write` is
  `"true"` in the configuration file passed to `InitEx`, or
  `OPENVIX_HOTADD_WRITE=1` or `OPENVIX_NBD_WRITE=1` is in the
  environment, for the transports it names (`README.md`, "Writing").
  Without the switch, `Open` without the read-only flag fails with
  `VIX_E_NOT_SUPPORTED` (6) on a connection for writing and with
  `VIX_E_INVALID_ARG` (3) on a read-only connection. For nbdkit's VDDK
  plugin this means `-r` (or `readonly=true`) unless writes are on;
  virt-v2v passes it.
- **What may be written.** Only the current top file of a powered-off VM's
  flat, sparse or SEsparse disk, with no snapshot named. VMware's library
  also writes a snapshot point and a file lower in a snapshot chain, which
  changes the snapshot's content and breaks the chain: the VM's current
  state then fails to open with 16008 (HOTADD-A001). LibreVDDK refuses those
  opens, and running VMs, independent disks, raw device mappings, encrypted
  disks and disks shared for multi-writer access, with
  `VIX_E_FILE_ACCESS_ERROR` (13) before any transport is tried.
- **A read-only handle.** On a disk opened read-only, `Write`,
  `WriteMetadata`, `Shrink` and `Defragment` return `VIX_E_FILE_READ_ONLY`
  (11); `WriteAsync` returns `VIX_ASYNC` and reports 11 through its
  callback; a write call in the other I/O mode than the handle's first
  write returns `VIX_E_ASYNC_MIXEDMODE_UNSUPPORTED`, as VMware's library
  does.
- **`WriteMetadata`, `Shrink` and `Defragment` on a disk open for writing**
  return what VMware's library returns (NET-A005, NBD-A008):
  - Over HotAdd neither library stores what `WriteMetadata` sets: it is gone
    once the disk is closed. LibreVDDK logs a warning at every such call.
    Over NBDSSL and NBD both store it.
  - Neither checks the text. A line break in a value can leave a disk that
    no longer opens; LibreVDDK logs a warning.
  - `Shrink` and `Defragment` change nothing on a datastore's disk in either
    library, and LibreVDDK logs that.
  - When the host ends the session over a key (an empty or a too long one),
    `Flush` and `Close` fail if data was written and not flushed, and later
    writes return 14009. VMware's library returns 0 from `Flush` and `Close`
    and 1 from the writes.
  - LibreVDDK's `GetInfo` keeps what `Open` learnt: a changed UUID, adapter
    type or geometry shows on the next open. This was not compared with
    VMware's library.
- **Functions that create or change disks** (`Create`, `CreateChild`,
  `Clone`, `Grow`, `Rename`, `Unlink`, `Attach`, `CheckRepair`,
  `SpaceNeededForClone`, `IsAttachPossible`) fail with an explicit error;
  none of them returns success without doing its work. Reading metadata
  (`GetMetadataKeys`, `ReadMetadata`) works as in VMware's library.
- **Three internal functions** that VMware's library exports for its own
  tooling, and that no public document describes, are not exported.
- **Programs built against VDDK 7.** They run with LibreVDDK through a link
  named after the file they were built against (for VDDK 7.0.3,
  `libvixDiskLib.so.7.0.3`), and get VDDK 8.0.3's answers. Such a link is a
  workaround, not a compatibility claim. The one difference to VDDK 7.0.3
  found while it was compared (until 26 October 2026): over HotAdd, 7.0.3 also reports a
  BIOS geometry (in `GetInfo` and as the metadata keys
  `geometry.biosCylinders`, `geometry.biosHeads`, `geometry.biosSectors`);
  8.0.3 and LibreVDDK report none (NBD-0005, NBD-0010, NBD-0017).
- **SIGURG on Linux.** VMware's library leaves SIGURG alone. LibreVDDK's Go
  runtime installs a SIGURG handler at the first call into the library.
  When the program had one already, as every Go program has, LibreVDDK
  calls the program's handler after its own for each SIGURG, so a Go
  program that uses the library through cgo keeps working. The program's
  handler therefore also receives the library's SIGURG signals, which
  carry nothing to read (D-A009).

## Windows

The Windows build, `vixDiskLib.dll`, is compared with VMware's VDDK 9.1 for Windows; the interface facts
come from VDDK 8.0.3 for Windows (D-A007, ABI-A001, ABI-A002, NBD-A006). Everything above holds on Windows too,
apart from HotAdd and what follows.

- **Transports.** `ListTransportModes` returns `nbdssl:nbd`; VMware's DLL lists
  `file:san:hotadd:nbdssl:nbd`. HotAdd is not built for Windows: in a list, `Open` skips it for the next
  transport with one log line, and a list whose only transport is `hotadd` fails at `ConnectEx` with "No
  transport modes available to access disks" and `VIX_E_INVALID_ARG`, as VMware's library answers on a machine
  that is not a VMware VM (ABI-A002). On a Windows VM that could serve as a HotAdd proxy, VMware's library uses HotAdd and LibreVDDK does not.
  `Cleanup` answers 0 cleaned and 0 remaining.
- **Exports.** The DLL exports the 43 public functions of VDDK 8.0.3, by name. VMware's 8.0.3 DLL exports three
  internal functions more, and its 9.1 DLL seven more, those three and four functions of VDDK 9.x. A program
  that imports one of them does not start with this DLL, and `GetProcAddress` for one returns NULL. VMware's
  mount library, `vixMntapi.dll`, imports one of the internal functions; mounting is not provided on Windows.
- **Ordinals.** VMware's import libraries bind every function by name, and the ordinals of VMware's DLLs follow
  the sorted names, so they differ between VMware's versions. This DLL's ordinals follow its own sorted names
  and match neither; a program bound by ordinal would call the wrong functions.
- **Client versions.** `InitEx` with client version 8.1, 8.3 or 9.0 returns 6 (`VIX_E_NOT_SUPPORTED`), as
  VDDK 8.0.3 does; VDDK 9.1 accepts them, on Windows as on Linux.
- **Re-initialization.** After `InitEx`, `Exit`, `InitEx`, VDDK 9.1 for Windows ends the process with an
  access violation (on Linux it aborts). LibreVDDK initializes again.
- **What the library needs.** The DLL needs only Windows. VMware's DLLs need the Visual C++ 2015-2022 runtime,
  and its `bin` folder on `PATH` or the program in it: otherwise its transport modules do not load, it lists
  `file:nbd` and a remote open fails. VMware's `vstor2` driver is never needed.
- **Two processes at once.** While one VDDK 9.1 process had a disk open through vCenter, a second one on the
  same machine could not create its folder under `%TEMP%\vmware-<user>` and opened over NBD although NBDSSL was
  asked for. LibreVDDK keeps no such folder and uses the transport asked for.
- **Local paths.** Both libraries read a path passed as `char *`, such as the configuration file passed to
  `InitEx`, as UTF-8. A path whose bytes are not UTF-8, such as `ë` in the ANSI code page, ends VDDK 9.1's
  process with a panic; LibreVDDK does not find the file and goes on without it (ABI-A002).

## Behaviour that is better on purpose

- **A lost vCenter session at Close.** If the library's session was removed
  while a disk was open, VMware's library returns success from `Close` but
  leaves the disk attached to the worker. LibreVDDK signs in again with the
  connection's credentials, finishes the detach and returns success.
- **vCenter unreachable at Close.** VMware's library returns success after
  a long wait and leaves the disk attached. LibreVDDK fails `Close`
  after at most 150 seconds and keeps a journal record; the next `Open` or
  `Cleanup` on the worker removes the attachment.
- **The worker's ESXi host briefly loses vCenter during Close.** VMware's
  library returns success from `Close` although its detach failed
  (vCenter reported the host as not connected); the disk stays attached to
  the worker, and its per-VM folder under `/tmp/vmware-root/` makes its next
  run on that VM use NBD without being asked, until a `Cleanup` removes
  both. A consumer that trusts the success does not know a `Cleanup` is
  needed. LibreVDDK waits up to 90 seconds for the host to come back and
  finishes the detach; if the host stays away it fails `Close` with
  `VIX_E_FAIL` (1) and keeps its journal record, and the next `Cleanup` or
  `Open` on the worker removes the attachment.
- **The worker's ESXi host not connected to vCenter during a HotAdd
  `Open`.** LibreVDDK waits up to 60 seconds for the host to come back and
  then attaches; if the host stays away it fails with
  `VIX_E_FILE_ACCESS_ERROR` (13), as VMware's library does. VMware's
  library does not wait for the host: it returns 13, unless its own attach
  step happens to come after the host is back.
- **No free SCSI slot on the worker.** Both libraries fail with 13;
  LibreVDDK without waiting, VMware's library only after a long wait.
- **A missing file in the disk's snapshot chain** fails `Open` before any
  attach, without a vCenter task.
- **The same disk opened by two processes.** The second `Open` fails;
  VMware's library opens it over NBD instead.
- **A missing vCenter privilege is named.** The codes are VMware's (13 at
  `Open`, 3014 at `PrepareForAccess` and `EndAccess`), and the log line
  says which privilege is missing on which object. Without "Low level
  file operations" on the datastore, `Open` fails before any attach
  instead of reading with incomplete disk information.
- **A worker restart with a disk attached** (a crash, a reset, a kernel
  panic). LibreVDDK keeps its records on disk (`/var/lib/openvix/hotadd`);
  the next `Cleanup` or `Open` on the worker detaches the leftover disk.
  VMware's library keeps its state under `/tmp`, which the restart
  clears: its `Cleanup` returns success, finds
  nothing, and the disk stays attached to the worker until someone removes
  it in vCenter. On vSphere 6.7, an ESXi host stall during a VDDK 7.0.3
  HotAdd read left the source disk attached in the same way. When the
  worker next started, its volume group and the source disk's had the
  same name (`almalinux`), and the worker did not boot until the disk was
  removed by hand.
- **Fewer vCenter privileges.** LibreVDDK reads with exactly the privileges
  listed in `README.md`. With a role holding only those, VMware's library
  could not attach the disk (vCenter refused it).
- **Disk-changing calls on a HotAdd disk.** Over a read-write HotAdd
  connection, VMware's library accepts metadata writes, shrink and
  defragment and reports success, but the changes go to the attachment's
  temporary redo log and are discarded at detach: they never reach the
  source disk. LibreVDDK refuses these calls with an explicit code.
- **A worker booted from a Debian 13.7 live image.** In our test VMware's
  library aborted inside `OpenEx` (glibc reported an invalid pointer
  freed) before any vCenter call, every time, and left a per-VM folder
  under `/tmp/vmware-root/` behind, after which its next run used NBD
  without being asked. LibreVDDK opened and read the disk on the same
  worker.
- **A worker on a stock AlmaLinux 9 or 10 install.** VMware's library loads its
  transport plugin (`libdiskLibPlugin.so`), which needs `libcrypt.so.1`.
  AlmaLinux 9 (like RHEL 9) ships that file only in the optional
  `libxcrypt-compat` package. Without it every `Open` with VMware's library
  fails, on every transport, with VixError 16053 ("One or more required
  subsystems failed to initialize"); the missing file is named only in the
  library's log. LibreVDDK needs no extra package on the same worker. On an
  AlmaLinux 10 system without the file, `PrepareForAccess` fails with 16053
  as well: a backup application that carries on after that failure backs
  up without Storage vMotion being blocked. LibreVDDK opens, reads and
  blocks relocation on the same system.
- **A source disk that shares an LVM volume with the worker** (both made
  from one template) is reported at `Open` with a warning that names the
  volume and the remedy (see "A restart with a disk attached" in
  `README.md`). `Open` still succeeds.
- **Slow storage over NBDSSL and NBD.** The host serves an NFC session one
  buffer at a time, 64 KiB unless a larger buffer is asked for, so one
  session reads slowly from a slow datastore with either library.
  - **The buffer key.** `vixDiskLib.nfcAio.Session.BufSizeIn64KB` raises
    that rate for large reads with both libraries.
  - **Several sessions.** `OpenVDDK.nbd.sessions` (LibreVDDK only) opens the
    disk in several NFC sessions.
  - **Through nbdkit's VDDK plugin as virt-v2v uses it** (one 256 KiB read at
    a time, as in CloudStack's built-in import), VMware's library sends each
    read on its own, and the buffer key does not change its rate.
    LibreVDDK's read-ahead serves those reads from larger requests fetched
    ahead, so the buffer key and several sessions take effect for them,
    with the same data (NBD-0027).
- **VMware's configuration keys.** A configuration file written for
  VMware's library works unchanged.
  - **Same effect as with VMware's library:**
    - `vixDiskLib.nfcAio.Session.BufSizeIn64KB` and `.BufCount`;
    - `vixDiskLib.nfc.ReadTimeoutMs`;
    - the four `vixDiskLib.nfcAio.SocketOption` keys (the host's buffers at
      most 1 MiB, as VMware's library sends them);
    - `tmpDirectory`, for the library's own log file;
    - `vixDiskLib.transport.LogLevel` and `vixDiskLib.nfc.LogLevel`. Messages
      are held back by level; higher levels add nothing, because the library
      has no more detailed messages.
  - **Accepted without effect.** InitEx names each one that is set in a
    warning with the reason:
    - `vixDiskLib.nfc.AcceptTimeoutMs`, `RequestTimeoutMs` and
      `vixDiskLib.nfcFssrvr.TimeoutMs`: VMware's library showed no
      effect, or no consistent one, in the cases observed;
    - `vixDiskLib.ssl.enableSslFIPS`: no FIPS mode;
    - `vixDiskLib.disklib.EnableCache`: no such cache;
    - the SAN lists (no SAN transport), `vixDiskLib.nfc.WriteTimeoutMs`
      (writes wait for the host as long as reads do,
      `vixDiskLib.nfc.ReadTimeoutMs`), `vixDiskLib.nfcFssrvrWrite.TimeoutMs`
      (the library does not write through the NFC file server), and
      `vixDiskLib.phoneHome.*` (no usage data is sent).

  A `#` outside double quotes starts a comment, as in VMware's guide.
- **The host stops answering during a read** (NBDSSL and NBD). In our tests
  VMware's library ended the calling program with SIGPIPE some time after
  the host went silent, sooner with `vixDiskLib.nfc.ReadTimeoutMs`. That
  is, unless the program ignores
  SIGPIPE. LibreVDDK returns 14009 from the read after its read timeout
  (60 s by default, or `ReadTimeoutMs`), and the program goes on (NBD-0028).
- **NBDSSL is not replaced by NBD without being asked.** Asked for
  NBDSSL, VMware's library opened disks over clear-text NBD, without an
  error, in every situation below that we tested. Its log says it cannot
  create its per-VM directory under `/tmp/vmware-root/`, so it does not use
  its advanced transports.
  - **After an earlier run on the same VM was killed, or saw a network
    error.** Even a run that recovered from a 3-second network
    interruption and finished correctly leaves its per-VM folder under
    `/tmp/vmware-root/`. Every later run for that VM on that worker uses
    NBD, until the folder is removed by hand or `/tmp` is cleared.
  - **When more than one process reads the same VM.**
    - Two nbdkit readers started at once both used NBD; so did four.
    - A reader started 20 s after another used NBD.
    - virt-v2v starts one nbdkit per disk. In 3 of 3 conversions of a
      two-disk VM, the second disk's first open used NBD, while virt-v2v
      inspected the guest's file systems.
    - Two virt-v2v conversions of one VM at once used NBD for 14 of
      their 24 opens.
  - **When a disk is reopened after a network error.** nbdkit's retry
    filter, which virt-v2v uses, closes and reopens the disk after an
    error. VMware's library reopened over NBD, and it used NBD for the rest
    of the conversion, including the next disk: 7 of 13 opens.
  - **When one process opens the same disk on several connections**
    (nbdkit's multi-conn with `nbdcopy --connections`, as a wrapper around
    virt-v2v may set it). With `transports=nbdssl` only, the
    first connection used NBDSSL and the other three clear-text NBD
    (NBD-0026).

  LibreVDDK keeps no such state and gives the transport asked for, or
  fails. Every open in its runs of the same tests used NBDSSL, and every
  copy had the expected SHA-256 (NBD-0004, NBD-0026). It uses clear-text NBD for an
  NBDSSL request only when the application listed `nbd` after `nbdssl` and
  the host refused TLS for the data stream, and logs a warning then.
- **A snapshot that does not exist.** Over NBD,
  VMware's library logs that it cannot find the snapshot, then opens the
  named file anyway. Asked for NBDSSL, it opens the file over clear-text
  NBD. On vSphere 6.7 it does the same when HotAdd is asked for (VDDK 7.0.3,
  and VDDK 8.0.3 rechecked on 2026-10-26, NBD-0029).
  A consumer holding a stale snapshot reference then reads a file that
  may belong to a running VM, by a transport it did not ask for and
  without the encryption it may have asked for. LibreVDDK fails with
  `VIX_E_SNAPSHOT_NOTFOUND` (13003) over every transport.
- **A lost NFC connection during a read** (NBDSSL and NBD). Both
  libraries answer the read with 14009; VMware's library then let the
  consumer process die of SIGPIPE, LibreVDDK's consumer ended normally and
  `Close` succeeded. With the host silent, VMware's library gave up after
  a long wait, LibreVDDK after its 60 s read timeout. On vSphere 6.7 it was
  worse: with TCP resets VMware's consumer was killed by SIGPIPE before it
  reported anything, and with the host silent VMware's library did not
  return before the test's time limit in three of four cases (VDDK 7.0.3
  over NBD and NBDSSL, VDDK 8.0.3 over NBDSSL). LibreVDDK answered 14009 in
  every case, after its read timeout.
- **ESXi management agents restarted during a read** (NBDSSL and NBD;
  vSphere 6.7, `hostd`, `vpxa` or all agents). The host ends
  the NFC session and the read fails with 14009 in both libraries (VDDK
  7.0.3 answers 1). Once in eight cases VMware's VDDK 8.0.3 consumer was
  killed by SIGPIPE before it could report anything; LibreVDDK's consumer
  always ended normally, and `Close` and `Disconnect` succeeded.
- **A synchronous Read from inside a ReadAsync callback** (NBDSSL and NBD).
  VMware's library hangs; LibreVDDK returns the data. Calling `Wait` or
  `Close` on a disk from that disk's own callback hangs both libraries, and
  in both `Wait` returns only after every callback has finished (NBD-0016).
- **Invalid arguments** that would crash or misbehave in VMware's library
  (a NULL output pointer to `Connect`, garbage in `GetInfo`'s handle)
  return an error instead.
- **The transport list `san:san:hotadd` on a machine that is not a VMware
  virtual machine.** VMware's library ends the process with an uncaught
  C++ exception (`basic_string: construction from null is not valid`,
  exit 134); LibreVDDK fails `Open` with 1, as VMware's library answers
  `san:hotadd` there (NBD-0021).

## Writing

Compared with VMware's VDDK 9.1 on the same disks (HOTADD-A001 to
HOTADD-A009, NET-A001 to NET-A003, NBD-A001, NBD-A002). The switch and the
disks that may be written are under "Scope" above. Both libraries wrote the
same bytes and allocated the same space (HOTADD-A004).

- **No silent move between transports.** VMware's library moved a write
  asked for HotAdd to NBDSSL, and to clear-text NBD, without telling the
  program. LibreVDDK moves a write on from HotAdd only when HotAdd cannot run
  on that machine or the datastore may not hold the write, with a warning,
  and never from NBDSSL to NBD. Each write open over NBD logs a warning that
  the data crosses the network in clear text.
- **The HotAdd attachment.** VMware's library attaches the disk to the
  worker `persistent`; LibreVDDK attaches it `independent_persistent`, so a
  snapshot of the worker taken during the copy does not capture the
  writes. A HotAdd write needs the disk to be identified by its disk ID and
  always needs the worker's LVM restricted, unless LVM is not installed
  (`README.md`, "Writing").
- **vCenter privileges for writes** (HOTADD-A009, NBD-A007). Over NBDSSL and
  NBD both libraries need Allow disk access and nothing else; LibreVDDK up
  to 26.12.24 needed two Datastore privileges as well. Over HotAdd a role
  made for one library may not be enough for the other:
  - LibreVDDK needs Browse datastore and Low level file operations;
    VMware's library wrote without them.
  - VMware's library also needs Allow disk access, because it asks for the
    NFC write ticket before the attach; LibreVDDK does not.

  A missing privilege is reported differently:
  - Without Allow disk access, `Open` over NBDSSL answers 13 with LibreVDDK
    and 1 with VMware's library.
  - Without Remove disk, the disk stays attached to the worker with both
    libraries. LibreVDDK's `Close` fails and names the privilege; VMware's
    `Close` returned 0.
- **`Close` flushes.** VMware's library syncs only at `Flush`; at `Close`
  it does not. LibreVDDK flushes at `Close` as well (`fdatasync` over HotAdd,
  the flush message over NBDSSL and NBD), and `Close` returns an error when
  that flush fails. Over HotAdd the disk is detached all the same.
- **`Flush` and `Close` after a failed write** (NBDSSL and NBD). VMware's
  library returns 0 from both, without sending anything, although data it
  had already written was lost. LibreVDDK returns the first error of the
  handle from both. A program that relies on `Flush` to know its copy is
  stored is told the truth.
- **Errors during a write** (NBDSSL and NBD). A full datastore answers 8
  and a lost connection 14009, as in VMware's library (NET-A002);
  LibreVDDK answers any other refusal by the host with 7. After a failed
  write the host ends the session; LibreVDDK then answers later writes with
  14009 and a read with 1.
- **A full datastore during a HotAdd write.** With both libraries ESXi
  stops the worker VM with an out-of-space question, and no call returns
  an error (HOTADD-A003). VMware's library checks nothing beforehand.
  LibreVDDK compares the room a thin disk or a delta may still need with the
  datastore's free space before it attaches the disk, and does not use
  HotAdd when the disk may not fit: the open moves on to NBDSSL or NBD if
  listed, or fails with 8 (`OpenVDDK.hotadd.write.spaceCheck`).
- **A device removed from the worker during a HotAdd write.** Both
  libraries answer the write with 8, the code the kernel's `ENOSPC` maps to;
  LibreVDDK's log says the device may be gone. VMware's `Close` then returns
  0 and leaves the disk attached until a `Cleanup`; LibreVDDK's `Close`
  detaches it by its journal record, and reports a detach that fails.
- **A written disk the worker claims.** Closing the device lets the
  worker's udev see what was written. When something on the worker then
  claims the disk (LVM, MD, a mount), LibreVDDK leaves it attached, with its
  journal record, for review, instead of pulling it away.
- **`WriteAsync` over NBDSSL and NBD.** Both libraries return
  `VIX_ASYNC` at once, keep several write requests in flight and call back
  on a thread of their own. VMware's library ran every callback of an open on
  one thread; LibreVDDK runs them on its library threads, not always the
  same one. Before 26.11.28 LibreVDDK wrote on the calling thread and
  called back before it returned.
- **Change tracking.** A write over HotAdd ends the disk's changed block
  tracking with both libraries; over NBDSSL and NBD it is kept
  (HOTADD-A004).

## Performance-related behaviour

- **NBDSSL on a reader without AES instructions.** Some virtual machines
  are not given AES instructions. ESXi accepts only AES ciphers for
  NBDSSL; without the instructions LibreVDDK decrypts with its own software
  AES, and VMware's library with the OpenSSL code it uses (NBD-0023); NBD
  is not affected. With ESXi 8.0, LibreVDDK's NFC connections use
  TLS 1.3 (AES-128-GCM); VMware's library offers only TLS 1.2 (the host
  chooses AES-256-GCM). From 0.7.2, on a CPU without AES instructions,
  LibreVDDK logs a warning at Open over NBDSSL and asks ESXi 6.7 and 7.0 for
  AES-128-GCM, which its software AES decrypts more quickly. Give a
  reader VM the host's CPU features (for example libvirt's
  `host-passthrough` or `host-model` CPU mode; generic models such as
  QEMU's `qemu64` hide AES).
- **NBD compression flags.** With `skipz` the host leaves zero data out of
  what it sends (NBD-0024).
  VMware's library asks for it when the application opens with `skipz`, and
  so does LibreVDDK, as OpenVDDK has since 0.7.2 (NET-0004; 0.7.1 and earlier read the disk
  whole). `zlib` and `fastlz` are accepted and read whole. Migratekit asks
  for `skipz`.
- **QueryAllocatedBlocks.** Both libraries open one NFC session to the ESXi
  host per query. When the host has no VMkernel adapter selected for
  vSphere Backup NFC, both connect to the host by name, so a slow DNS
  server adds its delay to every call.
- **A slow DNS server.** VMware's library looks names up inside `Open`
  (four lookups per `Open` in our tests), so on a worker whose first DNS
  server does not answer each of them waits for the resolver's timeout.
  LibreVDDK's `Open` uses the connection's vCenter session and looks no name
  up (HOTADD-0043).
- **Read-ahead.** After two sequential reads on a handle, the library reads
  ahead in 2 MiB blocks, up to 8 in flight per open disk (about 16 MiB of
  memory per disk). The look-ahead grows with the length of a sequential
  run, so short reads such as CBT extents are read exactly as asked. See
  `OpenVDDK.hotadd.readAheadKB` and `readAheadDepth` in `README.md`. When
  the application works between reads (hashing, writing), the next blocks
  are read meanwhile. LibreVDDK uses CPU for it, as the read-ahead copies
  through its buffers.
- **Reading one block at a time from storage that answers each read
  slowly.** Lab tests with a fixed delay per read showed several things
  (HOTADD-0055):
  - For an application that reads a disk front to back one block at a time,
    LibreVDDK's read-ahead keeps several blocks in flight.
  - On a list of short extents with gaps between them (a thin disk read
    allocated-blocks-only), the read-ahead starts over after each gap and
    adds much less.
  - With both libraries, a larger read per call raises the rate, because
    one call reaches the disk as several requests in flight together. Several
    threads reading the same handle raise it too.
  - Several threads on one HotAdd handle returned the right bytes with both
    libraries.
- **One connection over NBD or NBDSSL from slow storage.** A single
  connection is limited by how ESXi serves one session. Several
  connections (several handles on the disk) raised the rate with both
  libraries (NBD-0026).
- **While the worker is reconfigured** (a disk attached or detached), each
  open disk keeps at most one read in flight, because ESXi completes the
  reconfigure only after the I/O in flight on the worker's disks has
  drained. See `OpenVDDK.hotadd.reconfigureReads`.

## Messages

- **Error texts** returned by `GetErrorText` are our own wording; the codes
  are VMware's.
- **A wrong vCenter thumbprint.** Both libraries fail `Open` with 1. Only
  LibreVDDK's log line names the cause: "certificate thumbprint does not
  match the pinned value". VMware's library gives only the generic text
  for code 1, and nbdkit then lists several possible causes.
- **The host ends an NFC session during a read** because its NFC memory
  is full (too many sessions at once, or 2 MiB buffers; NBDSSL and NBD).
  Both libraries fail the read with 1 (OpenVDDK from 0.7.5; 0.7.4 answered
  14009). VMware's library logs only `NFC_SESSION_ERROR`; LibreVDDK logs
  once per disk that the host's NFC memory is the likely cause, and what to
  do about it (NBD-0033).
- **Log lines** start with the call's name as VMware's library logs it,
  without the `VixDiskLib: ` that VMware's library puts before it, or with
  the text for a line that belongs to no call. The per-disk statistics at
  `Close` and the summary at `Disconnect` use VMware's labels, so existing
  log searches keep working. A message that no callback takes goes to
  `<temporary directory>/librevddk-<user>/librevddk-<pid>.log`.
- **Identification to vCenter.** The library identifies itself as
  `LibreVDDK/<version> (VixDiskLib 8.0.3 compatible) <program>` in vCenter's
  session list.
