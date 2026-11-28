# D-A008 — WriteAsync and writes in flight over NBDSSL and NBD

- Date: 2026-11-28
- Contract: §131
- Status: accepted (2026-11-28, contract 26.11.28.1). Amends D-A002 point 6: its "One at a time" and its
  "WriteAsync". Writes over HotAdd keep D-A003 point 7: `WriteAsync` completes on the calling thread there.
- Reference for writes: VMware VDDK 9.1, as for D-A001.

## Context

D-A002 kept one write request in flight per handle, and its `WriteAsync` made the write on the calling thread and
called back before it returned. VMware's library does otherwise over NBDSSL and NBD (NET-A002):

- NW3: `WriteAsync` returns 25000 (`VIX_ASYNC`) and the callback runs later on a thread of the library, the same
  thread for every callback of an open;
- NW1: eight `WriteAsync` calls of 64 KiB were all sent before the first reply; of eight calls of 4 MiB, the next
  request started before the previous reply, so at most two were outstanding. The host answered out of order, each
  reply naming its own request's offset and length.

With one request in flight a write waits one round trip for each request of up to 4 MiB, and a program that keeps
several `WriteAsync` calls outstanding to hide the network's latency gains nothing; its own thread is also held for
the whole write. The session already matches replies by operation number, as reads keep several requests in flight,
and the reply of a write is checked against its own request's offset and length (D-A002 point 6). D-A002 left
several writes in flight to a later change; this is that change.

## Decision

1. **WriteAsync over NBDSSL and NBD.** It returns `VIX_ASYNC` once the write is checked and accepted, before
   anything is sent, as VMware's library returns (NBD-A005). A goroutine of the handle sends the accepted writes in
   the order of the calls, and the callback runs on a library thread when the write's replies have come, as with
   VMware's library. The program's buffer is used until the callback. As before:
   - a refusal before anything is sent (a read-only handle, a NULL buffer, a range past the end, or zero sectors,
     which succeeds) goes to the callback before `WriteAsync` returns;
   - an invalid handle and a call in the other I/O mode than the handle's first write are returned at once,
     without a callback.
2. **Writes in flight.** Requests of several calls are in flight together on the disk's session, `Write` calls
   from several threads included, up to `OpenVDDK.nbd.write.inFlight` (1 to 64; default 16). nbdkit's VDDK plugin
   keeps up to 16 `WriteAsync` calls outstanding with its default threads, and VMware's library took all 16
   (NBD-A005). A call larger than 4 MiB sends its requests one after another without waiting for their replies. The
   pieces of one request never mix with another's. `1` restores one request at a time on the wire; `WriteAsync`
   still returns at once, and the accepted writes wait in the handle's queue.
3. **Order.** Requests go out in the order of the calls, and the host may complete them in any order.
   Overlapping writes in flight together land in an undefined order, as overlapping `pwrite` calls do over HotAdd
   (§126.13); a program that needs one waits for the earlier callback.
4. **Reads, Flush and Close.** `Read`, `ReadAsync`, `Flush` and `Close` wait for every write accepted before them,
   sent or still queued, and no write is accepted while they run: a `WriteAsync` meanwhile waits for them. A `Flush`
   therefore covers every write accepted before it. `Wait` returns when every callback of the handle has returned;
   `Close` waits for them first.
5. **Errors.** Each call gets the result of its own requests, with the codes of D-A002 point 8. After a refused
   write the host ends the session, so the requests still in flight fail with 14009 and later calls fail without
   being sent. `Flush` and `Close` return the refusal (8 or 7), not the 14009 that followed it, whatever order the
   replies were handled in.
6. **Callbacks.** They run on library threads, not on one thread for each handle as observed for VMware's library,
   and with no lock of the library held. A callback may call the library again, but not `Wait` or `Close` for its
   own handle: both wait for the callback, as they do for a `ReadAsync` callback.
7. **HotAdd.** Unchanged: `WriteAsync` writes on the calling thread and calls back before it returns, as VMware's
   library does over HotAdd (HOTADD-A001, HW4) and as `ReadAsync` over HotAdd does (HOTADD-0004).

## Observed

The candidate rows NW1 and NW3 of NBD-A001 were recorded before this change, with one request in flight and the
callback on the calling thread. NBD-A004 repeats them with LibreVDDK 26.11.28 over NBDSSL: every call returned before
its write was sent, no callback ran on the calling thread, every write read back exactly, and 64 KiB writes were 1.5
to 1.7 times as fast with 16 requests in flight as with one.

NBD-A005 runs nbdkit's VDDK plugin with `nbdcopy` through both libraries. A development version of this change
returned from `WriteAsync` only once the write's requests were sent: it held the plugin's one worker thread for
0.8 to 3 ms per call, where VMware's library returned in 20 to 33 µs, which led to point 1. With point 1 and 16 in
flight, LibreVDDK's `WriteAsync` returned in 13 to 19 µs, and both libraries wrote the same data at the same rate.

A capture of the wire, and writes in flight on a datastore that fills, are still to be recorded.

## Consequences

- KNOWN-DIFFERENCES no longer lists `WriteAsync` over NBDSSL and NBD as a difference. The thread of the callbacks
  is the one difference left (point 6).
- SECURITY.md says that the library uses a `WriteAsync` buffer until its callback, as it uses a `ReadAsync` one.
- The developer guide tells programs to keep the buffer of a `WriteAsync` unchanged until its callback and to wait
  for the callback of an earlier write that a later one overlaps.
- The kit's README lists `OpenVDDK.nbd.write.inFlight`.
- The accepted writes of a handle are not bounded in number: they hold only the program's buffers, and a program
  bounds them by the calls it keeps outstanding, as nbdkit does with its threads.
- More data is in flight when a datastore fills: the host may refuse a later request of those in flight. After any
  failed write the data written since the last successful `Flush` is undefined, as before (D-A002 point 7).
