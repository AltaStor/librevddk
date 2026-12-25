# LibreVDDK developer guide

This guide is for people writing a program that reads VMware virtual disks
through LibreVDDK, or writes one back: a backup tool, a migration tool, a
scanner, a restore. It describes
the library's C interface, which is the VixDiskLib 8 interface that
existing tools already use, and how LibreVDDK behaves behind it. Go programs
also have LibreVDDK's Go package, which follows the C interface (see "Go
programs" below).

A program written against this interface, as the examples in this kit are,
runs with LibreVDDK and with VMware's VDDK 8.0.3 alike: the function names,
structures, constants and error codes are the same. Where the two libraries
answer differently, `KNOWN-DIFFERENCES.md` says how and why.

LibreVDDK reads disks. It writes only the current disk of a powered-off VM,
and only once writes are switched on outside the program (see "Writing"
below).

## Contents

1. Building and linking
2. The life of a program
3. Connecting to a VM's disks
4. Reading
5. Asynchronous reads
6. Which parts of a disk hold data
7. Disk information and metadata
8. Closing, and after a crash
9. Transports
10. Threads and callbacks
11. Errors
12. Writing
13. Functions and their status
14. Writing a program that runs with both libraries
15. The examples

## 1. Building and linking

The kit's `include/` directory has two headers:

- `vixDiskLib.h` is the one to include. It declares the functions and
  types, and adds the `VIX_E_*` error names, `VIX_SUCCEEDED`/`VIX_FAILED`
  and the basic type names (`Bool`, `uint32`, ...) that VixDiskLib programs
  use. If another header of your program defines those basic type names
  already, define `OPENVIX_NO_BASIC_TYPES` before including it.
- `openvix/vixdisklib_abi.h` holds the declarations alone; `vixDiskLib.h`
  includes it.

Neither header contains VMware code: both were written for OpenVDDK from
the facts of the public interface (names, types, values, order of fields).

The library is `lib/libvixDiskLib.so.8.0.3`, with the links
`libvixDiskLib.so.8` and `libvixDiskLib.so`. Link with `-lvixDiskLib`:

```sh
cc -std=gnu11 -I KIT/include -o myprog myprog.c -L KIT/lib -lvixDiskLib
```

or through pkg-config, with the kit's `lib/pkgconfig` on the search path:

```sh
export PKG_CONFIG_PATH=KIT/lib/pkgconfig
cc -std=gnu11 -o myprog myprog.c $(pkg-config --cflags --libs librevddk)
```

The module is `librevddk` only. A build line written for OpenVDDK's module `openvddk` names
`librevddk` instead.

At run time the program finds the library through its run path (the
examples use `$ORIGIN/../lib`), `LD_LIBRARY_PATH`, or the system's library
directories. The library runs on Linux x86-64 with glibc 2.28 or newer; it
is tested on Enterprise Linux 8 and 9.

Programs that load the library at run time with `dlopen` work as well; the
VDDK plugin of nbdkit, which virt-v2v uses, loads LibreVDDK unchanged.
Loading the library starts no threads, so a program may load it, fork, and
initialise it in the child, as nbdkit does.

### Installing for an existing program

An existing program finds the library by one of these names:

| The program | Looks for |
|---|---|
| Built against VDDK 8.0.3, or against this kit | `libvixDiskLib.so.8.0.3`: the kit's file |
| Built against another VDDK release | That release's full file name, for example `libvixDiskLib.so.7.0.3` for VDDK 7.0.3: each VDDK library carries its full version as its name (SONAME), and a program built against it asks for exactly that name |
| Loads the library at run time, such as nbdkit's VDDK plugin and virt-v2v | `lib64/libvixDiskLib.so.8` under the directory it is given (`libdir=`), and lower versions (`libvixDiskLib.so.7`, ...) if that is missing |

`readelf -d PROGRAM | grep libvixDiskLib` shows the name a program was
built against; for a running process, `grep -m1 libvixDiskLib
/proc/PID/maps` shows the file it actually loaded.

With the kit unpacked in `/opt/librevddk`, these commands create the names
that are missing; run only the ones your program needs:

```sh
K=/opt/librevddk
# a program built against VDDK 7.0.3
ln -s libvixDiskLib.so.8.0.3 $K/lib/libvixDiskLib.so.7.0.3
# a tool that loads the library by major version and knows only VDDK 7
ln -s libvixDiskLib.so.8.0.3 $K/lib/libvixDiskLib.so.7
# a tool that expects VDDK's directory layout (lib64/ under libdir=/opt/librevddk):
# the kit carries this link; recreate it only in a copy that lost it
ln -s lib $K/lib64
# tell the program where the library is (or add $K/lib to /etc/ld.so.conf.d/ and run ldconfig)
export LD_LIBRARY_PATH=$K/lib
```

These links are a workaround, not a compatibility claim: under any name,
LibreVDDK behaves as VDDK 8.0.3 (D-0047). An nbdkit older than its VDDK 8
support (added upstream in November 2022) looks only for
`libvixDiskLib.so.7` and older, and needs the second link.

Alternatively, replace the file in an existing VDDK directory: keep a copy
of VMware's file, then copy the kit's library over the file that the
directory's links point to (for VDDK 7.0.3, `lib64/libvixDiskLib.so.7.0.3`).
The existing links stay valid, and the other files of VMware's directory
are not used by LibreVDDK. Restart every process that uses the library.

A program built against VDDK 7 initialises the library with version 7;
LibreVDDK accepts every version up to 8.0. It provides the same symbol
versions as VMware's libraries (`VIXDISKLIB_1.0` to `VIXDISKLIB_6.8`), so
the program's references resolve. LibreVDDK is tested against vSphere 6.7,
7.0.3 and 8.0.3.

LibreVDDK gives such a program VDDK 8.0.3's answers. The one difference to
VDDK 7.0.3 found while it was compared (until 26 October 2026; it is no
longer used as a reference): over HotAdd, 7.0.3 also reports a BIOS geometry
(in `GetInfo` and as three `geometry.bios*` metadata keys); 8.0.3 and
LibreVDDK report none. A program built against VDDK 7.0.3 was run this way,
through a `libvixDiskLib.so.7.0.3` link, and nbdkit through a
`libvixDiskLib.so.7` link alone (NBD-0017).

### Windows

The Windows developer kit, `librevddk-devkit-<version>-<commit>-windows-x64.zip`, has the same headers in
`include\`, the DLL in `bin\vixDiskLib.dll`, and in `lib\` the import library `vixDiskLib.lib` and the module
definition file `vixDiskLib.def` it is made from (D-A007).

- **Linking.** Link with `lib\vixDiskLib.lib`, as with VMware's import library; the program then binds every
  function by name. With mingw-w64:

  ```sh
  x86_64-w64-mingw32ucrt-gcc -std=gnu11 -I KIT/include -o myprog.exe myprog.c KIT/lib/vixDiskLib.lib
  ```

  The examples build with `make WINDOWS=1 CC=x86_64-w64-mingw32ucrt-gcc` in `examples\`; the kit's build checks
  that they build against the kit alone and need only `vixDiskLib.dll` and Windows. The import library is made
  by GNU dlltool. MSVC's `lib.exe /def:vixDiskLib.def /machine:x64 /out:vixDiskLib.lib` makes one from the same
  file; the project tests only the kit's own.
- **Layout.** On Windows the header packs its structures to 4 bytes, as VMware's Windows header does, and
  `long` has 4 bytes: `VixDiskLibConnectParams` has 116 bytes, and the blocks of a `VixDiskLibBlockList` start
  at offset 4. Do not compile against the header with other packing.
- **Paths.** Pass local paths, such as the configuration file for `InitEx`, as UTF-8, as VMware's library
  expects them: VDDK 9.1 for Windows ends the process on a path whose bytes are not UTF-8, and LibreVDDK does not
  find such a file (ABI-A002). `main`'s `argv` is in the ANSI code page; convert it, or take the arguments with
  `GetCommandLineW` and `WideCharToMultiByte(CP_UTF8, ...)`.
- **Functions.** Only the 43 public functions of VDDK 8.0.3 are exported. A program that imports any other
  function of VMware's DLL does not start with this one; look such a function up with `GetProcAddress`, which
  returns NULL here, if the program should run with both.
- **At run time.** The program finds `vixDiskLib.dll` in its own folder, on `PATH`, or where it loads it from
  with `LoadLibrary`. The DLL needs only Windows: no Visual C++ runtime and no other DLL of its own. It stays
  loaded once loaded, and the Go runtime inside it starts at load, so there is no fork rule on Windows.

### Go programs

A Go program has two ways to the library: LibreVDDK's Go package, which builds the library's code into the program,
and the C library through cgo, as with VMware's library.

**The Go package** (D-A011) suits a program written for LibreVDDK. It needs no cgo, no C toolchain and no library
file at run time, and the process has one Go runtime. It needs Go 1.26 or later.

```go
import librevddk "github.com/AltaStor/librevddk/go"
```

`go get github.com/AltaStor/librevddk@v0.YY.MDD` takes release `YY.MM.DD`; the month and day are one number
without a leading zero, so release 27.01.05 is `v0.27.105`. The package's interface may change from one release to
the next while its version is 0. `go doc github.com/AltaStor/librevddk/go` describes it.

```go
if err := librevddk.Init(librevddk.Options{ConfigFile: "/etc/myapp/vddk.conf", Log: logf}); err != nil {
	return err
}
defer librevddk.Exit()
conn, err := librevddk.Connect(librevddk.ConnectParams{
	Server: "vcenter1", Thumbprint: thumbprint, User: user, Password: password,
	VM: "vm-123", Snapshot: "snapshot-45", Transports: []librevddk.Transport{librevddk.HotAdd, librevddk.NBDSSL},
})
if err != nil {
	return err
}
defer conn.Close()
disk, err := conn.Open("[datastore1] vm1/vm1.vmdk", 0)
if err != nil {
	return err
}
defer disk.Close()
_, err = io.Copy(out, io.NewSectionReader(disk, 0, disk.Size()))
```

- **The same library.** Each call keeps the rules of the C call it corresponds to (CONTRACT.md §11.3): the same
  configuration file and environment variables, the same messages, and on failure an error that carries the code a C
  program gets (`errors.Is(err, librevddk.ErrFileReadOnly)`). This guide's sections on transports, configuration and
  logs apply as they stand.
- **Reads and writes** are calls that return when they are done. Call `ReadAt` and `WriteAt` from several goroutines
  to keep the host busy; there is no `ReadAsync`. Offsets are bytes. A read past the end returns the part inside
  the disk and `io.EOF`, as `io.ReaderAt` does; a write takes whole sectors of 512 bytes.
- **Writes** are switched on outside the program, as for a C program (section 12). The zero values read: a disk is
  opened for writing only with `librevddk.OpenWrite`, on a connection made with `Writable: true`.
- **Metadata.** `Metadata` and `MetadataKeys` read it, and `WriteMetadata` sets a key of a disk open for writing, with
  the limits of the C call: over HotAdd the value is gone once the disk is closed, and a line break in it can leave
  a disk that no longer opens (section 12).
- **Messages** go to `Options.Log`, from the library's goroutines too; without it they go to the library's own log
  file.
- **One library in the process.** `Init` and `Exit` are for the process, as `InitEx` and `Exit` are. A program
  that also loads the C library has two libraries that know nothing of each other.

**Through cgo** a Go program uses the C library as it would use VMware's: include `vixDiskLib.h`, link with
`-lvixDiskLib` or through pkg-config on Linux, and with `vixDiskLib.lib` on Windows. This suits a program that must
also run with VMware's library.

- **Two Go runtimes.** The library runs a Go runtime of its own, and both runtimes stop goroutines with SIGURG.
  On Linux the library's runtime starts at the first call into the library, after the program's runtime has
  installed its SIGURG handler. The library then calls both handlers for each SIGURG, so the program's
  collections and scheduling keep working (D-A009). LibreVDDK 26.11.29 and OpenVDDK 0.7.5 do not: there a Go
  program hangs in its first garbage collection that meets a goroutine in a loop without a function call.
- **Your own SIGURG handler**, in C or through `os/signal`, also receives the library's SIGURG signals, which
  carry nothing to read. Install it before the first call into the library; one installed later replaces the
  library's handler, and the library's goroutines then stop only at function calls.
- **Message callbacks** receive a `va_list`, which Go cannot take. Write the callback in C, format the message
  with `vsnprintf`, and pass the line to a Go function exported with `//export`.
- **Buffers** of `ReadAsync` and `WriteAsync` must be C memory, such as from `C.malloc`: the library uses them
  after the call returns, and cgo forbids C to keep a Go pointer. `Read` and `Write` may take Go memory.

## 2. The life of a program

```text
VixDiskLib_InitEx            once per process
  VixDiskLib_AllocateConnectParams, fill in the fields
  [VixDiskLib_PrepareForAccess]
  VixDiskLib_ConnectEx       one connection per VM and snapshot
    VixDiskLib_Open          one handle per disk
      VixDiskLib_GetInfo, VixDiskLib_GetTransportMode
      VixDiskLib_Read / VixDiskLib_ReadAsync + VixDiskLib_Wait
      VixDiskLib_QueryAllocatedBlocks, VixDiskLib_ReadMetadata
    VixDiskLib_Close
  VixDiskLib_Disconnect
  [VixDiskLib_EndAccess]
  VixDiskLib_FreeConnectParams
VixDiskLib_Exit              once, at the end
```

`VixDiskLib_InitEx(8, 0, log, warn, panic, libDir, configFile)` starts the
library. The three callbacks receive the library's messages; any of them
may be `NULL`. A message whose level has no callback goes to the next one
(panic, then warn, then log), marked with its level; a message no callback
takes is written to the library's own file,
`<temporary directory>/librevddk-<user>/librevddk-<pid>.log`. `libDir` may be
`NULL`. `configFile` names an optional configuration file; its keys are
described in `OPERATIONS.md` ("Configuration").

`VixDiskLib_Exit` closes every disk and connection that is still open and
ends the library's work. No callback runs after it returns.

## 3. Connecting to a VM's disks

```c
VixDiskLibConnectParams *p = VixDiskLib_AllocateConnectParams();
p->vmxSpec = "moref=vm-NNNN";              /* the VM's managed object ID */
p->serverName = "vcenter.example.com";
p->thumbPrint = "AA:BB:...";               /* vCenter's certificate */
p->credType = VIXDISKLIB_CRED_UID;
p->creds.uid.userName = "backup@vsphere.local";
p->creds.uid.password = password;
p->port = 443;

VixDiskLibConnection conn;
err = VixDiskLib_ConnectEx(p, TRUE, "snapshot-NNNN", "hotadd:nbdssl", &conn);
```

- **vCenter.** The connection goes to vCenter, which tells the library
  where the VM and its disks are. The user needs the privileges listed in
  `OPERATIONS.md`.
- **Thumbprint.** The thumbprint of vCenter's certificate, which the
  library checks before it sends the password. LibreVDDK accepts SHA-1 or
  SHA-256 in hex, with or without colons.
- **Read-only.** Pass `TRUE` for `readOnly`, and open disks with
  `VIXDISKLIB_FLAG_OPEN_READ_ONLY`. To write, see section 12.
- **Snapshot.** Read a running VM at a snapshot: create the snapshot
  through vCenter first, pass its ID (`snapshot-NNNN`), and open the disk by
  the file name the snapshot lists for it. A powered-off VM can also be read
  without a snapshot (`NULL`).
- **Transports.** The fourth argument lists the transports the library
  may use, in order of preference, separated by colons (section 9).
- **The strings belong to you.** The library copies what it needs. Before
  `VixDiskLib_FreeConnectParams`, set the pointers you filled in back to
  `NULL`, as the examples do, so the library does not free your memory.

`VixDiskLib_PrepareForAccess(p, "my-backup-tool")` asks vCenter not to
relocate the VM (move it to another host or datastore) while you read it,
and `VixDiskLib_EndAccess` with the same name allows it again; use the pair
around a backup, as with VMware's library.

## 4. Reading

```c
VixDiskLibHandle disk;
err = VixDiskLib_Open(conn, "[datastore1] vm/vm.vmdk",
                      VIXDISKLIB_FLAG_OPEN_READ_ONLY, &disk);
err = VixDiskLib_Read(disk, startSector, numSectors, buffer);
```

- Positions and lengths are in sectors of `VIXDISKLIB_SECTOR_SIZE` (512)
  bytes; the buffer holds `numSectors * 512` bytes.
- `VixDiskLib_GetInfo` gives the disk's capacity in sectors. A read that
  goes past it fails; nothing is read short and reported as complete.
- Reads of 1 MiB (2048 sectors) or more per call are a good size. With
  HotAdd, LibreVDDK reads ahead for programs that read in order.
- `VixDiskLib_GetTransportMode(disk)` returns the transport the disk was
  opened with: `"hotadd"`, `"nbdssl"` or `"nbd"`. The string belongs to the
  library.

## 5. Asynchronous reads

`VixDiskLib_ReadAsync(disk, start, count, buffer, callback, data)` starts a
read and returns `VIX_ASYNC`; the callback receives `data` and the result
when the read ends. `VixDiskLib_Wait(disk)` returns when every read of the
handle has ended and every callback has finished. `async-read.c` keeps
several reads in flight this way.

The rules, which hold for both libraries:

- the buffer stays untouched until its callback has run;
- the callback may run on a library thread, or on your thread before
  `ReadAsync` returns, when a read ends at once (a zero-length read, or one
  outside the disk); keep it short and thread-safe;
- a callback must not call `VixDiskLib_Wait` or `VixDiskLib_Close`: that
  hangs with both libraries. A synchronous `VixDiskLib_Read` inside a
  callback hangs VMware's library, so do not do that either;
- if `ReadAsync` returns anything other than `VIX_ASYNC` or `VIX_OK`, the
  read was not started and no callback will come.

## 6. Which parts of a disk hold data

`VixDiskLib_QueryAllocatedBlocks(disk, start, count, chunk, &list)` returns
the parts of a range that hold data, so a program can skip space that was
never written. Free the list with `VixDiskLib_FreeBlockList`.

- `chunk` is the granularity, in sectors: a power of two from
  `VIXDISKLIB_MIN_CHUNK_SIZE` (128 sectors, 64 KiB) to
  `VIXDISKLIB_MAX_CHUNK_SIZE`.
- `start` and `count` are multiples of `chunk`; one call covers at most
  `VIXDISKLIB_MAX_CHUNK_NUMBER` chunks. Anything else returns
  `VIX_E_INVALID_ARG`.
- A range that runs past the end of the disk is clipped to it; the last
  block may still be rounded up to a whole chunk, so stop reading at the
  capacity (`allocated-blocks.c` shows how).
- LibreVDDK asks the disk's ESXi host for the map over every transport, as
  VMware's library does, and returns the same blocks. If the host cannot be
  asked, it reports the whole range as allocated and logs the reason: never
  less than the disk holds.

## 7. Disk information and metadata

`VixDiskLib_GetInfo` returns a structure the library allocates; free it
with `VixDiskLib_FreeInfo`. It holds the capacity, the geometry, the
adapter type, the number of links in the disk's chain, the parent's file
name and the disk's UUID.

`VixDiskLib_GetMetadataKeys` and `VixDiskLib_ReadMetadata` fill a buffer
you pass. Call them first without a buffer: they return
`VIX_E_BUFFER_TOOSMALL` with the length needed; then call again with a
buffer of that length. The key list is a series of NUL-terminated keys,
ended by one more NUL. An unknown key returns `VIX_E_DISK_KEY_NOTFOUND`.
`disk-info.c` prints every key and value.

## 8. Closing, and after a crash

`VixDiskLib_Close` ends the use of a disk. With HotAdd it detaches the disk
from the worker VM; the snapshot can be removed after it returns.
`VixDiskLib_Disconnect` ends the connection.

If a program is killed while a disk is attached over HotAdd, the disk stays
attached to the worker. The next `VixDiskLib_Cleanup(p, &cleaned,
&remaining)`, or the next HotAdd `Open` of the same library on that worker,
detaches it; the `librevddk-admin` tool shows and clears what is left
(`ADMIN.md`).

On a disk open for writing, `Close` first flushes what was written and
returns an error when that fails (section 12). A disk that was open for
writing when its program was killed is detached the same way, and its
content is undefined until the copy is run again.

## 9. Transports

| Transport | How the disk is read | Needs |
|---|---|---|
| `hotadd` | The disk is attached to the VM the program runs in (the worker) and read as a local device | A worker VM in the same vSphere, with access to the datastore; root |
| `nbdssl` | From the disk's ESXi host over the network, encrypted | Network access to the ESXi host's port 902 |
| `nbd` | The same, unencrypted | The same |

`VixDiskLib_ListTransportModes()` returns `hotadd:nbdssl:nbd`, VMware's
order without the `file` and `san` transports, which LibreVDDK does not
have.

The list passed to `ConnectEx` decides what may be used:

- the transports are tried in the order listed; `NULL` means
  `hotadd:nbdssl:nbd`;
- names count only when written exactly (`hotadd`, `nbdssl`, `nbd`, lower
  case, no spaces); `file`, `san` and unknown names are skipped, as
  VMware's library skips them for a vCenter or ESXi connection; a list with
  nothing usable, an empty string included, fails `ConnectEx` with
  `VIX_E_INVALID_ARG`;
- only listed transports are used: when HotAdd cannot be used for a disk,
  the next listed one is tried, and the log says why;
- NBDSSL becomes clear-text NBD only when the list has `nbd` after `nbdssl`
  and the ESXi host refused encryption for the data. A program that wants
  encryption in every case lists `nbdssl` without `nbd`;
- a disk opened for writing uses only the listed transports whose write
  switch is on, and never moves from NBDSSL to NBD (section 12).

The requirements of each transport (the worker VM for HotAdd, privileges,
network ports) are in `OPERATIONS.md`.

## 10. Threads and callbacks

The library is built for programs with several threads. Each function
belongs to one of four classes:

| Class | Functions | Meaning |
|---|---|---|
| global | `Init`, `InitEx`, `Exit`, `Cleanup` | one at a time in the process |
| per connection | `Open`, `Disconnect` | one at a time per connection |
| per disk | `Read`, `ReadAsync`, `Write`, `WriteAsync`, `Flush`, `Wait`, `Close`, `GetInfo`, `QueryAllocatedBlocks`, `ReadMetadata`, ... | one at a time per disk handle |
| any | the rest | any thread, any time |

Different disks can be read in parallel from different threads. To keep
several reads of one disk in flight, use `ReadAsync` rather than several
threads calling `Read` on the same handle.

The message callbacks given to `InitEx`:

- run on the thread that produced the message, possibly a library thread;
- receive a format and arguments that are valid only during the call;
- must not call back into the library: messages produced inside a callback
  are dropped, `Init`/`InitEx` called from a callback return
  `VIX_E_OBJECT_IS_BUSY`, and `Exit` called from a callback is ignored;
- never run after `Exit` has returned.

## 11. Errors

Every function that can fail returns a `VixError`, `VIX_OK` (0) on success.
`VIX_ERROR_CODE(err)` gives the code to compare with the `VIX_E_*` names,
and `VixDiskLib_GetErrorText(err, NULL)` a text to show, freed with
`VixDiskLib_FreeErrorText`. The codes you are most likely to meet:

| Code | Name | Typical cause |
|---|---|---|
| 3 | `VIX_E_INVALID_ARG` | An argument outside the rules (for example a chunk size that is not a power of two), or `Open` without the read-only flag on a read-only connection |
| 6 | `VIX_E_NOT_SUPPORTED` | A function or mode LibreVDDK does not provide (section 13), or `Open` without the read-only flag on a connection for writing while writes are off for every listed transport (section 12) |
| 7 | `VIX_E_FILE_ERROR` | A write or `Flush` the device or the ESXi host refused (section 12) |
| 8 | `VIX_E_DISK_FULL` | A write or `Flush` that ran out of space, or a HotAdd write open whose datastore may not hold the write (section 12) |
| 11 | `VIX_E_FILE_READ_ONLY` | A write call on a disk opened read-only (section 12) |
| 13 | `VIX_E_FILE_ACCESS_ERROR` | The disk is not a disk of the VM at that snapshot: a wrong path, or an independent disk, which snapshots do not capture; or a disk that may not be written (section 12) |
| 24 | `VIX_E_BUFFER_TOOSMALL` | The first call of the two-call pattern (section 7) |
| 1000 | `VIX_E_INVALID_HANDLE` | A handle that was closed or never opened |
| 13003 | `VIX_E_SNAPSHOT_NOTFOUND` | The snapshot does not exist |
| 14009 | `VIX_E_HOST_NETWORK_CONN_REFUSED` | The network connection to the ESXi host was lost (NBDSSL, NBD) |
| 16007 | `VIX_E_DISK_OUTOFRANGE` | A write that reaches past the end of the disk; nothing of it is written |
| 16052 | `VIX_E_DISK_KEY_NOTFOUND` | An unknown metadata key |
| 25000 | `VIX_ASYNC` | Not an error: `ReadAsync` or `WriteAsync` started the call |

Treat any other code as a failure of the call and show its text; the log
says more.

## 12. Writing

LibreVDDK writes a disk only when all of these hold:

- **Writes are switched on** for the transport, outside the program:
  `OpenVDDK.hotadd.write = "true"` (HotAdd) or `OpenVDDK.nbd.write =
  "true"` (NBDSSL and NBD) in the configuration file passed to `InitEx`, or
  `OPENVIX_HOTADD_WRITE=1` or `OPENVIX_NBD_WRITE=1` in the environment.
  They are off by default, so a program cannot turn them on by itself, and
  a host where nobody did stays read-only.
- **The connection is for writing:** `ConnectEx` with `readOnly` FALSE and
  no snapshot (`snapshotRef` NULL).
- **The VM is powered off**, and the path is the disk's current top file:
  its delta when the VM has snapshots, its base disk otherwise. The disk is
  a flat, sparse or SEsparse disk, not independent, not a raw device
  mapping, not encrypted.

```c
err = VixDiskLib_ConnectEx(p, FALSE, NULL, "hotadd:nbdssl", &conn);
err = VixDiskLib_Open(conn, "[datastore1] vm/vm.vmdk", 0, &disk);
err = VixDiskLib_Write(disk, startSector, numSectors, buf);
/* ... every write checked ... */
err = VixDiskLib_Flush(disk);   /* only now is the data stored */
err = VixDiskLib_Close(disk);
```

- **Refusals.** With writes off, `Open` without the read-only flag fails
  with 6; on a read-only connection with 3; for a disk outside the rules
  above with 13, before any transport is tried.
- **Transports.** Only the listed transports whose switch is on are used,
  in the list's order. HotAdd gives way to the next one only when it cannot
  run on this machine, or when the disk's datastore may not hold the write
  (a thin disk or a delta on a nearly full datastore; with nothing writable
  after HotAdd, `Open` fails with 8). A write never moves from NBDSSL to
  clear-text NBD. A HotAdd write also needs the worker's disk ID settings
  and its LVM restricted, unless LVM is not installed (`OPERATIONS.md`).
- **Requests.** Offsets and lengths are in 512-byte sectors, as for reads.
  A write that reaches past the end of the disk fails with 16007 and
  writes nothing. `WriteAsync` returns `VIX_ASYNC`. Over NBDSSL and NBD it
  returns before anything is sent, and its callback runs on a library
  thread once the host has answered: keep the
  buffer unchanged until then, and wait for the callback of an earlier
  write before you start one that overlaps it, as the order of overlapping
  writes in flight is not defined. Over HotAdd the callback runs before
  `WriteAsync` returns. A refusal (a read-only handle, a NULL buffer, a
  range past the end) reaches the callback before `WriteAsync` returns.
  Do not call `Wait` or `Close` for a handle from one of its callbacks,
  and do not mix `Write` and `WriteAsync` on one handle.
- **Durability.** A `Write` that returned 0 is not yet stored. Call
  `Flush` and check it before you treat the copy as complete: only a
  successful `Flush` says that what was written before it is on the
  datastore. `Close` flushes too and returns an error when that fails.
- **Errors.** 8 means no space (the datastore, or over HotAdd a device
  removed from the worker), 7 another refusal by the device or the host,
  14009 a lost connection or, after a failed write over NBDSSL or NBD, any
  later write. Over NBDSSL and NBD, after a failed write or flush, `Flush`
  and `Close` keep returning the first error. On every transport, after an
  error the data written since the last successful `Flush` is undefined:
  run the copy again.
- **Metadata.** `WriteMetadata` adds or changes a key of a disk open for
  writing. Over NBDSSL and NBD the ESXi host stores it in the disk's
  descriptor at once. Over HotAdd it returns 0 but the value is gone once
  the disk is closed, as with VMware's library: open the disk again over
  NBDSSL to store it.
  - The text is sent as it is. Keep line breaks out of it: one in a value
    can leave a disk that no longer opens. Keep `=` out of keys.
  - An empty key or value, or more than about 8000 bytes together, makes
    the host end the session: the call returns 1 and the disk has to be
    opened again. Call `Flush` before `WriteMetadata` so that no data is
    lost with it.
- **`Shrink` and `Defragment`** return 0 and change nothing: they apply to
  hosted disks, not to a disk on a datastore. The progress function is not
  called.
- **Read-only.** On a disk opened read-only these three return
  `VIX_E_FILE_READ_ONLY` (11), as `Write` does.

VMware's library writes without any switch, also at a snapshot and into a
parent of a snapshot chain (which breaks the chain), and moves writes
between transports without telling the program. `KNOWN-DIFFERENCES.md`
lists every difference for writes.

## 13. Functions and their status

| Functions | Status |
|---|---|
| `InitEx`, `Init`, `Exit`, `ListTransportModes` | Provided |
| `AllocateConnectParams`, `FreeConnectParams` | Provided |
| `ConnectEx`, `Connect`, `Disconnect`, `PrepareForAccess`, `EndAccess`, `Cleanup` | Provided for VMs managed by vCenter |
| `Open`, `Close`, `GetInfo`, `FreeInfo`, `GetTransportMode` | Provided; opens for writing as section 12 says |
| `Read`, `ReadAsync`, `Wait`, `Flush` | Provided |
| `Write`, `WriteAsync` | Provided for the current disk of a powered-off VM, once writes are switched on (section 12) |
| `QueryAllocatedBlocks`, `FreeBlockList` | Provided |
| `GetMetadataKeys`, `ReadMetadata` | Provided |
| `GetErrorText`, `FreeErrorText` | Provided |
| `WriteMetadata` | Provided on a disk open for writing; stored over NBDSSL and NBD only (section 12) |
| `Shrink`, `Defragment` | Return 0 and change nothing on a disk open for writing, as VMware's library does (section 12) |
| `GetConnectParams` | Planned: returns `VIX_E_NOT_SUPPORTED` |
| `Create`, `CreateChild`, `Clone`, `Grow`, `Rename`, `Unlink`, `IsAttachPossible`, `Attach`, `SpaceNeededForClone`, `CheckRepair` | Not provided: these work on local disk files rather than disks of VMs in vSphere; they fail with an error, never with a false success |

## 14. Writing a program that runs with both libraries

- Include only `vixDiskLib.h` and use only the functions marked
  "Provided" above.
- Connect read-only, open read-only, read at a snapshot.
- To write, write only the current disk of a powered-off VM without a
  snapshot, check every `Write`, and call `Flush` and check it before
  `Close`. Such a program writes with both libraries; LibreVDDK also needs
  its switch (section 12).
- Pass the transport list you mean; do not rely on the default.
- Check every return code, and show `GetErrorText` for failures.
- Follow the callback rules in sections 5 and 10.
- Read `KNOWN-DIFFERENCES.md`: it lists every case found where the two
  libraries answer differently, for example a snapshot that does not exist
  (LibreVDDK returns 13003; VMware's library opens the disk's current file).

## 15. The examples

| Example | Shows |
|---|---|
| `read-disk.c` | The whole life of a program in one file: connect, open, read a disk in order, close |
| `disk-info.c` | The transport chosen, `GetInfo`, and every metadata key and value (the two-call pattern) |
| `allocated-blocks.c` | `QueryAllocatedBlocks` over a whole disk, and reading only the parts that hold data |
| `async-read.c` | Several reads in flight with `ReadAsync` and `Wait`, following the callback rules |

`make -C examples` builds them against the kit alone; `make -C examples
PKGCONFIG=1` builds them through pkg-config. All four take the same
connection options; run one without options to see them.
