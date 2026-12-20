package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ─────────────────────── command line and auto-start ────────────────────

const (
	autostartBegin = "# >>> openmux autostart >>>"
	autostartEnd   = "# <<< openmux autostart <<<"
)

// autostartBlock is added to ~/.bashrc (and ~/.zshrc when present). It makes
// OpenMux the first thing a new Termux session shows. When OpenMux ends with
// a normal exit the session is closed, so the plain Termux prompt is never
// shown. If OpenMux crashes the normal shell is kept so you are not locked out.
const autostartBlock = autostartBegin + `
# Managed by "openmux --autostart". Remove with: openmux --autostart off
if [ -z "$OPENMUX_ACTIVE" ] && [ -z "$OPENMUX_SKIP" ] && [[ $- == *i* ]] && [ -t 0 ] && [ -t 1 ] \
   && [ -z "$SSH_CONNECTION" ] && [ ! -e "$HOME/.config/openmux/no-autostart" ] \
   && command -v openmux >/dev/null 2>&1; then
  export OPENMUX_ACTIVE=1
  openmux
  openmux_status=$?
  if [ "$openmux_status" -eq 0 ]; then
    exit 0
  fi
  echo "OpenMux stopped unexpectedly (exit code $openmux_status). Staying in the normal shell."
  echo "Start it again with: openmux      Turn auto-start off with: openmux --autostart off"
  unset openmux_status
fi
` + autostartEnd + "\n"

const usageText = "openmux " + version + `

Usage:
  openmux                      start OpenMux
  openmux --version            print the version
  openmux --autostart on       make OpenMux the first screen of every new Termux session
  openmux --autostart off      go back to the normal Termux screen
  openmux --autostart status   show whether auto-start is enabled
  openmux --help               show this help

Escape hatches if auto-start is on:
  OPENMUX_SKIP=1 bash          open a plain shell once
  touch ~/.config/openmux/no-autostart    pause auto-start (delete the file to resume)
  Termux: long-press NEW SESSION and choose "Failsafe"
`

func rcFiles() []string {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		return nil
	}
	files := []string{filepath.Join(home, ".bashrc")}
	if _, err := os.Stat(filepath.Join(home, ".zshrc")); err == nil {
		files = append(files, filepath.Join(home, ".zshrc"))
	}
	return files
}

// stripBlock removes the auto-start block from text.
func stripBlock(text string) (string, bool) {
	i := strings.Index(text, autostartBegin)
	if i < 0 {
		return text, false
	}
	j := strings.Index(text[i:], autostartEnd)
	if j < 0 {
		return text, false
	}
	end := i + j + len(autostartEnd)
	if end < len(text) && text[end] == '\n' {
		end++
	}
	before := strings.TrimRight(text[:i], "\n")
	after := strings.TrimLeft(text[end:], "\n")
	switch {
	case before == "":
		return after, true
	case after == "":
		return before + "\n", true
	}
	return before + "\n\n" + after, true
}

func autostartOn() error {
	if _, err := exec.LookPath("openmux"); err != nil {
		return fmt.Errorf("openmux is not installed in your PATH yet; run ./install.sh first")
	}
	files := rcFiles()
	if len(files) == 0 {
		return fmt.Errorf("cannot find your home directory")
	}
	for _, f := range files {
		data, err := os.ReadFile(f)
		existed := err == nil
		text := string(data)
		if existed {
			if _, statErr := os.Stat(f + ".openmux-backup"); statErr != nil {
				_ = os.WriteFile(f+".openmux-backup", data, 0600)
			}
		}
		text, _ = stripBlock(text)
		if text != "" && !strings.HasSuffix(text, "\n") {
			text += "\n"
		}
		if text != "" {
			text += "\n"
		}
		if err := os.WriteFile(f, []byte(text+autostartBlock), 0644); err != nil {
			return err
		}
		fmt.Println("auto-start enabled in", f)
	}
	return nil
}

func autostartOff() error {
	changed := false
	for _, f := range rcFiles() {
		data, err := os.ReadFile(f)
		if err != nil {
			continue
		}
		if text, ok := stripBlock(string(data)); ok {
			if err := os.WriteFile(f, []byte(text), 0644); err != nil {
				return err
			}
			fmt.Println("auto-start removed from", f)
			changed = true
		}
	}
	if !changed {
		fmt.Println("auto-start was not enabled")
	}
	return nil
}

func autostartEnabled() bool {
	for _, f := range rcFiles() {
		if data, err := os.ReadFile(f); err == nil {
			if strings.Contains(string(data), autostartBegin) && strings.Contains(string(data), autostartEnd) {
				return true
			}
		}
	}
	return false
}

// handleArgs runs the command line options. It returns true when the program
// should exit instead of starting the interface.
func handleArgs(args []string) (bool, int) {
	if len(args) == 0 {
		return false, 0
	}
	switch args[0] {
	case "-v", "--version":
		fmt.Println("openmux " + version)
		return true, 0
	case "-h", "--help":
		fmt.Print(usageText)
		return true, 0
	case "--autostart":
		action := "status"
		if len(args) > 1 {
			action = args[1]
		}
		var err error
		switch action {
		case "on":
			if err = autostartOn(); err == nil {
				fmt.Println("Done. Open a new Termux session to see OpenMux.")
			}
		case "off":
			if err = autostartOff(); err == nil {
				fmt.Println("Done. New Termux sessions will show the normal prompt.")
			}
		case "status":
			if autostartEnabled() {
				fmt.Println("auto-start: on")
			} else {
				fmt.Println("auto-start: off")
			}
		default:
			fmt.Fprintln(os.Stderr, "usage: openmux --autostart on|off|status")
			return true, 2
		}
		if err != nil {
			fmt.Fprintln(os.Stderr, "openmux:", err)
			return true, 1
		}
		return true, 0
	}
	fmt.Fprintf(os.Stderr, "openmux: unknown option %q (try --help)\n", args[0])
	return true, 2
}
