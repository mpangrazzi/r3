#!/usr/bin/env bash
set -euo pipefail

if [ "$#" -ne 2 ]; then
  echo "usage: $0 <tag> <checksums.txt>" >&2
  exit 2
fi

tag="$1"
checksums="$2"
version="${tag#v}"

if [ -z "$version" ] || [ ! -r "$checksums" ]; then
  echo "error: invalid tag '$tag' or unreadable checksums file '$checksums'" >&2
  exit 2
fi

case "$tag" in
  *\"*|*$'\n'*|*' '*|*'\\'*)
    echo "error: invalid characters in tag '$tag'" >&2
    exit 2
    ;;
esac

lookup_sha() {
  local file="$1"
  local sha
  sha="$(awk -v target="$file" '
    {
      name = $2
      sub(/^\*/, "", name)
      sub(/^\.\//, "", name)
      if (name == target) {
        print tolower($1)
        exit
      }
    }
  ' "$checksums")"
  if [[ ! "$sha" =~ ^[0-9a-f]{64}$ ]]; then
    echo "error: missing or invalid sha256 for $file in $checksums" >&2
    exit 1
  fi
  printf '%s' "$sha"
}

darwin_arm64="$(lookup_sha r3_darwin_arm64.tar.gz)"
darwin_amd64="$(lookup_sha r3_darwin_amd64.tar.gz)"
linux_arm64="$(lookup_sha r3_linux_arm64.tar.gz)"
linux_amd64="$(lookup_sha r3_linux_amd64.tar.gz)"

cat <<EOF
class R3 < Formula
  desc "Review GitHub pull requests by intent in your terminal"
  homepage "https://github.com/mpangrazzi/r3"
  version "${version}"
  license "MIT"

  depends_on "gh"

  on_macos do
    on_arm do
      url "https://github.com/mpangrazzi/r3/releases/download/${tag}/r3_darwin_arm64.tar.gz"
      sha256 "${darwin_arm64}"
    end
    on_intel do
      url "https://github.com/mpangrazzi/r3/releases/download/${tag}/r3_darwin_amd64.tar.gz"
      sha256 "${darwin_amd64}"
    end
  end

  on_linux do
    on_arm do
      url "https://github.com/mpangrazzi/r3/releases/download/${tag}/r3_linux_arm64.tar.gz"
      sha256 "${linux_arm64}"
    end
    on_intel do
      url "https://github.com/mpangrazzi/r3/releases/download/${tag}/r3_linux_amd64.tar.gz"
      sha256 "${linux_amd64}"
    end
  end

  def install
    bin.install "r3"
  end

  test do
    assert_match "usage: r3", shell_output("#{bin}/r3 --help 2>&1")
  end
end
EOF
