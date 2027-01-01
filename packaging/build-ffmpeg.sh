#!/usr/bin/env bash
# Builds a small ffmpeg that can do one job: make and check Easy Calibrate's
# HEVC pattern files. Everything else in ffmpeg is left out, so it is a few
# megabytes, needs no other libraries, and its complete source is two archives.
#
#   packaging/build-ffmpeg.sh linux-amd64|linux-arm64|windows-amd64|darwin-amd64|darwin-arm64 OUTDIR
#
# Linux targets build on a machine of the same type. Windows builds on Linux
# with mingw-w64. Mac targets build on a Mac.
# Writes OUTDIR/ffmpeg[.exe], and the exact sources to OUTDIR/sources/.
set -euo pipefail
target=$1
mkdir -p "$2"
out=$(cd "$2" && pwd)
here=$(cd "$(dirname "$0")" && pwd)
. "$here/versions.env"
. "$here/fetch.sh"

work=$(mktemp -d)
trap 'rm -rf "${work:?}"' EXIT
jobs=$(getconf _NPROCESSORS_ONLN)
prefix=$work/prefix
mkdir -p "$out/sources" "$prefix"

echo "== sources"
fetch "$X265_URL" "$X265_SHA256" "$out/sources/x265_$X265_VERSION.tar.gz"
mkdir "$work/x265"
tar -xzf "$out/sources/x265_$X265_VERSION.tar.gz" -C "$work/x265" --strip-components=1

# A commit id is a checksum of the source, so fetching by commit pins it.
git init -q "$work/ffmpeg"
git -C "$work/ffmpeg" fetch -q --depth 1 https://github.com/FFmpeg/FFmpeg.git "$FFMPEG_COMMIT"
git -C "$work/ffmpeg" checkout -q FETCH_HEAD
[ "$(git -C "$work/ffmpeg" rev-parse HEAD)" = "$FFMPEG_COMMIT" ]
git -C "$work/ffmpeg" archive --prefix="ffmpeg-$FFMPEG_TAG/" -o "$out/sources/ffmpeg-$FFMPEG_TAG.tar.gz" HEAD

exe=
cmake_args=()
ff_args=()
case $target in
  linux-*)
    ff_args+=(--extra-ldflags=-static) ;;
  windows-amd64)
    exe=.exe
    cmake_args+=(-DCMAKE_SYSTEM_NAME=Windows -DCMAKE_SYSTEM_PROCESSOR=x86_64
      -DCMAKE_C_COMPILER=x86_64-w64-mingw32-gcc-posix -DCMAKE_CXX_COMPILER=x86_64-w64-mingw32-g++-posix
      -DCMAKE_RC_COMPILER=x86_64-w64-mingw32-windres)
    ff_args+=(--enable-cross-compile --arch=x86_64 --target-os=mingw32 --cross-prefix=x86_64-w64-mingw32-
      --cc=x86_64-w64-mingw32-gcc-posix --cxx=x86_64-w64-mingw32-g++-posix --extra-ldflags=-static) ;;
  darwin-*)
    arch=${target#darwin-}; [ "$arch" = amd64 ] && arch=x86_64
    export MACOSX_DEPLOYMENT_TARGET=12.0
    cmake_args+=(-DCMAKE_OSX_ARCHITECTURES="$arch" -DCMAKE_SYSTEM_NAME=Darwin -DCMAKE_SYSTEM_PROCESSOR="$arch")
    ff_args+=(--enable-cross-compile --target-os=darwin --arch="$arch" "--cc=clang -arch $arch" "--cxx=clang++ -arch $arch") ;;
  *) echo "unknown target $target" >&2; exit 2 ;;
esac

echo "== x265 (10-bit only)"
cmake -S "$work/x265/source" -B "$work/x265-build" -DCMAKE_BUILD_TYPE=Release \
  -DCMAKE_INSTALL_PREFIX="$prefix" -DHIGH_BIT_DEPTH=ON -DENABLE_SHARED=OFF -DENABLE_CLI=OFF \
  -DENABLE_LIBNUMA=OFF -DENABLE_SVE2=OFF ${cmake_args[@]+"${cmake_args[@]}"} >"$work/x265.log" 2>&1 ||
  { tail -40 "$work/x265.log"; exit 1; }
cmake --build "$work/x265-build" -j "$jobs" >>"$work/x265.log" 2>&1 || { tail -40 "$work/x265.log"; exit 1; }
cmake --install "$work/x265-build" >>"$work/x265.log"

# x265 lists the shared gcc runtime too, which a static build can't use.
sed -i.bak 's/-lgcc_s//g' "$prefix/lib/pkgconfig/x265.pc"

echo "== ffmpeg"
cd "$work/ffmpeg"
# pkg-config must look only at our x265, and must list what it needs in turn.
PKG_CONFIG_LIBDIR="$prefix/lib/pkgconfig" ./configure --prefix="$prefix" \
  --pkg-config=pkg-config --pkg-config-flags=--static \
  --enable-gpl --enable-libx265 --disable-everything --disable-autodetect --disable-network \
  --disable-doc --disable-debug --disable-ffplay --disable-ffprobe --disable-avdevice \
  --enable-encoder=libx265,rawvideo --enable-decoder=rawvideo,hevc --enable-parser=hevc \
  --enable-demuxer=rawvideo,mov,concat --enable-muxer=rawvideo,mp4 --enable-protocol=file,pipe \
  --enable-filter=scale,format,null,copy,buffer,buffersink,fps,trim,setpts \
  --enable-bsf=hevc_mp4toannexb,extract_extradata,hevc_metadata \
  ${ff_args[@]+"${ff_args[@]}"} >"$work/ff.log" 2>&1 || { tail -20 "$work/ff.log"; tail -40 ffbuild/config.log; exit 1; }
make -j "$jobs" "ffmpeg$exe" >>"$work/ff.log" 2>&1 || { tail -40 "$work/ff.log"; exit 1; }
cp "ffmpeg$exe" "$out/ffmpeg$exe"
mkdir -p "$out/licenses"
cp COPYING.GPLv2 "$out/licenses/ffmpeg-and-x265-GPLv2.txt"
ls -l "$out/ffmpeg$exe"
