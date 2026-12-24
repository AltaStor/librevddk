# HOTADD-A009 — The vCenter privileges a write needs (D-A004, FS2)

- **Why:** the runtime kit's README listed the privileges for reads over HotAdd (HOTADD-0031), and said that those for
  writes had not been checked with a minimal role. FS2 of D-A004 asks for the privilege of the free-space check and of
  the write ticket over NBDSSL and NBD.
- **Libraries:** LibreVDDK 26.12.23, the developer kit of a release that was replaced by 26.12.24 before it was
  published, with the same library code; VMware VDDK 9.1 (`libvixDiskLib.so.9.1.0.0`), the reference for writes.
- **Consumer:** a small C program, built once for each library, that opens the disk for writing, writes 1 MiB, calls
  `Flush`, reads the data back and compares it, then writes the original bytes back and closes.
- **Environment:**
  - vCenter 8.0.3 build 24022515, the ESXi host host1;
  - the target VM vm1, powered off: its 10 GiB thin flat disk `[datastore1] vm1/vm1.vmdk` on VMFS;
  - LibreVDDK over NBDSSL and NBD on a Linux machine outside vSphere, and over HotAdd on the worker VM vm2 on host1,
    Debian 13, with its disk ID settings already on; VMware's library on the worker over every transport.
- **Method:**
  - a temporary vCenter user that held one test role and nothing else, given at the vCenter root and propagating;
    vCenter adds System.Anonymous, System.Read and System.View to every role;
  - NBDSSL: the role started with no privilege, and each privilege the library's log named was added until the write
    ran;
  - HotAdd: the role started with the privileges HOTADD-0031 found for reads;
  - then each privilege was removed in turn and the write run again;
  - after a HotAdd case that failed, `librevddk-admin cleanup` and `EndAccess` with the administrator's account;
  - VMware's library: the same roles first, then the privileges vCenter named added, then each removed. It ran through a
    recording relay, as in NET-A003, for vCenter's refusals. Its `Cleanup` ran with the administrator's account after
    every case, and a case counted only when the transport reported was the one asked for. vCenter's reconfigure events
    of the worker show which user detached the disk.
- **Date:** 2026-12-24. **Evidence:** the program's output and the library's log of every case, kept privately.

## Result with LibreVDDK

| Write over | Privileges that are enough, each of them needed |
|---|---|
| NBDSSL, NBD | Datastore > Browse datastore; Datastore > Low level file operations; Virtual machine > Provisioning > Allow disk access (`VirtualMachine.Provisioning.DiskRandomAccess`) |
| HotAdd | Datastore > Browse datastore; Datastore > Low level file operations; Virtual machine > Change configuration > Add existing disk; Virtual machine > Change configuration > Remove disk |
| HotAdd, with `PrepareForAccess` and `EndAccess` | the four above; Global > Disable methods; Global > Enable methods |

A HotAdd write needs the same privileges as a HotAdd read.

**Since the change of D-A013**, after release 26.12.24, a write over NBDSSL or NBD needs Allow disk access only
(NBD-A007). The lists for HotAdd did not change.

## One privilege removed, LibreVDDK

| Removed privilege | Over NBDSSL | Over HotAdd | vCenter checks it on |
|---|---|---|---|
| Browse datastore | Open 13, names it | Open 13, names it, nothing attached | the target's datastore |
| Low level file operations | Open 13, names it | Open 13, names it, nothing attached | the target's datastore |
| Allow disk access | Open 13, names it (`NfcRandomAccessOpenDisk`) | not in the role, not needed | the target VM |
| Add existing disk | not in the role, not needed | Open 13, names it, nothing attached | the worker VM |
| Remove disk | not in the role, not needed | the write and `Flush` 0, then Close 1, names it; the disk stays attached and the journal keeps the record; Cleanup as administrator recovered it | the worker VM |
| Disable methods | not run | `PrepareForAccess` 3014, names it | the authorization manager |
| Enable methods | not run | the write 0, then `EndAccess` 3014, names it; `EndAccess` as administrator returned 0 | the authorization manager |

## Other cases with the minimal role, LibreVDDK

| Case | Result |
|---|---|
| NBD, the NBDSSL list | written, read back exactly |
| The delta of a VM with a snapshot, over NBDSSL and over HotAdd | written, read back exactly; the snapshot was removed normally afterwards |
| `QueryAllocatedBlocks` on the disk open for writing over NBDSSL | the host's map, 18 blocks; the same answer with Allow virtual machine download added, so a write open does not need it |
| The free-space check of HotAdd | ran for the thin disk and for the delta; vCenter refused neither refresh, so no cached value was used |

`QueryAllocatedBlocks` on a disk open for writing over HotAdd was run with the administrator's account only: the host
refused to open the disk over NFC, and the range was reported as allocated.

## VMware's library

| Write over | LibreVDDK's list | What VMware's library needs |
|---|---|---|
| NBDSSL, NBD | enough | Allow disk access only |
| HotAdd | **not enough**: Open 13 before any attach, vCenter refused `VirtualMachine.Provisioning.DiskRandomAccess` on the target VM | Allow disk access, Add existing disk, Remove disk |
| `PrepareForAccess`, `EndAccess` | enough | Disable methods, Enable methods |

- **HotAdd asks for the write ticket too.** Before the attach VMware's library calls `NfcRandomAccessOpenDisk`, the call
  of a write over NBDSSL, so it needs Allow disk access. LibreVDDK does not make this call for HotAdd.
- **No datastore privilege.** It wrote over all three transports without Browse datastore and without Low level file
  operations. LibreVDDK reads the disk's descriptors through vCenter's datastore file service, which checks both.

| Removed privilege | Over NBDSSL | Over HotAdd |
|---|---|---|
| Allow disk access | Open 1 | Open 13, nothing attached |
| Add existing disk | not needed | Open 13, nothing attached |
| Remove disk | not needed | the write, `Flush` and **`Close` 0**, but vCenter refused the detach: the disk stayed attached to the worker until `Cleanup` as administrator |
| Disable methods | not run | `PrepareForAccess` 3014 |
| Enable methods | not run | `EndAccess` 3014 |

`PrepareForAccess` and `EndAccess` were called without an open. The delta of the VM with a snapshot was written over
NBDSSL with Allow disk access only, and over HotAdd with Allow disk access and Add existing disk; that role lacked
Remove disk, so `Cleanup` detached the delta as well. `QueryAllocatedBlocks` on the disk open for writing gave the same
18 blocks over NBDSSL, and failed with 15 over HotAdd (administrator's account).

**A first run was discarded**, except for its cases of `PrepareForAccess` and `EndAccess`, which use no transport. After
the refused open over NBDSSL, VMware's library left its folder for the VM under `/tmp/vmware-root` (HOTADD-A001), and
every later open went over clear-text NBD, whether NBDSSL or HotAdd was the only transport listed. `Cleanup` removed the
folder.

## Not tested

- The role given on the target VM, its datastore and the worker VM instead of the vCenter root. The last column of
  the second table is what vCenter named in its refusals.
- A worker without the disk ID settings. The library then changes the worker's advanced settings before the first
  attach, for which HOTADD-0031 lists Advanced configuration.
- vSphere other than 8.0.3, and datastores other than VMFS.
- Reads over NBDSSL and NBD with one privilege removed at a time.
- VMware's library older than 9.1 with these roles.

## Teardown

The permission, the role and the user were removed after each run, and vCenter lists none of them. The target VM has no
snapshot and its original bytes, relocation is not disabled on it, and the worker has only its own disk and an empty
journal.
