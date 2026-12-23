# D-A012 — QueryAllocatedBlocks never answers from changed block tracking

- Date: 2026-12-23
- Contract: §35
- Status: accepted (2026-12-23, contract 26.12.23; proposed 2026-12-23).
- Origin: OpenVDDK issue 14, "ESXi CBT errors can reach QueryAllocatedBlocks through its vCenter fallback", which
  LibreVDDK shares up to 26.12.09. Supersedes D-0035 and amends D-0036 (point 3, the fallback).

## Context

`QueryAllocatedBlocks` asks the disk's ESXi host for its allocation map over NFC, as VMware's library does (D-0036).
When the host could not be asked, the library answered from vCenter's map of the areas in use
(`QueryChangedDiskAreas` with change ID `"*"`, D-0035), and only without that map reported the whole range.

vCenter's map is built from ESXi's changed block tracking, and that tracking can miss data. Broadcom documents such
cases: in KB 313038, on ESXi 8.0 U2, changes can be lost after a disk is extended while its VM runs. With such
a disk the library reported fewer areas than the disk holds, without an error, and a program that copies only the
allocated areas left data out of its copy.

D-0035 took the map for a statement of the areas in use rather than of changes, equal to the reference's answer on
every disk measured. Those disks had correct tracking. The library cannot tell a correct map from a wrong one.

VMware's library has no second source. The issue records VDDK 8.0.3 on vSphere 7.0 with port 902 refused: the call
fails with 1 (`VIX_E_FAIL`), once with 16017, and returns no blocks.

## Decision

1. **One source.** The answer comes from the ESXi host's allocation map over NFC, over every transport.
2. **Without it, the whole range.** When the host cannot be asked (no route to port 902, a refused ticket, a protocol
   error), the requested range, cut at the end of the disk, is reported as allocated. The library does not ask
   vCenter for changed areas.
3. **Once per handle.** As before, the first failure is logged with its reason, and the later queries on that handle
   report their whole range without asking the host again.
4. **No failure in place of the answer.** The call succeeds, where VMware's library fails. A program then copies more
   than it needs to, and never less.

## Observed

A unit test gives the library a vCenter whose map names only the first MiB of a disk, and a host that cannot be asked
over NFC. 26.12.09 reports 1 MiB or nothing for ranges of 64 and 32 MiB; with this change every range is reported
whole and vCenter is not asked for changed areas.

On vSphere 8.0.3, vm1's 10 GiB disk on VMFS, 26.12.09 against this change:

| Case | 26.12.09 | This change |
|---|---|---|
| HotAdd, host reachable | 87 blocks, 4,220,928 sectors | the same list |
| NBDSSL, host reachable | the same list | the same list |
| HotAdd, port 902 blocked on the worker | asked vCenter, which had no map for this disk, then the whole disk | the whole disk, vCenter not asked |

A disk with wrong tracking was not available in the lab; the unit test stands for it.

## Consequences

- A copy of a disk whose host cannot be reached over NFC reads the whole disk, also when changed block tracking is
  on. It is slower, and the data is complete. The remedy is the network route or the privilege that the log line
  names.
- The library no longer uses the privilege "Virtual machine > Provisioning > Allow read-only disk access" for
  this call.
- Finding 4 of SECURITY-REVIEW-0.7.4 proposed vCenter's map for a host that refuses an encrypted allocation query.
  The whole range takes its place there too.
- Programs that ask vCenter for changed areas themselves, for incremental copies, are not affected by this decision
  and still depend on correct tracking.
- Copies made by an earlier version are suspect only where its log has the line `the ESXi host's allocation map is
  not available over NFC (…); using vCenter's map`.
