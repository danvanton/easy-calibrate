#!/usr/bin/env bash
# Runs an unpacked download the way a new user would have it: nothing else
# installed, so it can only use the programs it came with.
#
#   packaging/smoke-test.sh FOLDER   (EasyCalibrate, easy-calibrate or "Easy Calibrate")
#
# Needs curl. On Windows, run it with Git Bash.
set -euo pipefail
dir=$(cd "$1" && pwd)
exe= tools=$dir/tools
for f in "$dir/EasyCalibrate.exe" "$dir/easycal" "$dir/Easy Calibrate.app/Contents/MacOS/easycal"; do
  if [ -f "$f" ]; then exe=$f; fi
done
case $exe in *.app/*) tools="$dir/Easy Calibrate.app/Contents/Resources/tools" ;; esac
work=$(mktemp -d)
pid=
trap '[ -z "$pid" ] || kill "$pid" 2>/dev/null || true' EXIT
fail() { echo "FAILED: $*" >&2; [ ! -f "$work/log" ] || cat "$work/log" >&2; exit 1; }

# No PATH, so an installed ffmpeg or ArgyllCMS can't stand in for the bundled one.
bare() { env PATH=/nonexistent "$@"; }

echo "== version"
bare "$exe" version

case $(uname -s) in MINGW* | MSYS*)
  echo "== Windows shows what the app is"
  (cd "$dir" && powershell.exe -NoProfile -Command '
    $v = (Get-Item EasyCalibrate.exe).VersionInfo
    $v | Format-List ProductName, CompanyName, ProductVersion, FileVersionRaw
    if ($v.ProductName -ne "Easy Calibrate" -or -not $v.CompanyName -or -not $v.ProductVersion) { exit 1 }') ||
    fail "Windows details"
  ;;
esac

echo "== pattern files, HDR10 and SDR (encodes, then checks what it decodes)"
for f in hdr10 sdr; do
  bare "$exe" patterns -format "$f" -step 50 -size 640x360 -minutes 0.1 -hold 6 -out "$work/$f" >"$work/log" 2>&1 || fail "$f patterns"
  [ "$(ls "$work/$f"/*.mp4 | wc -l)" -eq 12 ] || fail "$f: wrong number of files"
  grep -qa mp4a "$work/$f"/00*.mp4 || fail "$f: the video has no silent sound track"
done

echo "== meter program starts"
# The usage text. spotread waits for a key at the end of it on some systems.
sr=$(ls "$tools"/argyll/bin/spotread*)
"$sr" '-?' </dev/null >"$work/spotread" 2>&1 &
pid=$!
for _ in $(seq 20); do grep -q 'Measure spot values' "$work/spotread" && break; sleep 0.5; done
kill "$pid" 2>/dev/null || true; wait "$pid" 2>/dev/null || true; pid=
grep 'Measure spot values' "$work/spotread" || { cat "$work/spotread"; fail "spotread"; }

echo "== app starts, finds its own tools, and quits"
url=http://127.0.0.1:18642
bare "$exe" -no-browser -addr 127.0.0.1:18642 -sessions "$work/sessions" >"$work/log" 2>&1 &
pid=$!
for _ in $(seq 40); do curl -fs "$url/api/hello" >/dev/null 2>&1 && break; sleep 0.25; done
state=$(curl -fsS "$url/api/state") || fail "app did not start"
curl -fsS "$url/" | grep -q 'Easy Calibrate' || fail "no page"
want='spotread ffmpeg'
case $exe in *.exe) want="$want driver" ;; esac
for t in $want; do
  echo "$state" | grep -oE "\"$t\":\"[^\"]*tools[^\"]*\"" || fail "$t is not the bundled one: $state"
done
bare "$exe" -no-browser -addr 127.0.0.1:18642 | grep 'already running' || fail "second start"
curl -fsS -X POST "$url/api/quit"
echo
wait "$pid" || fail "exit code after Quit"
pid=
[ -s "$dir/READ ME FIRST.txt" ] || fail "no directions"
[ -s "$dir/licenses/Easy-Calibrate-AGPLv3.txt" ] || fail "no license"
echo OK
