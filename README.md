# LibreVDDK

LibreVDDK is a free and open-source Vendor Dependency Delete Kit (VDDK), not to be confused with
the VMware Virtual Disk Development Kit, which uses the same acronym.

LibreVDDK is a fork of OpenVDDK, which was originally written by Andrija Panić and reads virtual
disks only. LibreVDDK also writes disks and aims to cover more of the public API and behaviour of
VMware's VDDK. What it implements today is listed function by function in
[COMPATIBILITY.md](COMPATIBILITY.md).

LibreVDDK is an independent implementation of VMware's VixDiskLib, the virtual disk library of
VMware's VDDK 8.0.3, for Linux x86-64 and Windows x64. It is a drop-in replacement: it builds as
`libvixDiskLib.so.8.0.3` (with the `.so.8` and `.so` links) and, on Windows, as `vixDiskLib.dll`
with the import library `vixDiskLib.lib`, and has the same C interface, so programs written for
VixDiskLib, such as AltaStor Backup & Replication, nbdkit's VDDK plugin and virt-v2v, load it in
place of VMware's library without source changes.

LibreVDDK reads disks at a snapshot or, on a powered-off VM, as they are. It also writes the current
disk of a powered-off VM over HotAdd, NBDSSL and NBD, with no snapshot named. Writes are off by
default and are switched on explicitly (see "Switching writes on" below); so far they have been
tested on vSphere 8.0.3 only.

The library names itself LibreVDDK in its first log line, in the client identification it sends
to vCenter and ESXi and in its own log files (`librevddk-<user>/librevddk-<pid>.log`). The kits
are `librevddk-runtime-…` and `librevddk-devkit-…`, with the pkg-config module `librevddk`; the
administrative program is `librevddk-admin` and the Go module is `github.com/AltaStor/librevddk`
(D-A010). Log lines start with the function they belong to (`VixDiskLib_OpenEx: …`) or with
their text. OpenVDDK's names remain where existing setups depend on them: the `OpenVDDK.`
configuration keys, the `OPENVIX_` environment variables and the HotAdd journal directory
`/var/lib/openvix/hotadd`.

It was written from public documentation, the facts any program needs to link against the library,
and observation of what VMware's library visibly does when it runs. It contains no VMware code. How
each behaviour was learned is recorded in [docs/CLEAN-ROOM.md](docs/CLEAN-ROOM.md),
[PROVENANCE.md](PROVENANCE.md) and the observation records under
[docs/observations/](docs/observations/); for writes, in decisions D-A001 to D-A004 under
[docs/decisions/](docs/decisions/).

## Status

**LibreVDDK 26.12.25** is the current version; **LibreVDDK 26.11.27** was the first version of
the project. [CHANGELOG.md](CHANGELOG.md) lists LibreVDDK's changes since OpenVDDK 0.7.5.

**LibreVDDK** is based on **OpenVDDK 0.7.5** (released 2026-11-22; release notes:
[docs/RELEASE-NOTES-0.7.5.md](docs/RELEASE-NOTES-0.7.5.md)) with LibreVDDK's writes over HotAdd,
NBDSSL and NBD on top (D-A001 to D-A004) and a Windows build (D-A007).

LibreVDDK's build version is the date of its source in the form YY.MM.DD, such as 26.12.25.
The [VERSION](VERSION) file holds it, and the build stamps it into the library and `librevddk-admin`:
it is the `<version>` of the library's first log line, of the client identification sent to vCenter
and ESXi, and of the kit archive names (CONTRACT.md §86).

Pull requests are welcome: please read CONTRIBUTING.md first, and for anything larger than a small
fix open an issue before you start. Problem reports and questions are welcome as issues (see
"Reporting problems" below).

## What is supported

- vSphere 6.7, 7.0, 8.0 and 9.1 (tested on 6.7 U3, 7.0.3, 8.0.3 and 9.1.1; ESXi 7.0 GA verified over
  NBDSSL and NBD on a user's host), through vCenter and by signing in to an ESXi host directly,
  including a standalone host without vCenter
  ([docs/COMPATIBILITY-MATRIX.md](docs/COMPATIBILITY-MATRIX.md)). Writes were tested on vSphere
  8.0.3 on VMFS only ("Writing" in the matrix).
- Transports HotAdd, NBDSSL and NBD, listed as `hotadd:nbdssl:nbd` (D-0039). HotAdd is used through
  vCenter.
- Linux x86-64 with glibc 2.28 or newer.
- Windows x64, built for Windows 10 and Windows Server 2016 or newer, as `vixDiskLib.dll` over
  NBDSSL and NBD, reads and writes; HotAdd is not built for Windows. The DLL exports the 43 public
  functions of VDDK 8.0.3 by name and nothing else, needs no runtime besides Windows' own C runtime,
  and was tested against VMware's VDDK 9.1 for Windows on Windows Server (D-A007; "Windows" in
  [runtime/README.md](runtime/README.md)).
- The 43 public functions of VixDiskLib 8.0.3 with the reference library's SONAME and symbol
  versions; the status of each function is in [COMPATIBILITY.md](COMPATIBILITY.md). Behaviour that
  differs from VMware's library on purpose is listed in
  [runtime/KNOWN-DIFFERENCES.md](runtime/KNOWN-DIFFERENCES.md).
- Go programs, through the Go package `github.com/AltaStor/librevddk/go`, which builds the library
  into the program without cgo, on Linux and Windows, with the rules of the C interface (D-A011;
  "Go programs" in [devkit/GUIDE.md](devkit/GUIDE.md)). Its interface is at version 0 and may
  change from one release to the next.

How to install and run the library is described in the user guide,
[runtime/README.md](runtime/README.md); the developer guide is [devkit/GUIDE.md](devkit/GUIDE.md);
the recovery and diagnostic program `librevddk-admin` is described in [docs/ADMIN.md](docs/ADMIN.md).
For large disks over NBDSSL and NBD (several NFC sessions per disk, larger buffers, and how many
disks a host serves at once), see [docs/TUNING.md](docs/TUNING.md).

## Switching writes on

Writes are off by default, so a program that opens disks writable unless told otherwise (nbdkit
without `-r`) stays read-only after an upgrade of the library. While they are off, `Open` without
the read-only flag fails with 6, and the log says which switch turns writes on.

Each transport family has its own switch, set outside the program. Either place is enough:

| Writes over | Key in the file passed to `InitEx` | Or in the environment |
|---|---|---|
| NBDSSL and NBD | `OpenVDDK.nbd.write = "true"` | `OPENVIX_NBD_WRITE=1` |
| HotAdd | `OpenVDDK.hotadd.write = "true"` | `OPENVIX_HOTADD_WRITE=1` |

A switch is on with `1`, `true`, `yes` or `on`, and off with `0`, `false`, `no` or `off`; any other
value leaves writes off and is logged as a warning. Set an environment variable before the program
starts. The switch is a safety interlock, not an access control: who may write a disk is decided by
the privileges of the vCenter or ESXi account.

**In the configuration file.** Add the keys to the file the program passes to `VixDiskLib_InitEx`,
one per line, as for any other key:

```text
# /etc/librevddk/vddk.conf
OpenVDDK.nbd.write = "true"
OpenVDDK.hotadd.write = "true"
```

**With nbdkit's VDDK plugin.** The plugin passes the file named by `config=` to `InitEx`. Leave out
`-r` to write; here the disk is written over NBDSSL only:

```sh
nbdkit vddk libdir=/opt/librevddk-runtime config=/etc/librevddk/vddk.conf \
  server=vcenter1 user=administrator@vsphere.local password=+/root/vcenter-password \
  thumbprint="$VCENTER_THUMBPRINT" vm=moref=vm-1 transports=nbdssl \
  file='[datastore1] vm1/vm1.vmdk'
```

**In the environment.** For one command:

```sh
OPENVIX_NBD_WRITE=1 nbdkit vddk libdir=/opt/librevddk-runtime ...
```

For a systemd service, in a drop-in made with `systemctl edit <service>`, then restart the service:

```ini
[Service]
Environment=OPENVIX_NBD_WRITE=1
Environment=OPENVIX_HOTADD_WRITE=1
```

On Windows, for the programs started from one PowerShell window:

```powershell
$env:OPENVIX_NBD_WRITE = "1"
.\restore.exe ...
```

In `cmd` the same is `set OPENVIX_NBD_WRITE=1`. For a Windows service, the key in its configuration
file is the simplest place. HotAdd is not built for Windows, so only the NBDSSL and NBD switch has
an effect there.

**Check the log.** `InitEx` logs each switch that is on and where it came from:

```text
writes over NBDSSL and NBD enabled by OPENVIX_NBD_WRITE=1: a disk opened without the read-only flag may be written
```

**In the program.** A program writes as it does with VMware's library: it connects read-write with
no snapshot named and opens the disk without the read-only flag. Only a successful `Flush` says that
the data written before it is stored; `Close` flushes too and returns an error when that fails.

```c
/* params names the server, the credentials and the VM (vmxSpec "moref=vm-1") */
VixDiskLib_InitEx(8, 0, NULL, NULL, NULL, NULL, "/etc/librevddk/vddk.conf");
VixDiskLib_ConnectEx(&params, 0 /* readOnly */, NULL /* no snapshot */, "nbdssl", &conn);
VixDiskLib_Open(conn, "[datastore1] vm1/vm1.vmdk", 0 /* not read-only */, &disk);
VixDiskLib_Write(disk, startSector, numSectors, buf);
err = VixDiskLib_Flush(disk);
VixDiskLib_Close(disk);
```

**What may be written.**

- The current disk of a **powered-off** VM, opened with **no snapshot** named, by its current top
  file: its delta when the VM has snapshots, its base disk otherwise. Flat, sparse and SEsparse
  disks only.
- Anything else fails `Open` with 13 before any transport is tried: a snapshot named, a file lower
  in the chain, a running VM, an independent disk, a raw device mapping, an encrypted disk, a disk
  shared for multi-writer access.
- A write open tries the listed transports whose switch is on, in the list's order. It never moves
  from NBDSSL to clear-text NBD. A write over NBD crosses the network unencrypted and can be read
  and changed on the way, and the log warns at each such open.
- HotAdd writes need the worker's disk ID settings and an LVM devices file or filter on the worker,
  unless LVM is not installed there.
  Before a thin disk or a delta is attached for writing, its datastore's free space is checked, as
  ESXi stops the worker VM with a question when a datastore fills under HotAdd.
- `WriteMetadata` stores a key in the disk's descriptor over NBDSSL and NBD. Over HotAdd the value is gone once the disk
  is closed, as with VMware's library. `Shrink` and `Defragment` return 0 and change nothing, as VMware's do on a
  datastore's disk.

"Writing" in [runtime/README.md](runtime/README.md) describes writes in full, and
[runtime/KNOWN-DIFFERENCES.md](runtime/KNOWN-DIFFERENCES.md) lists where VMware's library writes and
LibreVDDK refuses (CONTRACT.md §37, D-A001 to D-A004).

## Build and test

All builds run in a pinned AlmaLinux 8 container under rootless Podman or Docker, on Linux or in WSL2
(CONTRACT.md §82, D-A016). In the source tree:

```sh
tools/container/run.sh make check          # the full gate: format, vet, unit and race tests,
                                           # library build, ABI gate, layout, conformance, ledger
tools/container/run.sh make repro          # two clean builds, byte-compared
tools/container/run.sh make env-report     # builder identity
```

The first run builds the container image, which needs network access. The build itself runs without
network access and takes the Go modules pinned in `go.mod` and `go.sum` from the container's module
cache (the `openvddk-gomod` volume). `OPENVIX_NETWORK=1` gives the runner network access to fill
that cache once, for example:

```sh
OPENVIX_NETWORK=1 tools/container/run.sh env GOPROXY=https://proxy.golang.org go mod download
```

The runner uses Podman when it is installed and Docker otherwise; `OPENVIX_ENGINE=podman` or
`OPENVIX_ENGINE=docker` chooses one. Under Docker the files in `build/` belong to root, so remove them with
`tools/container/run.sh make clean`, also before a change to Podman.

The library lands in `build/lib/`: `libvixDiskLib.so.8.0.3` plus the `.so.8` and `.so` links.
`make runtime` and `make devkit` build the kits from a committed tree: the runtime kit holds what
a program needs to run with the library (the library, `librevddk-admin` and the user guide);
the developer kit adds the headers, examples, a pkg-config file and the developer guide.
Their archives are `librevddk-runtime-<version>-<commit>-linux-x64.tar.gz` and
`librevddk-devkit-<version>-<commit>-linux-x64.tar.gz` (D-A014).
[TESTING.md](TESTING.md) lists every target.

The Windows library is cross-built in a second pinned container, on Debian 13 with mingw-w64 for
the Universal C Runtime; Windows hosts only run the programs built there (D-A007):

```sh
tools/container/run.sh --win64 make check-windows   # vixDiskLib.dll and vixDiskLib.lib, go vet,
                                                    # the PE gate and the Windows test programs
tools/container/run.sh --win64 make repro-windows   # two clean builds of the DLL, byte-compared
tools/container/run.sh --win64 make runtime-windows devkit-windows   # the Windows kits (zip)
```

The DLL lands in `build/windows/`. The Windows kits are
`librevddk-runtime-<version>-<commit>-windows-x64.zip`, with `bin\vixDiskLib.dll` where VMware's
package has it, and `librevddk-devkit-…-windows-x64.zip`, which adds the headers,
`lib\vixDiskLib.lib`, `lib\vixDiskLib.def` and the examples. Neither holds `librevddk-admin`, whose
tasks are those of a Linux HotAdd worker.

Differential runs against VMware's library need VMware's VDDK package, which you obtain yourself; it
is mounted read-only and is test input only:

```sh
OPENVIX_REF_DIR=/path/to/vmware-vix-disklib-distrib \
  tools/container/run.sh make differential
```

## Layout

- `cabi/`: C ABI boundary: exported functions, callbacks, version script, layout pins; Go bridge
  (`package main`, c-shared); for Windows the module definition file and the version resource.
- `go/`: the Go package `librevddk`, LibreVDDK's Go interface for programs built without cgo
  (D-A011).
- `include/`: independently written declarations: `openvix/vixdisklib_abi.h` and
  the source-compatibility header `vixDiskLib.h` (D-0038).
- `internal/`: Go implementation: `vix` errors, `lifecycle`, `config`, `handles`, `core`,
  `transport`, `logx`, `buildinfo`; HotAdd in `hotadd` (transaction, journal, recovery), `vsphere`
  (session, inventory, proxy reconfigure, access control), `linuxdev` (SCSI discovery, verified
  device I/O, host safety), `vmdk` (descriptor parser); NBD and NBDSSL in `nfc`; `readahead`.
- `cmd/librevddk-admin/`: recovery utility and diagnostic bundle.
- `abi/vddk-8.0.3/`: ABI manifest and ledger source, reference ELF facts, layout, recorded reference
  transcript, accepted differences.
- `abi/vddk-8.0.3-win64/`: the Windows manifest for the PE gate and the Windows layout (D-A007).
- `tests/abi/`: native C conformance harness, layout probe, fork test; `winload`, the Windows load
  test.
- `tests/nbdkit/`: the patch and build script for nbdkit's VDDK plugin on Windows, the consumer of
  the Windows tests.
- `tests/consumer/`: `vixcopy` and other test consumers; `ab-swap.sh`, the library swap test against
  VMware's library with SHA-256 and timing (CONTRACT.md §124).
- `tests/lab/`: live HotAdd tooling: observation harness, crash series, proxy residue check.
- `tests/fixtures/`: fixture definitions and golden hashes (the VM images are not distributed).
- `tools/ovxtool/`: ELF facts, ABI gate, PE gate, layout check, transcript diff, ledger, SBOM, zip.
- `tools/container/`: pinned build containers (EL8; `Containerfile.win64` for Windows) and runner.
- `configs/`: lab description schema (example only).
- `runtime/`, `devkit/`: user guide, known differences, developer guide and examples shipped in
  the kits.
- `docs/decisions/`: decision records D-0001…
- `docs/observations/`: observation records: how VMware's library behaves, and how this library
  compares.

The governing specification is [CONTRACT.md](CONTRACT.md); the architecture is in
[ARCHITECTURE.md](ARCHITECTURE.md) and the security posture in [SECURITY.md](SECURITY.md).

## Reporting problems

Open an issue in this repository for a reproducible problem, a compatibility report (including "it
simply worked with tool X") or a question about behaviour.

- Name the exact build: the first line of the library's log reads
  `LibreVDDK <version> (<commit>) ...`.
- Remove sensitive details before you post: passwords, tokens, keys, session tickets; host names, IP
  addresses and user names of your vCenter and ESXi hosts; VM names, datastore names and paths that
  identify people, organisations or projects; certificate thumbprints. Keep versions, transport,
  datastore type, error codes and the library's log lines around the problem.
- Do not post VMware's library files, disassembly of them or their log text. If you compare with
  VMware's library, describe what it did (succeeded or failed, error code) instead of pasting its
  output.

Suspected security problems do not belong in issues: report them privately as
[SECURITY.md](SECURITY.md) describes.

## Support

LibreVDDK is provided under the Apache License 2.0 on an "AS IS" basis, without warranties or
conditions of any kind, and without liability for damages (sections 7 and 8 of the licence). There
is no guaranteed response time. Questions, problem reports and other enquiries go to the issue
tracker of github.com/AltaStor/LibreVDDK.

## Licence

Licensed under the Apache License, Version 2.0: see [LICENSE](LICENSE) and [NOTICE](NOTICE).
The third-party modules compiled into binary builds and their licences are listed in
[THIRD-PARTY-NOTICES](THIRD-PARTY-NOTICES).

Every source file carries an `SPDX-License-Identifier: Apache-2.0` line and the copyright line of
its author. OpenVDDK's files keep OpenVDDK's line, and the files LibreVDDK changed add Norvitex OÜ's
line for the changes. A new file names its author or, by default, the LibreVDDK contributors
(CONTRIBUTING.md).

Copyright 2026 Andrija Panić and the OpenVDDK contributors.  
Copyright 2026 Norvitex OÜ (AltaStor.com), for LibreVDDK's changes.

OpenVDDK was originally written by Andrija Panić.

VMware, vSphere, vCenter, ESXi and VDDK are trademarks of Broadcom Inc. or its subsidiaries.

LibreVDDK and OpenVDDK are independent projects and are not affiliated with or endorsed by Broadcom
Inc. or its subsidiaries.

Contact: librevddk@altastor.com
