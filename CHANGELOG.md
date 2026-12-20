# Changelog

## 1.0.0_STABLE

First public release.

- Live command output in cards, with answers to prompts typed in the input box.
- History, inline suggestions, path completion, typo fixes (`fix`), `!!` and `!N`.
- File icons for `ls` (Unicode symbols or Nerd Font).
- Command templates (`Ctrl+Alt+Y`).
- GitHub panel (`Ctrl+Alt+G`): connect with a token, upload selected files and folders, create repositories,
  commit, push, pull, clone, change visibility, delete.
- Themes, hex colours, ASCII banner editor with live preview, layout switches, border styles.
- English, Bahasa Indonesia and 中文 interface.
- Termux home screen: `openmux --autostart on|off|status`, `install.sh`, `uninstall.sh`.
- `exit` now ends the Termux session cleanly when OpenMux is the home screen; a crash falls back to the normal shell.
- Commands that are still running are stopped when OpenMux quits.
- Pressing `0` no longer opens settings.
- Removed the optional mouse mode: it made Termux stop showing the keyboard when tapping the screen.
- New setting "Wrap long lines": `chars`, `words` or `off` (Settings → Output & Shell).
