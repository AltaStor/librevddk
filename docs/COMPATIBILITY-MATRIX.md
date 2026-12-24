# Compatibility matrix — LibreVDDK 26.11.27

Where LibreVDDK has been tested, and with what. Reads were tested with
OpenVDDK, whose read path LibreVDDK keeps unchanged (read requests put the
same bytes on the wire as in 0.7.5); writes were tested with LibreVDDK
("Writing" below). "Verified" means compared
with VMware's library on the same inputs, with identical data and the same
answers, in the records named (docs/observations/). Function-level ABI
coverage is in `COMPATIBILITY.md`; the full test lists are
`docs/HOTADD-QUALIFICATION.md` and `docs/NBD-QUALIFICATION.md`.

Status: 2026-11-27, LibreVDDK 26.11.27, which adds writes (D-A001 to D-A004,
"Writing" below) to OpenVDDK 0.7.5 (released 2026-11-22 from `main`). The Windows rows are from
2026-11-28, LibreVDDK 26.11.28 (D-A007).
Changed in OpenVDDK 0.7.5 since 0.7.4: vSphere 9.1.1 (tested after 0.7.4 was released), encrypted VMs over NBD
(0.7.5), and ESXi 7.0 GA, verified on 0.7.5 by the reporter of
openvddk/openvddk#1 on 2026-11-23. Signing in to an ESXi host directly is new in 0.7.4. The HotAdd-only
line (`release/hotadd`, 0.6.x) is retired (D-0044).

## Interface and platform

| Item | Supported | Notes |
|---|---|---|
| ABI | VixDiskLib 8.0.3 (`libvixDiskLib.so.8.0.3`) | drop-in; programs written against 8.0.3 need no change (`COMPATIBILITY.md`) |
| ABI on Windows | VixDiskLib 8.0.3's 43 public functions in `vixDiskLib.dll`, bound by name, with `vixDiskLib.lib` | the Windows layout of VMware's header (4-byte packing); internal and VDDK 9.x functions are not exported (D-A007, ABI-A001) |
| Operating system | Linux x86-64, glibc 2.28 or newer | built in an Enterprise Linux 8 container; depends on nothing but glibc |
| Operating system, Windows | Windows x64, built for Windows 10 and Windows Server 2016 or newer; tested on Windows Server (build 26100) | built in a Debian 13 container with mingw-w64 for the Universal C Runtime; depends on nothing but Windows. NBDSSL and NBD only, reads and writes; HotAdd is not built for Windows. Compared with VDDK 9.1 for Windows: whole-disk reads, allocation maps and writes identical through vCenter and on an ESXi host directly, with nbdkit's VDDK plugin, `vixcopy` and `vixmulti` (NBD-A006) |
| Tested reader systems | AlmaLinux 9.8 (all transports); Debian 13 live (HotAdd, a worker without a disk of its own, HOTADD-0036); Ubuntu 24.04 as a KVM instance outside vSphere (NBDSSL, NBD; NBD-0020 to NBD-0022) | outside a VMware virtual machine HotAdd is skipped for the next listed transport, as VMware's library skips it (NBD-0021) |
| Transports | HotAdd, NBDSSL, NBD (listed in that order) | SAN and local file access are not supported (D-0039); a consumer's transport list is read as VMware's library reads it, every ordered list of the five names verified inside and outside vSphere (NBD-0021) |
| Writing | the current disk of a powered-off VM, no snapshot named; off unless switched on per transport family (D-A001) | HotAdd, NBDSSL and NBD; see "Writing" below |

## vSphere versions and transports

| vSphere | Builds tested | HotAdd | NBDSSL | NBD | Reference |
|---|---|---|---|---|---|
| 9.1.1 | vCenter b25712839, ESXi b25714478 | verified through vCenter: changed blocks (CBT) and whole disks read the same bytes as VDDK 8.0.3 (2026-11-02) | verified, through vCenter and directly on a standalone ESXi host (same check) | verified (same check) | VDDK 8.0.3 |
| 8.0.3 | vCenter b25600417, ESXi b25595708 | verified (the ENV-80 rows of HOTADD-QUALIFICATION) | verified (NBD-0006, NBD-0007) | verified (NBD-0006, NBD-0007) | VDDK 8.0.3 |
| 7.0.3 | vCenter b20990077 with ESXi b20328353; vCenter b19234570 with ESXi 7.0 U3c b19193900 | verified (the ENV-70A and ENV-70B rows of HOTADD-QUALIFICATION; HOTADD-0047 to -0051) | verified (NBD-0001 to -0004, -0009 to -0013) | verified (same) | VDDK 8.0.3 |
| 7.0 GA | ESXi 7.0.0 b15843807, standalone (no vCenter): the host of the reporter of openvddk/openvddk#1, with 0.7.5 | not tested | verified by the reporter: whole reads of both disks of a test VM with the same SHA-256 as VMware's library on the same host, the host's NFC version 5 in the log, and a complete warm migration from that host (2026-11-23; [openvddk/openvddk#1](https://github.com/openvddk/openvddk/issues/1#issuecomment-7093609781), NBD-0032) | verified (same) | VMware's library (the reporter's) |
| 6.7 Update 3 | vCenter b17137327 and b16046713 with ESXi b14320388 | verified (HOTADD-0045 to -0047) | verified (NBD-0005, -0008, -0010, -0011) | verified (same) | VDDK 8.0.3 since 2026-10-26 (D-0046; virt-v2v and HotAdd failed-Open rechecked, NBD-0029); VDDK 7.0.3 before |
| 6.5 and older | — | not supported for now | not supported | not supported | — |

## Signing in to vCenter or to an ESXi host

| Signed in to | HotAdd | NBDSSL | NBD | Records |
|---|---|---|---|---|
| vCenter | verified (above) | verified (above) | verified (above) | above |
| An ESXi host directly, from 0.7.4: ESXi 6.7 U3 b14320388 and 7.0 U3c b19193900 (managed by a vCenter, and 7.0 also with no vCenter managing it) | not used by LibreVDDK on such a connection; VMware's library uses it when the worker runs on that host (a known difference, D-0052) | verified (NBD-0031) | verified (NBD-0031) | NET-0005, D-0052 |
| An ESXi 7.0.0 GA b15843807 host that no vCenter manages, from 0.7.5 (the reporter's host) | not used (as above) | verified by the reporter | verified by the reporter | NBD-0032, [openvddk/openvddk#1](https://github.com/openvddk/openvddk/issues/1#issuecomment-7093609781) |
| An ESXi 8.0.3 b24677879 host that no vCenter manages | not used (as above) | verified (NBD-0031) | verified (NBD-0031) | NET-0005; with the "vSphere 8 Hypervisor" licence the host refuses API writes, and reads, allocation queries and the access calls work with both libraries |

On a direct connection the program names the VM and the snapshot by the
host's own IDs (for example `moref=N` and `N-snapshot-1`, where N is the
host's number for the VM).
PrepareForAccess and EndAccess answer 20 there, as VMware's library does.

## Datastores

| Datastore | HotAdd | NBDSSL and NBD | Notes |
|---|---|---|---|
| VMFS 6, iSCSI (shared) | verified | verified | including a RAM-backed LUN |
| VMFS 6, local | verified | verified | |
| VMFS 6, Fibre Channel | not tested | not tested | |
| NFS v3 (a storage array; a Linux server) | verified | verified | HotAdd through another host than the source VM's can stun the source VM (a vSphere issue; keep the worker on the same host) |
| NFS 4.1 (a storage array) | verified (HOTADD-0020) | not tested | |
| vSAN, vVols | not tested | not tested | |

## Disks

| Disk | Result |
|---|---|
| Thin, thick lazy-zeroed, thick eager-zeroed | verified, all transports |
| Snapshot chains (delta and SEsparse files), up to 32 snapshots; any file of the chain by path | verified (A10) |
| A powered-off VM without a snapshot | verified (D-0031) |
| Odd sizes (not a multiple of 1 MiB) and over 2 TiB (3 TiB) | verified (A9) |
| Virtual-mode raw device mapping | verified, all transports (HOTADD-0051, NBD-0012) |
| Independent disks, physical-mode RDMs | refused as VMware refuses them: not a disk of the VM, 13 (1 with `nbd` alone) |
| Encrypted VMs (vSphere 7.0.3, VM Encryption) | NBDSSL: verified, the same data as VMware's library; NBD: from 0.7.5 read over an encrypted NFC stream, as VMware's library does, while the transport is reported as NBD (0.7.4 was refused with 13; NBD-0034); HotAdd through a proxy that is not itself encrypted: refused with 13 by both libraries |

## Applications

| Application | Version | Transports | Records |
|---|---|---|---|
| [AltaStor Backup & Replication](https://altastor.com/product/backup-replication): full and incremental backups (changed areas from vCenter), restores onto the current disk of a powered-off VM | v26.11 | NBDSSL, NBD (HotAdd not tested) | NBD-A003 |
| nbdkit VDDK plugin, with nbdcopy and qemu-img, with virt-v2v's filters | nbdkit 1.38.5 | all three | HOTADD-QUALIFICATION, NBD-0002, NBD-0004 |
| virt-v2v, VDDK input mode | 2.7.1 | all three | X1 (HOTADD-QUALIFICATION), N-V2V-1 to N-V2V-4 (NBD-QUALIFICATION) |
| A migration application that reads disks over HotAdd (cold and warm migrations, up to 17 disks of one VM in parallel) | — | HotAdd | the B and Q-E2E rows of HOTADD-QUALIFICATION |
| Migratekit (VMware to OpenStack; full copy, changed blocks of a running VM, cutover) into DevStack 2026.1 | image `main` of 2026-08-26 | NBDSSL (its list is `file:nbdssl:nbd`) | NBD-0020, NBD-0022; needs 0.7.1 (0.7.0 could not open a disk, NBD-0019) |

## Writing

Writes (D-A001 to D-A004) were compared with VMware's VDDK 9.1, the
reference for writes. Everything below was run on one vSphere 8.0.3 lab
(vCenter b24022515, ESXi b24022510), from a Debian 13 worker VM, on VMFS.
AltaStor Backup & Replication ran from a Debian 13 machine outside vSphere
and was not compared with VMware's library.

| What | HotAdd | NBDSSL | NBD | Records |
|---|---|---|---|---|
| Through vCenter: a thick flat base disk, thin disks, the current SEsparse delta of a VM with a snapshot | verified: data read back exactly, the same bytes and space as VMware's library | verified (same check) | verified (same check) | HOTADD-A002, HOTADD-A004, NBD-A001 |
| Signing in to an ESXi host directly | not used (D-0052): the open moves on to the next listed transport | verified | verified | NBD-A002, NBD-A007 |
| Refusals: a snapshot named, a file lower in the chain, a running VM, writes off | verified (13, or 6 with writes off) | verified | verified | HOTADD-A002, NBD-A001 |
| A datastore that fills | the worker VM stops with either library; the free-space check refuses beforehand | 8, as VMware's library | 8 | HOTADD-A003, HOTADD-A008, NBD-A001 |
| Host and device failures: device offline or removed, the connection cut | VMware's library answers 7 and 8 (HOTADD-A001); LibreVDDK gives the same codes in unit tests, not yet run live | the connection cut: 14009, as VMware's library; Flush and Close report the error | as NBDSSL | HOTADD-A001, NBD-A001 |
| A kill at every journaled step, then Cleanup | verified: detached, nothing left | not applicable (nothing attached) | not applicable | HOTADD-A006 |
| Written images that LVM or MD could claim | LVM: refused without a filter, nothing claimed with one; MD: see SECURITY.md | not applicable | not applicable | HOTADD-A007 |
| A vCenter user with only the privileges a write needs, then with each removed | verified: the write runs, each refusal names the privilege | verified (same check): Allow disk access only, since D-A013; the same for a local user of an ESXi host | the write verified, no refusal run | HOTADD-A009, NBD-A007 |
| A restore by AltaStor Backup & Replication v26.11: a full backup written onto the current disk of a powered-off VM | not tested | a backup taken afterwards gives the image that was restored | as NBDSSL | NBD-A003 |

Not tested yet: NFS v3 and NFS 4.1 datastores (the attach and power-on
locks of HW1), vSAN, vSphere 6.7, 7.0 and 9.1, and LibreVDDK with a device
set offline or removed under a HotAdd writer.

## Requirements in short

- HotAdd: the reader is a VM in the same vCenter, on a host that sees the
  source datastore, with a BIOS UUID of its own (or other transports listed
  after `hotadd`), free PVSCSI slots, and an LVM configuration that leaves
  attached disks alone, or no LVM (`runtime/README.md`).
- NBDSSL and NBD: HTTPS to vCenter and TCP 902 to the source VM's ESXi host
  (or its vSphere Backup NFC address); any Linux machine. For NBDSSL speed
  the reader's CPU needs AES instructions; a reader VM should get the
  host's CPU features (NBD-0022, NBD-0023).
- vCenter privileges: `runtime/README.md`, "vCenter privileges".
- Writes: a switch outside the program per transport family; for HotAdd
  also the worker's disk ID settings and its LVM restricted or not
  installed (`runtime/README.md`, "Writing").
