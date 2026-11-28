# NBD-A005 — nbdkit's VDDK plugin writing through LibreVDDK and VMware's library over NBDSSL (D-A008)

- **Why:** the first run of the main consumer that writes with `WriteAsync`, through both libraries, after
  `WriteAsync` became asynchronous (D-A008).
- **Libraries:**
  - LibreVDDK 26.11.28 built outside the EL8 build container from this change before it was committed, with
    `WriteAsync` returning after its checks and 16 requests in flight by default; and a development version of it
    that returned from `WriteAsync` once the write's requests were sent, with 8 in flight by default;
  - VMware VDDK 9.1 (`libvixDiskLib.so.9.1.0.0`), the reference for writes.
- **Consumer:**
  - nbdkit 1.42.3 and its VDDK plugin, built from Debian's source package. One local change: the plugin also looks
    for `libvixDiskLib.so.9`, as 1.42.3 knows only `.so.6` to `.so.8`. nbdkit's default of 16 threads.
  - `nbdcopy` 1.22.2: one connection, sparse detection off (`-S 0`), `--flush`, its default 64 requests in
    flight, requests of 256 KiB or 64 KiB.
  - nbdkit's offset filter exposed 256 MiB of the disk at 8 GiB, and only that.
- **Environment:**
  - vCenter 8.0.3 build 24022515, the ESXi host host1;
  - the target VM vm1, powered off, no snapshot: its 10 GiB thick flat disk `[datastore1] vm1/vm1.vmdk`;
  - nbdkit on a Linux machine outside vSphere, over NBDSSL.
- **Method:**
  - the window read through both libraries first, and saved;
  - for each case, 256 MiB of new random data written with `nbdcopy`, read back through the other library and
    compared;
  - at the end, the saved window written back and checked through VMware's library;
  - each case once with plain nbdkit for the time, and once with `-v -D vddk.datapath=1 -D vddk.stats=1` for the
    calls: the depth is the most `WriteAsync` calls whose callback had not run, the time is what the plugin measured
    inside `WriteAsync`.
- **Date:** 2026-11-28. **Evidence:** the program output and nbdkit's logs of every run, kept privately.

## Results

| Case | Library | Requests | Copy time (rate) | `WriteAsync` calls | Outstanding at most | Time inside a `WriteAsync` |
|---|---|---|---|---|---|---|
| nk1 | LibreVDDK, 16 in flight | 256 KiB | 3.24 s (79 MiB/s) | 1024 | 16 | 18 µs |
| nk2 | VMware VDDK 9.1 | 256 KiB | 3.19 s (80 MiB/s) | 1024 | 16 | 33 µs |
| nk3 | LibreVDDK, 1 in flight | 256 KiB | 3.55 s (72 MiB/s) | 1024 | 16 | 19 µs |
| nk4 | LibreVDDK, 16 in flight | 64 KiB | 3.37 s (76 MiB/s) | 4096 | 16 | 17 µs |
| nk5 | VMware VDDK 9.1 | 64 KiB | 3.41 s (75 MiB/s) | 4096 | 16 | 23 µs |
| nk6 | LibreVDDK, 1 in flight | 64 KiB | 5.48 s (47 MiB/s) | 4096 | 16 | 13 µs |

- **Data.** Both libraries read the same window. Every case read back exactly through the other library, and the
  window read back as saved at the end. Every `WriteAsync` returned 25000 and every callback 0.
- **Rate.** LibreVDDK with sixteen requests in flight wrote as fast as VMware's library with both request sizes.
  With one in flight it was 9 % slower with 256 KiB requests and 38 % slower with 64 KiB requests.
- **The calls.** Both libraries returned from `WriteAsync` at once, LibreVDDK in 13 to 19 µs and VMware's library in
  20 to 33 µs, and both took every call nbdkit's 16 threads gave them: 16 is nbdkit's limit, not the libraries'.
  With one request in flight LibreVDDK still returned at once; the accepted writes waited in the handle's queue.
- **Logs.** The plugin passes a library's warnings to `nbdkit_error`, so LibreVDDK's warning that the disk is open
  for writing shows as an nbdkit error line. VMware's library logged `SAN transport mode requires a snapshot.` as a
  warning at `Open`. Nothing else was logged at warning level.

**The development version**, run the same way before the change above (cases with 8 in flight and with 1):

| Requests | Library | Rate | Outstanding at most | Time inside a `WriteAsync` |
|---|---|---|---|---|
| 256 KiB | development version, 8 in flight | 82 MiB/s | 8 | 2.7 ms |
| 256 KiB | VMware VDDK 9.1 | 82 MiB/s | 16 | 33 µs |
| 256 KiB | development version, 1 in flight | 73 MiB/s | 2 | 3.0 ms |
| 64 KiB | development version, 8 in flight | 78 MiB/s | 10 | 0.8 ms |
| 64 KiB | VMware VDDK 9.1 | 79 MiB/s | 16 | 20 µs |
| 64 KiB | development version, 1 in flight | 45 MiB/s | 3 | 1.25 ms |

It wrote the same data at the same rate, but its `WriteAsync` returned only once the write was on the wire, and
waited while eight requests were in flight: the plugin's worker thread, one per connection, spent nearly the whole
copy inside `WriteAsync`, where a read, a flush or another command queued behind the writes waits. This led to D-A008
point 1. It also logged `OpenVDDK.nbd.write.inFlight` as an unknown project key at `InitEx`, honouring it all the
same; the key is registered since.

## Still open

- A network with more latency; reads between the writes; a datastore that fills; virt-v2v writing a disk.
