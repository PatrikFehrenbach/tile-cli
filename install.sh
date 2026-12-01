#!/bin/sh
# Install the latest `tile` release for this machine:
#   curl -fsSL https://raw.githubusercontent.com/PatrikFehrenbach/tile-cli/main/install.sh | sh
# Set TILE_INSTALL_DIR to choose the folder (default: /usr/local/bin, else ~/.local/bin).
set -eu
REPO="PatrikFehrenbach/tile-cli"
os=$(uname -s | tr '[:upper:]' '[:lower:]')
arch=$(uname -m)
case "$arch" in x86_64|amd64) arch=amd64 ;; arm64|aarch64) arch=arm64 ;; *) echo "tile: unsupported CPU $arch" >&2; exit 1 ;; esac
case "$os" in darwin|linux) ;; *) echo "tile: use the Windows .zip from https://github.com/$REPO/releases" >&2; exit 1 ;; esac
url="https://github.com/$REPO/releases/latest/download/tile_${os}_${arch}.tar.gz"
dir="${TILE_INSTALL_DIR:-/usr/local/bin}"
if [ ! -w "$dir" ]; then dir="$HOME/.local/bin"; mkdir -p "$dir"; fi
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading $url"
curl -fsSL "$url" | tar -xz -C "$tmp"
install -m 0755 "$tmp/tile" "$dir/tile"
echo "Installed $("$dir/tile" version) to $dir/tile"
case ":$PATH:" in *":$dir:"*) ;; *) echo "Add $dir to your PATH." ;; esac
