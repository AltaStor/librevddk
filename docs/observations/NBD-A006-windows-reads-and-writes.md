# NBD-A006 — The Windows library over NBDSSL and NBD, reads and writes, against VDDK 9.1 (D-A007)

- **Why:** step 4 of D-A007: the Windows build with real consumers, through vCenter and on an ESXi host directly,
  next to VMware's library on the same host.
- **Libraries:** LibreVDDK 26.11.28's `vixDiskLib.dll`, built in the Windows build container from the commit that
  added it and the changes to the test consumers that followed it; VDDK 9.1.0.0 build 25379531 for Windows
  (ABI-A001), with its `bin` on the consumer's `PATH`.
- **Environment:**
  - the Windows host winhost1 (ABI-A001): Windows Server, build 26100, a Hyper-V host and not a VMware VM;
  - vCenter 8.0.3 build 24022515 and its ESXi host host1, ESXi 8.0.3 build 24022510;
  - the target VM vm1, powered off, no snapshot: one 10 GiB disk `[datastore1] vm1/vm1.vmdk` with 87 allocated
    extents.
- **Consumers, all cross-built in the Windows build container:**
  - nbdkit 1.48.1 with its VDDK plugin (`make nbdkit-windows`, `tests/nbdkit/windows-vddk.patch`), serving the disk
    on winhost1's loopback address. A Linux machine read it through an SSH tunnel with `nbdinfo` and `nbdcopy`
    (libnbd) and wrote it with `qemu-io` and `qemu-img` (QEMU 10.0.8). Every step is its own NBD connection, so
    every step is a new `ConnectEx` and `Open` in the plugin.
  - `vixcopy` and `vixmulti`, linked with the import library and run next to each DLL.
- **Configuration:** the candidate's writes over NBDSSL and NBD were switched on with
  `OpenVDDK.nbd.write = "true"` in the file the plugin passes to `InitEx`; VDDK 9.1 needs none.
- **Date:** 2026-11-28. **Evidence:** every run's summary, the libraries' logs, nbdkit's logs and the allocation
  maps, kept privately.

## Reads

Every read of the whole disk gave the same SHA-256, `c504ba876eb34f5a95b66bc4a161e99ea0e8389ab9db19583136b78458cea41f`.

| Consumer | Path | Candidate | VDDK 9.1 |
|---|---|---|---|
| nbdkit, `nbdcopy` | vCenter, NBDSSL | the hash | the hash |
| nbdkit, `nbdcopy` | vCenter, NBD | the hash | the hash |
| `vixcopy` | vCenter, NBDSSL | the hash | the hash |
| `vixcopy` | vCenter, NBD | the hash | the hash |
| `vixcopy` | host1, NBDSSL | the hash | the hash |
| `vixcopy` | host1, NBD | the hash | the hash |
| `vixmulti`, the disk opened twice over one connection and read on two threads | vCenter, NBDSSL | the hash twice | the hash twice |
| `vixmulti`, the same | vCenter, NBD | the hash twice | — |

- **Allocation map.** `nbdinfo --map` through nbdkit, which builds the map from `QueryAllocatedBlocks`, gave the
  same 173 extents with both libraries, 87 of them data. A direct `QueryAllocatedBlocks` of the whole disk with the
  candidate on winhost1 gave the same 87 blocks as the Linux library and VDDK 9.1 on Linux.
- **Transport.** Every open reported the transport it was asked for, apart from the case under Found.

## Writes

nbdkit, opened for writing. The test range is 4 MiB inside an allocated extent at byte 4,332,716,032. Each run
saved the range, wrote a pattern and flushed, read the pattern back on a new connection, wrote the saved bytes
back and flushed, and compared the range with the saved copy.

| Path | Candidate | VDDK 9.1 |
|---|---|---|
| vCenter, NBDSSL | pattern read back, range restored | pattern read back, range restored |
| host1, NBD | pattern read back, range restored | pattern read back, range restored |

After the writes the whole disk read back with the hash above.

## Found

- **The candidate's default.** nbdkit opens a disk for writing unless it is started read-only (`-r`). With the
  writes off, the candidate's `Open` refused with 6 (`VIX_E_NOT_SUPPORTED`) and a message naming the setting, as
  D-A001 says; VDDK 9.1 opened the disk.
- **The reference's folder.** Without VDDK 9.1's `bin` on `PATH`, its modules did not load (ABI-A001) and the
  plugin's `Open` failed with "One or more required subsystems failed to initialize". The candidate needs no
  folder of its own.
- **Two reference processes at once.** While one VDDK 9.1 process had the disk open through vCenter, a second one
  could not create its folder under `%TEMP%\vmware-<user>`, did not use its transport module, and opened the disk
  over NBD although NBDSSL was asked for. Run alone, the same open used NBDSSL. The candidate keeps no such folder.
- **nbdkit on Windows.** The server's replacement of `open_memstream`, which every debug message passes through,
  had an unlocked list of open streams; several threads logging at once broke it, and an assertion stopped nbdkit
  after the first open. `windows-vddk.patch` adds the lock. nbdkit on Windows takes no password from a file
  descriptor, so the runs passed it through a one-use named pipe that only the test account could open.

## Notes

The first write runs saved nothing, because `qemu-img dd` counts `count` from the start of its input, and wrote
the pattern without a copy to restore. The range was restored from the clone source of vm1, whose 4 MiB before
and after the range equal vm1's, and the whole disk then read back with the hash above. The runs in the table are
those of the corrected script, which writes only after a saved copy of the full size exists.

## Confidence

High: both libraries ran on the same host against the same disk, and every result is a hash or a byte comparison.
One VM and one disk; HotAdd is not built for Windows (D-A007 point 4).
