#!/usr/bin/env bash
# Install r3: curl -fsSL https://raw.githubusercontent.com/mpangrazzi/r3/main/install.sh | bash
# Env: R3_VERSION (e.g. v0.1.0, default latest), R3_INSTALL_DIR (default ~/.local/bin).
set -euo pipefail

repo=mpangrazzi/r3
dir=${R3_INSTALL_DIR:-$HOME/.local/bin}

case "$(uname -s)" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  *) echo "r3: unsupported OS $(uname -s)" >&2; exit 1 ;;
esac
case "$(uname -m)" in
  x86_64 | amd64) arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *) echo "r3: unsupported architecture $(uname -m)" >&2; exit 1 ;;
esac

if [ -n "${R3_VERSION:-}" ]; then
  base="https://github.com/$repo/releases/download/$R3_VERSION"
else
  base="https://github.com/$repo/releases/latest/download"
fi
asset="r3_${os}_${arch}.tar.gz"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
echo "Downloading $asset..."
curl -fsSL -o "$tmp/$asset" "$base/$asset"
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"

want=$(awk -v f="$asset" '$2 == f { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null; then
  got=$(sha256sum "$tmp/$asset" | awk '{ print $1 }')
else
  got=$(shasum -a 256 "$tmp/$asset" | awk '{ print $1 }')
fi
if [ -z "$want" ] || [ "$want" != "$got" ]; then
  echo "r3: checksum mismatch for $asset" >&2
  exit 1
fi

tar -xzf "$tmp/$asset" -C "$tmp" r3
if ! mkdir -p "$dir" 2>/dev/null || [ ! -w "$dir" ]; then
  echo "r3: cannot write to $dir; set R3_INSTALL_DIR to a writable directory" >&2
  exit 1
fi
install -m 755 "$tmp/r3" "$dir/r3"
echo "Installed r3 to $dir/r3"

case ":$PATH:" in
  *":$dir:"*) ;;
  *) echo "Note: $dir is not on your PATH. Add: export PATH=\"$dir:\$PATH\"" ;;
esac
for tool in git gh claude; do
  command -v "$tool" >/dev/null || echo "Note: r3 needs '$tool' on your PATH at runtime."
done
