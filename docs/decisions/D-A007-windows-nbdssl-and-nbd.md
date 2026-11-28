# D-A007 — A Windows build: `vixDiskLib.dll` with NBDSSL and NBD

- Date: 2026-11-27
- Contract: §6, §8, §9, §10, §11.1, §49, §81, §82, §122, §124, §125, §127, §129
- Status: accepted (2026-11-28; proposed 2026-11-27). The contract text below is applied in LibreVDDK document
  version 26.11.28.2, with the first Windows build (§117).
  Amends D-0013 (Windows lab hosts run test programs), D-0015 (the deferred runtime start is a Linux rule),
  D-0046 (VDDK 9.1 is the reference for Windows tests) and, for the Windows kit only, D-A006 point 2.
- Packages, kept privately with the Linux packages (§49, §121):
  - `VMware-vix-disklib-8.0.3-23950268.x86_64.zip`, VDDK 8.0.3 for Windows
  - `VMware-vix-disklib-9.1.0.0.25379531.x86_64.zip`, VDDK 9.1 for Windows

  Both came from VMware's download page, as the Linux packages did (D-0053 item 4). Their
  `doc/vmware-general-terms.pdf` is the same file as the Linux packages' (SHA-256
  `7ca6efae3eab3336e76dada258fafe808e0601d4ae7e5044ef1fff14be8d6758`), so items 4 and 5 of D-0053 apply to them
  unchanged. The VDDK 7.0.3 package for Windows is not used (D-0046).

## Context

LibreVDDK builds only for Linux x86-64. The contract lists Windows DLL compatibility among the non-goals (§6),
puts Windows builds outside the project's scope (§81), and runs every project step in Linux (§125, D-0013).

Backup products run on Windows as well. They load `vixDiskLib.dll` from a VDDK folder and use it over NBDSSL and
NBD from any Windows server that reaches vCenter or the ESXi hosts. HotAdd needs the program on a Windows VM that
serves as the proxy, and a Windows counterpart of the Linux device layer: disk discovery, host safety, raw disk
I/O and the journal's locks and permissions. It is left for a later decision.

**The code.** The transports NBDSSL and NBD, the vSphere session, NFC and the VMDK descriptor are Go without
operating system calls, and compile for Windows today. The Linux-only parts are the HotAdd device layer
(`internal/linuxdev`), the journal's `flock`, the owner checks of the log file and the journal, a few fixed paths,
and at the C boundary the pthread calls of `cabi/shim.c`, the version script and the ELF post-link step.

**What the Windows packages show.** These facts were read from the DLLs' PE headers and export tables and from the
import libraries, never from code sections, as D-0053 item 5 describes for the Linux library:

- VDDK 8.0.3's DLL exports 46 functions: the 43 public functions of the Linux library and three internal ones,
  counted and not named here (D-0054). VDDK 9.1's DLL exports 50: four more functions of VDDK 9.x.
- Both import libraries declare every function by name. The ordinals follow the alphabetical order of the names,
  so they differ between 8.0.3 and 9.1. The 8.0.3 package's sample program, built with MSVC 14.36, imports the 34
  functions it uses by name. A consumer therefore finds a function by its name, never by its ordinal.
- The 9.1 package's sample program imports three of the four newer functions.
- On Windows the header packs its structures to 4 bytes, and `long` is 4 bytes there. The project's own
  declarations compiled that way give `VixDiskLibConnectParams` 116 bytes instead of 128 (fields after
  `privateUse` move by 8), the first block of `VixDiskLibBlockList` at offset 4 instead of 8 and the `capacity`
  of `VixDiskLibCreateParams` at offset 12 instead of 16. `VixDiskLibInfo` keeps its layout.
- Both DLLs use the Universal C Runtime (`api-ms-win-crt-*`).

## Decision

1. **Target.** A Windows x86-64 build of the library, `vixDiskLib.dll`, with the import library `vixDiskLib.lib`,
   for Windows 10 and Windows Server 2016 or newer (the oldest Windows that Go 1.26 supports). It is built from
   the same source as the Linux library. The Linux library and its gates do not change.

2. **Exports: VDDK 8.0.3's public functions only.** The DLL exports exactly the 43 public functions of VDDK
   8.0.3, by name, and nothing else: none of the internal functions (D-0008), none of VDDK 9.x's functions, no
   Go runtime symbol and no bridge function. Ordinals carry no meaning and are not matched.
   - A program that imports a function the DLL lacks does not load; the 9.1 package's sample program is such a
     program. A program that looks such a function up with `GetProcAddress` gets NULL.

3. **Layout.** The Windows layout of VDDK 8.0.3's declarations: 4-byte packing and a 4-byte `long`.
   - The numbers come from a layout probe compiled against the official Windows header in the private
     environment, as D-0005 allows; only the probe's numeric output is committed, as
     `abi/vddk-8.0.3-win64/layout.json`.
   - The project's header packs its structures to 4 bytes when `_WIN32` is defined and compiles with MSVC and
     with mingw-w64. `cabi/layout_assert.c` pins the Windows numbers at compile time as it pins the Linux ones.
   - Fields that the packing leaves misaligned, such as the blocks of `VixDiskLibBlockList`, are read and written
     in `cabi/shim.c`, because cgo cannot address them.

4. **Transports.** NBDSSL and NBD work as on Linux, reads and writes alike, with the same switches (D-A001,
   D-A002). HotAdd is not built for Windows; the library reports it as unable to run on this machine, the case
   the code already handles outside a VMware VM, with a message that names the Windows build:

   | The program asks for | The Windows build |
   |---|---|
   | `nbdssl:nbd`, `nbd`, no list | NBDSSL or NBD, as on Linux |
   | `hotadd:nbdssl:nbd` | Open skips HotAdd with one log line and tries NBDSSL, then NBD |
   | `hotadd` alone | ConnectEx answers "No transport modes available to access disks", as outside a VM (NBD-0021) |
   | a write with `hotadd:nbdssl` | the open moves on to NBDSSL, as from a HotAdd that cannot run here (D-A003) |
   | `ListTransportModes` | `nbdssl:nbd`: what this build supports, as `file` and `san` are left out on Linux |
   | `PrepareForAccess`, `EndAccess` | as on Linux; they use only vSphere |
   | `Cleanup` | 0 cleaned and 0 remaining, without a journal |

   Unlike the reference, the library does not use HotAdd on a Windows VM that could serve as a proxy. This is a
   known difference until a later decision adds HotAdd.

5. **Runtime start and unload.** Windows has no `fork`, so the reason for the deferred start of §11.1 does not
   apply there. The Go runtime starts when the DLL is loaded, as Go starts it in any Windows DLL; `ovxtool
   defer-go-init` and `make fork-test` stay Linux-only.
   - A Go runtime cannot be unloaded, so the DLL pins itself in memory: `FreeLibrary` leaves it loaded and later
     calls keep working.
   - The rules for callbacks, threads and locks (§13) stay; `cabi/shim.c` implements them with Windows
     primitives (one-time initialization, slim reader/writer locks, thread-local storage).

6. **Behaviour that depends on the system.** One behaviour on both systems, with these Windows forms:
   - Windows system errors map to the VIX codes of their Linux counterparts: refused, reset or timed-out
     connections, access denied, file not found, no space.
   - The owner checks of the log file and its folder use the file's owner and access list in place of the user ID
     and the mode bits.
   - Paths passed as `char *` are read as VDDK 9.1 reads them on Windows; the encoding is the first observation
     of the Windows work.
   - The configuration file passed to `InitEx` and the `OPENVIX_` variables keep their meaning.

7. **Build.** The DLL is cross-built in a second pinned build container, `tools/container/Containerfile.win64`
   (§82), next to the EL8 container, which does not change (chosen 2026-11-28). Windows hosts still do not
   build.
   - The toolchain is mingw-w64 GCC 14.2 for the Universal C Runtime, with binutils 2.44 and mingw-w64 12.0,
     from Debian 13: the base image is pinned by digest, the package archive by snapshot date and the packages by
     version, and Go is the one of the EL8 container, pinned by SHA-256. The DLL uses the Universal C Runtime,
     as VMware's DLL does, and links libgcc statically, so it imports only DLLs that are part of Windows:
     `KERNEL32.dll` and the C runtime's `api-ms-win-crt-*` sets.
   - The Go code is built as an archive, and the cross compiler links the DLL from it with the flags of Go's own
     DLL link. A DLL built by Go would also export the bridge functions, because Go adds an export list of its
     own.
   - A module definition file, `cabi/vixDiskLib.def`, lists the 43 exports. It is the DLL's only export list,
     and the import library is made from it.
   - The DLL carries a version resource with LibreVDDK's name and version (§86), and no VMware names or marks.
   - The PE timestamp is left out and the image base is fixed, so `make repro-windows` proves the DLL and its
     import library byte-identical.
   - A PE gate checks the machine type, the exports against the manifest, the imported DLLs against an allowed
     list, the ASLR, high-entropy ASLR and DEP flags, the version resource and the import library.
   - `make check` runs `go vet` for Windows without cgo. `make check-windows`, in the Windows container, runs it
     with cgo, builds the DLL, which compiles the layout pins for Windows, runs the PE gate and builds the test
     programs for a Windows host.

8. **Reference.** VDDK 8.0.3 for Windows supplies the interface facts: the exports, the binding by name and the
   layout probe. VDDK 9.1 for Windows is the reference library for the Windows tests, for reads and writes
   alike; it is already the reference for writes (D-A001). Both are used as the Linux packages are: kept
   privately, test input only, examined only through their dynamic tables and by running them.
   - The observations call only functions and arguments of VDDK 8.0.3's interface.
   - Where VDDK 9.1 on Windows answers as VDDK 9.1 on Linux does and unlike VDDK 8.0.3, the library keeps 8.0.3's
     answer, and the record names the difference. Behaviour that exists only on Windows, such as path
     encoding, log location and network errors, follows VDDK 9.1 on Windows.
   - The reference's `vstor2` driver is never installed; NBDSSL and NBD do not need it.

9. **Tests on Windows.** The Windows hosts of the lab's Hyper-V test cluster (Windows Server) run the Windows
   tests.
   - Lab operations stay in Linux: programs cross-built in the container are copied to a host over SSH, run there,
     and their output is brought back. No project tool is built and no project script is written for Windows.
   - A run uses a folder made for it and changes no host configuration. It installs nothing: no driver, no
     service. Credentials are read at run time as §125 requires and never reach the host's disk.
   - VDDK 9.1's DLLs need the Visual C++ 2015-2022 runtime, which the lab's Windows hosts lacked. It was installed
     once on the test host for these tests (2026-11-28); the library needs no runtime of its own.
   - The consumers are nbdkit with its VDDK plugin and the project's `conformance`, `vixcopy` and `vixmulti`, all
     cross-built for Windows. `make nbdkit-windows` builds nbdkit 1.48.1 with `tests/nbdkit/windows-vddk.patch`,
     which lets the VDDK plugin build and load the DLL on Windows. The library swap test (§124) runs them with
     VMware's DLL and then with the library. VMware's sample programs are not used in tests (2026-11-28).
   - Each record says whether the test host is a VMware VM, because the reference's answer to a list with
     HotAdd depends on it.

10. **Kits.** The Windows runtime kit is `librevddk-runtime-<version>-<commit>-windows-x64.zip`. It holds
    `bin\vixDiskLib.dll` (where VMware's package has it), the README, `KNOWN-DIFFERENCES`, the licence files, the
    SBOM, `BUILD.txt` and `SHA256SUMS`. It carries no `openvddk-admin`: that program's tasks are HotAdd recovery
    and a diagnostic bundle of a Linux worker. The Windows developer kit adds `include\`, `lib\vixDiskLib.lib`,
    `vixDiskLib.def` and the examples.

## Contract text

Applied with the first Windows build, in one revision (26.11.28.2):

- **Header.** The binary targets name `vixDiskLib.dll` for Windows x86-64 next to the Linux library.
- **§6.** "Windows DLL compatibility" leaves the non-goals; HotAdd, SAN and the mount library on Windows join them.
- **§8.** A subsection for the Windows artifact: `vixDiskLib.dll` and `vixDiskLib.lib`, the 43 exports of VDDK
  8.0.3 by name, no ordinal binding (point 2).
- **§9.** The PE checks of point 7, next to the ELF checks.
- **§10.** The Windows layout and its probe (point 3); `abi/vddk-8.0.3-win64/` holds the manifest, the layout and
  the public export facts, with the internal functions counted (D-0054).
- **§11.1.** The deferred start is a Linux rule; on Windows the runtime starts at load and the DLL pins itself
  (point 5).
- **§49.** The Windows packages and their hashes; VDDK 9.1 for Windows is the reference for Windows tests (point 8).
- **§81.** The target table gains `windows/amd64`, Windows 10 and Windows Server 2016 or newer, the Universal C
  Runtime; the sentence that puts Windows builds outside the scope goes.
- **§82.** The Windows build container and its toolchain, pinned like the EL8 container; `make repro-windows`
  covers the DLL.
- **§122.** HotAdd is not built for Windows (point 4).
- **§124.** The Windows swap test with nbdkit's VDDK plugin and the project's consumers (point 9).
- **§125.** Windows lab hosts run cross-built test programs over SSH; every other project step stays in Linux
  (point 9, amending D-0013).
- **§127, §129.** The Windows kits (point 10).
- **§123.** The decision log gains this row.

## Consequences

- **Code.**
  - Linux-only files get `//go:build linux`: the device layer of `internal/linuxdev`, `internal/hotadd/system.go`,
    the journal lock and the fault tests' self-kill.
  - The data types and UUID helpers that HotAdd and vSphere share keep compiling on both systems.
  - One check in `internal/core`, that HotAdd is built for this system and the machine is a VMware VM, takes the
    place of the VMware VM check where it decides about HotAdd.
  - Per-system files cover the log file's owner checks, the process name, the journal folder's default path and
    the error mapping. cgo links `-lpthread` on Linux only.
- **ABI records.** New observations ABI-A001 and on: the exports and their binding, the layout probe, path
  encoding, log location, network errors, and the answer to a HotAdd-only list on a host that is not a VMware VM.
- **Documents.** README, the user guide, KNOWN-DIFFERENCES and the compatibility matrix gain Windows sections;
  COMPATIBILITY.md keeps one row per function, with the Windows status in its notes.
- **Not planned here:** HotAdd on Windows, 32-bit Windows, ARM64, and the four functions of VDDK 9.x.

## Implementation plan

1. **Platform split.** Build tags and per-system files as listed above; `GOOS=windows go vet ./...` joins
   `make check`. The Linux gates stay green, and the Linux library's behaviour does not change.
2. **Windows facts.** The observations ABI-A001 and on, with VDDK 8.0.3 for the interface and VDDK 9.1 for
   behaviour, on a Hyper-V test host.
3. **The DLL.** The toolchain in the container, the Windows primitives in `shim.c`, the module definition file,
   the header's packing and the layout pins, the version resource, the PE gate, `make lib-windows` and the
   repro check.
4. **Tests on the Hyper-V hosts.** Conformance against the recorded transcript, the swap test with nbdkit,
   `vixcopy` and `vixmulti` over NBDSSL and NBD, reads and writes, through vCenter and on an ESXi host directly,
   compared with VDDK 9.1 on the same host. A load test takes the place of `make fork-test`: it loads
   the DLL, calls it from several threads, and frees it.
5. **Kits and documents.** The Windows kits, the SBOM entry for the DLL, the documents and the contract text
   above, in one change with the first Windows build.
6. **Later, by its own decision:** HotAdd from a Windows proxy VM.
