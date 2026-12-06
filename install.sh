#!/usr/bin/env bash
# Install ytd into its own application directory.
#
#   curl -fsSL .../install.sh | bash    → download the prebuilt bundle
#   ./install.sh                        from a checkout: build it
#   PREFIX=/usr/local ./install.sh      install under /usr/local
#   YTD_HOME=~/apps/ytd ./install.sh    choose the application directory
#   YTD_FROM_SOURCE=1 ./install.sh      force a source build
#
# ytd looks for yt-dlp and deno next to its own executable, so all three live
# in one directory:
#
#   ~/.local/opt/ytd/{ytd,yt-dlp,deno}
#
# A symlink in ~/.local/bin/ytd puts ytd on PATH without exposing yt-dlp and
# deno to every other command; the installer adds ~/.local/bin to your shell
# profile only when it is missing from PATH. On Linux the installer downloads
# ytd-linux-<arch>-bundle.zip, so nothing is downloaded on first use and Go is
# not needed. macOS has no bundle yet, so it builds from source and needs
# Go 1.26.5+. ffmpeg stays optional: MP4 video+audio merges without it, and
# Ajustes > Complementos downloads it for WebM/MKV.
set -euo pipefail

repo_dir=""
tmp_dir=""
tmp_binary=""

cleanup() {
  if [[ -n "$tmp_binary" ]]; then
    rm -f -- "$tmp_binary"
  fi
  if [[ -n "$tmp_dir" ]]; then
    rm -rf -- "$tmp_dir"
  fi
}
trap cleanup EXIT

PREFIX="${PREFIX:-$HOME/.local}"
APPDIR="${YTD_HOME:-$PREFIX/opt/ytd}"
BINDIR="$PREFIX/bin"

if [[ -n "${BASH_SOURCE[0]:-}" && -f "${BASH_SOURCE[0]}" ]]; then
  repo_dir="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")" && pwd)"
fi

os="$(uname -s | tr '[:upper:]' '[:lower:]')"
case "$os" in
  linux) bundle_os="linux" ;;
  darwin) bundle_os="" ;; # no macOS bundle yet
  *) echo "ytd: unsupported OS '$os' — use the Windows installer." >&2; exit 1 ;;
esac

from_source=""
if [[ -n "$repo_dir" && -f "$repo_dir/go.mod" ]]; then
  from_source=1
fi
if [[ -n "${YTD_FROM_SOURCE:-}" ]]; then
  from_source=1
fi
if [[ -z "$bundle_os" ]]; then
  from_source=1
fi

if [[ -z "$from_source" ]]; then
  case "$(uname -m)" in
    x86_64|amd64) bundle_arch="amd64" ;;
    aarch64|arm64) bundle_arch="arm64" ;;
    *) echo "ytd: unsupported architecture '$(uname -m)' — build from source with ./install.sh." >&2; exit 1 ;;
  esac

  # Outside Windows yt-dlp ships as a Python zipapp, so the bundle is only
  # usable with python3. Checking now beats installing a ytd that cannot run it.
  if ! command -v python3 >/dev/null 2>&1; then
    echo "ytd: python3 is required: the bundled yt-dlp is a Python zipapp." >&2
    echo "     Install python3 and run the installer again." >&2
    exit 1
  fi

  if ! command -v curl >/dev/null 2>&1; then
    echo "ytd: curl is required to download the bundle." >&2
    exit 1
  fi

  asset="ytd-$bundle_os-$bundle_arch-bundle.zip"
  url="https://github.com/HectorYanes/ytd/releases/latest/download/$asset"
  tmp_dir="$(mktemp -d)"
  echo "ytd: downloading $asset..."
  if ! curl -fsSL --retry 3 --retry-delay 2 -o "$tmp_dir/$asset" "$url"; then
    echo "ytd: could not download $url" >&2
    echo "     If no release ships the bundle yet, build from a checkout: ./install.sh (needs Go)." >&2
    exit 1
  fi

  src="$tmp_dir/unpacked"
  mkdir -p "$src"
  if command -v unzip >/dev/null 2>&1; then
    unzip -q "$tmp_dir/$asset" -d "$src"
  else
    # The Linux bundle ships yt-dlp as a Python zipapp, so python3 exists
    # wherever the installed ytd can work at all.
    python3 -m zipfile -e "$tmp_dir/$asset" "$src"
  fi
  for name in ytd yt-dlp deno; do
    if [[ ! -f "$src/$name" ]]; then
      echo "ytd: the downloaded bundle did not contain $name." >&2
      exit 1
    fi
  done

  # Install each binary atomically and executable, whatever extractor ran:
  # python3 -m zipfile does not restore the mode bits stored in the archive.
  mkdir -p "$APPDIR"
  for name in ytd yt-dlp deno; do
    tmp_binary="$(mktemp "$APPDIR/.$name.XXXXXXXX")"
    cp -- "$src/$name" "$tmp_binary"
    chmod 755 "$tmp_binary"
    mv -f -- "$tmp_binary" "$APPDIR/$name"
    tmp_binary=""
  done
else
  if ! command -v go >/dev/null 2>&1; then
    echo "ytd: Go 1.26.5+ is required to build from source (https://go.dev/dl/)." >&2
    exit 1
  fi

  # A source build downloads the same zipapp on first use unless the user
  # already has yt-dlp on PATH.
  if ! command -v yt-dlp >/dev/null 2>&1 && ! command -v python3 >/dev/null 2>&1; then
    echo "ytd: python3 is required: without it ytd cannot run the yt-dlp it downloads." >&2
    echo "     Install python3, or put a yt-dlp on PATH, and run the installer again." >&2
    exit 1
  fi

  if [[ -z "$repo_dir" || ! -f "$repo_dir/go.mod" ]]; then
    if ! command -v curl >/dev/null 2>&1 || ! command -v tar >/dev/null 2>&1; then
      echo "ytd: curl and tar are required to download the source archive." >&2
      exit 1
    fi
    tmp_dir="$(mktemp -d)"
    echo "ytd: downloading source from GitHub..."
    curl -fsSL --retry 3 \
      "https://codeload.github.com/HectorYanes/ytd/tar.gz/refs/heads/main" \
      | tar -xz -C "$tmp_dir"
    repo_dir="$tmp_dir/ytd-main"
    if [[ ! -f "$repo_dir/go.mod" ]]; then
      echo "ytd: downloaded source archive did not contain go.mod." >&2
      exit 1
    fi
  fi

  cd "$repo_dir"
  VERSION="$(git describe --tags --always --dirty 2>/dev/null || echo dev)"

  echo "ytd: building $VERSION for $os/$(uname -m)…"
  mkdir -p "$APPDIR"
  tmp_binary="$(mktemp "$APPDIR/.ytd.XXXXXXXX")"
  go build -trimpath -ldflags "-s -w -X main.version=$VERSION" -o "$tmp_binary" ./cmd/ytd
  chmod 755 "$tmp_binary"
  mv -f -- "$tmp_binary" "$APPDIR/ytd"
  tmp_binary=""
fi

# Put only ytd on PATH: a symlink keeps yt-dlp and deno out of every other
# command's way while ytd still finds them beside its real executable.
mkdir -p "$BINDIR"
if [[ -L "$BINDIR/ytd" ]] && [[ "$(readlink -- "$BINDIR/ytd")" == "$APPDIR/ytd" ]]; then
  :
else
  ln -sfn -- "$APPDIR/ytd" "$BINDIR/ytd"
  echo "ytd: linked $BINDIR/ytd -> $APPDIR/ytd"
fi

case ":$PATH:" in
  *":$BINDIR:"*) ;;
  *)
    case "$(basename -- "${SHELL:-sh}")" in
      zsh) rc="$HOME/.zshrc" ;;
      bash) rc="$HOME/.bashrc" ;;
      fish) rc="$HOME/.config/fish/config.fish" ;;
      *) rc="$HOME/.profile" ;;
    esac
    if [[ -n "$rc" ]] && ! grep -qF "# >>> ytd >>>" "$rc" 2>/dev/null; then
      mkdir -p -- "$(dirname -- "$rc")"
      if {
        if [[ "$rc" == */config.fish ]]; then
          printf '\n# >>> ytd >>>\nfish_add_path %s\n# <<< ytd <<<\n' "$BINDIR"
        else
          printf '\n# >>> ytd >>>\nexport PATH="%s:$PATH"\n# <<< ytd <<<\n' "$BINDIR"
        fi
      } >>"$rc" 2>/dev/null; then
        echo "ytd: added $BINDIR to PATH in $rc (open a new terminal)."
      else
        echo "ytd: could not update $rc; add this line yourself:" >&2
        echo "     export PATH=\"$BINDIR:\$PATH\"" >&2
      fi
    fi
    ;;
esac

if ! command -v ffmpeg >/dev/null 2>&1; then
  echo "ytd: ffmpeg is not installed. MP4 video+audio still merges without it;"
  echo "     for WebM/MKV open Ajustes > Complementos and download it."
fi

echo "ytd: installed $APPDIR/ytd"

if [[ -n "$from_source" ]]; then
  # A source build carries no yt-dlp or deno, so fetch them into the cache.
  "$APPDIR/ytd" --update || true
fi
"$APPDIR/ytd" --check
