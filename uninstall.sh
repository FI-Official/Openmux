#!/usr/bin/env bash
# OpenMux uninstaller.
#
#   ./uninstall.sh             remove OpenMux and turn auto-start off (keeps your settings)
#   ./uninstall.sh --purge     also delete settings, templates, history and the GitHub token
set -euo pipefail

PURGE=0
for arg in "$@"; do
  case "$arg" in
    --purge) PURGE=1 ;;
    -h|--help) sed -n '2,6p' "${BASH_SOURCE[0]}" | sed 's/^# \{0,1\}//'; exit 0 ;;
    *) echo "Unknown option: $arg (try --help)" >&2; exit 2 ;;
  esac
done

if [ -d /data/data/com.termux/files/usr ]; then
  BIN_DIR="${PREFIX:-/data/data/com.termux/files/usr}/bin"
else
  BIN_DIR="$HOME/.local/bin"
fi

# 1. Turn auto-start off first, so a new session never looks for a missing program.
if [ -x "$BIN_DIR/openmux" ]; then
  "$BIN_DIR/openmux" --autostart off || true
fi
for rc in "$HOME/.bashrc" "$HOME/.zshrc"; do
  if [ -f "$rc" ] && grep -q '# >>> openmux autostart >>>' "$rc"; then
    sed -i '/# >>> openmux autostart >>>/,/# <<< openmux autostart <<</d' "$rc"
    echo "auto-start removed from $rc"
  fi
done

# 2. Remove the program.
if [ -e "$BIN_DIR/openmux" ]; then
  rm -f "$BIN_DIR/openmux"
  echo "removed $BIN_DIR/openmux"
fi

# 3. Optionally remove personal data.
if [ "$PURGE" -eq 1 ]; then
  rm -rf "$HOME/.config/openmux"
  echo "removed $HOME/.config/openmux (settings, templates, history, GitHub token)"
else
  echo "Your settings are kept in ~/.config/openmux (use --purge to delete them)."
fi
echo "Backups of your shell files, if any, are next to them as .bashrc.openmux-backup / .zshrc.openmux-backup."
echo "OpenMux is uninstalled. Open a new Termux session to see the normal screen."
