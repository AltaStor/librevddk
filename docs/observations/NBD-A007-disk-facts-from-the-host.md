# NBD-A007 — GetInfo and the metadata calls answered by the host, against 26.12.24 and VDDK 9.1 (D-A013)

- **Why:** D-A013 takes `GetInfo` and the metadata calls over NBDSSL and NBD from the disk's ESXi host instead of the
  downloaded descriptors. The answers must stay what they were, and what VMware's library gives.
- **Libraries:**
  - the candidate: the change of D-A013 built from its branch, on LibreVDDK 26.12.24;
  - LibreVDDK 26.12.24, the developer kit of the release;
  - VMware VDDK 9.1 (`libvixDiskLib.so.9.1.0.0`, SHA-256 `c955e08f…`), run in a container.
- **Environment:**
  - vCenter 8.0.3 build 24022515, ESXi 8.0.3 build 24022510;
  - the VM vm1, powered off: one 10 GiB thin flat disk `[datastore1] vm1/vm1.vmdk` on VMFS, with two snapshots taken
    for the test, so three links: the base, the middle delta at the second snapshot, the top delta as the current
    disk;
  - the programs on a Linux machine outside vSphere, through vCenter with the administrator's account, except in
    "Roles with one privilege" and "A direct connection to the ESXi host".
- **Consumers:** `vixmeta` and `vixcopy` (`--no-read --query-allocated`), each built once for each library; the write
  program of HOTADD-A009; a small program for the content ID (NET-A004).
- **Date:** 2026-12-24. **Evidence:** every program's output and summary and the libraries' logs, kept privately.

## The answers

Each link was opened read-only over NBDSSL and over NBD.

| Check | Candidate against 26.12.24 | Candidate against VDDK 9.1 |
|---|---|---|
| `vixmeta`: `GetMetadataKeys` with no buffer, one byte and the whole buffer; `ReadMetadata` of every key with no buffer, whole and one byte short; a key that does not exist; a NULL key | byte-identical, 6 of 6 | byte-identical on the base and the top delta over NBD |
| `GetInfo`: capacity, adapter type, both geometries, links, parent hint, UUID, sector sizes | equal, 6 of 6 | equal on the base and the top delta over NBDSSL |
| `QueryAllocatedBlocks`, chunk 128: blocks, sectors and the hash of the list | equal, 6 of 6 | equal on the same two |

For the top delta the three libraries list 15 keys in 196 bytes, `grain` and `longContentID` twice before the base's
eleven, and report the base's adapter type, geometry and UUID.

## Open

`vixcopy`'s time inside `Open`, one run each:

| Disk | Candidate, NBDSSL | 26.12.24, NBDSSL | Candidate, NBD | 26.12.24, NBD |
|---|---|---|---|---|
| the base, one link | 0.09 s | 0.48 s | 0.10 s | 0.53 s |
| the middle delta, two links | 0.10 s | 0.86 s | 0.10 s | 0.88 s |
| the top delta, three links | 0.09 s | 1.26 s | 0.09 s | 1.21 s |

The library's own timing line shows where the time went: 26.12.24 spent 1.16 s on the three descriptors of the top
delta, and the candidate 3 ms on the eight key requests.

**vCenter's events.** For the descriptors of vm1's disk vCenter logged 52 `DatastoreFileDownloadEvent` entries from the
programs run with 26.12.24, and none from the programs run with the candidate. vCenter merges bursts of this event, so
52 is not the full count.

## Writes

- **A write round trip.** The program of HOTADD-A009 on the top delta, over NBDSSL and over NBD: open for writing,
  `GetInfo`, read 1 MiB, `QueryAllocatedBlocks`, write a pattern, `Flush`, read back and compare, write the old bytes
  back, `Flush`, read back, `Close`. Every call returned 0, and the data compared equal both times.
- **The content ID.** `longContentID` read on the handle before and after its write:

  | Moment | Candidate | VDDK 9.1 | 26.12.24 |
  |---|---|---|---|
  | before the write | the old value | the old value | the old value |
  | after the write, the same handle | a new value | a new value | **the old value** |
  | after `Flush` | the same new value | the same new value | **the old value** |
  | a new read-only open | the same new value | the same new value | a new value |

  26.12.24 built the metadata once for each handle and kept it. The candidate asks the host at each call, as VMware's
  library does.
- **The key list on the handle that writes:** 196 bytes and 15 keys before and after the write, with every library.

## The whole disk

After the snapshots were removed, the whole disk was read over NBDSSL with the candidate and with 26.12.24: 10 GiB
each, SHA-256 `c504ba876eb34f5a95b66bc4a161e99ea0e8389ab9db19583136b78458cea41f` both times, the hash NBD-A006
recorded for this disk.

## Roles with one privilege (KH1, KH2)

The method of HOTADD-A009: a temporary vCenter user that held one test role and nothing else, given at the vCenter
root and propagating; vCenter adds System.Anonymous, System.Read and System.View to every role. Only the candidate
was run. HOTADD-A009 has the same writes with LibreVDDK 26.12.23, which needed two Datastore privileges as well, and
with VMware VDDK 9.1, which needed Allow disk access only.

The write program is that of HOTADD-A009. The metadata program reads two keys and the key list on a disk open for
writing, writes 1 MiB, reads them again and writes the old bytes back. The delta is that of one new snapshot.

| Role | Disk | Over | What ran | Result |
|---|---|---|---|---|
| Allow disk access | the base | NBDSSL, NBD | the write program | every call 0, read back exactly |
| Allow disk access | the base | NBDSSL | the same with `QueryAllocatedBlocks` | the host's map, 18 blocks |
| Allow disk access | the delta | NBDSSL | the write program | every call 0, read back exactly |
| Allow disk access | the base, the delta | NBDSSL | the metadata program | every call 0; the new content ID after the write |
| Allow virtual machine download | the base | NBDSSL | a read with `QueryAllocatedBlocks` | the host's map, 18 blocks |
| Allow virtual machine download | the base | NBD | a read | every call 0 |
| Allow virtual machine download | the base, the base at the snapshot, the delta | NBDSSL | `vixmeta` | every key read |

A role without the needed privilege, over NBDSSL on the base. `Open` answered 13 each time, and the log named the
privilege:

| Role | Opened for | The log names |
|---|---|---|
| no privilege | writing | `VirtualMachine.Provisioning.DiskRandomAccess` |
| Browse datastore, Low level file operations | writing | `VirtualMachine.Provisioning.DiskRandomAccess` |
| Allow virtual machine download | writing | `VirtualMachine.Provisioning.DiskRandomAccess` |
| no privilege | reading | `VirtualMachine.Provisioning.GetVmFiles` |
| Allow disk access | reading | `VirtualMachine.Provisioning.GetVmFiles` |

**Two runs were first reported as failed:** the metadata program on the base and on the delta. After it closed the
disk it opened it again read-only, and that open was refused with 13, naming
`VirtualMachine.Provisioning.GetVmFiles`, as in the last row above. Every call on the disk open for writing had
returned 0. The expectation was wrong, not the library: a program that also reads the disk needs both privileges.

## A direct connection to the ESXi host (KH3)

The programs signed in to the host as root and named the VM and its snapshots by the host's own IDs. The chain was
again the base and two new snapshots. The host was managed by its vCenter during the test.

| Check | Candidate against 26.12.24 | Candidate against VDDK 9.1 |
|---|---|---|
| `vixmeta` on each link, over NBDSSL and NBD | byte-identical, 6 of 6 | byte-identical, 6 of 6 |
| `GetInfo` and `QueryAllocatedBlocks` on each link, over NBDSSL and NBD | equal, 6 of 6 | equal, 6 of 6 |

| Written disk | Over | Program | Result |
|---|---|---|---|
| the base | NBDSSL, NBD | the write program | every call 0, read back exactly |
| the base | NBDSSL | the same with `QueryAllocatedBlocks` | the host's map, 18 blocks |
| the base | NBDSSL, NBD | the metadata program | every call 0; the new content ID after the write and in a new read-only open |
| the top delta | NBDSSL, NBD | the write program | every call 0, read back exactly |
| the top delta | NBDSSL | the metadata program | as on the base |

`Open` gains little here, because the host serves the descriptors itself: 0.06 to 0.07 s for every link, where 26.12.24
took 0.07 s for the base and 0.09 s for the top delta.

After the snapshots were removed, the whole disk read over NBDSSL on this connection gave the hash above.

**A local user with one privilege.** The cases of "Roles with one privilege", signed in to the host as a temporary
local user that held one test role and nothing else, given at the host's root folder and propagating:

| Role | Candidate | 26.12.24, NBDSSL | VDDK 9.1, NBDSSL |
|---|---|---|---|
| Allow disk access | writes of the base over NBDSSL and NBD, of a delta over NBDSSL, `QueryAllocatedBlocks` and the metadata program: every call on the disk open for writing 0, read back exactly | the write 0, read back exactly, but `GetInfo` **without UUID and with an unknown adapter type** | the write 0, read back exactly |
| Allow disk access, Browse datastore, Low level file operations | not run | the same with a complete `GetInfo` | not run |
| Allow virtual machine download | reads of the base over NBDSSL and NBD, `QueryAllocatedBlocks`, `vixmeta` on the base, the base at a snapshot and the delta: every call 0 | the read 0, `GetInfo` incomplete as above | the read 0 |
| both | the metadata program with its read-only open at the end: every call 0 | not run | not run |

The candidate refused as through vCenter: `Open` answered 13, and the log named the privilege, for a write with no
privilege, with the two Datastore privileges and with Allow virtual machine download, and for a read with no privilege
and with Allow disk access. VMware's library answered 1 to a write and to a read with no privilege.

**26.12.24 does not notice the missing privileges on a host.** The host's file service answered 401 to the descriptor
download. Through vCenter the library then finds the missing privilege and `Open` answers 13. Here it logged
`descriptor of … not readable (… 401 Unauthorized); GetInfo uses what is known`, and `Open` returned 0. The candidate
downloads no descriptor.

## Not tested

- A host without vCenter.
- The two roles given on the VM instead of the root folder, and with an encrypted VM.
- `PrepareForAccess` and `EndAccess` with these roles. They need Disable methods and Enable methods (HOTADD-A009).
- vSphere older than 8.0.3 (KH4).
- A chain with a missing file, and a host that refuses a key request.
- The Windows library.

## Teardown

Every snapshot was removed, and vCenter lists none. The disk is the base file again, with its original bytes: read
whole with the candidate after the last test, it gave the hash above. The permissions, the roles and the users were
removed: vCenter lists none of them, and the host has the users, roles and permissions it had before the test.
