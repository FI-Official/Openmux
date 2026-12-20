package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const (
	version       = "1.0.0_STABLE"
	cursorMark    = "▏"
)

var spinnerFrames = []string{"◐", "◓", "◑", "◒"}

// ─────────────────────────────── theme ──────────────────────────────────
// Colours are derived from a few user-chosen hex values (see Config) by
// applyTheme, so the whole UI can be restyled live from the settings screen.

var (
	cText, cSoft, cMuted, cDim, cLine, cBorder, cAccent, cOK, cWarn, cErr lipgloss.Color

	sText, sTextB, sSoft, sMuted, sDim, sLine, sAccent, sAccentB lipgloss.Style
	sOK, sOKB, sWarn, sWarnB, sErr, sErrB                        lipgloss.Style

	gutMid, gutEnd string
	gutW           = 2
	bgSeq          string // ANSI sequence that paints the chosen background
	themeGen       int    // bumped on every theme change to invalidate caches

	// behaviour switches mirrored from Config by applyTheme
	lineLimit  = 2000
	wrapMode   = "chars"
	saveHist   = true
	loginFlag  = "-lc"
)

func fg(c lipgloss.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }

func init() { applyTheme(defaultConfig()) }

func applyTheme(c Config) {
	base := c.Background
	if base == "" {
		base = "#000000"
	}
	cText = lipgloss.Color(c.Text)
	cSoft = lipgloss.Color(mixHex(c.Text, base, 0.22))
	cMuted = lipgloss.Color(mixHex(c.Text, base, 0.50))
	cDim = lipgloss.Color(mixHex(c.Text, base, 0.66))
	cLine = lipgloss.Color(mixHex(c.Text, base, 0.80))
	if c.Border != "" {
		cBorder = lipgloss.Color(c.Border)
	} else {
		cBorder = lipgloss.Color(mixHex(c.Text, base, 0.40))
	}
	cAccent = lipgloss.Color(c.Accent)
	cOK = lipgloss.Color(c.Success)
	cWarn = lipgloss.Color(c.Warning)
	cErr = lipgloss.Color(c.Error)

	sText, sTextB = fg(cText), fg(cText).Bold(true)
	sSoft, sMuted, sDim, sLine = fg(cSoft), fg(cMuted), fg(cDim), fg(cLine)
	sAccent, sAccentB = fg(cAccent), fg(cAccent).Bold(true)
	sOK, sOKB = fg(cOK), fg(cOK).Bold(true)
	sWarn, sWarnB = fg(cWarn), fg(cWarn).Bold(true)
	sErr, sErrB = fg(cErr), fg(cErr).Bold(true)
	if c.Gutter {
		gutMid = sLine.Render("│ ")
		gutEnd = sLine.Render("╰ ")
	} else {
		gutMid, gutEnd = "  ", "  "
	}
	lang = c.Language
	lineLimit = max(100, c.MaxLines)
	wrapMode = c.WrapMode
	saveHist = c.SaveHistory
	loginFlag = "-c"
	if c.LoginShell {
		loginFlag = "-lc"
	}

	bgSeq = ""
	if c.Background != "" {
		probe := lipgloss.NewStyle().Background(lipgloss.Color(c.Background)).Render("X")
		if i := strings.Index(probe, "X"); i > 0 {
			bgSeq = probe[:i]
		}
	}
	themeGen++
}

// paintRow pads a row to the full width and keeps the chosen background
// alive across every style reset inside it.
func paintRow(row string, w int) string {
	if bgSeq == "" {
		return row
	}
	if pw := lipgloss.Width(row); pw < w {
		row += strings.Repeat(" ", w-pw)
	}
	row = strings.ReplaceAll(row, "\x1b[0m", "\x1b[0m"+bgSeq)
	return bgSeq + row + "\x1b[0m"
}

func parseHex(s string) (int, int, int, bool) {
	s = strings.TrimPrefix(strings.TrimSpace(s), "#")
	if len(s) == 3 {
		s = string([]byte{s[0], s[0], s[1], s[1], s[2], s[2]})
	}
	if len(s) != 6 {
		return 0, 0, 0, false
	}
	v, err := strconv.ParseUint(s, 16, 32)
	if err != nil {
		return 0, 0, 0, false
	}
	return int(v>>16) & 255, int(v>>8) & 255, int(v) & 255, true
}

func normHex(s string) (string, bool) {
	r, g, b, ok := parseHex(s)
	if !ok {
		return "", false
	}
	return fmt.Sprintf("#%02x%02x%02x", r, g, b), true
}

// mixHex returns a*(1-t) + b*t.
func mixHex(a, b string, t float64) string {
	ar, ag, ab, ok1 := parseHex(a)
	br, bgc, bb, ok2 := parseHex(b)
	if !ok1 || !ok2 {
		return a
	}
	f := func(x, y int) int { return int(float64(x)*(1-t) + float64(y)*t + 0.5) }
	return fmt.Sprintf("#%02x%02x%02x", f(ar, br), f(ag, bgc), f(ab, bb))
}

var blankSeg = []string{""}

// ─────────────────────────────── types ──────────────────────────────────

type outputLine struct{ text, kind string }

type entry struct {
	id       int
	command  string
	lines    []outputLine
	dropped  int
	running  bool
	canceled bool
	exit     int
	start    time.Time
	dur      time.Duration
	clock    string

	// rendered-row cache for the output body
	cache     []string
	cacheW    int
	cacheN    int
	cacheDrop int
	cacheGen  int

	ls *lsFormatter // adds file icons to ls output
}

type gitInfo struct {
	ok            bool
	branch        string
	dirty         int
	ahead, behind int
}

type clockTickMsg time.Time
type spinTickMsg struct{ id int }
type lineMsg struct {
	id         int
	text, kind string
}
type doneMsg struct {
	id       int
	exit     int
	elapsed  time.Duration
	cwd      string
	canceled bool
	lines    []outputLine
}
type gitMsg struct {
	cwd  string
	info gitInfo
}

type model struct {
	width, height int
	scroll        int // rendered rows above the bottom
	input         []rune
	cursor        int
	entries       []*entry
	history       []string
	historyPos    int
	cwd, prevCwd  string
	nextID        int
	runID         int
	runStart      time.Time
	cancel        context.CancelFunc
	spinner       int
	lastDur       time.Duration
	runCount      int
	exitCode      int
	git           gitInfo
	fix           string
	notice        string
	noticeUntil   time.Time
	quitUntil     time.Time
	tabHint       string
	draft         string

	cfg        Config
	screen     int
	setSel     int
	setLevel   int
	setGroup   int
	bnBuf      []rune
	bnCur      int
	feed       *stdinFeed
	keyMode    int
	keyLast    string
	keyCand    string
	keyNote    string
	keyTarget  string
	gh         *ghState
	templates  []Template
	tplSel     int
	tplMode    int
	tplField   int
	tplIdx     int
	tplBuf     []rune
	tplCur     int
	tplName    string
	tplCmd     string
	tplNote    string
	tplDel     bool
	setEditing bool
	setBuf     []rune
	setCur     int
	setNote    string
	resetArm   bool
	bannerRaw  string
	bannerRows []string
	bannerOK   bool

	sugOK   bool
	sugFor  string
	sugVal  string
	sugKind string
}

var program *tea.Program

// activePID is the process group of the command OpenMux is running, so it can
// be stopped when OpenMux quits (the command runs in its own session).
var activePID atomic.Int64

func stopActiveCommand() {
	pid := int(activePID.Load())
	if pid <= 0 {
		return
	}
	_ = syscall.Kill(-pid, syscall.SIGTERM)
	time.Sleep(300 * time.Millisecond)
	_ = syscall.Kill(-pid, syscall.SIGKILL)
}

func isTerminal(f *os.File) bool {
	fi, err := f.Stat()
	return err == nil && fi.Mode()&os.ModeCharDevice != 0
}

var (
	commandIndexOnce sync.Once
	commandIndex     []string
	commandSet       = map[string]bool{}
	builtinNames     = []string{"help", "history", "copy", "clear", "settings", "keys", "templates", "github", "exit", "fix"}
	builtinSet       = map[string]bool{"help": true, "history": true, "copy": true, "clear": true, "settings": true, "keys": true, "templates": true, "github": true, "exit": true, "quit": true, "cd": true}
)

// ─────────────────────────────── main ───────────────────────────────────

func main() {
	if handled, code := handleArgs(os.Args[1:]); handled {
		os.Exit(code)
	}
	if !isTerminal(os.Stdin) || !isTerminal(os.Stdout) {
		fmt.Fprintln(os.Stderr, "openmux needs an interactive terminal. Run it from Termux.")
		os.Exit(2)
	}
	// Everything started from here inherits this, so a shell opened inside
	// OpenMux never starts another OpenMux (see "openmux --autostart").
	_ = os.Setenv("OPENMUX_ACTIVE", "1")
	// Mouse reporting is never enabled: on Android, Termux must receive touch
	// gestures itself so tapping the screen shows the soft keyboard and pinch
	// changes the font size. With mouse reporting on, taps go to the program
	// instead and the keyboard stops appearing.
	m := initialModel()
	// OpenMux handles SIGINT itself (by ignoring it): a Ctrl+C typed inside an
	// interactive program such as `pkg upgrade` must only reach that program,
	// never close OpenMux. Handled (not ignored) signals are reset to the
	// default in child processes, so those programs stay interruptible.
	opts := []tea.ProgramOption{tea.WithAltScreen(), tea.WithoutSignalHandler()}
	program = tea.NewProgram(m, opts...)
	sigc := make(chan os.Signal, 8)
	signal.Notify(sigc, syscall.SIGINT, syscall.SIGTERM, syscall.SIGHUP)
	go func() {
		for sg := range sigc {
			if sg != syscall.SIGINT {
				program.Send(tea.QuitMsg{})
			}
		}
	}()
	_, err := program.Run()
	if m.cancel != nil {
		m.cancel()
	}
	stopActiveCommand()
	if err != nil {
		fmt.Fprintln(os.Stderr, "OpenMux:", err)
		os.Exit(1)
	}
	// A normal exit (the exit command) must return status 0: Termux closes the
	// session by itself only after a clean exit.
	os.Exit(0)
}

func initialModel() *model {
	home, err := os.UserHomeDir()
	if err != nil || home == "" {
		home = "."
	}
	cfg := loadConfig()
	applyTheme(cfg)
	cwd, err := os.Getwd()
	if err != nil {
		cwd = home
	}
	if d := cfg.StartDir; d != "" {
		if strings.HasPrefix(d, "~") {
			d = home + d[1:]
		}
		if abs, err := filepath.Abs(d); err == nil {
			if st, err := os.Stat(abs); err == nil && st.IsDir() {
				cwd = abs
			}
		}
	}
	h := loadHistory()
	go availableCommands() // warm the PATH index in the background
	return &model{cwd: cwd, history: h, historyPos: len(h), cfg: cfg, templates: loadTemplates(), gh: &ghState{auth: loadGhAuth()}}
}

func (m model) Init() tea.Cmd { return tea.Batch(clockTick(), gitStatusCmd(m.cwd)) }

// ─────────────────────────────── update ─────────────────────────────────

func (m *model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		changed := m.width != msg.Width || m.height != msg.Height
		m.width, m.height = max(1, msg.Width), max(1, msg.Height)
		if changed {
			return m, tea.ClearScreen
		}
		return m, nil
	case clockTickMsg:
		return m, clockTick()
	case spinTickMsg:
		if m.runID != 0 && msg.id == m.runID {
			m.spinner = (m.spinner + 1) % len(spinnerFrames)
			return m, spinTick(msg.id)
		}
		return m, nil
	case lineMsg:
		if e := m.find(msg.id); e != nil {
			text, override := msg.text, ""
			if e.ls != nil && msg.kind == "stdout" {
				text, override = e.ls.decorate(text)
			}
			k := classify(text, msg.kind)
			if override != "" && k == msg.kind {
				k = override
			}
			e.add(outputLine{text: text, kind: k})
			if m.scroll > 0 {
				m.scroll++ // keep the viewport anchored while output streams in
			}
		}
		return m, nil
	case doneMsg:
		return m.finish(msg)
	case gitMsg:
		if msg.cwd == m.cwd {
			m.git = msg.info
		}
		return m, nil
	case ghUserMsg:
		return m.ghOnUser(msg)
	case ghReposMsg:
		m.ghOnRepos(msg)
		return m, nil
	case ghLocalMsg:
		if m.gh != nil {
			m.gh.local = msg.info
		}
		return m, nil
	case ghProgressMsg:
		if m.gh != nil {
			m.gh.log = append(m.gh.log, msg.text)
			if len(m.gh.log) > 300 {
				m.gh.log = m.gh.log[len(m.gh.log)-300:]
			}
		}
		return m, nil
	case ghResultMsg:
		return m.ghOnResult(msg)
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m *model) finish(msg doneMsg) (tea.Model, tea.Cmd) {
	if m.runID != 0 && msg.id == m.runID {
		m.runID = 0
		m.feed = nil
		if m.cancel != nil {
			m.cancel()
			m.cancel = nil
		}
	}
	m.lastDur = msg.elapsed
	m.exitCode = msg.exit
	if msg.cwd != "" && msg.cwd != m.cwd {
		m.prevCwd = m.cwd
		m.cwd = msg.cwd
	}
	if e := m.find(msg.id); e != nil {
		e.running = false
		e.exit = msg.exit
		e.canceled = msg.canceled
		e.dur = msg.elapsed
		for _, l := range msg.lines {
			e.add(l)
		}
		if msg.exit != 0 && !msg.canceled {
			m.offerFix(e)
		}
		if n := m.cfg.NotifyAfter; n > 0 && msg.elapsed >= time.Duration(n)*time.Second {
			mark := tr("done")
			if msg.exit != 0 {
				mark = fmt.Sprintf(tr("failed (exit %d)"), msg.exit)
			}
			return m, tea.Batch(gitStatusCmd(m.cwd), notifyCmd("OpenMux", fmt.Sprintf("%s: %s (%s)", mark, truncate(e.command, 60), fmtDur(msg.elapsed))))
		}
	}
	return m, gitStatusCmd(m.cwd)
}

func (m *model) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch m.screen {
	case screenSettings:
		return m.handleSettingsKey(msg)
	case screenBanner:
		return m.handleBannerKey(msg)
	case screenKeys:
		return m.handleKeysKey(msg)
	case screenTemplates:
		return m.handleTemplatesKey(msg)
	case screenGitHub:
		return m.handleGitHubKey(msg)
	}
	if m.isGitHubKey(msg) {
		return m, m.openGitHub()
	}
	if m.isTemplatesKey(msg) {
		m.openTemplates()
		return m, nil
	}
	if m.isSettingsKey(msg) {
		m.openSettings()
		return m, nil
	}
	m.notice = ""
	if msg.Type != tea.KeyTab {
		m.tabHint = ""
	}

	switch msg.Type {
	case tea.KeyCtrlC:
		// Like the Termux shell: stop the running command, or cancel the
		// line being typed. It never closes OpenMux (use the exit command).
		if m.runID != 0 {
			if m.cancel != nil {
				m.cancel()
				m.setNotice("Stopping…")
			} else {
				m.setNotice("Just a moment…")
			}
			return m, nil
		}
		m.setInput("")
		m.scroll = 0
		return m, nil
	case tea.KeyCtrlT:
		if m.cfg.Arrows == "scroll" {
			m.cfg.Arrows = "history"
			m.setNotice("Up/Down: command history")
		} else {
			m.cfg.Arrows = "scroll"
			m.setNotice("Up/Down: scroll output")
		}
		saveConfig(m.cfg)
		return m, nil
	case tea.KeyEsc:
		if m.scroll > 0 {
			m.scroll = 0
		} else if len(m.input) > 0 {
			m.setInput("")
		}
		return m, nil
	case tea.KeyCtrlL:
		m.entries = nil
		m.exitCode = 0
		m.scroll = 0
		return m, nil
	case tea.KeyCtrlU:
		m.setInput("")
		return m, nil
	case tea.KeyCtrlK:
		m.input = m.input[:m.cursor]
		return m, nil
	case tea.KeyCtrlW:
		i := m.cursor
		for i > 0 && m.input[i-1] == ' ' {
			i--
		}
		for i > 0 && m.input[i-1] != ' ' {
			i--
		}
		m.input = append(m.input[:i], m.input[m.cursor:]...)
		m.cursor = i
		return m, nil
	case tea.KeyCtrlA, tea.KeyHome:
		m.cursor = 0
		return m, nil
	case tea.KeyCtrlE, tea.KeyEnd:
		m.cursor = len(m.input)
		return m, nil
	case tea.KeyLeft:
		if m.cursor > 0 {
			m.cursor--
		}
		return m, nil
	case tea.KeyRight:
		if m.cursor < len(m.input) {
			m.cursor++
		} else if cand, _ := m.suggest(); cand != "" {
			m.setInput(cand)
		}
		return m, nil
	case tea.KeyTab:
		m.complete()
		return m, nil
	case tea.KeyBackspace, tea.KeyCtrlH:
		if m.cursor > 0 {
			m.input = append(m.input[:m.cursor-1], m.input[m.cursor:]...)
			m.cursor--
		}
		return m, nil
	case tea.KeyDelete:
		if m.cursor < len(m.input) {
			m.input = append(m.input[:m.cursor], m.input[m.cursor+1:]...)
		}
		return m, nil
	case tea.KeyUp:
		if m.cfg.Arrows == "scroll" {
			m.scroll += 3
		} else {
			m.historyPrev()
		}
		return m, nil
	case tea.KeyDown:
		if m.cfg.Arrows == "scroll" {
			m.scroll = max(0, m.scroll-3)
		} else {
			m.historyNext()
		}
		return m, nil
	case tea.KeyPgUp:
		m.scroll += max(1, m.height/2)
		return m, nil
	case tea.KeyPgDown:
		m.scroll = max(0, m.scroll-max(1, m.height/2))
		return m, nil
	case tea.KeyCtrlP:
		m.historyPrev()
		return m, nil
	case tea.KeyCtrlN:
		m.historyNext()
		return m, nil
	case tea.KeyEnter:
		return m.submit()
	case tea.KeyRunes:
		m.scroll = 0
		m.insert(msg.Runes)
		return m, nil
	case tea.KeySpace:
		m.scroll = 0
		m.insert([]rune{' '})
		return m, nil
	}
	return m, nil
}

func (m *model) insert(rs []rune) {
	n := make([]rune, 0, len(m.input)+len(rs))
	n = append(n, m.input[:m.cursor]...)
	for _, r := range rs {
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		n = append(n, r)
	}
	n = append(n, m.input[m.cursor:]...)
	m.input = n
	m.cursor += len(rs)
}

func (m *model) setInput(s string) {
	m.input = []rune(s)
	m.cursor = len(m.input)
}

func (m *model) historyPrev() {
	if len(m.history) == 0 || m.historyPos <= 0 {
		return
	}
	if m.historyPos >= len(m.history) {
		m.draft = string(m.input) // keep what was being typed
	}
	m.historyPos--
	m.setInput(m.history[m.historyPos])
}

func (m *model) historyNext() {
	if m.historyPos >= len(m.history) {
		return
	}
	m.historyPos++
	if m.historyPos >= len(m.history) {
		m.setInput(m.draft)
		m.draft = ""
		return
	}
	m.setInput(m.history[m.historyPos])
}

func (m *model) setNotice(s string) {
	m.notice = tr(s)
	m.noticeUntil = time.Now().Add(3 * time.Second)
}

func (m *model) find(id int) *entry {
	for i := len(m.entries) - 1; i >= 0; i-- {
		if m.entries[i].id == id {
			return m.entries[i]
		}
	}
	return nil
}

func (m *model) addEntry(e *entry) {
	m.entries = append(m.entries, e)
	if limit := max(1, m.cfg.MaxEntries); len(m.entries) > limit {
		m.entries = m.entries[len(m.entries)-limit:]
	}
}

// begin creates a running entry and marks the workspace busy.
func (m *model) begin(command string) *entry {
	if m.cfg.OutputMode == "replace" {
		m.entries = nil
	}
	m.nextID++
	now := time.Now()
	e := &entry{id: m.nextID, command: command, running: true, start: now, clock: now.Format("15:04:05")}
	m.addEntry(e)
	m.runID = e.id
	m.runStart = now
	m.spinner = 0
	return e
}

// instant adds a finished entry (used by synchronous built-ins).
func (m *model) instant(command string, lines []outputLine) {
	if m.cfg.OutputMode == "replace" {
		m.entries = nil
	}
	m.nextID++
	e := &entry{id: m.nextID, command: command, clock: time.Now().Format("15:04:05")}
	for _, l := range lines {
		e.add(l)
	}
	m.addEntry(e)
	m.exitCode = 0
}

func (e *entry) add(l outputLine) {
	e.lines = append(e.lines, l)
	if len(e.lines) > lineLimit+500 {
		drop := len(e.lines) - lineLimit
		e.lines = append([]outputLine(nil), e.lines[drop:]...)
		e.dropped += drop
	}
}

// body returns the rendered output rows, rendering only new lines.
func (e *entry) body(w int) []string {
	if e.cacheW != w || e.cacheDrop != e.dropped || e.cacheN > len(e.lines) || e.cacheGen != themeGen {
		e.cache = e.cache[:0]
		e.cacheN = 0
		e.cacheW = w
		e.cacheDrop = e.dropped
		e.cacheGen = themeGen
		if e.dropped > 0 {
			e.cache = append(e.cache, gutMid+sMuted.Render(fmt.Sprintf(tr("⋯ %d earlier lines hidden"), e.dropped)))
		}
	}
	for ; e.cacheN < len(e.lines); e.cacheN++ {
		e.cache = append(e.cache, renderLine(e.lines[e.cacheN], w-gutW)...)
	}
	return e.cache
}

// expand resolves !!, !N and fix. It returns the new line, or a problem text.
func (m *model) expand(line string) (string, string) {
	switch {
	case line == "!!":
		if len(m.history) == 0 {
			return "", "No history yet"
		}
		return m.history[len(m.history)-1], ""
	case line == "fix" && m.fix != "":
		l := m.fix
		m.fix = ""
		return l, ""
	case len(line) > 1 && line[0] == '!' && allDigits(line[1:]):
		n, _ := strconv.Atoi(line[1:])
		if n < 1 || n > len(m.history) {
			return "", fmt.Sprintf(tr("No history entry %d"), n)
		}
		return m.history[n-1], ""
	}
	return line, ""
}

func (m *model) submit() (tea.Model, tea.Cmd) {
	if m.runID != 0 {
		// A command is running: what the user types is its input (answers to
		// prompts such as "Do you want to continue? [Y/n]").
		raw := string(m.input)
		if m.feed != nil && m.feed.send(raw+"\n") {
			if e := m.find(m.runID); e != nil {
				e.add(outputLine{"› " + raw, "input"})
			}
			m.setInput("")
			m.scroll = 0
			return m, nil
		}
		if strings.TrimSpace(raw) != "" {
			m.setNotice("This command takes no input · Ctrl+C to stop it")
		}
		return m, nil
	}
	line := strings.TrimSpace(string(m.input))
	if line == "" {
		return m, nil
	}
	expanded, problem := m.expand(line)
	if problem != "" {
		m.setInput("")
		m.setNotice(problem)
		return m, nil
	}
	line = expanded
	m.setInput("")
	m.scroll = 0
	m.tabHint = ""
	if line == "exit" || line == "quit" {
		return m, tea.Quit
	}
	m.history = appendHistory(m.history, line)
	m.historyPos = len(m.history)
	m.sugOK = false

	switch line {
	case "clear":
		m.entries = nil
		m.exitCode = 0
		return m, nil
	case "help":
		m.instant(line, helpLines())
		return m, nil
	case "settings":
		m.openSettings()
		return m, nil
	case "keys":
		m.openKeyScreen(keyModeTest)
		return m, nil
	case "templates", "tpl":
		m.openTemplates()
		return m, nil
	case "github":
		return m, m.openGitHub()
	case "history":
		m.instant(line, m.historyLines())
		return m, nil
	case "copy":
		text, n := m.lastOutput()
		if n == 0 {
			m.setNotice("Nothing to copy yet")
			return m, nil
		}
		e := m.begin(line)
		return m, tea.Batch(copyCmd(e.id, text, n), spinTick(e.id))
	}

	m.runCount++
	if isCD(line) {
		e := m.begin(line)
		return m, tea.Batch(changeDirectory(e.id, line, m.cwd, m.prevCwd), spinTick(e.id))
	}
	if isInteractive(line) {
		e := m.begin(line)
		id, cwd, start := e.id, m.cwd, time.Now()
		cmd := exec.Command(defaultShell(), loginFlag, line)
		cmd.Dir = cwd
		return m, tea.ExecProcess(cmd, func(err error) tea.Msg {
			d := doneMsg{id: id, elapsed: time.Since(start), cwd: cwd}
			if err != nil {
				d.exit = 1
				var ee *exec.ExitError
				if errors.As(err, &ee) {
					d.exit = ee.ExitCode()
				} else {
					d.lines = []outputLine{{err.Error(), "error"}}
				}
			}
			return d
		})
	}

	var ctx context.Context
	var cancel context.CancelFunc
	if m.cfg.Timeout > 0 {
		ctx, cancel = context.WithTimeout(context.Background(), time.Duration(m.cfg.Timeout)*time.Second)
	} else {
		ctx, cancel = context.WithCancel(context.Background())
	}
	m.cancel = cancel
	e := m.begin(line)
	e.ls = newLsFormatter(line, m.cwd, m.cfg.FileIcons)
	feed := &stdinFeed{}
	m.feed = feed
	return m, tea.Batch(runStream(ctx, e.id, line, m.cwd, feed), spinTick(e.id))
}

// offerFix handles "command not found": suggest a close match and let the
// user re-run the corrected command with a single word: fix.
func (m *model) offerFix(e *entry) {
	start := max(0, len(e.lines)-20)
	word := ""
	for i := len(e.lines) - 1; i >= start; i-- {
		if w := notFoundWord(e.lines[i].text); w != "" {
			word = w
			break
		}
	}
	if word == "" || strings.Contains(word, "/") {
		return
	}
	if cand := nearestCommand(word); cand != "" {
		e.add(outputLine{tr("Did you mean") + "  " + cand + " ?", "suggestion"})
		if fixed := strings.Replace(e.command, word, cand, 1); fixed != e.command {
			m.fix = fixed
			e.add(outputLine{tr("Type fix to run:") + " " + fixed, "suggestion"})
		}
	}
	e.add(outputLine{tr("Not installed? Try:") + " pkg search " + word, "muted"})
}

func (m *model) lastOutput() (string, int) {
	for i := len(m.entries) - 1; i >= 0; i-- {
		e := m.entries[i]
		if e.running || len(e.lines) == 0 {
			continue
		}
		parts := make([]string, 0, len(e.lines))
		for _, l := range e.lines {
			parts = append(parts, plainText(l.text))
		}
		return strings.Join(parts, "\n"), len(parts)
	}
	return "", 0
}

func (m *model) historyLines() []outputLine {
	if len(m.history) == 0 {
		return []outputLine{{tr("No commands yet."), "muted"}}
	}
	out := []outputLine{{tr("RECENT COMMANDS"), "head"}}
	for i := max(0, len(m.history)-15); i < len(m.history); i++ {
		out = append(out, outputLine{fmt.Sprintf("!%d\t%s", i+1, m.history[i]), "kv"})
	}
	out = append(out, outputLine{tr("Run one again with !N, repeat the last with !!"), "muted"})
	return out
}

func helpLines() []outputLine {
	kv := func(k, v string) outputLine { return outputLine{k + "\t" + tr(v), "kv"} }
	return []outputLine{
		{tr("BUILT-IN"), "head"},
		kv("help", "this guide"),
		kv("settings", "themes, banner, layout (Ctrl+O)"),
		kv("github", "connect GitHub: upload files, create repositories (Ctrl+Alt+G)"),
		kv("templates", "saved commands you can run from a list (Ctrl+Alt+Y)"),
		kv("keys", "test what your keyboard sends"),
		kv("history", "recent commands · !N re-run · !! repeat"),
		kv("fix", "re-run the last command with a typo fixed"),
		kv("copy", "copy the last output to the clipboard"),
		kv("clear", "clear the feed"),
		kv("exit", "close OpenMux (the only way to quit)"),
		{"", "stdout"},
		{tr("KEYS"), "head"},
		kv("Enter", "run command"),
		kv("Tab", "complete commands, history and paths"),
		kv("Right", "accept the grey suggestion"),
		kv("Up / Down", "command history (see settings)"),
		kv("PgUp / PgDn", "scroll output"),
		kv("Ctrl+O / G", "open settings (also F2)"),
		kv("Ctrl+Alt+Y", "open the template menu"),
		kv("Ctrl+Alt+G", "open GitHub"),
		kv("Ctrl+P / N", "command history"),
		kv("Ctrl+T", "switch Up/Down: history or scroll"),
		kv("Ctrl+A / E", "start / end of input"),
		kv("Ctrl+W / K", "delete word / to end"),
		kv("Ctrl+U / L", "clear input / feed"),
	}
}

// ───────────────────────── suggestions & completion ─────────────────────

func (m *model) suggest() (string, string) {
	if m.cursor != len(m.input) {
		return "", ""
	}
	if m.cfg.Suggest == "off" {
		return "", ""
	}
	cur := string(m.input)
	if m.sugOK && m.sugFor == cur {
		return m.sugVal, m.sugKind
	}
	v, k := commandSuggestion(cur, m.history)
	if m.cfg.Suggest == "history" && k != "history" {
		v, k = "", ""
	}
	m.sugOK, m.sugFor, m.sugVal, m.sugKind = true, cur, v, k
	return v, k
}

func (m *model) complete() {
	if m.cursor != len(m.input) || len(m.input) == 0 {
		return
	}
	if cand, _ := m.suggest(); cand != "" {
		m.setInput(cand)
		return
	}
	s := string(m.input)
	head, tok := splitLastToken(s)
	if head == "" && !strings.ContainsAny(tok, "/~") {
		return
	}
	dirPart, base, names := pathCandidates(tok, m.cwd)
	if len(names) == 0 {
		m.setNotice("No matches")
		return
	}
	common := commonPrefix(names)
	if len([]rune(common)) > len([]rune(base)) || len(names) == 1 {
		out := head + shellEscape(dirPart+common)
		if len(names) == 1 && !strings.HasSuffix(common, "/") {
			out += " "
		}
		m.setInput(out)
		if len(names) == 1 {
			return
		}
	}
	if len(names) > 1 {
		m.tabHint = strings.Join(names, "  ")
	}
}

func commandSuggestion(input string, history []string) (string, string) {
	if strings.TrimSpace(input) == "" {
		return "", ""
	}
	for i := len(history) - 1; i >= 0; i-- {
		c := history[i]
		if strings.HasPrefix(c, input) && c != input {
			return c, "history"
		}
	}
	word := strings.TrimSpace(input)
	if input != word || strings.ContainsAny(word, " \t/") || strings.HasPrefix(word, "!") {
		return "", ""
	}
	cmds := availableCommands()
	if isCommand(word) {
		return "", ""
	}
	best := ""
	for _, name := range cmds {
		if strings.HasPrefix(name, word) && (best == "" || len(name) < len(best)) {
			best = name
		}
	}
	for _, name := range builtinNames {
		if strings.HasPrefix(name, word) && (best == "" || len(name) < len(best)) {
			best = name
		}
	}
	if best != "" {
		return best, "command"
	}
	if len([]rune(word)) >= 3 {
		if c := nearestCommand(word); c != "" {
			return c, "correction"
		}
	}
	return "", ""
}

func availableCommands() []string {
	commandIndexOnce.Do(func() {
		seen := map[string]bool{}
		for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
			entries, err := os.ReadDir(dir)
			if err != nil {
				continue
			}
			for _, entry := range entries {
				name := entry.Name()
				if seen[name] || entry.IsDir() {
					continue
				}
				info, err := os.Stat(filepath.Join(dir, name))
				if err != nil || info.IsDir() || info.Mode()&0111 == 0 {
					continue
				}
				seen[name] = true
				commandIndex = append(commandIndex, name)
				commandSet[name] = true
			}
		}
	})
	return commandIndex
}

func isCommand(name string) bool {
	availableCommands()
	return commandSet[name] || builtinSet[name]
}

func nearestCommand(word string) string {
	if len([]rune(word)) < 2 {
		return ""
	}
	lw := strings.ToLower(word)
	best, bestDistance := "", 3
	for _, name := range availableCommands() {
		if diff := len(name) - len(word); diff > 2 || diff < -2 {
			continue
		}
		d := editDistance(lw, strings.ToLower(name))
		if d > 0 && d < bestDistance {
			best, bestDistance = name, d
		}
	}
	return best
}

func editDistance(a, b string) int {
	ra, rb := []rune(a), []rune(b)
	prev := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i, x := range ra {
		cur := make([]int, len(rb)+1)
		cur[0] = i + 1
		for j, y := range rb {
			cost := 0
			if x != y {
				cost = 1
			}
			cur[j+1] = min(cur[j]+1, min(prev[j+1]+1, prev[j]+cost))
		}
		prev = cur
	}
	return prev[len(rb)]
}

func notFoundWord(line string) string {
	t := strings.TrimSpace(line)
	const zsh = "command not found: "
	if i := strings.Index(t, zsh); i >= 0 {
		return strings.TrimSpace(t[i+len(zsh):])
	}
	for _, suf := range []string{": command not found", ": not found"} {
		if i := strings.LastIndex(t, suf); i >= 0 {
			head := t[:i]
			if j := strings.LastIndex(head, ": "); j >= 0 {
				head = head[j+2:]
			}
			return strings.TrimSpace(head)
		}
	}
	return ""
}

func splitLastToken(s string) (string, string) {
	r := []rune(s)
	for i := len(r) - 1; i >= 0; i-- {
		if r[i] == ' ' && (i == 0 || r[i-1] != '\\') {
			return string(r[:i+1]), string(r[i+1:])
		}
	}
	return "", s
}

func shellUnescape(s string) string {
	var b strings.Builder
	r := []rune(s)
	for i := 0; i < len(r); i++ {
		if r[i] == '\\' && i+1 < len(r) {
			i++
		}
		b.WriteRune(r[i])
	}
	return b.String()
}

func shellEscape(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(" ()&;'\"$`!#<>|*?[]{}\\", r) {
			b.WriteRune('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// pathCandidates lists entries completing tok. dirPart is the typed
// directory prefix (unescaped), base the typed file prefix.
func pathCandidates(tok, cwd string) (string, string, []string) {
	raw := shellUnescape(tok)
	if raw == "~" {
		return "", "~", []string{"~/"}
	}
	dirPart, base := "", raw
	if i := strings.LastIndex(raw, "/"); i >= 0 {
		dirPart, base = raw[:i+1], raw[i+1:]
	}
	lookup := dirPart
	switch {
	case lookup == "":
		lookup = cwd
	case strings.HasPrefix(lookup, "~"):
		home, _ := os.UserHomeDir()
		lookup = home + lookup[1:]
	case !filepath.IsAbs(lookup):
		lookup = filepath.Join(cwd, lookup)
	}
	entries, err := os.ReadDir(lookup)
	if err != nil {
		return dirPart, base, nil
	}
	var names []string
	for _, e := range entries {
		name := e.Name()
		if !strings.HasPrefix(name, base) {
			continue
		}
		if strings.HasPrefix(name, ".") && !strings.HasPrefix(base, ".") {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(lookup, name)); err == nil && st.IsDir() {
				isDir = true
			}
		}
		if isDir {
			name += "/"
		}
		names = append(names, name)
	}
	return dirPart, base, names
}

func commonPrefix(names []string) string {
	if len(names) == 0 {
		return ""
	}
	p := []rune(names[0])
	for _, n := range names[1:] {
		r := []rune(n)
		i := 0
		for i < len(p) && i < len(r) && p[i] == r[i] {
			i++
		}
		p = p[:i]
	}
	return string(p)
}

// ───────────────────────────── command running ──────────────────────────

func spinTick(id int) tea.Cmd {
	return tea.Tick(90*time.Millisecond, func(time.Time) tea.Msg { return spinTickMsg{id: id} })
}

func clockTick() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg { return clockTickMsg(t) })
}

// lineWriter turns a byte stream into lines delivered to the UI as they
// arrive, so long-running commands show live output.
type lineWriter struct {
	id    int
	kind  string
	mu    sync.Mutex
	buf   []byte
	timer *time.Timer
}

func (w *lineWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	w.buf = append(w.buf, p...)
	for {
		i := bytes.IndexByte(w.buf, '\n')
		if i < 0 {
			break
		}
		w.emit(string(w.buf[:i]))
		w.buf = w.buf[i+1:]
	}
	if len(w.buf) > 64*1024 {
		w.emit(string(w.buf))
		w.buf = nil
	}
	if len(w.buf) > 0 {
		// A partial line that stays quiet is probably a prompt ("[Y/n] ").
		w.timer = time.AfterFunc(350*time.Millisecond, w.promptFlush)
	}
	return len(p), nil
}

func (w *lineWriter) promptFlush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if len(w.buf) > 0 && looksLikePrompt(string(w.buf)) {
		w.emit(string(w.buf))
		w.buf = nil
	}
}

func (w *lineWriter) flush() {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.timer != nil {
		w.timer.Stop()
		w.timer = nil
	}
	if len(w.buf) > 0 {
		w.emit(string(w.buf))
		w.buf = nil
	}
}

func (w *lineWriter) emit(s string) {
	if program != nil {
		program.Send(lineMsg{id: w.id, text: cleanLine(s), kind: w.kind})
	}
}

func looksLikePrompt(s string) bool {
	if strings.ContainsAny(s, "\r%") {
		return false
	}
	t := strings.TrimRight(s, " ")
	if t == "" {
		return false
	}
	return strings.HasSuffix(s, " ") || strings.HasSuffix(t, "?") || strings.HasSuffix(t, ":") || strings.HasSuffix(t, "]")
}

// stdinFeed connects what the user types while a command runs to that
// command's standard input.
type stdinFeed struct {
	mu sync.Mutex
	w  io.WriteCloser
}

func (f *stdinFeed) attach(w io.WriteCloser) {
	f.mu.Lock()
	f.w = w
	f.mu.Unlock()
}

func (f *stdinFeed) send(text string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.w == nil || len(text) > 4096 {
		return false
	}
	_, err := io.WriteString(f.w, text)
	return err == nil
}

func (f *stdinFeed) eof() {
	f.mu.Lock()
	w := f.w
	f.w = nil
	f.mu.Unlock()
	if w != nil {
		_ = w.Close()
	}
}

func runStream(ctx context.Context, id int, line, cwd string, feed *stdinFeed) tea.Cmd {
	return func() tea.Msg {
		start := time.Now()
		cmd := exec.CommandContext(ctx, defaultShell(), loginFlag, line)
		cmd.Dir = cwd
		cmd.Env = commandEnv()
		// New session: no controlling terminal (so nothing can fight the UI
		// for /dev/tty) and a process group we can signal as a whole.
		cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
		cmd.Cancel = func() error {
			if cmd.Process == nil {
				return nil
			}
			pid := cmd.Process.Pid
			time.AfterFunc(2*time.Second, func() { _ = syscall.Kill(-pid, syscall.SIGKILL) })
			_ = syscall.Kill(-pid, syscall.SIGINT)
			return nil
		}
		cmd.WaitDelay = 2 * time.Second
		outW := &lineWriter{id: id, kind: "stdout"}
		errW := &lineWriter{id: id, kind: "stderr"}
		cmd.Stdout, cmd.Stderr = outW, errW

		if in, perr := cmd.StdinPipe(); perr == nil {
			feed.attach(in)
		}

		err := cmd.Start()
		if err == nil {
			activePID.Store(int64(cmd.Process.Pid))
			err = cmd.Wait()
			activePID.Store(0)
		}
		feed.eof()
		outW.flush()
		errW.flush()

		canceled := ctx.Err() != nil
		exit := 0
		if err != nil && !errors.Is(err, exec.ErrWaitDelay) {
			exit = 1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				exit = ee.ExitCode()
				if ws, ok := ee.Sys().(syscall.WaitStatus); ok && ws.Signaled() {
					exit = 128 + int(ws.Signal())
				}
			} else if !canceled {
				errW.emit(err.Error())
			}
		}
		if canceled {
			exit = 130
		}
		d := doneMsg{id: id, exit: exit, elapsed: time.Since(start), cwd: cwd, canceled: canceled}
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			d.lines = []outputLine{{tr("Stopped: command timeout reached"), "warning"}}
		}
		return d
	}
}

func isCD(s string) bool {
	f := strings.Fields(s)
	if len(f) == 0 || f[0] != "cd" {
		return false
	}
	// Only intercept a standalone cd builtin. Compound shell expressions are
	// executed by the normal shell instead of being misparsed here.
	return !strings.ContainsAny(s, ";|&><\n")
}

func changeDirectory(id int, line, cwd, prev string) tea.Cmd {
	return func() tea.Msg {
		start := time.Now()
		fail := func(msg string, exit int) tea.Msg {
			return doneMsg{id: id, exit: exit, elapsed: time.Since(start), cwd: cwd, lines: []outputLine{{msg, "error"}}}
		}
		args := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(line), "cd"))
		if args == "-" {
			if prev == "" {
				return fail("cd: OLDPWD not set", 1)
			}
			args = shellQuote(prev)
		}
		script := "cd"
		if args != "" {
			script += " -- " + args
		}
		script += " >/dev/null && pwd -P"
		cmd := exec.Command(defaultShell(), loginFlag, script)
		cmd.Dir = cwd
		cmd.Env = commandEnv()
		var stdout, stderr bytes.Buffer
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		if err := cmd.Run(); err != nil {
			msg := strings.TrimSpace(stderr.String())
			if msg == "" {
				msg = err.Error()
			}
			exit := 1
			var ee *exec.ExitError
			if errors.As(err, &ee) {
				exit = ee.ExitCode()
			}
			return fail(cleanLine(msg), exit)
		}
		newDir := strings.TrimSpace(stdout.String())
		if newDir == "" {
			return fail("cd: unable to resolve destination directory", 1)
		}
		newDir, _ = filepath.Abs(newDir)
		return doneMsg{id: id, elapsed: time.Since(start), cwd: newDir}
	}
}

func defaultShell() string {
	if s := os.Getenv("SHELL"); s != "" {
		if st, err := os.Stat(s); err == nil && !st.IsDir() {
			return s
		}
	}
	if p, err := exec.LookPath("bash"); err == nil {
		return p
	}
	return "sh"
}

func commandEnv() []string {
	drop := map[string]bool{"CLICOLOR_FORCE": true, "FORCE_COLOR": true, "NO_COLOR": true, "PAGER": true, "GIT_PAGER": true, "GIT_TERMINAL_PROMPT": true}
	env := os.Environ()
	out := make([]string, 0, len(env)+5)
	for _, item := range env {
		if drop[strings.SplitN(item, "=", 2)[0]] {
			continue
		}
		out = append(out, item)
	}
	if os.Getenv("TERM") == "" {
		out = append(out, "TERM=xterm-256color")
	}
	// Output is shown as plain text: no colour escapes, no pagers, and git
	// must fail fast instead of prompting on a terminal we do not own.
	return append(out, "NO_COLOR=1", "PAGER=cat", "GIT_PAGER=cat", "GIT_TERMINAL_PROMPT=0")
}

var (
	fullscreenCmds = map[string]bool{
		"nano": true, "vim": true, "vi": true, "nvim": true, "micro": true, "emacs": true,
		"top": true, "htop": true, "btop": true, "less": true, "more": true, "man": true,
		"ssh": true, "sftp": true, "ftp": true, "telnet": true, "tmux": true, "screen": true,
		"mc": true, "ranger": true, "nnn": true, "lf": true, "vifm": true, "watch": true,
		"ncdu": true, "w3m": true, "lynx": true, "fzf": true, "nmtui": true, "cmus": true,
	}
	replCmds = map[string]bool{
		"python": true, "python3": true, "node": true, "irb": true, "lua": true, "sqlite3": true,
		"bash": true, "zsh": true, "fish": true, "sh": true, "ruby": true, "php": true,
		"psql": true, "mysql": true, "redis-cli": true, "bc": true, "ghci": true,
	}
)

// isInteractive reports whether a line needs the real terminal: full-screen
// programs, REPLs and editors opened by git. Everything else, including
// prompts such as `pkg upgrade`, runs inside OpenMux with input forwarding.
func isInteractive(line string) bool {
	chain := strings.NewReplacer("&&", ";", "||", ";").Replace(line)
	for _, part := range strings.Split(chain, ";") {
		if i := strings.LastIndex(part, "|"); i >= 0 {
			part = part[i+1:]
		}
		if interactiveSegment(part) {
			return true
		}
	}
	return false
}

func interactiveSegment(seg string) bool {
	f := strings.Fields(seg)
	for len(f) > 0 && strings.Contains(f[0], "=") && !strings.HasPrefix(f[0], "-") {
		f = f[1:]
	}
	for len(f) > 0 && (f[0] == "sudo" || f[0] == "env" || f[0] == "command" || f[0] == "exec" || f[0] == "time" || f[0] == "nice") {
		f = f[1:]
	}
	if len(f) == 0 {
		return false
	}
	name, args := filepath.Base(f[0]), f[1:]
	if fullscreenCmds[name] {
		return true
	}
	if replCmds[name] {
		return len(args) == 0
	}
	switch name {
	case "git":
		if len(args) == 0 {
			return false
		}
		rest := args[1:]
		switch args[0] {
		case "commit":
			for _, a := range rest {
				short := strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--")
				if a == "--no-edit" || strings.HasPrefix(a, "--message") || strings.HasPrefix(a, "--file") ||
					(short && strings.ContainsAny(a, "mFC")) {
					return false
				}
			}
			return true
		case "rebase":
			for _, a := range rest {
				if a == "-i" || a == "--interactive" {
					return true
				}
			}
		case "add":
			for _, a := range rest {
				if a == "-p" || a == "-i" || a == "--patch" || a == "--interactive" {
					return true
				}
			}
		}
	}
	return false
}

func shellQuote(s string) string { return "'" + strings.ReplaceAll(s, "'", "'\\''") + "'" }

// ──────────────────────────── git & system info ─────────────────────────

func gitStatusCmd(cwd string) tea.Cmd {
	return func() tea.Msg {
		gp, err := exec.LookPath("git")
		if err != nil {
			return gitMsg{cwd: cwd}
		}
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, gp, "-C", cwd, "status", "--porcelain=v1", "-b")
		cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
		out, err := cmd.Output()
		if err != nil {
			return gitMsg{cwd: cwd}
		}
		lines := strings.Split(strings.TrimRight(string(out), "\n"), "\n")
		if len(lines) == 0 || !strings.HasPrefix(lines[0], "## ") {
			return gitMsg{cwd: cwd}
		}
		info := gitInfo{ok: true}
		head := strings.TrimPrefix(lines[0], "## ")
		extra := ""
		if i := strings.Index(head, " ["); i >= 0 {
			extra = strings.Trim(head[i+1:], "[]")
			head = head[:i]
		}
		if i := strings.Index(head, "..."); i >= 0 {
			head = head[:i]
		}
		head = strings.TrimPrefix(head, "No commits yet on ")
		head = strings.TrimPrefix(head, "Initial commit on ")
		if strings.HasPrefix(head, "HEAD (no branch)") {
			head = "detached"
		}
		info.branch = head
		for _, part := range strings.Split(extra, ",") {
			part = strings.TrimSpace(part)
			if strings.HasPrefix(part, "ahead ") {
				info.ahead, _ = strconv.Atoi(strings.TrimPrefix(part, "ahead "))
			} else if strings.HasPrefix(part, "behind ") {
				info.behind, _ = strconv.Atoi(strings.TrimPrefix(part, "behind "))
			}
		}
		info.dirty = len(lines) - 1
		return gitMsg{cwd: cwd, info: info}
	}
}

func copyCmd(id int, text string, n int) tea.Cmd {
	return func() tea.Msg {
		start := time.Now()
		res := func(exit int, lines ...outputLine) tea.Msg {
			return doneMsg{id: id, exit: exit, elapsed: time.Since(start), lines: lines}
		}
		p, err := exec.LookPath("termux-clipboard-set")
		if err != nil {
			return res(1,
				outputLine{tr("termux-clipboard-set not found"), "error"},
				outputLine{tr("Install: pkg install termux-api  (plus the Termux:API app)"), "muted"})
		}
		cmd := exec.Command(p)
		cmd.Stdin = strings.NewReader(text)
		if err := cmd.Run(); err != nil {
			return res(1, outputLine{tr("Could not copy:") + " " + err.Error(), "error"})
		}
		return res(0, outputLine{fmt.Sprintf(tr("Copied %d lines to the clipboard"), n), "success"})
	}
}

// ─────────────────────────────── history ────────────────────────────────

func loadHistory() []string {
	f, e := os.Open(historyPath())
	if e != nil {
		return nil
	}
	defer f.Close()
	var a []string
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if s := strings.TrimSpace(sc.Text()); s != "" {
			a = append(a, s)
		}
	}
	if len(a) > 200 {
		a = a[len(a)-200:]
	}
	return a
}

func appendHistory(a []string, s string) []string {
	if len(a) > 0 && a[len(a)-1] == s {
		return a
	}
	var f *os.File
	e := errors.New("history disabled")
	if saveHist {
		_ = os.MkdirAll(filepath.Dir(historyPath()), 0700)
		f, e = os.OpenFile(historyPath(), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	}
	if e == nil {
		_, _ = f.WriteString(strings.ReplaceAll(s, "\n", " ") + "\n")
		_ = f.Close()
	}
	a = append(a, s)
	if len(a) > 200 {
		a = a[len(a)-200:]
	}
	return a
}

func historyPath() string {
	h, e := os.UserHomeDir()
	if e != nil {
		return ".openmux_history"
	}
	return filepath.Join(h, ".config", "openmux", "history")
}

func displayPath(p string) string {
	h, _ := os.UserHomeDir()
	if h != "" && (p == h || strings.HasPrefix(p, h+string(os.PathSeparator))) {
		return "~" + strings.TrimPrefix(p, h)
	}
	return p
}

func shellName() string {
	s := filepath.Base(os.Getenv("SHELL"))
	if s == "." || s == "/" || s == "" {
		return "sh"
	}
	return s
}

// ────────────────────────────── text helpers ────────────────────────────

var ansiRE = regexp.MustCompile(`\x1b\[[0-9;?]*[ -/]*[@-~]|\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)|\x1b[@-Z\\-_]`)

// cleanLine makes raw program output safe to lay out: it drops escape
// sequences and control characters, keeps only the last rewrite of a
// carriage-return progress line and expands tabs.
func cleanLine(s string) string {
	if strings.Contains(s, "\r") {
		parts := strings.Split(s, "\r")
		s = ""
		for j := len(parts) - 1; j >= 0; j-- {
			if strings.TrimSpace(parts[j]) != "" {
				s = parts[j]
				break
			}
		}
	}
	s = ansiRE.ReplaceAllString(s, "")
	if strings.Contains(s, "\t") {
		var b strings.Builder
		col := 0
		for _, r := range s {
			if r == '\t' {
				n := 4 - col%4
				b.WriteString(strings.Repeat(" ", n))
				col += n
				continue
			}
			b.WriteRune(r)
			col++
		}
		s = b.String()
	}
	return strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
}

func hasAny(t string, subs ...string) bool {
	for _, s := range subs {
		if strings.Contains(t, s) {
			return true
		}
	}
	return false
}

func hasAnyPrefix(t string, subs ...string) bool {
	for _, s := range subs {
		if strings.HasPrefix(t, s) {
			return true
		}
	}
	return false
}

func allDigits(s string) bool {
	if s == "" {
		return false
	}
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return true
}

func classify(text, def string) string {
	t := strings.ToLower(strings.TrimSpace(text))
	if t == "" {
		return def
	}
	switch {
	case hasAnyPrefix(t, "error", "fatal", "e:", "bash:", "sh:", "zsh:", "traceback", "panic:") ||
		hasAny(t, "command not found", "permission denied", "no such file or directory"):
		return "error"
	case hasAnyPrefix(t, "hint:", "note:"):
		return "muted"
	case hasAnyPrefix(t, "warning", "warn:", "w:"):
		return "warning"
	case strings.HasPrefix(t, "✓") || strings.Contains(t, "successfully"):
		return "success"
	case hasAnyPrefix(t, "/data/", "/sdcard", "~/"):
		return "path"
	}
	if def == "stderr" && hasAny(t, "failed", "cannot", "can't", "unable to", "denied", "invalid", "unknown") {
		return "error"
	}
	return def
}

func runeW(r rune) int {
	if r < 0x300 {
		return 1
	}
	w := lipgloss.Width(string(r))
	if w < 1 {
		w = 1
	}
	return w
}

func wrapRunes(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	if s == "" {
		return []string{""}
	}
	var lines []string
	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := runeW(r)
		if used+rw > width && used > 0 {
			lines = append(lines, b.String())
			b.Reset()
			used = 0
		}
		b.WriteRune(r)
		used += rw
	}
	return append(lines, b.String())
}

func truncate(s string, w int) string {
	if w < 1 {
		return ""
	}
	if lipgloss.Width(s) <= w {
		return s
	}
	var b strings.Builder
	used := 0
	for _, r := range s {
		rw := runeW(r)
		if used+rw > w-1 {
			break
		}
		b.WriteRune(r)
		used += rw
	}
	return b.String() + "…"
}

func tailTruncate(s string, w int) string {
	if lipgloss.Width(s) <= w {
		return s
	}
	r := []rune(s)
	used, i := 0, len(r)
	for i > 0 {
		rw := runeW(r[i-1])
		if used+rw > w-1 {
			break
		}
		used += rw
		i--
	}
	return "…" + string(r[i:])
}

func spread(l, r string, w int) string {
	gap := w - lipgloss.Width(l) - lipgloss.Width(r)
	if r == "" || gap < 1 {
		return l
	}
	return l + strings.Repeat(" ", gap) + r
}

// spreadPick picks the first right-hand text that fits with room to breathe.
func spreadPick(l string, rights []string, w int) string {
	for _, r := range rights {
		if w-lipgloss.Width(l)-lipgloss.Width(r) >= 2 {
			return spread(l, r, w)
		}
	}
	return l
}

func fmtDur(d time.Duration) string {
	switch {
	case d < time.Second:
		return fmt.Sprintf("%dms", d.Milliseconds())
	case d < time.Minute:
		return fmt.Sprintf("%.1fs", d.Seconds())
	}
	return fmt.Sprintf("%dm%02ds", int(d.Minutes()), int(d.Seconds())%60)
}

func styleFor(kind string) lipgloss.Style {
	switch kind {
	case "error":
		return sErr
	case "warning":
		return sWarn
	case "success":
		return sOK
	case "path", "suggestion", "input":
		return sAccent
	case "muted", "stderr":
		return sMuted
	case "head":
		return sAccentB
	}
	return sSoft
}

// renderIconLine draws an ls entry whose text starts with an icon marker.
func renderIconLine(l outputLine, w int) []string {
	end := strings.Index(l.text, "\x02")
	if end < 3 {
		return nil
	}
	glyph, rest := l.text[2:end], l.text[end+1:]
	gw := max(1, lipgloss.Width(glyph))
	textW := max(4, w-gw-1)
	parts := wrapText(rest, textW)
	st := styleFor(l.kind)
	icon := iconStyle(l.text[1])
	rows := make([]string, len(parts))
	for i, p := range parts {
		lead := strings.Repeat(" ", gw+1)
		if i == 0 {
			lead = icon.Render(glyph) + " "
		}
		rows[i] = gutMid + lead + st.Render(p)
	}
	return rows
}

func renderLine(l outputLine, w int) []string {
	if w < 4 {
		w = 4
	}
	if strings.HasPrefix(l.text, "\x01") {
		if rows := renderIconLine(l, w); rows != nil {
			return rows
		}
	}
	if l.kind == "kv" {
		k, v, _ := strings.Cut(l.text, "\t")
		const kw = 13
		vw := max(8, w-kw)
		parts := wrapRunes(v, vw)
		rows := make([]string, 0, len(parts))
		for i, p := range parts {
			lead := strings.Repeat(" ", kw)
			if i == 0 {
				lead = sAccent.Render(truncate(k, kw-1)) + strings.Repeat(" ", max(1, kw-lipgloss.Width(truncate(k, kw-1))))
			}
			rows = append(rows, gutMid+lead+sSoft.Render(p))
		}
		return rows
	}
	st := styleFor(l.kind)
	parts := wrapText(l.text, w)
	rows := make([]string, len(parts))
	for i, p := range parts {
		rows[i] = gutMid + st.Render(p)
	}
	return rows
}

// ─────────────────────────────── input box ──────────────────────────────

func wrapInput(input []rune, cursor, width int, ghost []rune, prompt string) []string {
	if width < 8 {
		width = 8
	}
	contentWidth := max(4, width-2)
	var lines []string
	var current strings.Builder
	used := 0

	flush := func() {
		lines = append(lines, current.String())
		current.Reset()
		used = 0
	}
	put := func(r rune) {
		rw := runeW(r)
		if used+rw > contentWidth && used > 0 {
			flush()
		}
		current.WriteRune(r)
		used += rw
	}
	putCursor := func() {
		if used+1 > contentWidth && used > 0 {
			flush()
		}
		current.WriteString(cursorMark)
		used++
	}

	for i, r := range input {
		if i == cursor {
			putCursor()
		}
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		put(r)
	}
	if cursor >= len(input) {
		putCursor()
		for _, r := range ghost {
			put(r)
		}
	}
	if current.Len() > 0 || len(lines) == 0 {
		flush()
	}
	for i := range lines {
		if i == 0 {
			lines[i] = prompt + " " + lines[i]
		} else {
			lines[i] = "  " + lines[i]
		}
	}
	return lines
}

func styleInputRow(row string, past *bool, ghost bool) string {
	rs := []rune(row)
	prefix := ""
	if len(rs) >= 2 {
		prefix, rs = string(rs[:2]), rs[2:]
	}
	body := string(rs)
	var b strings.Builder
	b.WriteString(sAccentB.Render(prefix))
	if idx := strings.Index(body, cursorMark); idx >= 0 && !*past {
		b.WriteString(sText.Render(body[:idx]))
		b.WriteString(sAccentB.Render(cursorMark))
		after := body[idx+len(cursorMark):]
		if ghost {
			b.WriteString(sDim.Render(after))
			*past = true
		} else {
			b.WriteString(sText.Render(after))
		}
	} else if *past && ghost {
		b.WriteString(sDim.Render(body))
	} else {
		b.WriteString(sText.Render(body))
	}
	return b.String()
}

type boxChars struct{ tl, h, tr, v, bl, br string }

func boxFor(style string) boxChars {
	switch style {
	case "heavy":
		return boxChars{"┏", "━", "┓", "┃", "┗", "┛"}
	case "double":
		return boxChars{"╔", "═", "╗", "║", "╚", "╝"}
	}
	return boxChars{"╭", "─", "╮", "│", "╰", "╯"}
}

// renderInputBox draws a fixed-width frame. Every row has the same left and
// right edge, measured in terminal cells.
func renderInputBox(rows []string, width int, bc lipgloss.Color, ghost bool, bx boxChars) string {
	width = max(width, 8)
	inner := width - 2
	frame := fg(bc)
	out := []string{frame.Render(bx.tl + strings.Repeat(bx.h, inner) + bx.tr)}
	past := false
	for _, row := range rows {
		for lipgloss.Width(row) > inner {
			rs := []rune(row)
			row = string(rs[:len(rs)-1])
		}
		padding := inner - lipgloss.Width(row)
		out = append(out, frame.Render(bx.v)+styleInputRow(row, &past, ghost)+strings.Repeat(" ", max(0, padding))+frame.Render(bx.v))
	}
	out = append(out, frame.Render(bx.bl+strings.Repeat(bx.h, inner)+bx.br))
	return strings.Join(out, "\n")
}

// limitRows keeps at most maxRows input rows, centred on the cursor row.
func limitRows(lines []string, maxRows int) []string {
	if len(lines) <= maxRows {
		return lines
	}
	cursorLine := 0
	for i, line := range lines {
		if strings.Contains(line, cursorMark) {
			cursorLine = i
			break
		}
	}
	start := max(0, cursorLine-maxRows+1)
	end := start + maxRows
	if end > len(lines) {
		end = len(lines)
		start = end - maxRows
	}
	visible := append([]string(nil), lines[start:end]...)
	if start > 0 {
		visible[0] = "  … " + strings.TrimLeft(visible[0], " ")
	}
	if end < len(lines) {
		visible[len(visible)-1] += " …"
	}
	return visible
}

// ─────────────────────────────── view ───────────────────────────────────

func (m *model) gitChip() string {
	g := m.git
	if !g.ok {
		return ""
	}
	s := sMuted.Render(tr("on ")) + sAccent.Render(g.branch)
	if g.dirty > 0 {
		s += " " + sWarn.Render("±"+strconv.Itoa(g.dirty))
	}
	if g.ahead > 0 {
		s += " " + sOK.Render("↑"+strconv.Itoa(g.ahead))
	}
	if g.behind > 0 {
		s += " " + sErr.Render("↓"+strconv.Itoa(g.behind))
	}
	return s
}

func (m *model) welcome() []string {
	rows := []string{
		sTextB.Render(tr("Welcome back")),
		sMuted.Render(tr("A calm command workspace for Termux.")),
		"",
		sDim.Render(tr("TRY")),
	}
	tips := [][2]string{{"ls -la", tr("list files")}, {"settings", tr("Ctrl+O · theme, banner")}, {"github", tr("upload to GitHub (Ctrl+Alt+G)")}, {"templates", tr("saved commands (Ctrl+Alt+Y)")}, {"help", tr("keys and built-ins")}}
	for _, t := range tips {
		rows = append(rows, "  "+sAccent.Render(fmt.Sprintf("%-10s", t[0]))+sMuted.Render(t[1]))
	}
	if len(m.history) > 0 {
		rows = append(rows, "", sDim.Render(tr("RECENT")))
		for i := len(m.history) - 1; i >= max(0, len(m.history)-3); i-- {
			rows = append(rows, "  "+sMuted.Render(fmt.Sprintf("!%-3d", i+1))+sSoft.Render(truncate(m.history[i], max(4, m.width-12))))
		}
	}
	return rows
}

func (m *model) entryHead(e *entry, cw int) []string {
	var mark string
	switch {
	case e.running:
		mark = sAccentB.Render(spinnerFrames[m.spinner%len(spinnerFrames)])
	case e.canceled:
		mark = sWarnB.Render("■")
	case e.exit != 0:
		mark = sErrB.Render("✗")
	default:
		mark = sOKB.Render("✓")
	}
	meta := ""
	if e.running {
		meta = fmtDur(time.Since(e.start))
	} else if m.cfg.ShowTimes {
		meta = e.clock
		if e.dur > 0 {
			meta = e.clock + "  " + fmtDur(e.dur)
		}
	}
	cmdRows := wrapRunes(e.command, cw-2)
	rows := make([]string, 0, len(cmdRows)+1)
	for i, r := range cmdRows {
		prefix := "  "
		if i == 0 {
			prefix = mark + " "
		}
		rows = append(rows, prefix+sTextB.Render(r))
	}
	if meta == "" {
		return rows
	}
	meta = sDim.Render(meta)
	last := len(rows) - 1
	if lipgloss.Width(rows[last])+2+lipgloss.Width(meta) <= cw {
		rows[last] = spread(rows[last], meta, cw)
	} else {
		rows = append(rows, "  "+meta)
	}
	return rows
}

func (m *model) entryFoot(e *entry) []string {
	switch {
	case e.running:
		return nil
	case e.canceled:
		return []string{gutEnd + sWarn.Render(tr("stopped"))}
	case e.exit != 0 && m.cfg.ShowExit:
		return []string{gutEnd + sMuted.Render(fmt.Sprintf(tr("exit %d"), e.exit))}
	}
	return nil
}

func (m *model) View() string {
	if m.width < 1 || m.height < 1 {
		return "Starting OpenMux…"
	}
	switch m.screen {
	case screenSettings:
		return m.settingsView()
	case screenBanner:
		return m.bannerEditorView()
	case screenKeys:
		return m.keysView()
	case screenTemplates:
		return m.templatesView()
	case screenGitHub:
		return m.githubView()
	}
	w := m.width
	left := 2
	if w < 32 {
		left = 1
	}
	cw := max(12, w-left*2)
	pad := strings.Repeat(" ", left)
	now := time.Now()
	headerMode := m.cfg.Header
	if m.height < 18 && headerMode == "full" {
		headerMode = "compact"
	}

	// header
	chip := m.gitChip()
	pathAvail := cw - 2
	if chip != "" {
		pathAvail -= lipgloss.Width(chip) + 1
	}
	pathAvail = max(4, pathAvail)
	pathRow := spread(sAccent.Render("⌂")+" "+sTextB.Render(tailTruncate(displayPath(m.cwd), pathAvail)), chip, cw)
	var head []string
	switch headerMode {
	case "none":
	case "compact":
		head = []string{pad + pathRow}
	default:
		brand := sAccentB.Render("◈") + " " + sTextB.Render("openmux") + sDim.Render(" v"+version)
		clock := ""
		if m.cfg.ShowClock {
			clock = sMuted.Render(now.Format("15:04"))
		}
		head = []string{""}
		if br := m.bannerView(cw); len(br) > 0 && m.height >= 20+len(br) {
			for _, r := range br {
				head = append(head, pad+r)
			}
		}
		badge := m.ghBadge()
		right := badge
		if clock != "" {
			right = clock + "  " + badge
		}
		head = append(head,
			pad+spread(brand, right, cw),
			pad+pathRow,
			pad+sLine.Render(strings.Repeat("─", cw)),
		)
	}

	// input
	sug, kind := m.suggest()
	var ghost []rune
	if sug != "" && kind != "correction" && strings.HasPrefix(sug, string(m.input)) {
		ghost = []rune(sug)[len(m.input):]
	}
	if len(m.input) == 0 {
		if m.runID != 0 {
			ghost = []rune(tr("type a reply for the command…"))
		} else {
			ph := m.cfg.Placeholder
			if ph == "type a command…" {
				ph = tr(ph)
			}
			ghost = []rune(ph)
		}
	}
	inputLines := wrapInput(m.input, m.cursor, cw-2, ghost, m.cfg.Prompt)
	inputLines = limitRows(inputLines, max(1, m.cfg.InputRows))
	bc := cBorder
	switch {
	case m.runID != 0:
		bc = cWarn
	case len(m.input) > 0:
		bc = cAccent
	}
	box := renderInputBox(inputLines, cw, bc, len(ghost) > 0, boxFor(m.cfg.BorderStyle))

	// notice row (always one line, so the layout never jumps)
	notice := ""
	switch {
	case m.notice != "" && now.Before(m.noticeUntil):
		notice = pad + sWarn.Render(truncate(m.notice, cw))
	case m.tabHint != "":
		notice = pad + sMuted.Render(truncate(m.tabHint, cw))
	case kind == "correction" && sug != "":
		notice = pad + sAccent.Render(truncate(fmt.Sprintf(tr("did you mean %s?  Tab to accept"), sug), cw))
	case sug != "":
		notice = pad + sDim.Render(tr("Tab or → to accept"))
	case m.cfg.ShowHints && len(m.input) == 0 && m.runID != 0 && m.feed != nil:
		notice = pad + sDim.Render(truncate(tr("Answer prompts here · Ctrl+C stops the command"), cw))
	case m.cfg.ShowHints && len(m.input) == 0 && m.runID == 0 && m.scroll == 0:
		arrow := tr("↑↓ history")
		if m.cfg.Arrows == "scroll" {
			arrow = tr("↑↓ scroll")
		}
		notice = pad + sDim.Render(truncate(arrow+tr(" · Ctrl+T switch · Ctrl+O settings"), cw))
	}

	// status row
	var stLeft string
	switch {
	case m.runID != 0:
		stLeft = sAccentB.Render(spinnerFrames[m.spinner%len(spinnerFrames)]+" "+tr("RUNNING")) + sDim.Render("  "+fmtDur(now.Sub(m.runStart)))
	case m.exitCode != 0:
		stLeft = sErrB.Render("● "+tr("ERROR")) + sDim.Render("  "+fmt.Sprintf(tr("exit %d · %s"), m.exitCode, fmtDur(m.lastDur)))
	case m.runCount > 0:
		stLeft = sOKB.Render("● "+tr("READY")) + sDim.Render("  "+fmt.Sprintf(tr("exit 0 · %s · #%d"), fmtDur(m.lastDur), m.runCount))
	default:
		stLeft = sOKB.Render("● " + tr("READY"))
	}
	var hints []string
	switch {
	case m.runID != 0:
		hints = []string{"Enter send · Ctrl+C stop", "Ctrl+C stop"}
	case m.scroll > 0:
		hints = []string{"↓ scrolled · type to return", "↓ scrolled"}
	case len(m.input) > 0:
		hints = []string{"Enter run · Tab complete", "Tab complete"}
	default:
		hints = []string{"Ctrl+O settings · help", "Ctrl+O settings", "help"}
	}
	for i := range hints {
		hints[i] = tr(hints[i])
	}
	if !m.cfg.ShowHints {
		hints = nil
	}

	dock := []string{notice}
	for _, l := range strings.Split(box, "\n") {
		dock = append(dock, pad+l)
	}
	if m.cfg.ShowStatus {
		dock = append(dock, pad+spreadPick(stLeft, hints, cw))
	}

	// feed
	avail := max(1, m.height-len(head)-len(dock))
	var segs [][]string
	total := 0
	add := func(s []string) {
		if len(s) > 0 {
			segs = append(segs, s)
			total += len(s)
		}
	}
	if len(m.entries) == 0 {
		add(m.welcome())
	} else {
		for i, e := range m.entries {
			if i > 0 {
				add(blankSeg)
			}
			add(m.entryHead(e, cw))
			add(e.body(cw))
			add(m.entryFoot(e))
		}
	}
	maxScroll := max(0, total-avail)
	if m.scroll > maxScroll {
		m.scroll = maxScroll
	}
	end := total - m.scroll
	start := max(0, end-avail)
	visible := make([]string, 0, avail)
	idx := 0
	for _, s := range segs {
		segEnd := idx + len(s)
		if segEnd > start && idx < end {
			from, to := 0, len(s)
			if start > idx {
				from = start - idx
			}
			if end < segEnd {
				to = end - idx
			}
			for _, r := range s[from:to] {
				visible = append(visible, pad+r)
			}
		}
		idx = segEnd
		if idx >= end {
			break
		}
	}
	for len(visible) < avail {
		visible = append(visible, "")
	}

	rows := make([]string, 0, m.height)
	rows = append(rows, head...)
	rows = append(rows, visible...)
	rows = append(rows, dock...)
	for i := range rows {
		rows[i] = paintRow(rows[i], w)
	}
	return strings.Join(rows, "\n")
}

// ─────────────────────────────── config ─────────────────────────────────

const (
	screenMain = iota
	screenSettings
	screenBanner
	screenKeys
	screenTemplates
	screenGitHub
)

const (
	keyModeTest = iota
	keyModeCapture
	keyModeConfirm
)

const maxBannerLines = 16

type Config struct {
	Theme      string `json:"theme"`
	Background string `json:"background"`
	Accent     string `json:"accent"`
	Text       string `json:"text"`
	Success    string `json:"success"`
	Warning    string `json:"warning"`
	Error      string `json:"error"`

	Gutter    bool `json:"gutter"`
	ShowTimes bool `json:"show_times"`
	ShowExit  bool `json:"show_exit"`
	WrapMode  string `json:"wrap_mode"`

	Header     string `json:"header"`
	ShowClock  bool   `json:"show_clock"`
	ShowStatus bool   `json:"show_status"`
	ShowHints  bool   `json:"show_hints"`

	BannerOn    bool   `json:"banner_on"`
	Banner      string `json:"banner"`
	BannerAlign string `json:"banner_align"`
	BannerColor string `json:"banner_color"`

	Prompt      string `json:"prompt"`
	Placeholder string `json:"placeholder"`
	BorderStyle string `json:"border_style"`
	Border      string `json:"border"`
	InputRows   int    `json:"input_rows"`
	Suggest     string `json:"suggest"`
	Arrows      string `json:"arrows"`

	OutputMode string `json:"output_mode"`
	MaxEntries int    `json:"max_entries"`
	MaxLines   int    `json:"max_lines"`

	SaveHistory bool   `json:"save_history"`
	LoginShell  bool   `json:"login_shell"`
	Timeout     int    `json:"timeout"`
	NotifyAfter int    `json:"notify_after"`
	StartDir    string `json:"start_dir"`
	SettingsKey string `json:"settings_key"`
	Language    string `json:"language"`
	FileIcons   string `json:"file_icons"`
	TemplatesKey string `json:"templates_key"`
	GithubKey    string `json:"github_key"`
}

type theme struct{ name, bg, accent, text, ok, warn, bad string }

var themes = []theme{
	{"midnight", "", "#8FA8FF", "#E8EAF0", "#7BE0AD", "#F3CA7B", "#FF8C9B"},
	{"graphite", "#0F1115", "#C9D1E0", "#ECEEF2", "#9FD8B8", "#E6CB94", "#E8A0A8"},
	{"forest", "#0A110E", "#7BE0AD", "#E3EEE8", "#A6E3A1", "#E8D28A", "#F29A9A"},
	{"rose", "#120B0F", "#F29BB7", "#F0E6EA", "#8FDCB4", "#F2C98A", "#FF8C9B"},
	{"daylight", "#F6F7FA", "#3B5BDB", "#1C2130", "#2B8A57", "#B7791F", "#C92A4A"},
}

var bannerPresets = []struct{ name, text string }{
	{"none", ""},
	{"block", "╔═╗╔═╗╔═╗╔╗╔╔╦╗╦ ╦═╗ ╦\n║ ║╠═╝║╣ ║║║║║║║ ║╔╩╦╝\n╚═╝╩  ╚═╝╝╚╝╩ ╩╚═╝╩ ╚═"},
	{"box", "┌" + strings.Repeat("─", 17) + "┐\n│  O P E N M U X  │\n└" + strings.Repeat("─", 17) + "┘"},
	{"slim", "─── O P E N M U X ───"},
	{"mini", "◈ openmux"},
}

func defaultConfig() Config {
	c := Config{
		Gutter: true, ShowTimes: true, ShowExit: true, WrapMode: "chars",
		Header: "full", ShowClock: true, ShowStatus: true, ShowHints: true,
		BannerOn: true, BannerAlign: "left",
		Prompt: "❯", Placeholder: "type a command…", BorderStyle: "heavy", InputRows: 5, Suggest: "all", Arrows: "history",
		OutputMode: "stack", MaxEntries: 30, MaxLines: 2000,
		SaveHistory: true, LoginShell: true, Language: "en", FileIcons: "symbols",
	}
	c.useTheme(themes[0])
	return c
}

func (c *Config) useTheme(t theme) {
	c.Theme = t.name
	c.Background, c.Accent, c.Text = t.bg, t.accent, t.text
	c.Success, c.Warning, c.Error = t.ok, t.warn, t.bad
	c.Border = ""
}

func oneOf(v, def string, opts ...string) string {
	for _, o := range opts {
		if v == o {
			return v
		}
	}
	return def
}

func clampInt(v, lo, hi int) int { return min(max(v, lo), hi) }

func sanitizeConfig(c Config) Config {
	d := defaultConfig()
	fix := func(v, def string, allowEmpty bool) string {
		if v == "" && allowEmpty {
			return ""
		}
		if n, ok := normHex(v); ok {
			return n
		}
		return def
	}
	c.Background = fix(c.Background, d.Background, true)
	c.Border = fix(c.Border, "", true)
	c.BannerColor = fix(c.BannerColor, "", true)
	c.Accent = fix(c.Accent, d.Accent, false)
	c.Text = fix(c.Text, d.Text, false)
	c.Success = fix(c.Success, d.Success, false)
	c.Warning = fix(c.Warning, d.Warning, false)
	c.Error = fix(c.Error, d.Error, false)
	c.Header = oneOf(c.Header, d.Header, "full", "compact", "none")
	c.BannerAlign = oneOf(c.BannerAlign, d.BannerAlign, "left", "center")
	c.BorderStyle = oneOf(c.BorderStyle, d.BorderStyle, "rounded", "heavy", "double")
	c.OutputMode = oneOf(c.OutputMode, d.OutputMode, "stack", "replace")
	c.Arrows = oneOf(c.Arrows, d.Arrows, "history", "scroll")
	c.Suggest = oneOf(c.Suggest, d.Suggest, "all", "history", "off")
	c.WrapMode = oneOf(c.WrapMode, d.WrapMode, "chars", "words", "off")
	c.Language = oneOf(c.Language, d.Language, "en", "id", "zh")
	if c.FileIcons == "emoji" || c.FileIcons == "simple" {
		c.FileIcons = "symbols" // older versions used emoji
	}
	c.FileIcons = oneOf(c.FileIcons, d.FileIcons, "symbols", "nerd", "off")
	c.InputRows = clampInt(c.InputRows, 1, 10)
	c.MaxEntries = clampInt(c.MaxEntries, 1, 200)
	c.MaxLines = clampInt(c.MaxLines, 100, 20000)
	c.Timeout = clampInt(c.Timeout, 0, 86400)
	c.NotifyAfter = clampInt(c.NotifyAfter, 0, 86400)
	if p := []rune(strings.TrimSpace(c.Prompt)); len(p) == 0 || runeW(p[0]) != 1 {
		c.Prompt = d.Prompt
	} else {
		c.Prompt = string(p[0])
	}
	if ph := []rune(c.Placeholder); len(ph) > 60 {
		c.Placeholder = string(ph[:60])
	}
	if c.Theme == "" {
		c.Theme = "custom"
	}
	return c
}

func configPath() string {
	h, e := os.UserHomeDir()
	if e != nil {
		return ".openmux_config.json"
	}
	return filepath.Join(h, ".config", "openmux", "config.json")
}

func loadConfig() Config {
	c := defaultConfig()
	data, err := os.ReadFile(configPath())
	if err != nil {
		return c
	}
	_ = json.Unmarshal(data, &c)
	return sanitizeConfig(c)
}

func saveConfig(c Config) {
	_ = os.MkdirAll(filepath.Dir(configPath()), 0700)
	if data, err := json.MarshalIndent(c, "", "  "); err == nil {
		_ = os.WriteFile(configPath(), data, 0600)
	}
}

func notifyCmd(title, text string) tea.Cmd {
	return func() tea.Msg {
		if p, err := exec.LookPath("termux-notification"); err == nil {
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_ = exec.CommandContext(ctx, p, "--title", title, "--content", text).Run()
		}
		return nil
	}
}

// ─────────────────────────────── banner ─────────────────────────────────

// loadBanner turns the banner setting into plain rows. The setting is either
// multi-line art, a single line using \n as a line break (older configs), or
// @/path/to/file.txt.
func loadBanner(raw string) []string {
	raw = strings.Trim(raw, "\r\n")
	if strings.TrimSpace(raw) == "" {
		return nil
	}
	var text string
	if strings.HasPrefix(raw, "@") && !strings.Contains(raw, "\n") {
		p := strings.TrimSpace(raw[1:])
		if strings.HasPrefix(p, "~") {
			home, _ := os.UserHomeDir()
			p = home + p[1:]
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return []string{"banner: cannot read " + strings.TrimSpace(raw[1:])}
		}
		if len(data) > 8192 {
			data = data[:8192]
		}
		text = string(data)
	} else {
		text = raw
		if !strings.Contains(text, "\n") {
			text = strings.ReplaceAll(text, `\n`, "\n")
		}
	}
	var out []string
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		out = append(out, strings.TrimRight(cleanLine(l), " "))
	}
	for len(out) > 0 && out[len(out)-1] == "" {
		out = out[:len(out)-1]
	}
	for len(out) > 0 && out[0] == "" {
		out = out[1:]
	}
	if len(out) > maxBannerLines {
		out = out[:maxBannerLines]
	}
	return out
}

func (m *model) banner() []string {
	if !m.bannerOK || m.bannerRaw != m.cfg.Banner {
		m.bannerRows = loadBanner(m.cfg.Banner)
		m.bannerRaw = m.cfg.Banner
		m.bannerOK = true
	}
	return m.bannerRows
}

func (m *model) bannerStyle() lipgloss.Style {
	if m.cfg.BannerColor != "" {
		return fg(lipgloss.Color(m.cfg.BannerColor))
	}
	return sAccent
}

// styleBanner colours, clips and aligns banner rows to width cw.
func (m *model) styleBanner(rows []string, cw int) []string {
	st := m.bannerStyle()
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		r = truncate(r, cw)
		lead := ""
		if m.cfg.BannerAlign == "center" {
			lead = strings.Repeat(" ", max(0, (cw-lipgloss.Width(r))/2))
		}
		out = append(out, lead+st.Render(r))
	}
	return out
}

func (m *model) bannerView(cw int) []string {
	if !m.cfg.BannerOn {
		return nil
	}
	return m.styleBanner(m.banner(), cw)
}

func presetName(banner string) string {
	for _, p := range bannerPresets {
		if p.text == banner {
			return p.name
		}
	}
	return "custom"
}

func cycleIndex(cur string, opts []string, dir int) int {
	idx := -1
	for i, o := range opts {
		if o == cur {
			idx = i
		}
	}
	if idx < 0 {
		if dir > 0 {
			return 0
		}
		return len(opts) - 1
	}
	return (idx + dir + len(opts)) % len(opts)
}

// ───────────────────────────── settings model ───────────────────────────

const (
	kEnum = iota
	kBool
	kNum
	kColor
	kText
	kBanner
	kAction
	kInfo
)

type setItem struct {
	key, label, help string
	kind             int
	opts             []string
	unit             string
	get              func(*Config) string
	set              func(*Config, string) string // returns an error message or ""
}

type setGroup struct {
	name, desc string
	items      []setItem
}

func enumItem(key, label, help string, opts []string, f func(*Config) *string) setItem {
	return setItem{key: key, label: label, help: help, kind: kEnum, opts: opts,
		get: func(c *Config) string { return *f(c) },
		set: func(c *Config, v string) string { *f(c) = v; return "" }}
}

func boolItem(key, label, help string, f func(*Config) *bool) setItem {
	return setItem{key: key, label: label, help: help, kind: kBool, opts: []string{"on", "off"},
		get: func(c *Config) string {
			if *f(c) {
				return "on"
			}
			return "off"
		},
		set: func(c *Config, v string) string { *f(c) = v == "on"; return "" }}
}

func numItem(key, label, help, unit string, opts []int, f func(*Config) *int) setItem {
	strs := make([]string, len(opts))
	for i, o := range opts {
		strs[i] = strconv.Itoa(o)
	}
	return setItem{key: key, label: label, help: help, kind: kNum, opts: strs, unit: unit,
		get: func(c *Config) string { return strconv.Itoa(*f(c)) },
		set: func(c *Config, v string) string {
			n, err := strconv.Atoi(v)
			if err != nil {
				return "Invalid number"
			}
			*f(c) = n
			return ""
		}}
}

func colorItem(key, label, help, empty string, f func(*Config) *string, marksCustom bool) setItem {
	return setItem{key: key, label: label, help: help, kind: kColor, unit: empty,
		get: func(c *Config) string { return *f(c) },
		set: func(c *Config, v string) string {
			t := strings.TrimSpace(v)
			low := strings.ToLower(t)
			if empty != "" && (low == "" || low == empty || low == "default" || low == "auto" || low == "none") {
				*f(c) = ""
			} else {
				n, ok := normHex(t)
				if !ok {
					return "Invalid colour. Use hex like #8fa8ff"
				}
				*f(c) = n
			}
			if marksCustom {
				c.Theme = "custom"
			}
			return ""
		}}
}

func textItem(key, label, help string, maxRunes int, f func(*Config) *string, fix func(string) string) setItem {
	return setItem{key: key, label: label, help: help, kind: kText,
		get: func(c *Config) string { return *f(c) },
		set: func(c *Config, v string) string {
			s := strings.TrimSpace(v)
			if fix != nil {
				s = fix(s)
			}
			if r := []rune(s); len(r) > maxRunes {
				s = string(r[:maxRunes])
			}
			*f(c) = s
			return ""
		}}
}

func themeItem() setItem {
	names := make([]string, len(themes))
	for i, t := range themes {
		names[i] = t.name
	}
	return setItem{key: "theme", label: "Theme", kind: kEnum, opts: names,
		help: "Ready-made palettes. Choosing one replaces your colours below.",
		get:  func(c *Config) string { return c.Theme },
		set: func(c *Config, v string) string {
			for _, t := range themes {
				if t.name == v {
					c.useTheme(t)
				}
			}
			return ""
		}}
}

func presetItem() setItem {
	names := make([]string, len(bannerPresets))
	for i, p := range bannerPresets {
		names[i] = p.name
	}
	return setItem{key: "banner_preset", label: "Banner preset", kind: kEnum, opts: names,
		help: "Ready-made banner art. Use the banner editor for your own.",
		get:  func(c *Config) string { return presetName(c.Banner) },
		set: func(c *Config, v string) string {
			for _, p := range bannerPresets {
				if p.name == v {
					c.Banner = p.text
					if p.text != "" {
						c.BannerOn = true
					}
				}
			}
			return ""
		}}
}

var settingGroups = buildSettings()

func buildSettings() []setGroup {
	return []setGroup{
		{"Appearance", "theme and colours", []setItem{
			enumItem("language", "Language", "Interface language. Earlier results keep their language.", []string{"en", "id", "zh"}, func(c *Config) *string { return &c.Language }),
			themeItem(),
			colorItem("background", "Background", "Hex colour such as #0b0e14. Type default to use your terminal's own background.", "default", func(c *Config) *string { return &c.Background }, true),
			colorItem("accent", "Accent", "Hex colour for the prompt, cursor and highlights.", "", func(c *Config) *string { return &c.Accent }, true),
			colorItem("text", "Text", "Hex colour for main text. Softer greys and lines are derived from it.", "", func(c *Config) *string { return &c.Text }, true),
			colorItem("success", "Success", "Hex colour for the check mark and the ready state.", "", func(c *Config) *string { return &c.Success }, true),
			colorItem("warning", "Warning", "Hex colour for warnings and the busy state.", "", func(c *Config) *string { return &c.Warning }, true),
			colorItem("error", "Error", "Hex colour for errors and failed commands.", "", func(c *Config) *string { return &c.Error }, true),
		}},
		{"Banner", "ascii art in the header", []setItem{
			boolItem("banner_on", "Show banner", "Show or hide the banner without deleting it.", func(c *Config) *bool { return &c.BannerOn }),
			{key: "banner", label: "Edit banner art", kind: kBanner, help: "Opens a full-screen editor with a live preview. Paste art, press Enter for new lines. Start with @/path/file.txt to load a file."},
			presetItem(),
			enumItem("banner_align", "Alignment", "Left or centred in the header.", []string{"left", "center"}, func(c *Config) *string { return &c.BannerAlign }),
			colorItem("banner_color", "Banner colour", "Hex colour, or accent to follow the accent colour.", "accent", func(c *Config) *string { return &c.BannerColor }, false),
		}},
		{"Layout", "header, status bar, cards", []setItem{
			enumItem("file_icons", "File icons", "Show icons next to files and folders in ls output. symbols work in any font. nerd needs a Nerd Font installed in Termux.", []string{"symbols", "nerd", "off"}, func(c *Config) *string { return &c.FileIcons }),
			enumItem("header", "Header", "full shows name, clock, path and banner. compact shows the path only. none hides it.", []string{"full", "compact", "none"}, func(c *Config) *string { return &c.Header }),
			boolItem("show_clock", "Clock", "Show the time in the header.", func(c *Config) *bool { return &c.ShowClock }),
			boolItem("show_status", "Status bar", "The READY / RUNNING line under the input.", func(c *Config) *bool { return &c.ShowStatus }),
			boolItem("show_hints", "Key hints", "Short shortcut reminders near the input.", func(c *Config) *bool { return &c.ShowHints }),
			boolItem("gutter", "Output side bar", "Draw a thin bar beside command output.", func(c *Config) *bool { return &c.Gutter }),
			boolItem("show_times", "Time and duration", "Show when a command ran and how long it took.", func(c *Config) *bool { return &c.ShowTimes }),
			boolItem("show_exit", "Exit code line", "Show the exit code under failed commands.", func(c *Config) *bool { return &c.ShowExit }),
		}},
		{"Input & Keys", "prompt, history, shortcuts", []setItem{
			enumItem("arrows", "Up / Down keys", "history recalls commands, scroll scrolls the output. Switch any time with Ctrl+T. PgUp/PgDn always scroll.", []string{"history", "scroll"}, func(c *Config) *string { return &c.Arrows }),
			textItem("prompt", "Prompt symbol", "One character shown before your input.", 1, func(c *Config) *string { return &c.Prompt }, func(s string) string {
				r := []rune(s)
				if len(r) == 0 || runeW(r[0]) != 1 {
					return "❯"
				}
				return string(r[:1])
			}),
			textItem("placeholder", "Placeholder", "Grey hint shown in an empty input.", 60, func(c *Config) *string { return &c.Placeholder }, nil),
			enumItem("suggest", "Suggestions", "all uses history and installed commands. history uses history only.", []string{"all", "history", "off"}, func(c *Config) *string { return &c.Suggest }),
			enumItem("border_style", "Border style", "Shape of the input frame.", []string{"rounded", "heavy", "double"}, func(c *Config) *string { return &c.BorderStyle }),
			colorItem("border", "Border colour", "Hex colour, or auto to derive it from text and background.", "auto", func(c *Config) *string { return &c.Border }, false),
			{key: "bind_settings", label: "Settings shortcut", kind: kAction, help: "Choose your own key combination for opening settings. Built in: Ctrl+O, Ctrl+G, F2, Alt+O, Alt+0. Run the keys command to test what your keyboard sends.",
				get: func(c *Config) string {
					if c.SettingsKey == "" {
						return "none"
					}
					return c.SettingsKey
				}},
			{key: "bind_templates", label: "Template shortcut", kind: kAction, help: "Choose your own key combination for opening the template menu. Built in: Ctrl+Alt+Y, Ctrl+Y, Alt+Y. Run the keys command to test what your keyboard sends.",
				get: func(c *Config) string {
					if c.TemplatesKey == "" {
						return "none"
					}
					return c.TemplatesKey
				}},
			{key: "bind_github", label: "GitHub shortcut", kind: kAction, help: "Choose your own key combination for opening GitHub. Built in: Ctrl+Alt+G, Alt+G. Run the keys command to test what your keyboard sends.",
				get: func(c *Config) string {
					if c.GithubKey == "" {
						return "none"
					}
					return c.GithubKey
				}},
			numItem("input_rows", "Max input rows", "How tall the input may grow for long commands.", "rows", []int{2, 3, 5, 8}, func(c *Config) *int { return &c.InputRows }),
		}},
		{"Output & Shell", "limits, timeout, notifications", []setItem{
			enumItem("wrap_mode", "Wrap long lines", "words breaks lines at spaces, chars breaks at the screen edge, off cuts long lines with an ellipsis.", []string{"chars", "words", "off"}, func(c *Config) *string { return &c.WrapMode }),
			enumItem("output_mode", "Command output", "stack keeps earlier results. replace clears the screen before every command and shows only the new one.", []string{"stack", "replace"}, func(c *Config) *string { return &c.OutputMode }),
			numItem("max_entries", "Results kept", "How many command results stay on screen (stack mode).", "", []int{1, 5, 10, 30, 60}, func(c *Config) *int { return &c.MaxEntries }),
			numItem("max_lines", "Lines per result", "Older lines are dropped beyond this.", "lines", []int{200, 500, 2000, 5000}, func(c *Config) *int { return &c.MaxLines }),
			boolItem("login_shell", "Login shell", "on loads your shell profile for every command. off is faster.", func(c *Config) *bool { return &c.LoginShell }),
			numItem("timeout", "Command timeout", "Stop commands that run longer than this. off means no limit.", "s", []int{0, 30, 60, 120, 300}, func(c *Config) *int { return &c.Timeout }),
			numItem("notify_after", "Notify when done", "Send a Termux notification for commands slower than this. Needs termux-api.", "s", []int{0, 10, 30, 60}, func(c *Config) *int { return &c.NotifyAfter }),
			boolItem("save_history", "Save history", "Remember commands between sessions.", func(c *Config) *bool { return &c.SaveHistory }),
			textItem("start_dir", "Start directory", "Folder to open on launch. Empty uses the current directory.", 120, func(c *Config) *string { return &c.StartDir }, nil),
		}},
		{"About & Reset", "version, files, defaults", []setItem{
			{key: "version", label: "Version", kind: kInfo, help: "OpenMux version.", get: func(*Config) string { return version }},
			{key: "config_file", label: "Config file", kind: kInfo, help: "Settings are stored here. You can edit it by hand.", get: func(*Config) string { return configPath() }},
			{key: "history_file", label: "History file", kind: kInfo, help: "Command history is stored here.", get: func(*Config) string { return historyPath() }},
			{key: "reset", label: "Reset all settings", kind: kAction, help: "Press Enter twice to restore every setting to its default."},
		}},
	}
}

func (m *model) applyConfig() {
	applyTheme(m.cfg)
	saveConfig(m.cfg)
	m.sugOK = false
	m.bannerOK = false
	if limit := max(1, m.cfg.MaxEntries); len(m.entries) > limit {
		m.entries = m.entries[len(m.entries)-limit:]
	}
}

func (m *model) openSettings() {
	m.screen = screenSettings
	m.bannerOK = false
	m.setEditing = false
	m.setNote = ""
	m.resetArm = false
}

func (m *model) cycleItem(dir int) {
	it := settingGroups[m.setGroup].items[m.setSel]
	if it.kind != kEnum && it.kind != kBool && it.kind != kNum {
		return
	}
	idx := cycleIndex(it.get(&m.cfg), it.opts, dir)
	if errMsg := it.set(&m.cfg, it.opts[idx]); errMsg != "" {
		m.setNote = errMsg
		return
	}
	m.applyConfig()
	m.setNote = "Saved"
}

func (m *model) activateItem(armed bool) {
	it := settingGroups[m.setGroup].items[m.setSel]
	switch it.kind {
	case kEnum, kBool, kNum:
		m.cycleItem(1)
	case kColor, kText:
		m.setEditing = true
		m.setBuf = []rune(it.get(&m.cfg))
		m.setCur = len(m.setBuf)
		m.setNote = ""
	case kBanner:
		m.openBannerEditor()
	case kInfo:
		m.setNote = "Read only"
	case kAction:
		if it.key == "bind_settings" || it.key == "bind_templates" || it.key == "bind_github" {
			m.keyTarget = "settings"
			switch it.key {
			case "bind_templates":
				m.keyTarget = "templates"
			case "bind_github":
				m.keyTarget = "github"
			}
			m.openKeyScreen(keyModeCapture)
			return
		}
		if !armed {
			m.resetArm = true
			m.setNote = "Press Enter again to reset everything"
			return
		}
		m.cfg = defaultConfig()
		m.applyConfig()
		m.setNote = "Defaults restored"
	}
}

func insertRunes(buf []rune, cur int, rs []rune) ([]rune, int) {
	n := make([]rune, 0, len(buf)+len(rs))
	n = append(n, buf[:cur]...)
	for _, r := range rs {
		if r == '\n' || r == '\r' || r == '\t' {
			r = ' '
		}
		n = append(n, r)
	}
	n = append(n, buf[cur:]...)
	return n, cur + len(rs)
}

func (m *model) handleSettingsKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	g := settingGroups[m.setGroup]

	if m.setEditing {
		switch msg.Type {
		case tea.KeyEsc, tea.KeyCtrlC:
			m.setEditing = false
			m.setNote = ""
		case tea.KeyEnter:
			it := g.items[m.setSel]
			if errMsg := it.set(&m.cfg, string(m.setBuf)); errMsg != "" {
				m.setNote = errMsg
				return m, nil
			}
			m.applyConfig()
			m.setEditing = false
			m.setNote = "Saved"
		case tea.KeyBackspace, tea.KeyCtrlH:
			if m.setCur > 0 {
				m.setBuf = append(m.setBuf[:m.setCur-1], m.setBuf[m.setCur:]...)
				m.setCur--
			}
		case tea.KeyDelete:
			if m.setCur < len(m.setBuf) {
				m.setBuf = append(m.setBuf[:m.setCur], m.setBuf[m.setCur+1:]...)
			}
		case tea.KeyLeft:
			if m.setCur > 0 {
				m.setCur--
			}
		case tea.KeyRight:
			if m.setCur < len(m.setBuf) {
				m.setCur++
			}
		case tea.KeyHome, tea.KeyCtrlA:
			m.setCur = 0
		case tea.KeyEnd, tea.KeyCtrlE:
			m.setCur = len(m.setBuf)
		case tea.KeyCtrlU:
			m.setBuf, m.setCur = nil, 0
		case tea.KeyRunes:
			m.setBuf, m.setCur = insertRunes(m.setBuf, m.setCur, msg.Runes)
		case tea.KeySpace:
			m.setBuf, m.setCur = insertRunes(m.setBuf, m.setCur, []rune{' '})
		}
		return m, nil
	}

	armed := m.resetArm
	m.resetArm = false
	if m.isSettingsKey(msg) {
		m.screen = screenMain
		m.setNote = ""
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC, tea.KeyBackspace, tea.KeyCtrlH:
		m.setNote = ""
		if m.setLevel == 1 {
			m.setLevel = 0
		} else {
			m.screen = screenMain
		}
	case tea.KeyUp:
		m.setNote = ""
		if m.setLevel == 0 {
			m.setGroup = (m.setGroup - 1 + len(settingGroups)) % len(settingGroups)
		} else {
			m.setSel = (m.setSel - 1 + len(g.items)) % len(g.items)
		}
	case tea.KeyDown, tea.KeyTab:
		m.setNote = ""
		if m.setLevel == 0 {
			m.setGroup = (m.setGroup + 1) % len(settingGroups)
		} else {
			m.setSel = (m.setSel + 1) % len(g.items)
		}
	case tea.KeyLeft:
		if m.setLevel == 1 {
			m.cycleItem(-1)
		}
	case tea.KeyRight:
		if m.setLevel == 0 {
			m.setLevel, m.setSel = 1, 0
		} else {
			m.cycleItem(1)
		}
	case tea.KeyEnter:
		if m.setLevel == 0 {
			m.setLevel, m.setSel = 1, 0
		} else {
			m.activateItem(armed)
		}
	}
	return m, nil
}

func wrapSel(s string, sel bool) string {
	if sel {
		return sMuted.Render("‹ ") + sAccent.Render(s) + sMuted.Render(" ›")
	}
	return sAccent.Render(s)
}

func (m *model) itemDisplay(it setItem, sel bool) string {
	val := ""
	if it.get != nil {
		val = it.get(&m.cfg)
	}
	swatch := func(c lipgloss.Color, label string) string {
		return fg(c).Render("██") + " " + sMuted.Render(label)
	}
	switch it.kind {
	case kBool:
		if val == "on" {
			return sOK.Render("● " + tr("on"))
		}
		return sMuted.Render("○ " + tr("off"))
	case kEnum:
		if it.key == "language" {
			return wrapSel(langName(val), sel)
		}
		return wrapSel(tr(val), sel)
	case kNum:
		switch {
		case val == "0" && it.unit == "s":
			val = tr("off")
		case it.unit != "":
			val += " " + tr(it.unit)
		}
		return wrapSel(val, sel)
	case kColor:
		if val == "" {
			switch it.key {
			case "border":
				return swatch(cBorder, tr("auto"))
			case "banner_color":
				return swatch(cAccent, tr("accent"))
			}
			return sMuted.Render(tr(it.unit))
		}
		return swatch(lipgloss.Color(val), val)
	case kText:
		if val == "" {
			return sMuted.Render(tr("(empty)"))
		}
		return sSoft.Render(truncate(val, 14))
	case kBanner:
		n := len(loadBanner(m.cfg.Banner))
		switch {
		case n == 0:
			return sMuted.Render(tr("empty"))
		case !m.cfg.BannerOn:
			return sMuted.Render(fmt.Sprintf(tr("%d lines · hidden"), n))
		}
		return sAccent.Render(fmt.Sprintf(tr("%d lines"), n))
	case kInfo:
		return sMuted.Render(tailTruncate(val, 18))
	case kAction:
		if it.get != nil {
			return sAccent.Render(val)
		}
	}
	return ""
}

func windowRows(rows []string, selStart, avail int) []string {
	if len(rows) <= avail {
		out := append([]string(nil), rows...)
		for len(out) < avail {
			out = append(out, "")
		}
		return out
	}
	start := min(max(0, selStart-avail/3), len(rows)-avail)
	return rows[start : start+avail]
}

func (m *model) previewStrip() string {
	return sOKB.Render("✓ "+tr("ok")) + "  " + sErrB.Render("✗ "+tr("error")) + "  " + sWarnB.Render("■ "+tr("warn")) + "  " +
		sAccent.Render(tr("accent")) + "  " + sSoft.Render(tr("text")) + "  " + sMuted.Render(tr("muted"))
}

func (m *model) settingsView() string {
	w := m.width
	left := 2
	if w < 32 {
		left = 1
	}
	cw := max(12, w-left*2)
	pad := strings.Repeat(" ", left)
	g := settingGroups[m.setGroup]

	title := sAccentB.Render("◈") + " " + sTextB.Render(tr("Settings"))
	if m.setLevel == 1 {
		title += sMuted.Render("  ›  ") + sAccentB.Render(tr(g.name))
	}
	head := []string{
		"",
		pad + spread(title, sMuted.Render(tr("Esc back")), cw),
		pad + sLine.Render(strings.Repeat("─", cw)),
		pad + truncate(m.previewStrip(), 4*cw),
	}
	if m.setLevel == 1 && g.name == "Banner" {
		head = append(head, "")
		br := m.styleBanner(m.banner(), cw)
		if len(br) == 0 {
			head = append(head, pad+sMuted.Render(tr("(no banner yet)")))
		}
		for i, r := range br {
			if i >= max(3, m.height/3) {
				head = append(head, pad+sMuted.Render("…"))
				break
			}
			head = append(head, pad+r)
		}
		if len(br) > 0 && !m.cfg.BannerOn {
			head = append(head, pad+sMuted.Render(tr("(hidden: Show banner is off)")))
		}
	}
	head = append(head, "")

	// dock: description, editor, note, hint
	var dock []string
	helpText := tr("Pick a section, then Enter to open it.")
	if m.setLevel == 1 {
		helpText = tr(g.items[m.setSel].help)
	}
	desc := wrapRunes(helpText, cw)
	if len(desc) > 3 {
		desc = desc[:3]
	}
	for _, d := range desc {
		dock = append(dock, pad+sMuted.Render(d))
	}
	if m.setEditing {
		lines := limitRows(wrapInput(m.setBuf, m.setCur, cw-2, nil, m.cfg.Prompt), 4)
		for _, l := range strings.Split(renderInputBox(lines, cw, cAccent, false, boxFor(m.cfg.BorderStyle)), "\n") {
			dock = append(dock, pad+l)
		}
	}
	note := ""
	if m.setNote != "" {
		st := sWarn
		switch m.setNote {
		case "Saved", "Defaults restored", "Banner saved":
			st = sOK
		}
		note = pad + st.Render(truncate(tr(m.setNote), cw))
	}
	dock = append(dock, note)
	var hints []string
	switch {
	case m.setEditing:
		hints = []string{"Enter save · Esc cancel", "Enter save"}
	case m.setLevel == 0:
		hints = []string{"↑↓ choose · Enter open · Esc back", "Enter open · Esc back", "Esc back"}
	default:
		hints = []string{"↑↓ select · ←→ change · Enter edit · Esc back", "←→ change · Esc back", "Esc back"}
	}
	for i := range hints {
		hints[i] = tr(hints[i])
	}
	hint := hints[len(hints)-1]
	for _, h := range hints {
		if lipgloss.Width(h) <= cw {
			hint = h
			break
		}
	}
	dock = append(dock, pad+sDim.Render(truncate(hint, cw)))

	avail := max(1, m.height-len(head)-len(dock))
	var rows []string
	selStart := 0
	if m.setLevel == 0 {
		for i, gr := range settingGroups {
			lead, nameSt := "  ", sSoft
			if i == m.setGroup {
				lead, nameSt = sAccentB.Render("› "), sTextB
			}
			rows = append(rows, pad+spread(lead+nameSt.Render(tr(gr.name)), sMuted.Render(fmt.Sprintf("%d", len(gr.items))), cw))
			rows = append(rows, pad+"  "+sMuted.Render(truncate(tr(gr.desc), cw-2)))
		}
		selStart = 2 * m.setGroup
	} else {
		for i, it := range g.items {
			var lead string
			if i == m.setSel {
				lead = sAccentB.Render("› ") + sTextB.Render(tr(it.label))
			} else {
				lead = "  " + sSoft.Render(tr(it.label))
			}
			rows = append(rows, pad+spread(lead, m.itemDisplay(it, i == m.setSel), cw))
		}
		selStart = m.setSel
	}
	list := windowRows(rows, selStart, avail)

	out := make([]string, 0, m.height)
	out = append(out, head...)
	out = append(out, list...)
	out = append(out, dock...)
	for i := range out {
		out[i] = paintRow(out[i], w)
	}
	return strings.Join(out, "\n")
}

// ──────────────────────────── banner editor ─────────────────────────────

func bannerLines(buf []rune) [][]rune {
	var lines [][]rune
	cur := []rune{}
	for _, r := range buf {
		if r == '\n' {
			lines = append(lines, cur)
			cur = []rune{}
		} else {
			cur = append(cur, r)
		}
	}
	return append(lines, cur)
}

func bannerCursor(buf []rune, cur int) (int, int) {
	line, col := 0, 0
	for i := 0; i < cur && i < len(buf); i++ {
		if buf[i] == '\n' {
			line++
			col = 0
		} else {
			col++
		}
	}
	return line, col
}

func bannerMove(buf []rune, cur, delta int) int {
	lines := bannerLines(buf)
	line, col := bannerCursor(buf, cur)
	t := line + delta
	if t < 0 || t >= len(lines) {
		return cur
	}
	pos := 0
	for i := 0; i < t; i++ {
		pos += len(lines[i]) + 1
	}
	return pos + min(col, len(lines[t]))
}

// bannerLineEdges returns the buffer index where the cursor's line starts and ends.
func bannerLineEdges(buf []rune, cur int) (int, int) {
	start := cur
	for start > 0 && buf[start-1] != '\n' {
		start--
	}
	end := cur
	for end < len(buf) && buf[end] != '\n' {
		end++
	}
	return start, end
}

func insertText(buf []rune, cur int, rs []rune) ([]rune, int) {
	lines := len(bannerLines(buf))
	add := make([]rune, 0, len(rs))
	for _, r := range rs {
		switch {
		case r == '\r':
		case r == '\t':
			add = append(add, ' ', ' ', ' ', ' ')
		case r == '\n':
			if lines < maxBannerLines {
				add = append(add, '\n')
				lines++
			}
		default:
			add = append(add, r)
		}
	}
	if len(buf)+len(add) > 4000 {
		return buf, cur
	}
	n := make([]rune, 0, len(buf)+len(add))
	n = append(n, buf[:cur]...)
	n = append(n, add...)
	n = append(n, buf[cur:]...)
	return n, cur + len(add)
}

func clipRunes(r []rune, w int) string {
	var b strings.Builder
	used := 0
	for _, x := range r {
		rw := runeW(x)
		if used+rw > w {
			break
		}
		b.WriteRune(x)
		used += rw
	}
	return b.String()
}

func (m *model) openBannerEditor() {
	txt := m.cfg.Banner
	if !strings.Contains(txt, "\n") {
		txt = strings.ReplaceAll(txt, `\n`, "\n")
	}
	m.bnBuf = []rune(txt)
	m.bnCur = len(m.bnBuf)
	m.screen = screenBanner
}

func (m *model) handleBannerKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.cfg.Banner = strings.TrimRight(string(m.bnBuf), "\n")
		if strings.TrimSpace(m.cfg.Banner) != "" {
			m.cfg.BannerOn = true
		}
		m.applyConfig()
		m.screen = screenSettings
		m.setNote = "Banner saved"
	case tea.KeyCtrlC:
		m.screen = screenSettings
		m.setNote = "Cancelled, banner unchanged"
	case tea.KeyEnter:
		m.bnBuf, m.bnCur = insertText(m.bnBuf, m.bnCur, []rune{'\n'})
	case tea.KeyBackspace, tea.KeyCtrlH:
		if m.bnCur > 0 {
			m.bnBuf = append(m.bnBuf[:m.bnCur-1], m.bnBuf[m.bnCur:]...)
			m.bnCur--
		}
	case tea.KeyDelete:
		if m.bnCur < len(m.bnBuf) {
			m.bnBuf = append(m.bnBuf[:m.bnCur], m.bnBuf[m.bnCur+1:]...)
		}
	case tea.KeyLeft:
		if m.bnCur > 0 {
			m.bnCur--
		}
	case tea.KeyRight:
		if m.bnCur < len(m.bnBuf) {
			m.bnCur++
		}
	case tea.KeyUp:
		m.bnCur = bannerMove(m.bnBuf, m.bnCur, -1)
	case tea.KeyDown:
		m.bnCur = bannerMove(m.bnBuf, m.bnCur, 1)
	case tea.KeyHome, tea.KeyCtrlA:
		m.bnCur, _ = bannerLineEdges(m.bnBuf, m.bnCur)
	case tea.KeyEnd, tea.KeyCtrlE:
		_, m.bnCur = bannerLineEdges(m.bnBuf, m.bnCur)
	case tea.KeyCtrlK:
		_, end := bannerLineEdges(m.bnBuf, m.bnCur)
		m.bnBuf = append(m.bnBuf[:m.bnCur], m.bnBuf[end:]...)
	case tea.KeyCtrlU:
		m.bnBuf, m.bnCur = nil, 0
	case tea.KeyCtrlN:
		names := make([]string, len(bannerPresets))
		for i, p := range bannerPresets {
			names[i] = p.name
		}
		cur := presetName(string(m.bnBuf))
		p := bannerPresets[cycleIndex(cur, names, 1)]
		m.bnBuf = []rune(p.text)
		m.bnCur = len(m.bnBuf)
	case tea.KeyRunes:
		m.bnBuf, m.bnCur = insertText(m.bnBuf, m.bnCur, msg.Runes)
	case tea.KeySpace:
		m.bnBuf, m.bnCur = insertText(m.bnBuf, m.bnCur, []rune{' '})
	}
	return m, nil
}

func (m *model) bannerEditorView() string {
	w := m.width
	left := 2
	if w < 32 {
		left = 1
	}
	cw := max(12, w-left*2)
	pad := strings.Repeat(" ", left)

	head := []string{
		"",
		pad + spread(sAccentB.Render("◈")+" "+sTextB.Render(tr("Banner editor")), sMuted.Render(tr("Esc save · Ctrl+C cancel")), cw),
		pad + sLine.Render(strings.Repeat("─", cw)),
	}
	foot := []string{pad + sDim.Render(truncate(tr("Enter new line · Ctrl+N next preset · Ctrl+U clear all"), cw))}

	avail := max(4, m.height-len(head)-len(foot)-2)
	prev := m.styleBanner(loadBanner(string(m.bnBuf)), cw)
	pvH := min(max(1, len(prev)), max(2, avail/3))
	edH := max(2, avail-pvH)

	lines := bannerLines(m.bnBuf)
	curLine, curCol := bannerCursor(m.bnBuf, m.bnCur)

	rows := append([]string(nil), head...)
	rows = append(rows, pad+sDim.Render(tr("PREVIEW")))
	for i := 0; i < pvH; i++ {
		switch {
		case i < len(prev):
			rows = append(rows, pad+prev[i])
		case i == 0:
			rows = append(rows, pad+sMuted.Render(tr("(empty)")))
		default:
			rows = append(rows, "")
		}
	}
	rows = append(rows, pad+spread(sDim.Render(tr("EDIT")), sMuted.Render(fmt.Sprintf(tr("line %d/%d · col %d"), curLine+1, len(lines), curCol+1)), cw))

	top := 0
	if curLine >= edH {
		top = curLine - edH + 1
	}
	ew := max(4, cw-3)
	hs := 0
	if curCol > ew-2 {
		hs = curCol - (ew - 2)
	}
	for i := 0; i < edH; i++ {
		li := top + i
		if li >= len(lines) {
			rows = append(rows, "")
			continue
		}
		num := sDim.Render(fmt.Sprintf("%2d ", li+1))
		ln := lines[li]
		from := min(hs, len(ln))
		var body string
		if li == curLine {
			before := string(ln[from:curCol])
			after := clipRunes(ln[curCol:], max(0, ew-lipgloss.Width(before)-1))
			body = sText.Render(before) + sAccentB.Render(cursorMark) + sText.Render(after)
		} else {
			body = sText.Render(clipRunes(ln[from:], ew))
		}
		rows = append(rows, pad+num+body)
	}
	rows = append(rows, foot...)
	for i := range rows {
		rows[i] = paintRow(rows[i], w)
	}
	return strings.Join(rows, "\n")
}

// ───────────────────────── key tester and binder ────────────────────────

var reservedKeys = map[string]bool{
	"enter": true, "esc": true, "tab": true, "backspace": true, "delete": true,
	"up": true, "down": true, "left": true, "right": true, "pgup": true, "pgdown": true,
	"home": true, "end": true, " ": true,
	"ctrl+c": true, "ctrl+t": true, "ctrl+u": true, "ctrl+l": true,
	"ctrl+a": true, "ctrl+e": true, "ctrl+k": true, "ctrl+w": true, "ctrl+p": true, "ctrl+n": true, "ctrl+h": true,
}

// isSettingsKey reports whether msg opens or closes the settings screen.
func (m *model) isSettingsKey(msg tea.KeyMsg) bool {
	s := msg.String()
	switch s {
	case "ctrl+o", "ctrl+g", "ctrl+0", "f2", "alt+o", "alt+0", "alt+s":
		return true
	}
	return m.cfg.SettingsKey != "" && s == m.cfg.SettingsKey
}

func describeKey(msg tea.KeyMsg) string {
	return fmt.Sprintf("%q  (alt %v, runes %q)", msg.String(), msg.Alt, string(msg.Runes))
}

func (m *model) openKeyScreen(mode int) {
	m.screen = screenKeys
	m.keyMode = mode
	m.keyLast = ""
	m.keyCand = ""
	m.keyNote = ""
}

func (m *model) captureKey(msg tea.KeyMsg) {
	s := msg.String()
	switch {
	case reservedKeys[s]:
		m.keyMode = keyModeCapture
		m.keyNote = fmt.Sprintf(tr("%q is used by OpenMux. Try another key."), s)
	case msg.Type == tea.KeyRunes && !msg.Alt:
		m.keyMode = keyModeCapture
		m.keyNote = tr("That key just types text. Use Ctrl, Alt or an F-key.")
	default:
		m.keyCand = s
		m.keyNote = ""
		m.keyMode = keyModeConfirm
	}
}

func (m *model) handleKeysKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.keyLast = describeKey(msg)
	switch m.keyMode {
	case keyModeTest:
		if msg.Type == tea.KeyEsc || msg.Type == tea.KeyCtrlC {
			m.screen = screenMain
		}
	case keyModeCapture:
		if msg.Type == tea.KeyEsc || msg.Type == tea.KeyCtrlC {
			m.screen = screenSettings
			m.setNote = "Cancelled"
			return m, nil
		}
		m.captureKey(msg)
	case keyModeConfirm:
		switch msg.Type {
		case tea.KeyEnter:
			switch m.keyTarget {
			case "templates":
				m.cfg.TemplatesKey = m.keyCand
			case "github":
				m.cfg.GithubKey = m.keyCand
			default:
				m.cfg.SettingsKey = m.keyCand
			}
			m.applyConfig()
			m.screen = screenSettings
			m.setNote = "Saved"
		case tea.KeyEsc, tea.KeyCtrlC:
			m.screen = screenSettings
			m.setNote = "Cancelled"
		default:
			m.captureKey(msg)
		}
	}
	return m, nil
}

func (m *model) keysView() string {
	w := m.width
	left := 2
	if w < 32 {
		left = 1
	}
	cw := max(12, w-left*2)
	pad := strings.Repeat(" ", left)

	title := "Key tester"
	if m.keyMode != keyModeTest {
		title = "Settings shortcut"
		switch m.keyTarget {
		case "templates":
			title = "Template shortcut"
		case "github":
			title = "GitHub shortcut"
		}
	}
	rows := []string{
		"",
		pad + spread(sAccentB.Render("◈")+" "+sTextB.Render(tr(title)), sMuted.Render(tr("Esc to leave")), cw),
		pad + sLine.Render(strings.Repeat("─", cw)),
		"",
	}
	say := func(st lipgloss.Style, text string) {
		for _, l := range wrapRunes(tr(text), cw) {
			rows = append(rows, pad+st.Render(l))
		}
	}
	switch m.keyMode {
	case keyModeTest:
		say(sSoft, "Press any key to see exactly what OpenMux receives. Esc leaves.")
	case keyModeCapture:
		switch m.keyTarget {
		case "templates":
			say(sSoft, "Press the key combination you want to use for the template menu.")
		case "github":
			say(sSoft, "Press the key combination you want to use for opening GitHub.")
		default:
			say(sSoft, "Press the key combination you want to use for opening settings.")
		}
	case keyModeConfirm:
		switch m.keyTarget {
		case "templates":
			say(sSoft, "Use this key to open the template menu?")
		case "github":
			say(sSoft, "Use this key to open GitHub?")
		default:
			say(sSoft, "Use this key to open settings?")
		}
		rows = append(rows, "")
		say(sAccentB, m.keyCand)
		rows = append(rows, "")
		say(sMuted, "Enter saves. Esc cancels. Press another key to choose a different one.")
	}
	rows = append(rows, "")
	if m.keyLast != "" {
		say(sDim, "LAST KEY RECEIVED")
		say(sTextB, m.keyLast)
	} else {
		say(sDim, "Waiting for a key…")
	}
	if m.keyNote != "" {
		rows = append(rows, "")
		say(sWarn, m.keyNote)
	}
	rows = append(rows, "")
	if m.keyTarget == "github" && m.keyMode != keyModeTest {
		say(sDim, tr("BUILT IN:")+" ctrl+alt+g, alt+g")
		if m.cfg.GithubKey != "" {
			say(sDim, tr("YOUR KEY:")+" "+m.cfg.GithubKey)
		}
	} else if m.keyTarget == "templates" && m.keyMode != keyModeTest {
		say(sDim, tr("BUILT IN:")+" ctrl+alt+y, ctrl+y, alt+y")
		if m.cfg.TemplatesKey != "" {
			say(sDim, tr("YOUR KEY:")+" "+m.cfg.TemplatesKey)
		}
	} else {
		say(sDim, tr("BUILT IN:")+" ctrl+o, ctrl+g, ctrl+0, f2, alt+o, alt+0, alt+s")
		if m.cfg.SettingsKey != "" {
			say(sDim, tr("YOUR KEY:")+" "+m.cfg.SettingsKey)
		}
	}
	say(sMuted, "In Termux, tap ALT in the extra keys, then a letter or digit, to send Alt+key.")
	for len(rows) < m.height {
		rows = append(rows, "")
	}
	if len(rows) > m.height {
		rows = rows[:m.height]
	}
	for i := range rows {
		rows[i] = paintRow(rows[i], w)
	}
	return strings.Join(rows, "\n")
}

// ghBadge is the GitHub mark at the top right of the header. A filled dot
// means the account is connected.
func (m *model) ghBadge() string {
	mark, st := sMuted.Render("○"), sMuted
	if m.gh != nil && m.gh.auth.Token != "" {
		mark, st = sOK.Render("●"), sSoft
	}
	if m.cfg.FileIcons == "nerd" {
		mark = st.Render("\uf09b")
	}
	return mark + " " + st.Render("GitHub")
}

// wrapText lays a line of output out in rows of at most w cells, following
// the "Wrap long lines" setting.
func wrapText(s string, w int) []string {
	switch wrapMode {
	case "off":
		return []string{truncate(s, w)}
	case "words":
		return wrapWords(s, w)
	}
	return wrapRunes(s, w)
}

// wrapWords breaks at spaces when it can and falls back to breaking inside a
// word that is longer than the row.
func wrapWords(s string, width int) []string {
	if width < 1 {
		width = 1
	}
	if lipgloss.Width(s) <= width {
		return []string{s}
	}
	var lines []string
	r := []rune(s)
	for len(r) > 0 {
		used, fit := 0, 0
		for fit < len(r) {
			rw := runeW(r[fit])
			if used+rw > width {
				break
			}
			used += rw
			fit++
		}
		if fit >= len(r) {
			lines = append(lines, string(r))
			break
		}
		if fit == 0 {
			fit = 1
		}
		lead := 0
		for lead < len(r) && r[lead] == ' ' {
			lead++
		}
		cut := fit
		for j := fit; j > lead; j-- {
			if r[j] == ' ' {
				cut = j
				break
			}
		}
		lines = append(lines, strings.TrimRight(string(r[:cut]), " "))
		r = r[cut:]
		for len(r) > 0 && r[0] == ' ' {
			r = r[1:]
		}
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}
