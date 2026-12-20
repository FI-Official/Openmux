# OpenMux

**A modern command workspace for Termux.** OpenMux replaces the plain Termux prompt with a clean, touch-friendly
screen: live command output, command history and suggestions, saved command templates, themes, ASCII banners and a
simple GitHub panel for people who have never used git.

Version **1.0.0_STABLE** · Languages: English, Bahasa Indonesia, 中文 · 🇮🇩 [Baca dalam Bahasa Indonesia](README.id.md)

---

## Contents

1. [Features](#features)
2. [Requirements](#requirements)
3. [Install](#install)
4. [Make OpenMux your Termux home screen](#make-openmux-your-termux-home-screen)
5. [Quick start](#quick-start)
6. [Keyboard shortcuts](#keyboard-shortcuts)
7. [Built-in commands](#built-in-commands)
8. [Settings guide](#settings-guide)
9. [GitHub guide for beginners](#github-guide-for-beginners)
10. [Command templates](#command-templates)
11. [Where OpenMux stores things](#where-openmux-stores-things)
12. [Limitations](#limitations)
13. [Troubleshooting](#troubleshooting)
14. [Uninstall](#uninstall)
15. [Build from source](#build-from-source)
16. [Security and privacy](#security-and-privacy)
17. [License](#license)

---

## Features

- **Live output.** Command output appears as it is produced. `pkg upgrade`, `git clone` and friends run *inside*
  OpenMux, and you can answer their prompts (such as `[Y/n]`) right in the input box.
- **Cards instead of a wall of text.** Every command becomes a card with its status, time and duration.
- **Smart input.** Grey inline suggestions from your history and installed commands, path completion with `Tab`,
  "did you mean…" for typos (type `fix` to run the corrected command), and `!!` / `!N` to repeat commands.
- **File icons for `ls`.** Folders and files get coloured icons (plain Unicode symbols that work in any font, or Nerd
  Font icons).
- **Command templates.** Save the commands you type often and run them from a list with one key.
- **GitHub panel.** Connect your account, then upload files and folders you pick, create repositories, commit, push,
  pull, clone and more, without typing git commands.
- **Themes and banners.** Five built-in themes, any colour by hex code, your own ASCII-art banner, border styles,
  layout switches.
- **Three languages.** English (default), Bahasa Indonesia and 中文.
- **Termux home screen.** One command makes OpenMux the first thing every new Termux session shows, and `exit`
  closes Termux.

## Requirements

- Android with [Termux](https://termux.dev) (install it from F-Droid or GitHub releases).
- **Go 1.23 or newer** to build (the installer installs it for you with `pkg install golang`).
- **git** for the GitHub commit, push, pull and clone features (`pkg install git`). Uploading selected files uses the
  GitHub web API and does not need git.
- An internet connection for the first build and for GitHub features.
- Optional: the **Termux:API** app and `pkg install termux-api` for clipboard copy and "command finished" notifications.

## Install

```sh
pkg update
pkg install git
git clone https://github.com/YOUR_USERNAME/openmux.git
cd openmux
./install.sh
```

The installer builds OpenMux, copies it to `$PREFIX/bin/openmux`, and asks whether OpenMux should become your default
Termux screen. Useful options:

| Command | What it does |
| --- | --- |
| `./install.sh` | Build, install, then ask about the Termux home screen. |
| `./install.sh --default` | Also turn the Termux home screen on, without asking. |
| `./install.sh --no-default` | Install only. Your shell startup files are not touched. |
| `./install.sh --yes` | Install missing packages (Go, git) without asking first. |

Start it with:

```sh
openmux
```

Check the version with `openmux --version`.

## Make OpenMux your Termux home screen

Turn it on (the installer can do this for you):

```sh
openmux --autostart on
```

Open a **new** Termux session (or restart Termux) and OpenMux is the first thing you see.

How it works: `openmux --autostart on` adds a small, clearly marked block to `~/.bashrc` (and `~/.zshrc` if you have
one). A backup of the original file is saved once as `.bashrc.openmux-backup`.

- **`exit` closes Termux.** Typing `exit` (or `quit`) in OpenMux ends the session. You are *not* dropped into the plain
  Termux prompt. When it was the last session, the Termux app closes.
- **If OpenMux ever crashes**, you land in the normal shell with a message, so you are never locked out.
- **Other programs are not affected.** Only interactive sessions that have a real terminal start OpenMux. Scripts,
  Termux:Widget, Termux:Boot, Tasker and SSH logins are skipped, and a shell opened *inside* OpenMux never starts a
  second OpenMux.

Turn it off at any time:

```sh
openmux --autostart off        # go back to the normal Termux screen
openmux --autostart status     # is it on?
```

**Escape hatches** (use them if something is wrong and you want the plain shell right now):

| Method | Effect |
| --- | --- |
| `OPENMUX_SKIP=1 bash` | Opens one plain shell. |
| `touch ~/.config/openmux/no-autostart` | Pauses auto-start. Delete the file to resume. |
| Long-press **NEW SESSION** in Termux → **Failsafe** | A session that ignores your startup files. |

## Quick start

1. Type a command and press **Enter**, for example `ls -la`.
2. Press **Tab** to complete commands and paths. Press **→** to accept the grey suggestion.
3. Press **↑ / ↓** to bring back earlier commands.
4. Type `help` to see every key and command.
5. Press **Ctrl+O** (or type `settings`) to change the look.
6. Type `github` (or press **Ctrl+Alt+G**) to connect GitHub.

Tip for the Termux extra-keys row: tap **CTRL**, then the letter. For **Ctrl+Alt+Y** tap **CTRL**, **ALT**, then **y**.
If a shortcut does not work on your keyboard, run `keys` to see what OpenMux receives, then pick your own key in
*Settings → Input & Keys*.

## Keyboard shortcuts

| Key | Action |
| --- | --- |
| `Enter` | Run the command (or send your answer to a command that is asking something). |
| `Tab` | Complete commands, history and file paths. |
| `→` at the end of the line | Accept the grey suggestion. |
| `↑` / `↓` | Command history (or scroll, see `Ctrl+T`). |
| `Ctrl+T` | Switch `↑` / `↓` between *history* and *scroll*. |
| `PgUp` / `PgDn` | Scroll the output. |
| `Ctrl+P` / `Ctrl+N` | Previous / next command in history. |
| `Ctrl+C` | Stop the running command. With nothing running, clear the input line. It never closes OpenMux. |
| `Esc` | Clear the input, or jump back to the bottom of the output. |
| `Ctrl+A` / `Ctrl+E` | Start / end of the line. |
| `Ctrl+W` / `Ctrl+K` | Delete the previous word / delete to the end of the line. |
| `Ctrl+U` | Clear the input line. |
| `Ctrl+L` | Clear the output. |
| `Ctrl+O`, `Ctrl+G`, `F2`, `Alt+O`, `Alt+S` | Open settings. |
| `Ctrl+Alt+Y` (also `Ctrl+Y`, `Alt+Y`) | Open the command template menu. |
| `Ctrl+Alt+G` (also `Alt+G`) | Open GitHub. |

Programs that need the whole screen (`nano`, `vim`, `htop`, `less`, `man`, `ssh`, REPLs such as `python` with no
arguments, `git commit` without `-m`) temporarily take over the terminal and return to OpenMux when you quit them.

## Built-in commands

| Command | What it does |
| --- | --- |
| `help` | Shows keys and commands. |
| `settings` | Opens settings. |
| `github` | Opens the GitHub panel. |
| `templates` (or `tpl`) | Opens the command template menu. |
| `history` | Lists recent commands. Run one again with `!N`, repeat the last with `!!`. |
| `fix` | After a "command not found" typo, runs the corrected command. |
| `copy` | Copies the last output to the clipboard (needs Termux:API). |
| `clear` | Clears the output. |
| `keys` | Key tester: shows exactly what a key press sends. Also lets you bind your own shortcut. |
| `cd` | Changes directory (`cd -` goes back). |
| `exit` / `quit` | Closes OpenMux (and Termux, when it is your home screen). |

Anything else is run by your shell (`$SHELL -lc "…"`).

## Settings guide

Open settings with **Ctrl+O** or `settings`. Pick a section with ↑/↓ and **Enter**, change a value with **←/→** (or
Enter), go back with **Esc**. Everything is saved automatically and applies immediately.

| Section | What you can change |
| --- | --- |
| **Appearance** | Interface language, theme (midnight, graphite, forest, rose, daylight) and any colour by hex code: background, accent, text, success, warning, error. |
| **Banner** | Show or hide, a full-screen **banner editor** with live preview (paste ASCII art, or start the text with `@/path/to/file.txt` to load a file), presets, alignment, colour. |
| **Layout** | File icon style (`symbols`, `nerd`, `off`), header style, clock, status bar, key hints, output side bar, time and duration, exit-code line, line wrapping. |
| **Input & Keys** | `↑`/`↓` mode, prompt symbol, placeholder text, suggestions, border style and colour, custom shortcuts for settings, templates and GitHub, optional "tap the GitHub badge", input height. |
| **Output & Shell** | `stack` or `replace` output (replace clears the screen before every command), results and lines kept, login shell, command timeout, "notify when done", save history, start directory. |
| **About & Reset** | Version, file locations, reset everything to defaults (press Enter twice). |

Colours are plain hex codes such as `#8fa8ff`. Softer greys and the divider lines are derived automatically from your
text and background colours, so two or three colours are enough for a good-looking theme. Type `default` as the
background to use your terminal's own background.

## GitHub guide for beginners

Open the panel with `github` or **Ctrl+Alt+G**. The **GitHub** mark at the top right of the header shows a green dot
when you are connected. (Optional: switch on *Settings → Input & Keys → Tap the GitHub badge* to open the panel by
tapping the mark. While that is on, Termux sends taps to OpenMux, so tapping no longer opens the keyboard.)

### Connect your account (once)

1. In the GitHub panel choose **Connect GitHub → Open the token page in the browser**. This opens GitHub's
   "new personal access token" page with the right permission (`repo`) already selected.
2. Create the token and **copy** it. (GitHub shows it only once.)
3. Back in OpenMux choose **Connect with a token**, long-press the input, **Paste**, press Enter.

The panel now shows your account, your git name and email, the state of the current folder (branch, number of
changes, linked repository) and your repositories.

### Upload files or folders

1. Choose **Upload files or folders**.
2. Move with `↑/↓`. Press **Enter** to tick a file or folder, **→** to open a folder, **←** to go back. You can tick
   as many as you like. `a` ticks everything in the folder, `c` clears the ticks, `h` shows hidden files.
3. Press **`u`** (or the green **Upload selected** line at the top) to continue.
4. Choose where it goes: **a new repository** (give it a name, a description, private or public) or one of your
   existing repositories.
5. Write a short description of the upload, review the summary, and choose **Upload now**.

Large files (over 50 MB), links and folders such as `node_modules` are skipped, and the result screen says how many.

### Everyday actions

| Action | What it does |
| --- | --- |
| **Commit and push this folder** | Saves every change in the current folder and sends it to GitHub. |
| **Pull latest changes** | Downloads changes made elsewhere. |
| **Clone** a repository | Downloads one of your repositories into the current folder. |
| **New repository** | Creates an empty repository on GitHub. |
| **Make private / public** | Changes who can see a repository. |
| **Delete repository** | Permanently deletes it. You must type the repository name to confirm. |
| **Set my git name and email** | The identity attached to your saved changes. |
| **Disconnect GitHub** | Removes the token from this device. |

OpenMux covers the common tasks. For anything else (branches, issues, pull requests…) you can still use `git` or the
`gh` tool directly inside OpenMux.

## Command templates

Open the menu with **Ctrl+Alt+Y** (or `templates`). It starts empty.

- **New:** choose **+ New template** (or press `n`), type a name, press Enter, type the command, press Enter.
- **Run:** select a template and press **Enter**.
- **Insert without running:** press **→** to put the command in the input box so you can edit it first.
- **Edit / delete:** press `e` to edit, `d` twice to delete.

Up to 50 templates are stored in `~/.config/openmux/templates.json`.

## Where OpenMux stores things

| File | Contents |
| --- | --- |
| `~/.config/openmux/config.json` | Your settings. Safe to edit by hand. |
| `~/.config/openmux/templates.json` | Your command templates. |
| `~/.config/openmux/history` | Command history (switch off in settings). |
| `~/.config/openmux/github.json` | Your GitHub token and account name (file mode `0600`). |
| `~/.config/openmux/no-autostart` | If this file exists, auto-start is paused. |
| `~/.bashrc` (and `~/.zshrc`) | Contains the auto-start block while it is switched on. |

## Limitations

- **Not a persistent shell.** Every command runs in a fresh shell (`$SHELL -lc`), only `cd` is remembered. Variables
  set with `export`, shell functions and aliases from your `~/.bashrc` do not carry over from one command to the next.
  Put several steps in one line (`cd app && npm install`) or use a script or template.
- Full-screen programs temporarily leave OpenMux (see above).
- Built for Termux on Android. It uses Linux system calls and does not build on Windows.
- Some keyboards cannot send certain combinations (for example `Ctrl+0`). Use the `keys` command to find a combination
  that works and bind it in settings.
- Emoji are not used for file icons. If a symbol shows as an empty box in your font, switch *File icons* to `nerd`
  (with a Nerd Font) or `off`.

## Troubleshooting

**I want the normal Termux screen right now.** Run `OPENMUX_SKIP=1 bash`, or use a *Failsafe* session. To make it
permanent run `openmux --autostart off`.

**OpenMux says "needs an interactive terminal".** It must be started by hand in a Termux session, not from a pipe or
script.

**`./install.sh` says Go is missing.** Run `pkg install golang`, then run the installer again.

**The build fails or downloads nothing.** The first build needs internet access to fetch the Go modules. Check your
connection and run `./install.sh` again.

**A shortcut does nothing.** Run `keys`, press the combination, and look at what is shown. Then set your own key in
*Settings → Input & Keys*.

**GitHub says the token was not accepted.** Make sure you copied the whole token and that it has the `repo`
permission. Choose **Disconnect GitHub**, then connect again.

**`commit`, `push`, `pull` or `clone` fail with "git is not installed".** Run `pkg install git`.

**Colours look wrong.** Use *Settings → Appearance → Theme* to start from a built-in theme, or *About & Reset → Reset
all settings*.

## Uninstall

```sh
./uninstall.sh            # remove OpenMux and turn auto-start off, keep your settings
./uninstall.sh --purge    # also delete settings, templates, history and the GitHub token
```

Open a new Termux session afterwards to see the normal screen.

## Build from source

```sh
git clone https://github.com/YOUR_USERNAME/openmux.git
cd openmux
go mod tidy
go build -trimpath -ldflags "-s -w" -o openmux ./cmd/openmux
./openmux --version
```

The code lives in `cmd/openmux/`: `main.go` (interface and shell), `github.go` (GitHub panel), `templates.go`
(templates and file icons), `cli.go` (command line options and auto-start), `i18n*.go` (translations).

## Security and privacy

- OpenMux does not collect or send any data. The only network traffic is what *you* ask for: the GitHub API and `git`
  to `github.com`.
- Your GitHub token is stored on your device in `~/.config/openmux/github.json`, readable only by your Termux user. It is
  not encrypted. Use a token with the `repo` permission only, and disconnect when you no longer need it.
- Never commit `~/.config/openmux/` to a repository.

## License

MIT. See [LICENSE](LICENSE).
