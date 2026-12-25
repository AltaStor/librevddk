# NET-A005 — VMware's library on WriteMetadata, Shrink and Defragment

- **Why:** the three calls answered 6 on a disk open for writing (D-A001). D-A015 gives them the reference's behaviour.
  This record holds that behaviour over NBD and HotAdd.
- **Reference:** VMware VDDK 9.1 (`libvixDiskLib.so.9.1.0.0`, SHA-256 `c955e08f…`), the reference for writes (D-A001).
- **Environment:**
  - vCenter 8.0.3 build 24022515, ESXi 8.0.3 build 24022510, the host host1;
  - the VM vm1, powered off, with a 64 MiB thin flat disk on VMFS made for the test and made again between runs;
  - over NBD the program ran in a container outside vSphere, over HotAdd on a worker VM of the same host.
- **Method:**
  - `vixedit`, a lab program that runs a list of calls on one disk and prints each answer;
  - the disk's descriptor downloaded before and after each run;
  - over NBD, tcpdump on port 902, decoded as for NET-A001. Shrink and Defragment were captured alone, with pauses of
    2 s around them.
- **Date:** 2026-12-25. **Evidence:** the programs' output, the captures and the descriptors, kept privately.
- **Public basis:** VDDK's API reference says that `WriteMetadata` updates a key or creates it, and that `Shrink` and
  `Defragment` apply to hosted, sparse disks only.

## WriteMetadata over NBD

- **On the wire:** one type 10 request, the message that sets the content ID (NET-A001): u64 file handle, u32 key
  length, u32 value length, then the key and the value. The reply is 16 zero bytes. A request took about 15 ms.
- **In the descriptor:** a line `ddb.<key> = "<value>"`, in key order. The metadata calls of the same handle and of a
  new open return it.
- **Content ID:** unchanged. A `longContentID` the program sets stays until the first `Write` of an open, which sets a
  new one.
- **No key is protected:** `uuid`, `adapterType`, `geometry.heads`, `toolsVersion` and `longContentID` were all changed.
- **A delta:** the key is set in the delta's descriptor and the base's stays as it was. Once the snapshot is removed the
  base has the delta's value.

| Input | Answer | Afterwards |
|---|---|---|
| a NULL key or value | 3, also on a read-only handle | nothing was sent |
| a read-only handle | 11 | nothing was sent |
| quotation marks, a backslash or UTF-8 in the value | 0 | read back unchanged on a new open |
| spaces at the end of a value | 0 | gone on a new open |
| a key with `=` | 0 | on a new open the key ends before the `=` |
| a line break in the value | 0 | **the disk no longer opens: 1; vCenter refused to delete it as corrupted** |
| an empty key or an empty value | 1 | the host ended the session |
| a value of 4000 to 8000 bytes, key of 20 bytes | 0 | read back unchanged |
| a value of 8171 bytes or more, key of 20 bytes | 1 | the host ended the session |

- The limit is for one call: five values of 3000 bytes each were taken on one disk.
- **After the host ended the session** every call on the handle answers 1, `Write` included, and `Flush` and `Close`
  answer 0. The host sends the classic end-of-session frame, as after a failed write (NET-A002). The keys set before
  are in the descriptor.

## WriteMetadata over HotAdd

- It answers 0, also for an empty key or value, and the metadata calls of the same handle return the new value.
- **The value does not reach the disk.** After `Close` a new open does not have the key (16052), and a changed key has
  its old value. The descriptor on the datastore has neither.
- NULL and a read-only handle answer 3 and 11, as over NBD.
- One run set, on one handle, a value with a line break and then one of 9000 bytes. That call and every later
  `WriteMetadata`, `Write` and `Close` answered 16000, and the disk stayed attached to the worker until it was detached
  by hand. Which of the two values caused it was not established; three values of 3000 bytes caused no error.

## Shrink and Defragment

Over NBD on the base and on a delta, and over HotAdd on the base, each with and without a progress function:

- both answer 0 on a disk open for writing and 11 on a read-only handle;
- the progress function is never called;
- over NBD nothing is sent to the host;
- nothing changes: a region of zeros that `QueryAllocatedBlocks` listed before is listed after, and the data reads back.

## Not observed

- Hosts older than 8.0.3, and a direct connection to an ESXi host.
- NBDSSL with VMware's library. The candidate was compared over both (NBD-A008).
