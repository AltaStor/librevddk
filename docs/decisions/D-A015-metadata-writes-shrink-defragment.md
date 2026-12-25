# D-A015 — WriteMetadata, Shrink and Defragment answer as the reference does

- Date: 2026-12-25
- Contract: §2, §11.3, §37, §39, §131
- Status: accepted (2026-12-25, contract 26.12.25).
- Origin: the maintainer's request that the three calls work on a disk open for writing, with the behaviour of
  VMware's library, and that the Go package has `WriteMetadata`. Amends D-A001 point 4, D-A011 point 8 and D-0027.

## Context

On a disk open for writing the three calls answered `VIX_E_NOT_SUPPORTED` (6). VMware's library answers 0 (NET-A005):

- `WriteMetadata` sets the key in the disk's descriptor over NBDSSL and NBD. Over HotAdd the value lives only as long as
  the handle.
- `Shrink` and `Defragment` apply to hosted disks, as VMware documents, and do nothing on a datastore's disk.

A program written for VMware's library takes the 6 for a failed job.

## Decision

1. **`WriteMetadata` over NBDSSL and NBD.** The key and the value are sent to the ESXi host with the type 10 message, in
   the write session, after every write accepted before them. The content ID stays as it is.
2. **The text is not checked,** as the reference does not check it. The host's answer is the call's answer. A key or a
   value with a line break is logged at warning level, because it can leave the descriptor unreadable.
3. **`WriteMetadata` over HotAdd.** The value is kept with the handle: `ReadMetadata` and `GetMetadataKeys` return it
   until `Close`, and it does not reach the descriptor. Every such call logs a warning that says so.
4. **`Shrink` and `Defragment`** answer 0 and do nothing on every transport. The progress function is not called. Every
   call logs a warning that nothing was changed.
5. **Codes.** Unknown handle 1000; a NULL key or value 3, before the check for a read-only handle; a read-only handle 11.
   A key the host refuses answers 8 without space and 7 otherwise; 1 once the host has ended the session; 14009 for a
   session lost on the network.
6. **After the host ended the session over a key** `Flush` and `Close` answer 0, as the reference's do, when no data was
   sent since the last successful `Flush`. Otherwise, and after a later `Write`, they answer the error: D-A002 point 7
   stands, since that data is undefined.
7. **The write scope and switches** of D-A001 apply unchanged: a disk open for writing is one that passed them.

8. **The Go package** has `Disk.WriteMetadata`, with the rules and answers of the C call. A key or a value with a NUL
   byte, which C text cannot hold, is refused with `ErrInvalidArg` before anything is sent (§11.3). `Shrink` and
   `Defragment` are not offered: they have nothing to do on the disks the package opens.

## The rule on false success

§2 says that unsupported functionality must not silently return success. Points 3 and 4 return 0 for a call that leaves
nothing on the disk, because the reference does. They are exceptions to that rule, limited to these calls, and are not
silent: the log has a warning at every call.

## Observed

The same steps with this change and with VDDK 9.1, on fresh disks over NBD, NBDSSL and HotAdd, gave the same answers and
the same descriptor, except that reading an empty key from an ended session answers 16052 here and 1 there (NBD-A008).

## Consequences

- A program can store metadata, such as the tools version or the adapter type, in a disk it restores over NBDSSL or NBD.
  After a write over HotAdd it opens the disk once more over NBDSSL or NBD to do so.
- A program that passes text from outside into `WriteMetadata` has to keep line breaks out of it, as with VMware's
  library: a disk whose descriptor is broken this way does not open.
- `GetInfo` keeps what `Open` learnt, so a changed `uuid`, `adapterType` or geometry shows on the next open.
