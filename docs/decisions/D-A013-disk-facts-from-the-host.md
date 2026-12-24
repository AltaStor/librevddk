# D-A013 — Over NBDSSL and NBD a disk's facts come from its ESXi host

- Date: 2026-12-24
- Contract: §19, §39, §127.2, §131
- Status: accepted (2026-12-24, contract 26.12.24; proposed 2026-12-24).
- Origin: HOTADD-A009. A write over NBDSSL or NBD needed Browse datastore and Low level file operations with
  LibreVDDK, and no Datastore privilege with VMware's library. Amends D-0034, its amendment for NBD and NBDSSL.

## Context

At `Open` the library reads the disk's descriptor, and the descriptor of each parent, through vCenter's datastore
file service. `GetInfo` reports the adapter type, the geometry and the UUID from them, and over NBDSSL and NBD the
metadata calls are answered from them too (D-0034). The file service checks Browse datastore and Low level file
operations on the datastore (D-0032). These reads are the only reason a read or a write over NBDSSL or NBD needs a
Datastore privilege.

VMware's library reads no file. It asks the ESXi host over the disk's own NFC session: one message for a key
(NET-0003), one for the list of keys (NET-A004). The host answers a key from the nearest link of the chain that sets
it, and lists each link's own keys, the top link first. That is the walk the library makes through the downloaded
descriptors, and the list D-0034 rebuilt from them.

HotAdd has no NFC session for the disk, and needs Low level file operations for its redo log check as well.

## Decision

1. **`GetInfo`.** At `Open` over NBDSSL and NBD, after the file is open, the library asks the host for eight keys in
   the disk's NFC session: `adapterType`, `uuid`, the three of `geometry.` and the three of `geometry.bios`. The
   answers are read as the descriptor's lines were. The capacity is vSphere's, and the disk is one link with no parent
   hint, as before.
2. **`ReadMetadata`.** One key request for each call. A reply without a value is 16052
   (`VIX_E_DISK_KEY_NOTFOUND`). An empty key and a key longer than 1024 bytes are answered 16052 without asking.
3. **`GetMetadataKeys`.** One key list request for each call. The answer is the host's list with one zero byte added.
4. **No copy is kept.** Each metadata call asks the host, as VMware's library does. A value that changes while the
   disk is open, such as the content ID after the handle's first write, is answered as it is at the call.
5. **No file service.** Over NBDSSL and NBD the library reads no file through the datastore file service, for reads
   and for writes.
6. **A disk open for writing.** The requests go in the write session. They wait for every write accepted before
   them, as a read does (D-A002, D-A008), and are answered 1 once the host has ended the session.
7. **Failures.**
   - A session that fails while the keys are asked at `Open` fails the open, with the code of a failed open over
     NFC.
   - A key the host refuses at `Open` stays unknown, with a warning, as an unreadable descriptor did.
   - A metadata call the host cannot answer fails with 1 and logs the reason. The next call asks again.
8. **What the host sends is checked** (§19). A value is at most 64 KiB and a list at most 1 MiB; a longer one ends
   the session before it is read. A list must be key after key, each of 1 to 1024 bytes and ended by a zero byte, or
   the call fails. Both parsers have fuzz targets.
9. **HotAdd is unchanged.** It reads the descriptors through the file service and needs the two Datastore
   privileges.

## Observed

On vSphere 8.0.3, a 10 GiB thin disk on VMFS with two snapshots, so three links; the administrator's account. The
new build against release 26.12.24 and VMware VDDK 9.1 (NBD-A007):

| Check | Result |
|---|---|
| `GetMetadataKeys` and `ReadMetadata` of every key, each link, NBDSSL and NBD | byte-identical to 26.12.24 on 6 of 6; to VDDK 9.1 on the 2 compared |
| `GetInfo` and the allocation list, each link, NBDSSL and NBD | equal to 26.12.24 on 6 of 6; to VDDK 9.1 on the 2 compared |
| `Open` of the base, the middle delta, the top delta | 0.09 s, 0.10 s, 0.09 s; 26.12.24 took 0.48 s, 0.86 s, 1.26 s |
| A write, `Flush`, read back, the old bytes written back; NBDSSL and NBD | passed |
| `longContentID` read on the handle after its write | the new value, as VDDK 9.1; 26.12.24 answered the old one |
| The whole disk read over NBDSSL | the same SHA-256 as 26.12.24 |
| A write with a user that holds Allow disk access only; a read with one that holds Allow virtual machine download only | both ran; without the privilege `Open` answered 13 and named it (KH1, KH2) |

## Checks before acceptance

| ID | Check |
|---|---|
| KH1 | A write over NBDSSL and over NBD with a role that holds Allow disk access and nothing else; the metadata calls with it; then the role without it. Done (NBD-A007): enough for the base and for a delta, with `QueryAllocatedBlocks` and the metadata calls; without it `Open` answers 13 and names it |
| KH2 | A read over NBDSSL and over NBD with a role that holds Allow virtual machine download and nothing else; the metadata calls and `QueryAllocatedBlocks` with it. Done (NBD-A007): enough for the base, the base at a snapshot and a delta; without it `Open` answers 13 and names it |
| KH3 | The same reads and writes on a direct connection to an ESXi host (D-0052). Done (NBD-A007): as root the same answers as 26.12.24 and VDDK 9.1 on every link, and every write read back exactly; for a local user of the host the one privilege of KH1 or KH2 is enough |
| KH4 | The key list on vSphere 7.0 and 6.7. The single key request is known there (NET-0003, NBD-0005); the list was seen only in what VMware's library returned (NBD-0003, NBD-0008). Not done, no such host was at hand; accepted without it |

## Consequences

- Over NBDSSL and NBD a write needs Allow disk access alone and a read Allow virtual machine download alone (KH1,
  KH2). A role made for VMware's library is enough for a write. Neither privilege replaces the other, so a program
  that writes a disk and then opens it read-only needs both. The same holds for a local user of an ESXi host (KH3).
- On a direct connection to an ESXi host, a user without the Datastore privileges no longer gets an incomplete
  `GetInfo`. 26.12.24 did not recognize the refused download as a missing privilege there: `Open` returned 0, and
  `GetInfo` had no UUID and an unknown adapter type (NBD-A007).
- `Open` over NBDSSL and NBD makes no request to vCenter between the lookup of the disk and the ticket. In the lab it
  took 0.4 s less for each link of the chain. On a direct connection to the ESXi host, which serves its files much
  faster, it took 0.01 s less for each link.
- vCenter logs no file download for an `Open` over NBDSSL or NBD (gap G2 of LOG-0001).
- A chain with a missing file is refused by the host when it opens the disk, and `Open` answers 13. Until now the
  descriptor walk found it and `Open` over NBDSSL or NBD answered 1. Not tested.
- The warning that a descriptor's size differs from vSphere's is no longer logged over NBDSSL and NBD, since no
  descriptor is read.
- `ReadMetadata` of a key set to an empty value answers 16052 over NBDSSL and NBD, where it answered an empty value.
  The host's reply does not tell the two apart.
- Every metadata call costs one request to the host, about 0.4 ms in the lab, where the calls after the first cost
  nothing before.
