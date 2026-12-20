#!/usr/bin/env bash
# OpenMux installer: builds OpenMux from source and installs it.
#
#   ./install.sh                 build, install, then ask about auto-start
#   ./install.sh --default       also make OpenMux the first screen of every Termux session
#   ./install.sh --no-default    install only, do not touch your shell startup files
#   ./install.sh --yes           do not ask before installing missing packages
set -euo pipefail

DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
ASK_DEFAULT=1
ENABLE_DEFAULT=0
ASSUME_YES=0

for arg in "$@"; do
  case "$arg" in
    --default)    ENABLE_DEFAULT=1; ASK_DEFAULT=0 ;;
    --no-default) ENABLE_DEFAULT=0; ASK_DEFAULT=0 ;;
    -y|--yes)     ASSUME_YES=1 ;;
    -h|--help)    sed -n '2,8p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Unknown option: $arg (try --help)" >&2; exit 2 ;;
  esac
done

say()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m  %s\n' "$*" >&2; }
die()  { printf '\033[1;31mxx\033[0m  %s\n' "$*" >&2; exit 1; }

ask() { # ask "question" -> 0 when the answer is yes
  [ "$ASSUME_YES" -eq 1 ] && return 0
  [ -t 0 ] || return 1
  read -r -p "$1 [y/N] " reply
  case "$reply" in y|Y|yes|YES) return 0 ;; *) return 1 ;; esac
}

IS_TERMUX=0
if [ -n "${TERMUX_VERSION:-}" ] || [ -d /data/data/com.termux/files/usr ]; then
  IS_TERMUX=1
fi

if [ "$IS_TERMUX" -eq 1 ]; then
  PREFIX="${PREFIX:-/data/data/com.termux/files/usr}"
  BIN_DIR="$PREFIX/bin"
else
  BIN_DIR="$HOME/.local/bin"
  warn "This does not look like Termux. OpenMux is made for Termux; installing to $BIN_DIR."
fi

install_pkg() { # install_pkg <termux-package> <command>
  command -v "$2" >/dev/null 2>&1 && return 0
  if [ "$IS_TERMUX" -eq 1 ] && command -v pkg >/dev/null 2>&1; then
    if ask "'$2' is missing. Install it with: pkg install $1 ?"; then
      pkg install -y "$1"
    fi
  fi
  command -v "$2" >/dev/null 2>&1
}

say "Checking requirements"
install_pkg golang go || die "Go is required to build OpenMux. Install it (Termux: pkg install golang) and run this script again."
if ! command -v git >/dev/null 2>&1; then
  install_pkg git git || warn "git is not installed. OpenMux works, but the GitHub commit/push/pull/clone features need it (pkg install git)."
fi

say "Building OpenMux (this needs an internet connection the first time)"
cd "$DIR"
go mod tidy
TMP_BIN="$(mktemp "${TMPDIR:-/tmp}/openmux.XXXXXX")"
trap 'rm -f "$TMP_BIN"' EXIT
CGO_ENABLED=0 go build -trimpath -ldflags "-s -w" -o "$TMP_BIN" ./cmd/openmux

"$TMP_BIN" --version >/dev/null || die "The new build does not start. Nothing was installed."

say "Installing to $BIN_DIR/openmux"
mkdir -p "$BIN_DIR"
cp "$TMP_BIN" "$BIN_DIR/openmux.new"
chmod 755 "$BIN_DIR/openmux.new"
mv -f "$BIN_DIR/openmux.new" "$BIN_DIR/openmux"
case ":$PATH:" in
  *":$BIN_DIR:"*) ;;
  *) warn "$BIN_DIR is not in your PATH. Add it, for example: echo 'export PATH=\"$BIN_DIR:\$PATH\"' >> ~/.bashrc" ;;
esac
say "Installed: $("$BIN_DIR/openmux" --version)"

if [ "$ASK_DEFAULT" -eq 1 ]; then
  echo
  echo "OpenMux can replace the normal Termux screen: every new session opens OpenMux,"
  echo "and typing 'exit' closes Termux. You can switch this off at any time with:"
  echo "    openmux --autostart off"
  if ask "Make OpenMux the default screen of Termux?"; then ENABLE_DEFAULT=1; fi
fi

if [ "$ENABLE_DEFAULT" -eq 1 ]; then
  "$BIN_DIR/openmux" --autostart on
else
  echo
  echo "Done. Start it with: openmux"
  echo "Make it the default Termux screen later with: openmux --autostart on"
fi
