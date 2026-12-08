# D-A010 — LibreVDDK's names for the Go module, the administrative program and the library's own names

- Date: 2026-12-08
- Contract: §14, §86, §127.1, §127.2, §127.6, §129
- Status: accepted (2026-12-08, contract 26.12.08; proposed 2026-12-08).
- Origin: LibreVDDK issue 4, "Please use LibreVDDK names for the Go module path and the admin program", opened by
  OpenVDDK's maintainer. Amends D-0022 (the own log file's name), D-0029 (the program's name), D-0041 (the
  `openvddk.pc` file) and D-A006 (the program in the runtime kit).

## Context

LibreVDDK 26.11.25 gave the library, the kits and the pkg-config module LibreVDDK's names, and kept OpenVDDK's
names where existing setups might depend on them. Some of those were names that identify a project rather than an
interface:

- the Go module `github.com/openvddk/openvddk`, a path that Go's tools resolve to OpenVDDK's repository;
- the administrative program `openvddk-admin` and its archive `openvddk-bundle-<time>.tar.gz`;
- a copy of the pkg-config file named `openvddk.pc`;
- the client name `openvddk` that the library sends to ESXi in NFC's connection data;
- the library's own log file, `<temporary directory>/openvddk-<user>/openvddk-<pid>.log`.

OpenVDDK's maintainer asked for the first three to carry LibreVDDK's names only: someone who finds `openvddk-admin`
on a system cannot tell which project built it, and problem reports may go to the wrong project. The maintainer
named the `OpenVDDK.` configuration keys and the `OPENVIX_` environment variables as interface compatibility, which
may stay. Section 6 of the Apache License 2.0 grants no use of a project's name beyond describing where the code
comes from, which `NOTICE` and the README do. The last two names have the same problem as the program, so they
change too.

All of the module's Go packages are under `internal/` and `cmd/`, so no program outside the repository imports
them, and the new module path changes nothing for one.

## Decision

1. **Go module.** The module is `github.com/AltaStor/librevddk`, and the binaries name it in their build
   information.
2. **Administrative program.** It is `librevddk-admin`, in `cmd/librevddk-admin/` and in the kits as
   `bin/librevddk-admin`. Its usage, messages and archive name LibreVDDK: the archive is
   `librevddk-bundle-<time>.tar.gz`, its entries are under `librevddk-bundle/`, and its summary starts with
   "LibreVDDK diagnostic bundle". No kit ships a link or a copy under the old name: a script that runs
   `openvddk-admin` is changed to run `librevddk-admin`. The commands and options are unchanged.
3. **pkg-config.** The developer kit carries `lib/pkgconfig/librevddk.pc` alone. A build line that names the module
   `openvddk` names `librevddk` instead.
4. **NFC client name.** The client name in the connection data is `librevddk`, for reads, writes and the allocation
   query. VMware's library sends a name of its own (NET-0002), and ESXi took OpenVDDK's name as it takes this one
   (Observed).
5. **Own log file.** A message no callback takes goes to
   `<temporary directory>/librevddk-<user>/librevddk-<pid>.log` (`%TEMP%\librevddk-<user>\librevddk-<pid>.log` on
   Windows), with the same checks of the directory as before. The diagnostic bundle takes the newest log files
   under both names, since logs of LibreVDDK 26.12.03 and earlier may hold the problem.
6. **What stays.** The `OpenVDDK.` configuration keys (and the older `OpenVix.`), the `OPENVIX_` environment
   variables and the default HotAdd journal directory `/var/lib/openvix/hotadd` stay, so configuration files,
   environments and journals of earlier versions keep working. The administrative program reads the journal that
   every earlier version wrote. The bundle still recognises an OpenVDDK library among the library files and
   searches the system journal for the lines of both libraries.
7. **Records.** OpenVDDK's records, LibreVDDK's earlier decisions, the qualification tables, the security reviews
   and the changelog's earlier versions keep the names they were written with.

## Consequences

- The exported interface (ABI), the headers, the configuration keys and every default are unchanged.
- A user upgrading from 26.12.03 or earlier changes scripts that call `openvddk-admin`, build lines that name the
  pkg-config module `openvddk`, and any monitoring that looks for the old log file names.
- `TestBundleTakesLogsUnderBothNames` checks that the bundle takes log files under both names, and the tests of the
  log file, the NFC connection data and the bundle's archive check the new names.

## Observed

On vSphere 8.0.3 (vCenter 8.0.3, an ESXi host at NFC version 11), with the library of this change:

- over NBDSSL, 1 GiB of vm1's disk read with the same SHA-256 as LibreVDDK 26.12.03 read on 2026-12-03;
- over NBD, `QueryAllocatedBlocks` answered from the host's map over NFC, 87 blocks.

Both sessions sent the client name `librevddk`. `make check` passed, and so did the gates of the runtime and
developer kits, which check their exact file lists and the examples' builds through pkg-config.
