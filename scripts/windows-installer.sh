#!/bin/sh
# Packs one Windows build into its installer. GoReleaser calls this after each
# build, see .goreleaser.yaml:
#
#   scripts/windows-installer.sh OS ARCH PROGRAM VERSION
set -eu
[ "$1" = windows ] || exit 0
if ! command -v makensis >/dev/null 2>&1; then
  echo "makensis is missing. Install NSIS, for example with: apt-get install nsis" >&2
  exit 1
fi
root="$(cd "$(dirname "$0")/.." && pwd)"
program="$(cd "$(dirname "$3")" && pwd)/$(basename "$3")"
out="$root/dist/installer"
mkdir -p "$out"
makensis -V2 "-DVERSION=$4" "-DPROGRAM=$program" "-DOUTPUT=$out/plugyard_windows_$2_setup.exe" "$root/installer/windows.nsi"
