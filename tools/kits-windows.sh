#!/usr/bin/env bash
# Copyright 2026 Norvitex OU (AltaStor.com)
# SPDX-License-Identifier: Apache-2.0
#
# Assembles and checks the Windows kits (D-A007, CONTRACT.md §127, §129). The runtime kit holds bin\vixDiskLib.dll,
# where VMware's package has it, the operations guide, the known differences, the licence files and the SBOM. The
# developer kit adds the headers, the import library, the module definition file, the developer guide and the
# examples. Neither has librevddk-admin, whose tasks are those of a Linux HotAdd worker. Called by
# `make runtime-windows` and `make devkit-windows` inside the Windows build container, after `make check-windows`
# and `make repro-windows`.
#
#   tools/kits-windows.sh <out-dir> <version> <commit> runtime|devkit
set -euo pipefail

out=$1 version=$2 commit=$3 kind=$4
cross=x86_64-w64-mingw32ucrt-

die() { echo "$kind-windows: $*" >&2; exit 1; }

case $kind in
  runtime|devkit) ;;
  *) die "the kit is runtime or devkit, not '$kind'" ;;
esac
case $commit in
  uncommitted|*-dirty) die "the tree is not committed ($commit); a kit is built from a committed tree only" ;;
esac
for f in LICENSE NOTICE THIRD-PARTY-NOTICES; do
  [ -f "$f" ] || die "no $f in the source tree"
done

dll_a=$out/repro-win-a/windows/vixDiskLib.dll dll_b=$out/repro-win-b/windows/vixDiskLib.dll
implib=$out/repro-win-a/windows/vixDiskLib.lib
[ -f "$dll_a" ] && [ -f "$dll_b" ] && [ -f "$implib" ] || die "run make repro-windows first"
cmp -s "$dll_a" "$dll_b" || die "the two reproducible builds differ"
ovxtool=$out/bin/ovxtool
[ -x "$ovxtool" ] || die "no $ovxtool"

name=librevddk-$kind-$version-$commit-windows-x64
work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
stage=$work/$name
rm -rf "$out/$kind-windows"
mkdir -p "$out/$kind-windows" "$stage/bin"

install -m 0644 "$dll_a" "$stage/bin/vixDiskLib.dll"
install -m 0644 runtime/KNOWN-DIFFERENCES.md LICENSE NOTICE THIRD-PARTY-NOTICES "$stage/"
examples="Makefile common.h read-disk.c disk-info.c allocated-blocks.c async-read.c"
if [ "$kind" = runtime ]; then
  install -m 0644 runtime/README.md "$stage/README.md"
else
  mkdir -p "$stage/include/openvix" "$stage/lib" "$stage/examples"
  install -m 0644 devkit/README.md devkit/GUIDE.md "$stage/"
  install -m 0644 runtime/README.md "$stage/OPERATIONS.md"
  install -m 0644 include/openvix/vixdisklib_abi.h "$stage/include/openvix/"
  install -m 0644 include/vixDiskLib.h "$stage/include/"
  install -m 0644 "$implib" "$stage/lib/vixDiskLib.lib"
  install -m 0644 cabi/vixDiskLib.def "$stage/lib/vixDiskLib.def"
  for e in $examples; do install -m 0644 "devkit/examples/$e" "$stage/examples/"; done
fi

epoch=$(git log -1 --format=%ct 2>/dev/null || echo 0)
{
  echo "LibreVDDK $kind kit $version for Windows x64, commit $commit"
  echo "library: bin\\vixDiskLib.dll, SHA-256 $(sha256sum "$dll_a" | cut -d' ' -f1)"
  echo "commit time: $(date -u -d "@$epoch" '+%Y-%m-%d %H:%M:%S UTC')"
  echo
  echo "Built in the project's pinned Windows build container (Debian 13, mingw-w64 GCC for the"
  echo "Universal C Runtime). The tree passed the project's Windows check gate, and two independent"
  echo "builds of the DLL were byte-identical to the file in bin\\."
  if [ "$kind" = devkit ]; then
    echo "Every example was built against this kit alone with mingw-w64."
  fi
  echo
  echo "Builder:"
  if [ -f "$out/env-report-windows.txt" ]; then grep -v '^dpkg-manifest' "$out/env-report-windows.txt"; fi
} > "$stage/BUILD.txt"

# The SBOM of the file shipped (CONTRACT.md §53, §84), with the C runtime code the DLL holds.
SOURCE_DATE_EPOCH=$epoch "$ovxtool" sbom -version "$version" -commit "$commit" "$stage/bin/vixDiskLib.dll" \
  > "$stage/SBOM.spdx.json" || die "SBOM failed"

# Gate 1: exactly the expected files.
expected="BUILD.txt KNOWN-DIFFERENCES.md LICENSE NOTICE README.md SBOM.spdx.json THIRD-PARTY-NOTICES bin/vixDiskLib.dll"
if [ "$kind" = devkit ]; then
  expected="$expected GUIDE.md OPERATIONS.md include/openvix/vixdisklib_abi.h include/vixDiskLib.h"
  expected="$expected lib/vixDiskLib.def lib/vixDiskLib.lib $(for e in $examples; do printf 'examples/%s ' "$e"; done)"
fi
expected=$(printf '%s\n' $expected | sort)
actual=$(cd "$stage" && find . \( -type f -o -type l \) | sed 's|^\./||' | sort)
[ "$expected" = "$actual" ] || { diff <(echo "$expected") <(echo "$actual") >&2 || true; die "unexpected kit contents"; }

# Gate 2: the PE gate on the shipped DLL, and every function the project's header declares is exported.
if [ "$kind" = devkit ]; then implibdir=$stage/lib; else implibdir=none; fi
"$ovxtool" pe-gate -manifest abi/vddk-8.0.3-win64/manifest.json -dir "$stage/bin" -implib "$implibdir" \
  -version "$version" > "$work/pe-gate.txt" || { cat "$work/pe-gate.txt" >&2; die "the PE gate failed"; }
declared=$(grep -oE '\bVixDiskLib_[A-Za-z_]+\s*\(' include/openvix/vixdisklib_abi.h | sed 's/[ (]//g' | sort -u)
exported=$(${cross}objdump -p "$stage/bin/vixDiskLib.dll" | sed -n '/\[Ordinal\/Name Pointer\] Table/,/^$/p' |
  grep -oE 'VixDiskLib_[A-Za-z_]+$' | sort -u)
missing=$(comm -23 <(echo "$declared") <(echo "$exported"))
[ -z "$missing" ] || die "declared but not exported: $missing"

# Gate 3: the examples build against the kit alone, without warnings, and need only the DLL and Windows.
if [ "$kind" = devkit ]; then
  cp -a "$stage" "$work/try"
  make -s -C "$work/try/examples" KIT=.. WINDOWS=1 CC=${cross}gcc CFLAGS="-std=gnu11 -O2 -Wall -Wextra -Werror" \
    >/dev/null || die "the examples do not build against the kit"
  for p in read-disk disk-info allocated-blocks async-read; do
    imports=$(${cross}objdump -p "$work/try/examples/$p.exe" | sed -n 's/^\tDLL Name: //p')
    others=$(grep -v -i -x -E 'vixDiskLib\.dll|KERNEL32\.dll|api-ms-win-crt-[a-z]+-l1-1-0\.dll' <<< "$imports" || true)
    [ -z "$others" ] || die "$p.exe needs $others"
    grep -q -x 'vixDiskLib.dll' <<< "$imports" || die "$p.exe does not use the DLL"
  done
fi

# Gate 4: no private names, addresses or paths (§127.3). A maintainer may list further patterns, one extended
# regular expression per line, in tools/private/kit-forbidden.txt, which is not part of the source tree.
forbidden='/mnt/[a-z]/|[A-Z]:\\GIT|[A-Z]:/GIT'
if [ -f tools/private/kit-forbidden.txt ]; then
  forbidden="$forbidden|$(grep -v '^#' tools/private/kit-forbidden.txt | grep . | paste -sd'|')"
fi
if grep -rEIl "$forbidden" "$stage" >/dev/null; then
  grep -rEIn "$forbidden" "$stage" >&2
  die "private names in the kit's text files"
fi
if grep -aEc "$forbidden" "$stage/bin/vixDiskLib.dll" >/dev/null; then
  die "private names inside vixDiskLib.dll"
fi

# Checksums, then a reproducible archive.
(cd "$stage" && find . -type f ! -name SHA256SUMS | sed 's|^\./||' | sort | xargs sha256sum > SHA256SUMS)
"$ovxtool" zip -mtime "$epoch" -o "$out/$kind-windows/$name.zip" "$stage"
if [ "$kind" = runtime ]; then
  # The same bytes under a fixed name, for a "latest" download link (D-0055).
  cp "$out/$kind-windows/$name.zip" "$out/$kind-windows/librevddk-runtime-windows-x64.zip"
fi
echo "$kind-windows kit: $out/$kind-windows/$name.zip"
(cd "$out/$kind-windows" && sha256sum ./*.zip)
