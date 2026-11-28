#!/usr/bin/env bash
# Copyright 2026 Norvitex OU (AltaStor.com)
# SPDX-License-Identifier: Apache-2.0
#
# Cross-builds nbdkit with its VDDK plugin for Windows, the consumer of the Windows tests (D-A007):
#
#   OPENVIX_SOURCES_DIR=DIR tools/container/run.sh --win64 make nbdkit-windows
#
# DIR holds the release tarballs of nbdkit and dlfcn-win32 named below; the container has no network, and the
# tarballs are checked by SHA-256. windows-vddk.patch lets the VDDK plugin build and load vixDiskLib.dll on Windows.
# The result is copied to a Windows host as it is: nbdkit.exe, the DLLs it needs and plugins\nbdkit-vddk-plugin.dll.
set -euo pipefail

src=$1
out=$2
here=$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)

NBDKIT=nbdkit-1.48.1
NBDKIT_SHA256=21ddcdd0bb3cd49ec47aa2d7ca3e69941426e991932b44dc34a856d063f41ead
DLFCN=dlfcn-win32-1.4.2
DLFCN_SHA256=f61a874bc9163ab488accb364fd681d109870c86e8071f4710cbcdcbaf9f2565
CROSS=x86_64-w64-mingw32ucrt

echo "$NBDKIT_SHA256  $src/$NBDKIT.tar.gz" | sha256sum -c --quiet -
echo "$DLFCN_SHA256  $src/$DLFCN.tar.gz" | sha256sum -c --quiet -

work=$(mktemp -d)
trap 'rm -rf "$work"' EXIT
tar -C "$work" -xzf "$src/$NBDKIT.tar.gz"
tar -C "$work" -xzf "$src/$DLFCN.tar.gz"
(cd "$work/$NBDKIT" && git apply "$here/windows-vddk.patch")
# The patch changes Makefile.am and the Makefile.in generated from it; the later time keeps automake from running.
touch "$work/$NBDKIT/plugins/vddk/Makefile.in"

# nbdkit loads its plugins with dlopen, which dlfcn-win32 provides as a DLL.
(cd "$work/$DLFCN" && ./configure --prefix="$work/prefix" --cross-prefix="$CROSS-" --enable-shared --disable-static \
   && make && make install) > "$work/dlfcn.log" 2>&1 || { tail -20 "$work/dlfcn.log"; exit 1; }

# configure asks pkg-config for the optional libraries; this one finds none, so every one of them stays off.
cat > "$work/pkg-config" <<'EOF'
#!/bin/sh
case "$1" in
  --atleast-pkgconfig-version) exit 0 ;;
  --version) echo 0.29.2; exit 0 ;;
esac
exit 1
EOF
chmod +x "$work/pkg-config"

mkdir "$work/build"
(cd "$work/build" && "$work/$NBDKIT/configure" --host="$CROSS" --prefix="$work/prefix" --enable-vddk \
   --disable-ocaml --disable-perl --disable-python --disable-lua --disable-golang --disable-rust --disable-tcl \
   --without-gnutls --without-libvirt --without-curl --without-ssh --without-zlib --without-liblzma \
   --without-libzstd --without-ext2 --without-iso --without-libguestfs --without-libnbd --without-selinux \
   CPPFLAGS="-I$work/prefix/include" LDFLAGS="-L$work/prefix/lib" PKG_CONFIG="$work/pkg-config") \
   > "$work/configure.log" 2>&1 || { tail -30 "$work/configure.log"; exit 1; }

# Only the server and the VDDK plugin; nbdkit's own test programs do not build for Windows.
for d in include common/include common/protocol common/replacements common/utils server plugins/vddk; do
  make -C "$work/build/$d" > "$work/make.log" 2>&1 || { grep -E "error" "$work/make.log" | head -30; exit 1; }
done

rm -rf "$out"
mkdir -p "$out/plugins"
cp "$work/build/server/.libs/nbdkit.exe" "$work/prefix/bin/libdl.dll" "/usr/$CROSS/lib/libwinpthread-1.dll" \
   "$(find "/usr/lib/gcc/$CROSS" -name libgcc_s_seh-1.dll | head -1)" "$out/"
cp "$work/build/plugins/vddk/.libs/nbdkit-vddk-plugin.dll" "$out/plugins/"
(cd "$out" && find . -type f | sort | xargs sha256sum)
