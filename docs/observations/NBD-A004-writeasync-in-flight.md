# NBD-A004 — LibreVDDK's asynchronous WriteAsync with writes in flight over NBDSSL (D-A008)

- **Why:** the first live runs of D-A008. They repeat NET-A002's NW1 and NW3 with the candidate and compare one
  write request in flight with sixteen.
- **Library:** LibreVDDK 26.11.28 built outside the EL8 build container from this change before it was committed,
  with `WriteAsync` returning after its checks and 16 requests in flight by default.
- **Environment:**
  - vCenter 8.0.3 build 24022515, the ESXi host host1 (NFC version 11);
  - the target VM vm1, powered off, no snapshot: its 10 GiB thick flat disk `[datastore1] vm1/vm1.vmdk`;
  - the program on a Linux machine outside vSphere, over NBDSSL.
- **Consumer:** `asyncwrite`, written for these runs against the project's header. It reads the region at 8 GiB,
  writes a pattern there with N `WriteAsync` calls of S sectors before one `Wait`, calls `Flush`, reads the pattern
  back through the same handle, writes the original content back the same way, calls `Flush` and `Close`, and
  checks the restored content through a read-only open of its own connection. For every call it records the return
  value, the callback's result and thread (`gettid`), and the order in which the callbacks ran.
- **Configuration:** `OpenVDDK.nbd.write = "true"` alone (16 in flight), or with `OpenVDDK.nbd.write.inFlight = 1`.
- **Date:** 2026-11-28. **Evidence:** the program's output and the library's log of every run, kept privately.

## Results

Every `WriteAsync` returned 25000 (`VIX_ASYNC`), every callback reported 0, `Wait` returned 0 after the last
callback, and every pattern and every restored region read back exactly, the restored one also through the
read-only open. The disk was left with its content as before and a new content ID.

| Case | In flight | Calls | All calls returned after | Wait after, pattern / restore | MiB/s, pattern / restore |
|---|---|---|---|---|---|
| aw1 | 16 | 8 of 64 KiB | under 1 ms, no callback before | 0.036 s / 0.005 s | 14 / 102 |
| aw2 | 16 | 32 of 64 KiB | under 1 ms, no callback before | 0.043 s / 0.017 s | 47 / 119 |
| aw3 | 1 | 32 of 64 KiB | under 1 ms, no callback before | 0.066 s / 0.029 s | 30 / 70 |
| aw4 | 16 | 8 of 4 MiB | under 1 ms, no callback before | 0.319 to 0.642 s / 0.274 to 0.302 s | 50 to 100 / 106 to 117 |
| aw5 | 1 | 8 of 4 MiB | under 1 ms, no callback before | 0.322 to 0.340 s / 0.280 to 0.296 s | 94 to 99 / 108 to 114 |

aw4 and aw5 ran three times each; the other cases once.

- **The calls.** Every call returned before its write was sent, with one request in flight as with sixteen: the
  accepted writes wait in the handle's queue, and the callbacks all came after the last call had returned.
- **Rate.** On this network, 64 KiB writes were 1.5 to 1.7 times as fast with sixteen requests in flight as with
  one (aw2, aw3). The first pass of each run also sets the content ID. 4 MiB writes ran at the same rate either way
  (aw4, aw5): the link, not the round trip, limited them. aw4's first pattern pass took 0.64 s once and 0.32 to
  0.35 s in the two repeats.
- **Threads.** No callback ran on the calling thread. The callbacks of one pass ran on several library threads;
  VMware's library ran every callback of an open on one thread (NET-A002, NW3). D-A008 point 6 states the
  difference.
- **Order.** Callbacks ran out of the calls' order in aw1 and aw2 (for example 0 2 3 1 4 5 6 7 in aw1): each
  callback runs on its own goroutine, so their order says nothing about the order of the host's replies, which was
  not captured.

## Still open

- A capture of the requests and replies on the wire (NBD and NBDSSL), as in NET-A002's NW1.
- Writes in flight on a datastore that fills (NW2 with several requests in flight).
- A network with more latency, where the gain for small writes should be larger.
