# Contributing to LibreVDDK

The project is openn for contributing. 
A few rules keep the project clean, and safe for everyone who builds on it
or ships it.

## The clean-room rule

LibreVDDK reproduces the behaviour of VMware's VixDiskLib, learned only from
outside: public documentation, the facts any program needs to link against
the library, and what it visibly does when it runs (docs/CLEAN-ROOM.md,
CONTRACT.md §50). In a contribution:

- never include code, disassembler or decompiler output, or message text
  from VMware's libraries or other proprietary software;
- never add material from VMware's packages (headers, documentation text,
  binaries); the reference library is test input only and stays outside the
  repository;
- name the source of every new fact about the reference library's
  behaviour: an observation record under `docs/observations/`, a public
  document, or a test, as the existing records do;
- take code from other open-source projects only under a licence compatible
  with Apache 2.0, and record it in PROVENANCE.md (CONTRACT.md §88).

These rules apply however a change was written, by hand or with AI
assistance (CONTRACT.md §89): it receives the same tests, review and
provenance checks.

## Sign-off (Developer Certificate of Origin)

Every commit carries a `Signed-off-by` line with your real name and e-mail
address; `git commit -s` adds it:

    Signed-off-by: Jane Doe <jane@example.org>

With it you certify the Developer Certificate of Origin 1.1
(<https://developercertificate.org/>): in short, that you wrote the change
or otherwise have the right to submit it under the project's licence, and
that the contribution and your sign-off are public and kept in the
project's history. There is no contributor licence agreement: you keep the
copyright of your contributions, and they are licensed under the project's
licence (LICENSE).

## Licence headers

Every new source file starts with the copyright line of its author and
the licence line `SPDX-License-Identifier: Apache-2.0`. Without an author
named, the copyright line is `Copyright <year> The LibreVDDK contributors`.
Existing copyright and licence notices are kept as they are.

`tools/stamp-headers.sh` adds both lines to files that lack them
(`--holder NAME` names the author), and `make headers` (part of `make check`)
fails on a file without the licence line.

## Before you send a change

- `tools/container/run.sh make check` passes (README, "Build and test"), and for a change
  that can affect the Windows build, `tools/container/run.sh --win64 make check-windows` too.
- A change of behaviour comes with a test, and a newly observed behaviour
  of the reference library with its record.
- Writes beyond what CONTRACT.md §37 allows need a new decision and a
  contract revision.

## Pull requests

- For anything larger than a small fix, open an issue first and describe
  the change, so the approach is agreed before you spend time on it.
- Keep a pull request to one topic, and fill in its template: what changes
  and why, the ESXi and vCenter versions you tested against (with the NFC
  version from the log where it matters), the transports and how you tested.
- Nothing runs automatically on pull requests. The maintainers review the
  change, run the tests and, where it changes what goes over the wire,
  re-test it against real hosts before merging.
- Only the maintainers merge.

## Security

Report suspected vulnerabilities privately, as SECURITY.md describes; do
not open public issues for them.

Contact: librevddk@altastor.com
