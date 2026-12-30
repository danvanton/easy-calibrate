#!/usr/bin/env bash
# Gets the parts of ArgyllCMS that Easy Calibrate runs: spotread (reads the
# meter), oeminst (one-time Spyder data) and the Windows USB driver. Windows and
# Mac use the official builds, Linux is built from the official source.
#
#   packaging/get-argyll.sh linux-amd64|linux-arm64|windows-amd64|darwin-amd64|darwin-arm64 OUTDIR
#
# Writes OUTDIR/argyll/, OUTDIR/licenses/ and the exact sources to OUTDIR/sources/.
set -euo pipefail
target=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
. "$here/versions.env"
. "$here/fetch.sh"
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT
mkdir -p "$out/argyll/bin" "$out/argyll/usb" "$out/licenses" "$out/sources"

name=Argyll_V$ARGYLL_VERSION
src=$out/sources/${name}_src.zip
fetch "$ARGYLL_BASE_URL/${name}_src.zip" "$ARGYLL_SRC_SHA256" "$src"
unzip -q "$src" -d "$work/src"
tree=$work/src/$name

case $target in
  windows-amd64)
    fetch "$ARGYLL_BASE_URL/${name}_win64_exe.zip" "$ARGYLL_WINDOWS_AMD64_SHA256" "$work/bin.zip"
    unzip -q "$work/bin.zip" -d "$work/official"
    cp "$work/official/$name/bin/spotread.exe" "$work/official/$name/bin/oeminst.exe" "$out/argyll/bin/"
    cp -R "$work/official/$name/usb/." "$out/argyll/usb/"
    cp "$tree/usb/bin/COPYING_GPL.txt" "$out/licenses/libusb-win32-GPL.txt"
    cp "$tree/usb/bin/COPYING_LGPL.txt" "$out/licenses/libusb-win32-LGPL.txt"
    cp "$tree/usb/bin/AUTHORS.txt" "$out/licenses/libusb-win32-AUTHORS.txt"
    fetch "$LIBUSB_WIN32_URL" "$LIBUSB_WIN32_SHA256" "$out/sources/libusb-win32-src-$LIBUSB_WIN32_VERSION.zip"
    ;;
  darwin-*)
    if [ "$target" = darwin-arm64 ]; then
      file=${name}_macOS11_arm64_bin.tgz sum=$ARGYLL_DARWIN_ARM64_SHA256
    else
      file=${name}_osx10.6_x86_64_bin.tgz sum=$ARGYLL_DARWIN_AMD64_SHA256
    fi
    fetch "$ARGYLL_BASE_URL/$file" "$sum" "$work/bin.tgz"
    mkdir "$work/official"
    tar -xzf "$work/bin.tgz" -C "$work/official"
    cp "$work/official/$name/bin/spotread" "$work/official/$name/bin/oeminst" "$out/argyll/bin/"
    rmdir "$out/argyll/usb"
    ;;
  linux-*)
    "$here/build-argyll.sh" "$src" "$out/argyll/bin"
    cp "$tree/usb/55-Argyll.rules" "$out/argyll/usb/"
    # The X11 libraries are linked in, so their notices come along.
    for p in libx11 libxext libxxf86vm libxinerama libxrandr libxss libxcb1 libxau libxdmcp libxrender; do
      cp "/usr/share/doc/$p-dev/copyright" "$out/licenses/$p.txt"
    done
    ;;
  *) echo "unknown target $target" >&2; exit 2 ;;
esac

cp "$tree/License.txt" "$out/licenses/ArgyllCMS-AGPLv3.txt"
cp "$tree/License2.txt" "$out/licenses/ArgyllCMS-parts-GPLv2.txt"
cp "$tree/License3.txt" "$out/licenses/ArgyllCMS-parts-GPLv3.txt"
cp "$tree/cgats/License4.txt" "$out/licenses/ArgyllCMS-parts-License4.txt"
cp "$tree/png/LICENSE" "$out/licenses/libpng.txt"
cp "$tree/zlib/LICENSE" "$out/licenses/zlib.txt"
cp "$tree/tiff/COPYRIGHT" "$out/licenses/libtiff.txt"
cp "$tree/jpeg/README" "$out/licenses/libjpeg.txt"
cp "$tree/yajl/COPYING" "$out/licenses/yajl.txt"
cp "$tree/xml/COPYING" "$out/licenses/mxml.txt"
ls "$out/argyll/bin" "$out/argyll/usb" 2>/dev/null
