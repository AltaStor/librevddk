# ABI-A002 — VDDK on Windows: local paths and a HotAdd-only transport list (D-A007)

- **Why:** two of the Windows observations D-A007 names: how a path passed as `char *` is read (point 6), and the
  answer to a list whose only transport is HotAdd on a host that is not a VMware VM.
- **Reference:** VDDK 9.1.0.0 build 25379531 for Windows (ABI-A001), with its `bin` on the program's `PATH`.
- **Candidate:** LibreVDDK 26.11.28's `vixDiskLib.dll` (NBD-A006).
- **Environment:** the Windows host winhost1 (ABI-A001), not a VMware VM; its ANSI code page is 1252. vCenter 8.0.3
  and the target VM vm1 of NBD-A006.
- **Consumer:** `vixcopy` built for Windows, querying vm1's allocated blocks over NBD without reading data. Its
  arguments reach it in the ANSI code page, and it passes them to the library unchanged.
- **Date:** 2026-11-28. **Evidence:** every run's summary and the libraries' logs, kept privately.

## Local paths

The configuration file passed to `InitEx` was the probe. Its content was the same in two folders, `cfg-ascii`
and `cfg-ë` (U+00EB): log levels 0, which silence the candidate, and a send buffer of 262144 bytes, which VDDK
logs when it applies it. Whether a library had read the file showed in its log.

| Path bytes passed to `InitEx` | VDDK 9.1 | Candidate |
|---|---|---|
| `…\cfg-ascii\vix.conf` | read | read |
| `…\cfg-` and 0xC3 0xAB, the UTF-8 form of `ë` | read `cfg-ë` | read `cfg-ë` |
| `…\cfg-` and 0xEB, `ë` in code page 1252 | stops: "PANIC: NOT_IMPLEMENTED" in its Unicode code, then writes a minidump and hangs | does not find the file and goes on without it |

Both libraries read a `char *` path as UTF-8. A path whose bytes are not UTF-8 ends VDDK 9.1's process; the
candidate treats it as a file that does not exist, as it treats any configuration file it cannot read.

## A list with HotAdd alone

`ConnectEx` with the transport list `hotadd` returned 3 (`VIX_E_INVALID_ARG`) from both libraries, without
opening a connection: the answer on a Linux machine that is not a VMware VM (NBD-0021). The candidate's log names
the Windows build as the reason.

## Consequences

- Local paths need no conversion at the C boundary on Windows: the library decodes them as UTF-8, as VDDK 9.1
  does (D-A007 point 6). A program that holds a path in the ANSI code page passes it to VDDK 9.1 only if it is
  ASCII, and the same holds for LibreVDDK.
- The HotAdd-only answer is the reference's, as D-A007 point 4 says.

## Confidence

High for both: the same consumer and inputs against both libraries on one host. One code page (1252) and one
non-ASCII character were tried.
