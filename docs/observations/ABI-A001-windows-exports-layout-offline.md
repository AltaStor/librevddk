# ABI-A001 — VDDK on Windows: exports, binding, layout and offline behavior (D-A007)

- **Reference:**
  - VDDK 8.0.3 build 23950268 for Windows, package SHA-256
    `1d81cf4b393fa75f23312a33532d3cad8bd2fa7fa137992adea01c897cc00eec`; `bin\vixDiskLib.dll`, SHA-256
    `f2b4924f7168998aee92eb37f520379d59d4c2e6ccef798542ccda84e149a566`;
  - VDDK 9.1.0.0 build 25379531 for Windows, package SHA-256
    `9c2cd70398bae4ad5802c730cfe2d56e86691fa105a875f04fd0c60847b89bb0`; `bin\vixDiskLib.dll`, SHA-256
    `2ac8d6a753e77921a7f2fe3e0b7a4e6b6c3ecf5a0c3536d6ebedae5446f6240b`.
- **Candidate:** LibreVDDK 26.11.28's `vixDiskLib.dll`, built in the Windows build container from the commit that
  added it and the changes to the test consumers that followed it.
- **Environment:**
  - the PE tables of both DLLs, read in the Windows build container with the cross toolchain's `objdump`;
  - the Windows host winhost1: Windows Server, build 26100, a Hyper-V host and not a VMware VM, with the Visual C++
    2015-2022 runtime 14.44.35211.0 installed for these runs.
- **Tools:** `tests/abi/layout_probe.c` built with mingw-w64 against the official Windows header
  (`-DOVX_OFFICIAL_HEADER`) and against the project's header; `tests/abi/conformance.c` built for Windows, run
  against both references and the candidate; `ovxtool conform-diff`.
- **Date:** 2026-11-28. **Evidence:** the transcripts, the probes' output and the export counts, kept privately.

## Observed

- **Exports.** VDDK 8.0.3's DLL exports 46 functions: the 43 public functions of the Linux library and three
  others. VDDK 9.1's DLL exports 50: the same 43 and seven others. The others are counted, not named (D-0054).
- **Binding.** Both import libraries (`lib\vixDiskLib.lib`) declare every entry by name: 46 and 50 short import
  entries of name type NAME, none by ordinal. In both DLLs the ordinals follow the sorted names, so they shift
  between versions: `VixDiskLib_Wait` is ordinal 43 in 8.0.3 and 47 in 9.1, and 40 in the candidate, whose
  ordinals also follow its sorted names. The candidate's import library, made by GNU dlltool, holds import objects
  rather than short import entries, also by name.
- **Run-time needs.** VDDK 9.1's DLLs import `VCRUNTIME140.dll`, `VCRUNTIME140_1.dll`, `MSVCP140.dll` and
  `MSVCP140_ATOMIC_WAIT.dll`. On a Windows Server host without the Visual C++ runtime they do not load; the
  candidate imports only `KERNEL32.dll` and the C runtime's `api-ms-win-crt-*` sets.
- **The reference's folder.** VDDK 9.1's `vixDiskLib.dll` loads its transport module and its vSphere access
  module from its `bin` folder, and those need the other DLLs there. When the program runs from another folder and
  `bin` is not on `PATH`, both fail to load (error 126, a module not found), `ListTransportModes` answers
  `file:nbd`, and a remote open fails. With `bin` on the program's `PATH`, or the program in `bin`, all of it loads.
  The candidate is one DLL and needs neither.
- **Layout.** The probe built against the official Windows header prints the same 60 values as the probe built
  against the project's header, recorded as `abi/vddk-8.0.3-win64/layout.json`: 4-byte packing and a 4-byte
  `long`. `VixDiskLibConnectParams` has 116 bytes, the first block of `VixDiskLibBlockList` is at offset 4 and the
  `capacity` of `VixDiskLibCreateParams` at offset 12.
- **The reference's own view of the layout.** A block from VDDK 9.1's `AllocateConnectParams` has non-zero bytes
  at offsets 72 to 85 on Windows, which are `reserved` and `state` in the Windows layout; on Linux they are at 80
  to 91.
- **Offline behavior.** All 76 offline cases ran on winhost1 against both libraries, one child process per case,
  with VDDK 9.1's `bin` on `PATH`.

  | Case | VDDK 9.1 on Windows | VDDK 8.0.3 on Linux (recorded) | Candidate on Windows |
  |---|---|---|---|
  | `ListTransportModes` after `InitEx` | `file:san:hotadd:nbdssl:nbd` | `file:san:hotadd:nbdssl:nbd` | `nbdssl:nbd` |
  | `InitEx` with client 8.1, 8.3, 9.0 | 0 | 6 | 6 |
  | `InitEx`, `Exit`, `InitEx` | 0, 0, then an access violation | 0, 0 | 0, 0 |
  | `Connect` with a NULL output, `GetInfo` with a garbage handle | access violation | SIGSEGV | 3 and 1000, as on Linux |

  Every other case answers the same in the three columns. VDDK 9.1 on Linux answers as on Windows: it accepts
  client 8.1, 8.3 and 9.0, and after the second `InitEx` of a re-initialization has returned 0 it ends the process,
  there with SIGABRT.
- **Candidate against the recorded transcript.** `conform-diff` of the candidate on Windows against VDDK 8.0.3's
  recorded transcript gives the result of the Linux library: 70 cases match, 6 differ as expected and none is
  unexplained.

## Consequences

- The Windows build answers as the Linux library does in every offline case, and its layout is the reference's.
- The client-version answers stay those of VDDK 8.0.3, as D-A007 point 8 says for a VDDK 9.1 answer that differs
  from 8.0.3 on both systems. The re-initialization crash is a reference defect and is not reproduced (§100).
- Test runs of VDDK 9.1 on Windows put its `bin` on the program's `PATH`; the live runs (NBD-A006) do.

## Confidence

High for the exports, the layout and the offline cases: they come from the files themselves and from runs of both
libraries on the same host. The transport list is that of one host that is not a VMware VM. A first run without
`bin` on `PATH` answered `file:nbd` and re-initialized without a crash, because VDDK's modules had not loaded; it
is not used here.
