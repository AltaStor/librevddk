# D-A014 — The kits' archives name their platform

- Date: 2026-12-24
- Contract: §127.1, §129
- Status: accepted (2026-12-24, contract 26.12.24.1).
- Origin: the maintainer's request. Amends D-0055 (the runtime kit's archive names) and D-0041 (the developer kit's).

## Context

The Windows kits have carried `-windows-x64` in their names since D-A007. The Linux kits kept the names from the time
when there was only one platform: a release listed `librevddk-runtime-windows-x64.zip` beside
`librevddk-runtime.tar.gz`, and nothing in the second name said which system it was for.

## Decision

1. The Linux kits end in `-linux-x64`: `librevddk-runtime-<version>-<commit>-linux-x64.tar.gz` and
   `librevddk-devkit-<version>-<commit>-linux-x64.tar.gz`. The top-level directory in each archive has the same name
   without `.tar.gz`, as before.
2. The fixed name of the newest runtime kit is `librevddk-runtime-linux-x64.tar.gz`.
3. No copy is built under the old fixed name, so every archive of a release names its platform.
4. The Windows kits, the contents of all kits and the names of the make targets are unchanged.

## Consequences

- `…/releases/latest/download/librevddk-runtime.tar.gz` stops working with the first release that has the new names.
  The release notes and the changelog give the new link.
- An installer that puts the file name together from a version and a commit adds `-linux-x64` when it moves to such
  a release. Files of earlier releases keep their names and checksums, so pinned installers keep working.
