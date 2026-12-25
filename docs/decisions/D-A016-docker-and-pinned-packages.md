# D-A016 — The build containers run under Docker too, and the EL8 packages are pinned

- Date: 2026-12-25
- Contract: §82
- Status: proposed (2026-12-25, contract 26.12.25.1).
- Origin: pull request 5. Amends D-0002 (the container's engine and what its image pins).

## Context

A build should give the same result on any machine and at any later time. Two things stood in the way:

- `tools/container/run.sh` needed rootless Podman, so a machine with only Docker, such as a CI agent, could not build.
- The EL8 image pinned its base image and Go, but took the newest AlmaLinux 8 packages on the day it was built.
  The 26.12.25 kits were built with GCC 8.5.0-30; on the day of that release the mirrors already had 8.5.0-31. An
  image built then has another compiler for the same commit.

The Windows image has pinned its packages since D-A007.

## Decision

1. `run.sh` uses Podman when it is installed and Docker otherwise. `OPENVIX_ENGINE=podman` or `OPENVIX_ENGINE=docker`
   chooses one. Both engines build the same Containerfiles, tag the images alike and run them with the same
   arguments, without a network.
2. Under Docker the build runs as root over a source tree of the host user. `run.sh` marks `/src` as a safe git
   directory, because git otherwise refuses the tree and the kit records its commit as `uncommitted`.
3. `Containerfile.el8` pins by version the packages that shape the library and the kits: GCC and its libraries,
   binutils, the glibc and kernel headers, tar and gzip. GCC and binutils are the versions of the 26.12.25 release;
   glibc, tar and gzip are those of the base image.
4. The other packages of the image, such as make and git-core, are not pinned. They compile, link and pack nothing.

## Evidence

Checked on 2026-12-25:

- `make runtime devkit` and `make runtime-windows devkit-windows` pass under Podman and under Docker, and all four
  kits are byte-identical between the two engines.
- The 26.12.25 tree, built in the pinned image, gives the released Linux runtime and developer kits byte for byte,
  with the image name of that release passed in (see Consequences).
- The image of the release and the pinned one also differ in git-core and openssh, which are not pinned.

## Consequences

- The kit's `BUILD.txt` names the build image by its tag, the hash of the Containerfile. The pins change the tag, so
  26.12.25 rebuilds byte for byte only when the pinned image is run with
  `OPENVIX_BUILDER_IMAGE=openvddk-builder:d586ba79bfeb`. A release made with the pinned Containerfile needs no such
  step.
- The RPM manifest digest of `make env-report` can differ between two images of the same Containerfile, because the
  packages of point 4 are not pinned. The kits do not contain it.
- A newer compiler, linker or header package reaches the build only through a change of the Containerfile.
- The image build fails when the mirrors no longer carry a pinned version. It does not take another one.
- Under Docker the files in `build/` belong to root. `tools/container/run.sh make clean` removes them.
