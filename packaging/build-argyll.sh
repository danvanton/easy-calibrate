#!/usr/bin/env bash
# Builds ArgyllCMS's spotread and oeminst for Linux on ARM (the Raspberry Pi),
# which has no official download. The other systems use the official builds.
# The source is not changed. The X11 libraries it wants are linked in, so it
# also starts on a Pi without a desktop.
#
#   packaging/build-argyll.sh SOURCE_ZIP OUTDIR
#
# Needs: gcc jam unzip libx11-dev libxext-dev libxxf86vm-dev libxinerama-dev
# libxrandr-dev libxss-dev
set -euo pipefail
src=$(realpath "$1")
mkdir -p "$2"
out=$(realpath "$2")
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT

# Each -lX... finds a small linker script naming the static libraries, because
# this folder comes first in the search order (Argyll adds its own -L).
libdir=$(dirname "$(gcc -print-file-name=libX11.a)")
libs=(X11 Xext Xxf86vm Xinerama Xrandr Xss xcb Xau Xdmcp Xrender)
all=
for l in "${libs[@]}"; do
  [ -f "$libdir/lib$l.a" ] || { echo "missing $libdir/lib$l.a" >&2; exit 1; }
  all="$all $libdir/lib$l.a"
done
mkdir "$work/static" "$work/bin"
for l in "${libs[@]}"; do echo "GROUP ($all )" >"$work/static/lib$l.a"; done
printf '#!/bin/sh\nexec /usr/bin/gcc -L%s "$@"\n' "$work/static" >"$work/bin/cc"
chmod +x "$work/bin/cc"

unzip -q "$src" -d "$work"
cd "$work"/Argyll_V*
chmod +x ./*.sh
export PATH="$work/bin:$PATH" OSTYPE MACHTYPE HOSTTYPE
# The bundled libtiff would otherwise pick up compression libraries that happen
# to be installed here.
export ac_cv_lib_lzma_lzma_code=no ac_cv_header_lzma_h=no ac_cv_lib_jbig_jbg_dec_init=no \
  ac_cv_lib_zstd_ZSTD_decompressStream=no ac_cv_lib_webp_WebPDecode=no
jam -q -fJambase -j"$(nproc)" -sBUILTIN_TIFF=true -sBUILTIN_JPEG=true -sBUILTIN_PNG=true \
  -sBUILTIN_Z=true -sBUILTIN_SSL=true '<spectro>spotread' '<spectro>oeminst' >"$work/log" 2>&1 ||
  { grep -v warning "$work/log" | tail -40; exit 1; }
[ -f spectro/spotread ] && [ -f spectro/oeminst ] || { tail -20 "$work/log"; exit 1; }
strip -o "$out/spotread" spectro/spotread
strip -o "$out/oeminst" spectro/oeminst
if objdump -p "$out/spotread" | grep 'NEEDED.*libX'; then
  echo "spotread still needs X11 libraries" >&2
  exit 1
fi
ls -l "$out"
