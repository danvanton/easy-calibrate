#!/usr/bin/env bash
# Puts the app and its tools together into one download.
#
#   packaging/package.sh TARGET VERSION TOOLS OUTDIR
#
# TOOLS is the folder build-ffmpeg.sh and get-argyll.sh wrote for TARGET. Mac
# targets need a Mac (for codesign). Also writes the source code download that
# belongs with it.
set -euo pipefail
target=$1 version=$2
tools=$(cd "$3" && pwd)
mkdir -p "$4"
out=$(cd "$4" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
. "$here/versions.env"
work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT
base=easy-calibrate-$version-$target
sources=easy-calibrate-sources-$version-$target.zip

for f in "$out/$base.zip" "$out/$base.tar.gz" "$out/$sources"; do
  [ ! -e "$f" ] || { echo "$f already exists" >&2; exit 1; }
done

build() { # output file
  (cd "$here/.." && CGO_ENABLED=0 GOOS=${target%-*} GOARCH=${target#*-} go build -trimpath \
    -ldflags "-s -w -X main.version=$version" -o "$1" ./cmd/easycal)
}
put_tools() { # tools folder, ffmpeg name
  mkdir -p "$1"
  cp "$tools/$2" "$1/"
  cp -R "$tools/argyll" "$1/"
}
put_licenses() { # folder
  local driver= text
  mkdir -p "$1"
  cp "$tools"/licenses/* "$1/"
  cp "$here/../LICENSE" "$1/Easy-Calibrate-AGPLv3.txt"
  cp "$(go env GOROOT)/LICENSE" "$1/Go.txt"
  if [ "$target" = windows-amd64 ]; then
    driver="
libusb-win32 $LIBUSB_WIN32_VERSION: the USB driver
  License: GNU GPL (driver) and LGPL (library), see the libusb-win32 files here.
"
  fi
  text=$(<"$here/files/THIRD-PARTY.txt")
  text=${text//@ARGYLL_VERSION@/$ARGYLL_VERSION}
  text=${text//@FFMPEG_TAG@/${FFMPEG_TAG#n}}
  text=${text//@X265_VERSION@/$X265_VERSION}
  text=${text//@DRIVER@/$driver}
  text=${text//@SOURCES@/$sources}
  printf '%s\n' "$text" >"$1/THIRD-PARTY.txt"
}
crlf() { sed 's/$/\r/' "$1" >"$2"; }

case $target in
  windows-*)
    dir=$work/EasyCalibrate
    mkdir "$dir"
    build "$dir/EasyCalibrate.exe"
    put_tools "$dir/tools" ffmpeg.exe
    put_licenses "$dir/licenses"
    crlf "$dir/licenses/THIRD-PARTY.txt" "$work/t" && mv "$work/t" "$dir/licenses/THIRD-PARTY.txt"
    crlf "$here/files/README-windows.txt" "$dir/READ ME FIRST.txt"
    (cd "$work" && zip -qr "$out/$base.zip" EasyCalibrate)
    ;;
  darwin-*)
    dir="$work/Easy Calibrate"
    app="$dir/Easy Calibrate.app"
    mkdir -p "$app/Contents/MacOS" "$app/Contents/Resources"
    build "$app/Contents/MacOS/easycal"
    put_tools "$app/Contents/Resources/tools" ffmpeg
    put_licenses "$app/Contents/Resources/licenses"
    # Apple wants plain numbers here; the full version is in the app.
    number=$(printf '%s' "${version#v}" | grep -oE '^[0-9]+(\.[0-9]+){0,2}' || echo 0.0.0)
    sed "s/@NUMBER@/$number/" "$here/files/Info.plist" >"$app/Contents/Info.plist"
    cp "$here/files/README-mac.txt" "$dir/READ ME FIRST.txt"
    cp -R "$app/Contents/Resources/licenses" "$dir/licenses"
    # Ad hoc: no Apple account, but Apple silicon runs nothing without it.
    for f in ffmpeg argyll/bin/spotread argyll/bin/oeminst; do
      codesign --force --sign - "$app/Contents/Resources/tools/$f"
    done
    codesign --force --sign - "$app"
    codesign --verify --strict "$app"
    ditto -c -k --keepParent "$dir" "$out/$base.zip"
    ;;
  linux-*)
    dir=$work/easy-calibrate
    mkdir "$dir"
    build "$dir/easycal"
    put_tools "$dir/tools" ffmpeg
    put_licenses "$dir/licenses"
    cp "$here/files/README-linux.txt" "$dir/READ ME FIRST.txt"
    tar -czf "$out/$base.tar.gz" --owner=0 --group=0 -C "$work" easy-calibrate
    ;;
  *) echo "unknown target $target" >&2; exit 2 ;;
esac

# The licenses ask for the exact source next to the programs, build scripts
# included. The app's own files are the ones git knows, as they are now.
mkdir -p "$work/src/easy-calibrate"
cp "$tools"/sources/* "$work/src/"
(cd "$here/.." && git ls-files -z >"$work/files" && tar --null -T "$work/files" -cf "$work/app.tar")
tar -xf "$work/app.tar" -C "$work/src/easy-calibrate"
(cd "$work/src" && zip -qr "$out/$sources" .)
ls -lh "$out"
