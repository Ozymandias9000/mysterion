#!/bin/sh
# Install the latest Mysterion release as mysterion and mys:
#   curl -fsSL https://raw.githubusercontent.com/Ozymandias9000/mysterion/main/install.sh | sh
# MYS_VERSION=0.1.0 pins a release; MYS_INSTALL_DIR (default ~/.local/bin) picks the folder.
set -eu

repo="Ozymandias9000/mysterion"
dir="${MYS_INSTALL_DIR:-$HOME/.local/bin}"

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "mysterion: unsupported OS $(uname -s); build from source instead" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) echo "mysterion: unsupported CPU $(uname -m); build from source instead" >&2; exit 1 ;;
esac

version="${MYS_VERSION:-}"
if [ -z "$version" ]; then
  # The latest release page redirects to .../tag/vX.Y.Z; no API token or jq needed.
  version="$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$repo/releases/latest")"
  version="${version##*/v}"
fi
name="mysterion-$version-$os-$arch"
base="https://github.com/$repo/releases/download/v$version"

tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
echo "Downloading mysterion $version for $os/$arch"
if ! curl -fsSL -o "$tmp/$name.tar.gz" "$base/$name.tar.gz" || ! curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"; then
  echo "mysterion: no release v$version for $os/$arch at https://github.com/$repo/releases" >&2
  exit 1
fi

expected="$(grep " $name.tar.gz\$" "$tmp/checksums.txt" | cut -d' ' -f1)"
if command -v sha256sum >/dev/null 2>&1; then
  actual="$(sha256sum "$tmp/$name.tar.gz" | cut -d' ' -f1)"
else
  actual="$(shasum -a 256 "$tmp/$name.tar.gz" | cut -d' ' -f1)"
fi
if [ -z "$expected" ] || [ "$expected" != "$actual" ]; then
  echo "mysterion: checksum mismatch for $name.tar.gz; nothing installed" >&2
  exit 1
fi

tar -xzf "$tmp/$name.tar.gz" -C "$tmp"
mkdir -p "$dir"
install -m 0755 "$tmp/$name/mysterion" "$dir/mysterion"
ln -sf mysterion "$dir/mys"
echo "Installed $dir/mysterion and $dir/mys"

case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Add $dir to your PATH to run mys." ;;
esac
echo "Next: run mys to browse the library, or see https://github.com/$repo#use-it-from-your-agent"
