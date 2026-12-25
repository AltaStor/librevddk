#!/usr/bin/env bash
# Copyright 2026 Andrija Panic and the OpenVDDK contributors
# Copyright 2026 Norvitex OU (AltaStor.com) (modifications)
# SPDX-License-Identifier: Apache-2.0
#
# Run a command inside the pinned EL8 build container, or with --win64 inside the pinned container that builds the
# Windows library (D-A007).
#
#   tools/container/run.sh make check
#   tools/container/run.sh --win64 make check-windows
#   OPENVIX_REF_DIR=/path/to/vmware-vix-disklib-distrib tools/container/run.sh make differential
#
# Host requirements: Linux or WSL2 with rootless podman, or Docker. No host
# compiler, Go toolchain or glibc is used. The container has no network
# access; the image itself is built once (network needed only for that step)
# and reused by content tag, so a Containerfile change produces a new image.
#
# The engine is podman when it is installed, Docker otherwise;
# OPENVIX_ENGINE=podman or OPENVIX_ENGINE=docker chooses one. Under Docker
# the container's root is the host's root, so the files the build writes
# under build/ belong to root.
set -euo pipefail

here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)
repo=$(cd "$here/../.." && pwd)
containerfile="$here/Containerfile.el8"
image=openvddk-builder
gocache=openvddk-gocache
if [[ "${1:-}" == --win64 ]]; then
  shift
  containerfile="$here/Containerfile.win64"
  image=openvddk-builder-win64
  gocache=openvddk-gocache-win64
fi
tag="$image:$(sha256sum "$containerfile" | cut -c1-12)"

engine=${OPENVIX_ENGINE:-}
if [[ -z "$engine" ]]; then
  if command -v podman >/dev/null; then
    engine=podman
  else
    engine=docker
  fi
fi
case "$engine" in
  podman)
    if ! podman image exists "$tag"; then
      echo "run.sh: building $tag" >&2
      podman build --pull=missing -t "$tag" -f "$containerfile" "$here" >&2
    fi
    ;;
  docker)
    # docker build pulls the base image only when it is missing, as podman's --pull=missing does.
    if ! docker image inspect "$tag" >/dev/null 2>&1; then
      echo "run.sh: building $tag" >&2
      docker build -t "$tag" -f "$containerfile" "$here" >&2
    fi
    ;;
  *)
    echo "run.sh: OPENVIX_ENGINE must be podman or docker, not '$engine'" >&2
    exit 2
    ;;
esac

# Builds never use the network. OPENVIX_NETWORK=1 is only for fetching Go
# modules (verified against go.sum / the checksum database) and for building
# operator tools such as govc.
net=--network=none
if [[ "${OPENVIX_NETWORK:-}" == 1 ]]; then
  net=--network=host
fi

args=(
  --rm "$net"
  --security-opt label=disable
  -v "$repo:/src"
  -v "$gocache:/root/.cache/go-build"
  -v openvddk-gomod:/root/go/pkg/mod
  -e OPENVIX_BUILDER_IMAGE="$tag"
  -w /src
)
if [[ "$engine" == docker ]]; then
  # The source tree belongs to the host user, and the build runs as root: without this git refuses the tree as
  # another user's, and the build would take its commit for "uncommitted". Rootless podman maps the user to root.
  args+=(-e GIT_CONFIG_COUNT=1 -e GIT_CONFIG_KEY_0=safe.directory -e GIT_CONFIG_VALUE_0=/src)
fi
if [[ -n "${OPENVIX_REF_DIR:-}" ]]; then
  # Reference VDDK: test input only, mounted read-only, never a build input.
  args+=(-v "$OPENVIX_REF_DIR:/ref:ro" -e OPENVIX_REF_DIR=/ref)
fi
if [[ -n "${OPENVIX_SOURCES_DIR:-}" ]]; then
  # Source tarballs of test tools, such as nbdkit for the Windows tests; mounted read-only.
  args+=(-v "$OPENVIX_SOURCES_DIR:/sources:ro")
fi
if [[ -t 0 && -t 1 ]]; then
  args+=(-it)
fi

exec "$engine" run "${args[@]}" "$tag" "$@"
