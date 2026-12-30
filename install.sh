#!/bin/sh
# Installs the latest stable release of plugyard on Linux or macOS, or updates it.
#
#   curl -fsSL https://raw.githubusercontent.com/Amraa1/plugyard/main/install.sh | sh
#
# It goes into ~/.local/bin unless PLUGYARD_INSTALL_DIR names another folder.
# PLUGYARD_VERSION names another release than the latest stable one, such as
# v1.3.0-beta.1. PLUGYARD_NO_DESKTOP leaves your applications as they are.
# PLUGYARD_RELEASES_URL names another copy of the releases, such as a mirror.
set -eu

repo="${PLUGYARD_RELEASES_URL:-https://github.com/Amraa1/plugyard}"
repo="${repo%/}"
dir="${PLUGYARD_INSTALL_DIR:-$HOME/.local/bin}"
if [ -n "${PLUGYARD_VERSION:-}" ]; then
  version="v${PLUGYARD_VERSION#v}"
  from="$repo/releases/download/$version"
else
  version="the latest release"
  from="$repo/releases/latest/download"
fi

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "plugyard has no build for $(uname -s). On Windows, use install.ps1." >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  aarch64 | arm64) arch=arm64 ;;
  *) echo "plugyard has no build for $(uname -m) processors." >&2; exit 1 ;;
esac

asset="plugyard_${os}_${arch}.tar.gz"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT

echo "Downloading $asset of $version"
for file in checksums.txt "$asset"; do
  if ! curl -fsSL "$from/$file" -o "$tmp/$file"; then
    echo "Could not download $file of $version; nothing was installed." >&2
    echo "The releases are listed at $repo/releases" >&2
    exit 1
  fi
done

# The download must match the checksum the release lists for it.
want="$(awk -v name="$asset" '$2 == name { print $1 }' "$tmp/checksums.txt")"
if command -v sha256sum >/dev/null 2>&1; then
  got="$(sha256sum "$tmp/$asset" | awk '{ print $1 }')"
else
  got="$(shasum -a 256 "$tmp/$asset" | awk '{ print $1 }')"
fi
if [ -z "$want" ] || [ "$want" != "$got" ]; then
  echo "$asset does not match its checksum; nothing was installed." >&2
  exit 1
fi

tar -xzf "$tmp/$asset" -C "$tmp" plugyard
mkdir -p "$dir"
# Moving the new program into place works even while the old one runs.
chmod 755 "$tmp/plugyard"
mv -f "$tmp/plugyard" "$dir/plugyard"

# "plugyard version" prints only the version; before v0.1.1 it printed
# "Version:  v0.1.0" as the first of several lines.
echo "Installed plugyard $("$dir/plugyard" version | head -n 1 | awk '{ print $NF }') in $dir"
next="Try it: plugyard init my-site"
# Releases before v1.3.0 have no launcher, and the program works without one.
if [ -z "${PLUGYARD_NO_DESKTOP:-}" ] && { [ "$os" = darwin ] || [ -n "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]; }; then
  if "$dir/plugyard" desktop add >/dev/null 2>&1; then
    next="Open Plugyard from your applications, or run: plugyard"
  fi
fi
case ":$PATH:" in
  *":$dir:"*) ;;
  *)
    echo "$dir is not on your PATH. Add this line to your shell's startup file:"
    echo "  export PATH=\"$dir:\$PATH\""
    ;;
esac
echo "$next"
