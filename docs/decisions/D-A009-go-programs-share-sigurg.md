# D-A009 — Go programs that use the library: SIGURG shared with the program's runtime

- Date: 2026-12-03
- Contract: §11.2
- Status: accepted (2026-12-04, contract 26.12.03; proposed 2026-12-03).
- Origin: OpenVDDK issue 5, "Library fails to load from any Go program", reported against OpenVDDK 0.7.5 and
  reproduced with LibreVDDK 26.11.29.

## Context

The library's code is Go, and the library carries its own Go runtime. A Go runtime stops a goroutine for the garbage
collector and the scheduler by sending SIGURG to the goroutine's thread (asynchronous preemption).
On Linux the library's runtime starts at the first call into the library (§11.1) and installs its own SIGURG handler
then. It keeps the handler it replaced but never calls it for SIGURG: a runtime inside a library forwards only
the signals of a fault and SIGPIPE. On a thread that it does not run, it drops a SIGURG, assuming that no other handler
exists.

A Go program that links the library through cgo, or loads it with `dlopen`, has a runtime of its own, and that
runtime installed its SIGURG handler first. Once the library's runtime starts, the program's SIGURG reaches only
the library's handler and is lost. A goroutine of the program in a loop without a function call can no longer be
stopped, and the program's next garbage collection waits for it forever. The reporter's program keeps every
processor busy with such loops and runs five collections: without `InitEx` they end in 20 to 60 ms each; after
`InitEx` the first one never ends. In a real program the hang comes at the first collection that meets such a loop.

A C program that handles SIGURG itself, for out-of-band data on a socket, loses its signals in the same way.
VMware's library does not touch SIGURG.

The Go project does not support two Go runtimes in one process (golang/go#65050). Its reasons there are symbols that
the dynamic linker may merge and Go values passed between the runtimes. Neither applies here. The library's version
script keeps every symbol of its runtime local, and only C memory and handles cross the C interface (§11).
Signal handlers are what the two runtimes share. The library's runtime passes the signals of a fault and SIGPIPE
on to the program's handler when the library's Go code did not cause them, so SIGURG is the one that needs help.

## Decision

1. **The chain.** On Linux, when the start of the library's runtime replaces a SIGURG handler that the process had,
   the library installs a SIGURG handler of its own. It calls the runtime's handler and then the one that was
   replaced, with the signal's information, whether that handler takes it or not. Each Go runtime ignores a SIGURG
   on a thread that it does not run, and on its own threads it takes a SIGURG that it did not ask for as harmless, so
   each side may safely see the other's signals.
2. **No handler before.** When SIGURG had no handler (default or ignored), the library installs nothing more and its
   runtime's handler stays alone, as before. This is the usual case of a C program.
3. **What the program's handler sees.** It also receives the SIGURG signals that the library's runtime sends to its
   own threads and to the program's threads while they run in the library. A Go runtime ignores them. A C handler
   must take a SIGURG with nothing to read as harmless, as any handler of SIGURG must where a Go runtime runs.
4. **Handlers installed later.** A SIGURG handler that the program installs after its first call into the library
   replaces the chain, as it would replace any handler. The library's runtime then stops its goroutines only at
   function calls, and its collections may take longer, but the program keeps its signals. A program that handles
   SIGURG installs its handler before its first call into the library; a Go runtime always does.
5. **Windows.** No change. A Go runtime on Windows stops threads without signals. A Go DLL crashes in a Go program
   on Windows (golang/go#22192); LibreVDDK's DLL is linked from a Go archive instead (D-A007), and a Go program that
   uses it worked in every test (Observed).
6. **Go packages.** The library's Go packages stay internal for now, and a Go program uses the C interface through
   cgo, as it uses VMware's library. The reporter's other proposal, Go packages that a Go program imports directly,
   is left to a decision of its own.

## Observed

On a Debian 13 machine with 4 processors, with the library built from LibreVDDK 26.11.29 and from this change:

| Program | 26.11.29 | With the chain |
|---|---|---|
| The reporter's program (busy loops on every processor, five collections) | hangs after `InitEx` | each collection 20 to 80 ms, as without `InitEx` |
| `gohost` (`make signal-test`): the same loops, Go message callbacks and calls into the library meanwhile | hangs after `InitEx` | passes; collections 5 to 109 ms |
| `sigurgtest` (`make signal-test`): a C handler, three SIGURG raised after `InitEx` | 0 of 3 seen | 3 of 3 seen, sometimes with up to 4 of the library's own |
| A Go program reading 1 GiB of vm1's disk over NBDSSL through vCenter 8.0.3, with busy loops on every processor and a collection every 50 ms | hangs after `Open` | 178 MiB/s, 51 collections, the longest 110 ms |

The data the Go program read had the SHA-256 that `vixcopy` read through the same library.

On Windows Server (winhost1, 6 processors) with the DLL of this change, `gohost` passed three times, its
collections taking 40 to 94 ms. The Go program read the same 1 GiB with the same SHA-256, at 107 MiB/s with busy loops
on every processor and at 136 MiB/s without them. With the busy loops the longest collection took 0.5 to 1.5 s,
while the loops and the library's threads competed for the 6 processors; without them it took 26 ms.

## Consequences

- §11.2 holds the rule. `make signal-test`, part of `make check`, runs `sigurgtest` and `gohost` under a time limit;
  both fail with 26.11.29.
- The developer guide says that Go programs use the library through cgo and what the program's SIGURG handler sees.
- KNOWN-DIFFERENCES lists the chain: VMware's library leaves SIGURG alone.
