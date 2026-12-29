#!/bin/bash
# Installs a release build the way a user does, on the machine this runs on,
# opens it, upgrades it while it runs, and removes it again. It changes the
# desktop of the user, so it is for CI.
#
#   scripts/check-desktop.sh FOLDER-WITH-THE-RELEASE-FILES ARCH
set -euo pipefail
[ -n "${CI:-}" ] || { echo "This changes your desktop. Set CI=1 to run it anyway." >&2; exit 1; }
files="$(cd "$1" && pwd)"
arch="$2"
home="$(mktemp -d)"
folder="$home/It's a folder/plugyard"
mkdir -p "$folder"
# Nothing here may need the internet.
export HTTP_PROXY=http://127.0.0.1:9 HTTPS_PROXY=http://127.0.0.1:9
unset PLUGYARD_DATA_DIR || true

fail() { echo "FAILED: $*" >&2; exit 1; }
has() { case "$1" in *"$2"*) ;; *) fail "expected '$2' in: $1" ;; esac; }

case "$(uname -s)" in
  MINGW* | MSYS*)
    exe="$folder/plugyard.exe"
    setup="$files/plugyard_windows_${arch}_setup.exe"
    key='HKCU\Software\Microsoft\Windows\CurrentVersion\Uninstall\Plugyard'
    # -Wait would also wait for the site and the Web UI that it starts again.
    install() {
      SETUP="$(cygpath -w "$setup")" ARGS="/S $1 /D=$(cygpath -w "$folder")" \
        powershell.exe -NoProfile -Command '$p = Start-Process $env:SETUP $env:ARGS -PassThru; $null = $p.Handle; $p.WaitForExit(); exit $p.ExitCode'
    }
    shortcut="$(cygpath "$APPDATA")/Microsoft/Windows/Start Menu/Programs/Plugyard.lnk"
    launcher() { [ -f "$shortcut" ] && MSYS2_ARG_CONV_EXCL='*' reg query "$key" >/dev/null 2>&1; }
    on_path() { powershell.exe -NoProfile -Command "[Environment]::GetEnvironmentVariable('Path','User')" | tr -d '\r' | grep -qF "$(cygpath -wl "$folder")"; }
    ;;
  Darwin | Linux)
    exe="$folder/plugyard"
    install() { tar -xzf "$files/plugyard_$(uname -s | tr A-Z a-z)_${arch}.tar.gz" -C "$folder" plugyard && "$exe" desktop add; }
    if [ "$(uname -s)" = Darwin ]; then
      app="$HOME/Applications/Plugyard.app"
      launcher() { [ -x "$app/Contents/MacOS/Plugyard" ]; }
    else
      launcher() { [ -f "${XDG_DATA_HOME:-$HOME/.local/share}/applications/plugyard.desktop" ]; }
    fi
    on_path() { true; }
    ;;
esac

install ""
[ -x "$exe" ] || fail "no program in $folder"
launcher || fail "no launcher"
on_path || fail "not on the PATH"
"$exe" version

if [ "$(uname -s)" = Darwin ]; then
  plutil -lint "$app/Contents/Info.plist"
  iconutil -c iconset -o "$home/icon.iconset" "$app/Contents/Resources/Plugyard.icns"
  open "$app"
  for _ in $(seq 40); do "$exe" ui status | grep -q http && break; sleep 0.5; done
else
  "$exe" ui --background --no-open
fi
has "$("$exe" ui status)" http://127.0.0.1:
curl -fsS --noproxy '*' "$("$exe" ui status | grep -o 'http://[^ ]*' | head -1)" | grep -q '<div id="root"' || fail "the Web UI did not answer"

# A site that runs through an upgrade. Nothing listens at its CSMS.
cd "$home"
"$exe" init demo
"$exe" site up -d -f demo/site.yaml
if [ -n "${setup:-}" ]; then
  if install ""; then fail "the installer restarted a running site without asking"; fi
  has "$("$exe" sites)" running
  install /RESTART
else
  install "" # The archive goes over a program that runs.
fi
has "$("$exe" sites)" running
has "$("$exe" ui status)" http://127.0.0.1:

"$exe" uninstall --yes
launcher && fail "the launcher is still there"
[ -n "${setup:-}" ] && on_path && fail "still on the PATH"
[ -f "$home/demo/site.yaml" ] || fail "the files of the user are gone"
for _ in $(seq 40); do [ -e "$folder" ] || break; sleep 0.5; done
[ ! -e "$folder" ] || fail "the program's folder is still there: $(ls "$folder")"
echo "Installed, opened, upgraded and removed."
