#!/usr/bin/env bash
# Install r3: curl -fsSL https://mpangrazzi.github.io/r3/install.sh | bash
# Env: R3_VERSION (e.g. v0.5.0, default latest), R3_INSTALL_DIR (default ~/.local/bin).
set -euo pipefail

repo=mpangrazzi/r3
dir=${R3_INSTALL_DIR:-$HOME/.local/bin}

if [ -t 1 ] && [ -z "${NO_COLOR:-}" ] && [ "${TERM:-dumb}" != "dumb" ]; then
  BOLD=$'\033[1m'
  DIM=$'\033[2m'
  ACCENT=$'\033[1;34m'
  CYAN=$'\033[36m'
  GREEN=$'\033[32m'
  YELLOW=$'\033[33m'
  RED=$'\033[31m'
  RESET=$'\033[0m'
else
  BOLD=""
  DIM=""
  ACCENT=""
  CYAN=""
  GREEN=""
  YELLOW=""
  RED=""
  RESET=""
fi

die() {
  printf '%s✗ %s%s\n' "$RED" "$1" "$RESET" >&2
  exit 1
}

step() {
  printf '%s▸%s %s\n' "$CYAN" "$RESET" "$1"
}

ok() {
  printf '%s✓%s %s\n' "$GREEN" "$RESET" "$1"
}

warn() {
  printf '%s!%s %s\n' "$YELLOW" "$RESET" "$1"
}

display_path() {
  case "$1" in
    "$HOME"/*) printf '~/%s' "${1#"$HOME"/}" ;;
    "$HOME")   printf '~' ;;
    *)         printf '%s' "$1" ;;
  esac
}

case "$(uname -s)" in
  Linux)  os=linux ;;
  Darwin) os=darwin ;;
  *)      die "Unsupported OS: $(uname -s)" ;;
esac

case "$(uname -m)" in
  x86_64 | amd64)  arch=amd64 ;;
  arm64 | aarch64) arch=arm64 ;;
  *)               die "Unsupported architecture: $(uname -m)" ;;
esac

if [ -n "${R3_VERSION:-}" ]; then
  version=$R3_VERSION
  base="https://github.com/$repo/releases/download/$version"
else
  latest_url=$(curl -fsSI -o /dev/null -w '%{redirect_url}' "https://github.com/$repo/releases/latest" || true)
  latest_url=${latest_url%/}
  tag=${latest_url##*/}
  case "$tag" in
    v*)
      version=$tag
      base="https://github.com/$repo/releases/download/$version"
      ;;
    *)
      version=latest
      base="https://github.com/$repo/releases/latest/download"
      ;;
  esac
fi

asset="r3_${os}_${arch}.tar.gz"
dir_display=$(display_path "$dir")
target_display=$(display_path "$dir/r3")

printf '\n%sr3%s %sinstaller%s\n\n' "$ACCENT" "$RESET" "$DIM" "$RESET"
printf '  %sVersion%s   %s%s%s\n' "$DIM" "$RESET" "$BOLD" "$version" "$RESET"
printf '  %sPlatform%s  %s/%s\n' "$DIM" "$RESET" "$os" "$arch"
printf '  %sTarget%s    %s\n\n' "$DIM" "$RESET" "$target_display"

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

step "Downloading ${BOLD}${asset}${RESET}..."
if [ -t 2 ] && [ -z "${NO_COLOR:-}" ]; then
  curl -fL --progress-bar -o "$tmp/$asset" "$base/$asset"
else
  curl -fsSL -o "$tmp/$asset" "$base/$asset"
fi
curl -fsSL -o "$tmp/checksums.txt" "$base/checksums.txt"

want=$(awk -v f="$asset" '$2 == f { print $1 }' "$tmp/checksums.txt")
if command -v sha256sum >/dev/null 2>&1; then
  got=$(sha256sum "$tmp/$asset" | awk '{ print $1 }')
else
  got=$(shasum -a 256 "$tmp/$asset" | awk '{ print $1 }')
fi
if [ -z "$want" ] || [ "$want" != "$got" ]; then
  die "Checksum mismatch for $asset"
fi
ok "Verified SHA-256 checksum"

tar -xzf "$tmp/$asset" -C "$tmp" r3
if ! mkdir -p "$dir" 2>/dev/null || [ ! -w "$dir" ]; then
  die "Cannot write to $dir (set R3_INSTALL_DIR to a writable directory)"
fi

updating=0
if [ -x "$dir/r3" ]; then
  updating=1
fi
install -m 755 "$tmp/r3" "$dir/r3"

if [ "$updating" -eq 1 ]; then
  ok "Updated ${BOLD}r3${RESET} to ${GREEN}${BOLD}${version}${RESET} ${DIM}(${target_display})${RESET}"
else
  ok "Installed ${BOLD}r3${RESET} ${GREEN}${BOLD}${version}${RESET} ${DIM}(${target_display})${RESET}"
fi

notes=0
case ":$PATH:" in
  *":$dir:"*) ;;
  *)
    printf '\n'
    warn "$dir_display is not on your PATH. Add: export PATH=\"$dir:\$PATH\""
    notes=1
    ;;
esac
for tool in git gh claude; do
  if ! command -v "$tool" >/dev/null 2>&1; then
    if [ "$notes" -eq 0 ]; then
      printf '\n'
      notes=1
    fi
    warn "r3 uses '$tool' on your PATH at runtime."
  fi
done
printf '\n'
