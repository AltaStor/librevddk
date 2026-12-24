# NET-A004 — A disk's descriptor keys from its host: the key list and a snapshot chain

- **Why:** over NBDSSL and NBD the library read a disk's descriptors through vCenter's datastore file service, which
  needs two Datastore privileges that VMware's library does not need (HOTADD-A009). NET-0003 recorded the message
  VMware's library uses for one key. This record adds the message for the list of keys, and what the host answers for a
  disk with snapshots. D-A013 is built on it.
- **Reference:** VMware VDDK 9.1 (`libvixDiskLib.so.9.1.0.0`, SHA-256 `c955e08f…`).
- **Environment:**
  - vCenter 8.0.3 build 24022515, ESXi 8.0.3 build 24022510, the host host1;
  - the VM vm1, powered off: one 10 GiB thin flat disk `[datastore1] vm1/vm1.vmdk` on VMFS;
  - two snapshots taken for the test, so the current disk is the SE sparse delta `vm1-000002.vmdk` on the delta
    `vm1-000001.vmdk` on the base;
  - the programs on a Linux machine outside vSphere.
- **Method:**
  - **The key list.** `vixmeta`, the project's program for the metadata calls, linked with VMware's library, with the
    transport list `nbd`. It ran in a container, where tcpdump recorded the container's own traffic on port 902. A lab
    script reassembles both directions, skips the authentication service's TLS records and splits the clear-text NFC
    stream into classic and AIO frames, as for NET-A001. Two captures: the base disk at the first snapshot, one link;
    the current disk, three links.
  - **The chain.** A probe built on the library's own NFC client opened each file of the chain and asked the host for
    a list of keys (type 11), over NBDSSL and over NBD, with the ticket of a read and with the ticket of a write. The
    descriptor of each file was downloaded beside it, with the administrator's account, for comparison.
- **Date:** 2026-12-24. **Evidence:** the two captures and their decodes, the program's output, the probe's output and
  the descriptors, kept privately.

## The list of keys (AIO type 14)

`VixDiskLib_GetMetadataKeys` sent one type 14 request each time it was called. `vixmeta` calls it three times (without
a buffer, with one byte, with a buffer of the required length), and the capture holds three requests with three equal
replies: VMware's library keeps no copy of the list.

- **Request (12 bytes):** u64 file handle; u32 zero. Nothing follows.
- **Reply (12 bytes):** 8 zero bytes; u32 length of the list. The list follows as plain bytes: each key followed by a
  zero byte.

| Disk | Length | The list |
|---|---|---|
| the base, one link | 155 | `adapterType`, `deletable`, `geometry.cylinders`, `geometry.heads`, `geometry.sectors`, `longContentID`, `thinProvisioned`, `toolsInstallType`, `toolsVersion`, `uuid`, `virtualHWVersion` |
| the current disk, three links | 195 | `grain`, `longContentID`; `grain`, `longContentID`; then the eleven keys of the base |

- The keys are those of the descriptor's `ddb.` lines without the prefix, in byte order within a link.
- For a chain the host lists each link's own keys, the top link first, in one reply. A key that several links carry is
  listed once for each: `longContentID` three times here.
- `GetMetadataKeys` returned the list with one more zero byte at its end: 156 and 196 bytes. This is what NBD-0003
  saw from outside.

## One key (AIO type 11), through a chain

The layout is NET-0003's. What the host answers for a link that does not set a key was not recorded there.

The descriptor of each delta holds two `ddb.` lines, `grain` and `longContentID`. Asked on the open delta, the host
answered:

| Key | The delta's descriptor | The host's answer |
|---|---|---|
| `adapterType` | not set | `buslogic`, the base's |
| `uuid` | not set | the base's UUID |
| `geometry.cylinders`, `.heads`, `.sectors` | not set | 1305, 255, 63, the base's |
| `virtualHWVersion`, `thinProvisioned`, `deletable`, `toolsVersion`, `toolsInstallType` | not set | the base's values |
| `longContentID` | set | the delta's own, also after a write had changed it (below) |
| `grain` | set | 8 |
| `geometry.biosCylinders`, `logicalSectorSize`, a key no descriptor has | not set anywhere | length 0 |
| `createType`, `parentFileNameHint`, `CID`, `parentCID`, `encoding` | header lines, not `ddb.` lines | length 0 |

- **The host walks the chain.** A key is answered from the nearest link that sets it. The same answers came for the
  middle delta at its snapshot and for the base.
- **Only `ddb.` keys.** The header lines of a descriptor cannot be asked for. A key with the `ddb.` prefix is not
  found.
- **Any ticket.** The answers were the same with the ticket of a read (`NfcGetVmFiles`) and a read-only open, with
  the ticket of a write (`NfcRandomAccessOpenDisk`, NET-A003) and a write open, over NBDSSL and over NBD.
- **Time.** A request took 0.3 to 0.5 ms. One descriptor download through vCenter took about 0.4 s.

## What VMware's library asks, and when

One `vixmeta` run on the base disk sent 49 type 11 requests and 3 type 14 requests:

- **At `Open`, 14 type 11 requests:** `resumeConsolidateSector`, `isDigest`, `iofilters`, `logicalSectorSize`,
  `physicalSectorSize`, `isNativeLinkedClone`, `KMFilters`, `sidecars`, and six repeats among them. None of these keys
  was set. VDDK 8.0.3 also asked for the adapter type, the UUID and the geometry at `Open` (NET-0003); 9.1 did not.
- **`ReadMetadata`, one type 11 request each call:** three for each of the eleven keys, since `vixmeta` reads each
  without a buffer, whole and one byte short. The key that does not exist got a reply of length 0 and the program got
  16052.
- **At `Close`:** `isDigest` once more, then the file was closed (NET-A001).

## The content ID after a write

A small program opened the current disk for writing over NBDSSL, read `longContentID`, wrote 1 MiB, read the key
again on the same handle, wrote the old bytes back, called `Flush` and `Close`, and read the key on a new read-only
open.

| Moment | VMware's library |
|---|---|
| before the write | the old value |
| after the write, the same handle | a new value |
| after `Flush`; a new read-only open | the same new value |

VMware's library asks the host each time, so the handle that wrote answers the content ID it set (NET-A001).

## The reply to the open (AIO type 4)

NET-0002 noted that the reply carries the disk's geometry. For the 10 GiB disk the 60 bytes held: the handle at
offset 8, the file type at 16, the flags at 20, u64 10,737,418,240 at 28 (the capacity in bytes), u32 512 at 36, and
u32 1305, 255 and 63 at 40, 44 and 48. The delta's reply held the same numbers. The library reads only the handle and
the file type.

## What this means

- Over NBDSSL and NBD the adapter type, the UUID, the geometry, every metadata value and the list of keys can come
  from the disk's own NFC session. The host does the walk through the chain, and no file is read through the
  datastore file service.
- The list needs no building: the reply is what `GetMetadataKeys` returns, with one zero byte added.

## Not observed

- The type 14 message on hosts older than 8.0.3. NBD-0003 and NBD-0008 show the same lists from VMware's library on
  vSphere 7.0 and 6.7, seen from outside; the message itself was not captured there.
- A host that refuses one of the two requests.
- NBDSSL was not decoded. The probe's answers over NBDSSL equal those over NBD.
- A disk with a `ddb.` key set to an empty value.
