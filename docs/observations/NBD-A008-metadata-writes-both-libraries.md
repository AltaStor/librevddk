# NBD-A008 — WriteMetadata, Shrink and Defragment, LibreVDDK against VDDK 9.1 (D-A015)

- **Why:** D-A015 gives the three calls the behaviour of VMware's library on a disk open for writing (NET-A005). Both
  libraries ran the same steps, over NBD, NBDSSL and HotAdd. The Windows library ran the steps over NBD and NBDSSL.
- **Libraries:**
  - the candidate: the change of D-A015 on LibreVDDK 26.12.25, as the Linux library and as `vixDiskLib.dll`;
  - VMware VDDK 9.1 (`libvixDiskLib.so.9.1.0.0`, SHA-256 `c955e08f…`).
- **Environment:** that of NET-A005. The disk was made again before each run over NBD and NBDSSL. The Windows library ran
  on winhost2: Windows Server, build 26100, a Hyper-V host and not a VMware VM.
- **Consumer:** `vixedit`, built once for each library, for Windows in the Windows build container.
- **Date:** 2026-12-25. **Evidence:** the programs' output, the libraries' logs and the descriptors, kept privately.

## NBD and NBDSSL

One list of steps over eight opens of the disk, 71 lines of output:

- keys set, changed and read back, on the same handle and on a new open: quotation marks, a backslash, UTF-8, `=` in
  a key, a value of 4000 bytes, `toolsVersion` and `adapterType`;
- an empty key, an empty value and a value of 9000 bytes, each of which makes the host end the session, with more calls
  after it;
- `Shrink` and `Defragment` with and without a progress function, before and after writes;
- NULL arguments, and the calls on a read-only handle.

VMware's library ran the list over NBD, the candidate over NBD and NBDSSL.

| Check | Result |
|---|---|
| every return code, value, key list and progress count, and the data read back | equal over both transports, except the line below |
| `ReadMetadata` of an empty key after the host ended the session | the candidate 16052, VDDK 9.1 1: the candidate does not ask the host for an empty key (D-A013) |
| the descriptor after the run, without its UUID and content IDs | byte-identical |

**Allocation of new writes.** In one run `QueryAllocatedBlocks` listed the last 2048 sectors of a write later than in
the others. Both libraries show this: six writes of 8192 sectors each, queried before and after `Flush`, gave the same
twelve lists in both. Before `Flush` the last write had 6144 sectors listed, after it 8192.

**A snapshot delta,** candidate only, over NBDSSL: two keys and 1 MiB written to the delta read back on a new open. The
base's descriptor did not change. After the snapshot was removed the base had both keys. VDDK 9.1 does the same
(NET-A005).

## HotAdd

One list of steps on a worker, 33 lines of output: identical. Both libraries used HotAdd.

- `WriteMetadata` answers 0 and the value reads back on the handle. On a new open a new key is missing (16052) and a
  changed key has its old value.
- The descriptor on the datastore had none of the values after either library's run.
- Both libraries detached the disk.

## Data not flushed

When the host ends the session over a key and data was written before it without `Flush`, VDDK 9.1 returns 0 from
`Flush` and `Close`. The candidate returns 14009 from both, as after a failed write (D-A002). A `Write` on such a
handle answers 14009 with the candidate and 1 with VDDK 9.1. The candidate was run through its Go package and as the
Windows and the Linux library (below).

## The Windows library

`vixDiskLib.dll` and the Linux library of the same source ran the same lists at the same time, through vCenter, each run
on a new disk of its own.

| Check | Result |
|---|---|
| the list of 71 lines above, over NBD and over NBDSSL | the Linux library's answers, except one allocation list (below) |
| the same answers next to those of VDDK 9.1 on Linux | equal, except the line on the empty key above |
| the descriptor after each run, without its UUID, content IDs and file names | identical to the Linux library's and to the one VDDK 9.1 left on Linux |
| a list of 30 lines over NBDSSL: the host ends the session over an empty or a too long value, with and without data that was not flushed | the Linux library's answers: 14009 from `Flush`, `Write` and `Close` with such data, 0 from `Flush` and `Close` without it |
| data flushed before the host ended the session, read back on a new open | equal |
| VDDK 9.1 on Linux reading the disk the DLL wrote over NBDSSL | every key and all data as written |
| `hotadd:nbdssl:nbd` as the transports | one log line says that HotAdd is not part of the Windows build; the key is stored over NBDSSL |

In the NBDSSL run on Linux `QueryAllocatedBlocks` before `Flush` listed 4096 sectors of the last write, in the other runs
8192. This is the difference described under "Allocation of new writes".

## The Go package

A program with the Go package of the candidate, built with cgo off, on the same disk through vCenter:

| Check | NBDSSL and NBD | HotAdd, on a worker |
|---|---|---|
| `WriteMetadata` of a new and of a changed key, read back on the same disk | the new values | the new values |
| the new key on a new open | the new value | `ErrDiskKeyNotFound`; the descriptor has neither key |
| a value with a NUL byte | `ErrInvalidArg` | `ErrInvalidArg` |
| on a disk open for reading | `ErrFileReadOnly` | `ErrFileReadOnly` |
| an empty value after `Flush` | `ErrFail`; `Flush` and `Close` return nil | not run |
| an empty value after a write without `Flush` | `ErrFail`; `Flush`, `WriteAt` and `Close` return `ErrHostConnRefused` | not run |

1 MiB written before the keys read back equal on the new open.

## Not observed

- A line break in a value with the candidate: with VDDK 9.1 it left a disk that did not open (NET-A005), and the
  candidate sends the same message.
- VDDK 9.1 for Windows in these calls: the Windows library was compared with VDDK 9.1 on Linux.
- Hosts older than 8.0.3, and a direct connection to an ESXi host.
