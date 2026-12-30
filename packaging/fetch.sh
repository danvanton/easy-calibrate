# Sourced by the other scripts.

# fetch URL SHA256 FILE: download a file and stop unless its checksum matches.
fetch() {
  local got
  curl -fsSL --retry 5 --retry-all-errors --connect-timeout 30 -o "$3" "$1"
  got=$( (sha256sum "$3" 2>/dev/null || shasum -a 256 "$3") | cut -d' ' -f1)
  if [ "$got" != "$2" ]; then
    echo "checksum mismatch for $1: got $got, want $2" >&2
    exit 1
  fi
}
