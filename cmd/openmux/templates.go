package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ───────────────────────────── command templates ────────────────────────

const (
	maxTemplates  = 50
	tplNameMax    = 30
	tplCommandMax = 500
)

type Template struct {
	Name    string `json:"name"`
	Command string `json:"command"`
}

func templatesPath() string {
	h, e := os.UserHomeDir()
	if e != nil {
		return ".openmux_templates.json"
	}
	return filepath.Join(h, ".config", "openmux", "templates.json")
}

func loadTemplates() []Template {
	data, err := os.ReadFile(templatesPath())
	if err != nil {
		return nil
	}
	var raw []Template
	if json.Unmarshal(data, &raw) != nil {
		return nil
	}
	var out []Template
	for _, t := range raw {
		t.Name, t.Command = strings.TrimSpace(t.Name), strings.TrimSpace(t.Command)
		if t.Name != "" && t.Command != "" && len(out) < maxTemplates {
			out = append(out, t)
		}
	}
	return out
}

func saveTemplates(t []Template) {
	_ = os.MkdirAll(filepath.Dir(templatesPath()), 0700)
	if data, err := json.MarshalIndent(t, "", "  "); err == nil {
		_ = os.WriteFile(templatesPath(), data, 0600)
	}
}

// isTemplatesKey: Ctrl+Alt+Y arrives as "alt+ctrl+y". Plain Ctrl+Y and Alt+Y
// are accepted too, because some keyboards drop one of the two modifiers.
func (m *model) isTemplatesKey(msg tea.KeyMsg) bool {
	s := msg.String()
	switch s {
	case "alt+ctrl+y", "ctrl+alt+y", "ctrl+y", "alt+y", "alt+Y":
		return true
	}
	return m.cfg.TemplatesKey != "" && s == m.cfg.TemplatesKey
}

func (m *model) openTemplates() {
	m.screen = screenTemplates
	m.tplMode = 0
	m.tplNote = ""
	m.tplDel = false
	m.tplSel = min(max(m.tplSel, 0), len(m.templates))
}

func (m *model) startTemplateEdit(idx int) {
	m.tplMode = 1
	m.tplIdx = idx
	m.tplField = 1
	m.tplName, m.tplCmd = "", ""
	m.tplBuf = nil
	if idx >= 0 {
		m.tplName, m.tplCmd = m.templates[idx].Name, m.templates[idx].Command
		m.tplBuf = []rune(m.tplName)
	}
	m.tplCur = len(m.tplBuf)
	m.tplNote = ""
}

func (m *model) useTemplate(insertOnly bool) (tea.Model, tea.Cmd) {
	if m.tplSel >= len(m.templates) {
		return m, nil
	}
	if !insertOnly && m.runID != 0 {
		m.tplNote = "Wait for the running command to finish"
		return m, nil
	}
	cmd := m.templates[m.tplSel].Command
	m.screen = screenMain
	m.setInput(cmd)
	if insertOnly {
		return m, nil
	}
	return m.submit()
}

func (m *model) handleTemplatesKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.tplMode == 1 {
		return m.handleTemplateEditKey(msg)
	}
	n := len(m.templates)
	armed := m.tplDel
	m.tplDel = false
	if m.isTemplatesKey(msg) {
		m.screen = screenMain
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		m.screen = screenMain
	case tea.KeyUp:
		m.tplNote = ""
		m.tplSel = (m.tplSel - 1 + n + 1) % (n + 1)
	case tea.KeyDown, tea.KeyTab:
		m.tplNote = ""
		m.tplSel = (m.tplSel + 1) % (n + 1)
	case tea.KeyEnter:
		if m.tplSel == n {
			m.newTemplate()
		} else {
			return m.useTemplate(false)
		}
	case tea.KeyRight:
		if m.tplSel < n {
			return m.useTemplate(true)
		}
	case tea.KeyRunes:
		switch strings.ToLower(string(msg.Runes)) {
		case "n":
			m.newTemplate()
		case "e":
			if m.tplSel < n {
				m.startTemplateEdit(m.tplSel)
			}
		case "d":
			if m.tplSel < n {
				if !armed {
					m.tplDel = true
					m.tplNote = "Press d again to delete"
					return m, nil
				}
				m.templates = append(m.templates[:m.tplSel], m.templates[m.tplSel+1:]...)
				saveTemplates(m.templates)
				m.tplSel = min(m.tplSel, len(m.templates))
				m.tplNote = "Template deleted"
			}
		}
	}
	return m, nil
}

func (m *model) newTemplate() {
	if len(m.templates) >= maxTemplates {
		m.tplNote = "Too many templates (max 50)"
		return
	}
	m.startTemplateEdit(-1)
}

func (m *model) handleTemplateEditKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		m.tplMode = 0
		m.tplNote = ""
	case tea.KeyEnter:
		text := strings.TrimSpace(string(m.tplBuf))
		if m.tplField == 1 {
			if text == "" {
				m.tplNote = "Name is required"
				return m, nil
			}
			m.tplName = text
			m.tplField = 2
			m.tplBuf = []rune(m.tplCmd)
			m.tplCur = len(m.tplBuf)
			m.tplNote = ""
			return m, nil
		}
		if text == "" {
			m.tplNote = "Command is required"
			return m, nil
		}
		t := Template{Name: m.tplName, Command: text}
		if m.tplIdx < 0 {
			m.templates = append(m.templates, t)
			m.tplSel = len(m.templates) - 1
		} else {
			m.templates[m.tplIdx] = t
			m.tplSel = m.tplIdx
		}
		saveTemplates(m.templates)
		m.tplMode = 0
		m.tplNote = "Template saved"
	case tea.KeyBackspace, tea.KeyCtrlH:
		if m.tplCur > 0 {
			m.tplBuf = append(m.tplBuf[:m.tplCur-1], m.tplBuf[m.tplCur:]...)
			m.tplCur--
		}
	case tea.KeyDelete:
		if m.tplCur < len(m.tplBuf) {
			m.tplBuf = append(m.tplBuf[:m.tplCur], m.tplBuf[m.tplCur+1:]...)
		}
	case tea.KeyLeft:
		if m.tplCur > 0 {
			m.tplCur--
		}
	case tea.KeyRight:
		if m.tplCur < len(m.tplBuf) {
			m.tplCur++
		}
	case tea.KeyHome, tea.KeyCtrlA:
		m.tplCur = 0
	case tea.KeyEnd, tea.KeyCtrlE:
		m.tplCur = len(m.tplBuf)
	case tea.KeyCtrlU:
		m.tplBuf, m.tplCur = nil, 0
	case tea.KeyRunes, tea.KeySpace:
		rs := msg.Runes
		if msg.Type == tea.KeySpace {
			rs = []rune{' '}
		}
		limit := tplCommandMax
		if m.tplField == 1 {
			limit = tplNameMax
		}
		if len(m.tplBuf)+len(rs) <= limit {
			m.tplBuf, m.tplCur = insertRunes(m.tplBuf, m.tplCur, rs)
		}
	}
	return m, nil
}

func (m *model) templatesView() string {
	w := m.width
	left := 2
	if w < 32 {
		left = 1
	}
	cw := max(12, w-left*2)
	pad := strings.Repeat(" ", left)

	title := tr("Templates")
	right := sMuted.Render(tr("Esc close"))
	if m.tplMode == 1 {
		title = tr("New template")
		if m.tplIdx >= 0 {
			title = tr("Edit template")
		}
		right = ""
	}
	head := []string{
		"",
		pad + spread(sAccentB.Render("◈")+" "+sTextB.Render(title), right, cw),
		pad + sLine.Render(strings.Repeat("─", cw)),
		"",
	}

	var body []string
	var dock []string
	if m.tplMode == 1 {
		box := func(active bool, plain string) []string {
			if !active {
				if plain == "" {
					return []string{pad + "  " + sMuted.Render(tr("(empty)"))}
				}
				return []string{pad + "  " + sSoft.Render(truncate(plain, cw-2))}
			}
			lines := limitRows(wrapInput(m.tplBuf, m.tplCur, cw-2, nil, m.cfg.Prompt), 4)
			var out []string
			for _, l := range strings.Split(renderInputBox(lines, cw, cAccent, false, boxFor(m.cfg.BorderStyle)), "\n") {
				out = append(out, pad+l)
			}
			return out
		}
		body = append(body, pad+sDim.Render(tr("Name")))
		body = append(body, box(m.tplField == 1, m.tplName)...)
		body = append(body, "", pad+sDim.Render(tr("Command")))
		body = append(body, box(m.tplField == 2, m.tplCmd)...)
		hint := tr("Enter next · Esc cancel")
		if m.tplField == 2 {
			hint = tr("Enter save · Esc cancel")
		}
		dock = append(dock, pad+sDim.Render(truncate(hint, cw)))
	} else {
		n := len(m.templates)
		for i, t := range m.templates {
			lead, st := "  ", sSoft
			if i == m.tplSel {
				lead, st = sAccentB.Render("› "), sTextB
			}
			body = append(body, pad+lead+st.Render(truncate(t.Name, cw-2)))
			body = append(body, pad+"  "+sMuted.Render(truncate(t.Command, cw-2)))
		}
		if n == 0 {
			for _, l := range wrapRunes(tr("No templates yet. Create your first one to run commands with a single tap."), cw) {
				body = append(body, pad+sMuted.Render(l))
			}
			body = append(body, "")
		}
		lead, st := "  ", sSoft
		if m.tplSel == n {
			lead, st = sAccentB.Render("› "), sTextB
		}
		body = append(body, pad+lead+st.Render("+ "+tr("New template")))

		hints := []string{tr("↑↓ select · Enter run · → insert · n new · e edit · d delete"), tr("Enter run · n new · Esc close"), tr("Esc close")}
		hint := hints[len(hints)-1]
		for _, h := range hints {
			if lipgloss.Width(h) <= cw {
				hint = h
				break
			}
		}
		dock = append(dock, pad+sDim.Render(truncate(hint, cw)))
	}
	if m.tplNote != "" {
		st := sWarn
		switch m.tplNote {
		case "Template saved", "Template deleted":
			st = sOK
		}
		dock = append([]string{pad + st.Render(truncate(tr(m.tplNote), cw))}, dock...)
	}

	var rows []string
	rows = append(rows, head...)
	if m.tplMode == 1 {
		rows = append(rows, body...)
		for len(rows) < m.height-len(dock) {
			rows = append(rows, "")
		}
	} else {
		avail := max(1, m.height-len(head)-len(dock))
		selStart := 2 * m.tplSel
		rows = append(rows, windowRows(body, selStart, avail)...)
	}
	rows = append(rows, dock...)
	for i := range rows {
		rows[i] = paintRow(rows[i], w)
	}
	return strings.Join(rows, "\n")
}

// ───────────────────────────── file and folder icons ────────────────────

var lsLongRE = regexp.MustCompile(`^([-dlcbps][-rwxsStT]{9}[.+@]?)\s+\d+\s+\S+\s+\S+\s+\S+\s+(\S+\s+\d+\s+(?:\d{1,2}:\d{2}|\d{4})|\d{4}-\d{2}-\d{2}(?:\s+\d{2}:\d{2}(?::\d{2})?)?)\s+(.+)$`)

// lsFormatter adds an icon in front of every entry printed by a plain `ls`.
type lsFormatter struct {
	cwd     string
	base    string
	long    bool
	headers bool
	mode    string
	count   int
}

// newLsFormatter returns nil unless line is a simple ls command.
func newLsFormatter(line, cwd, mode string) *lsFormatter {
	if mode == "off" || strings.ContainsAny(line, ";|&><\n`$(){}*?\"'\\") {
		return nil
	}
	f := strings.Fields(line)
	if len(f) == 0 || f[0] != "ls" {
		return nil
	}
	lf := &lsFormatter{cwd: cwd, base: cwd, mode: mode}
	var paths []string
	rec, dirOnly := false, false
	for _, a := range f[1:] {
		switch {
		case strings.HasPrefix(a, "--"):
			switch a {
			case "--recursive":
				rec = true
			case "--directory":
				dirOnly = true
			case "--format=long", "--format=verbose":
				lf.long = true
			}
		case strings.HasPrefix(a, "-") && len(a) > 1:
			if strings.ContainsAny(a, "Cxm") {
				return nil // multi-column or comma output: not one entry per line
			}
			lf.long = lf.long || strings.ContainsAny(a, "lgo")
			rec = rec || strings.Contains(a, "R")
			dirOnly = dirOnly || strings.Contains(a, "d")
		default:
			paths = append(paths, a)
		}
	}
	lf.headers = len(paths) > 1 || rec
	if len(paths) == 1 && !dirOnly {
		p := lf.resolve(paths[0], cwd)
		if st, err := os.Stat(p); err == nil && st.IsDir() {
			lf.base = p
		}
	}
	return lf
}

func (f *lsFormatter) resolve(name, base string) string {
	if strings.HasPrefix(name, "~") {
		home, _ := os.UserHomeDir()
		name = home + name[1:]
	}
	if filepath.IsAbs(name) {
		return name
	}
	return filepath.Join(base, name)
}

// fileIcon returns a glyph and a colour category for a file or folder.
// Categories: d dir, l link, x executable/script, a archive, c config/data,
// m media, p code, t text/doc, f other. mode is "symbols" or "nerd".
func fileIcon(mode string, isDir, isLink, isExec bool, name string) (string, byte) {
	nerd := mode == "nerd"
	pick := func(sym, nf string, cat byte) (string, byte) {
		if nerd {
			return nf, cat
		}
		return sym, cat
	}
	switch {
	case isLink:
		return pick("↪", "\uf0c1", 'l')
	case isDir:
		return pick("▣", "\uf07b", 'd')
	}
	ext := strings.ToLower(strings.TrimPrefix(filepath.Ext(name), "."))
	switch ext {
	case "png", "jpg", "jpeg", "gif", "webp", "svg", "bmp", "ico":
		return pick("◧", "\uf1c5", 'm')
	case "mp3", "wav", "flac", "ogg", "m4a", "opus":
		return pick("♪", "\uf1c7", 'm')
	case "mp4", "mkv", "avi", "mov", "webm":
		return pick("▷", "\uf1c8", 'm')
	case "zip", "tar", "gz", "tgz", "bz2", "xz", "7z", "rar", "zst", "deb", "apk":
		return pick("▥", "\uf1c6", 'a')
	case "md", "txt", "rst", "pdf", "doc", "docx", "odt", "log":
		return pick("≡", "\uf15c", 't')
	case "json", "yaml", "yml", "toml", "ini", "conf", "cfg", "env", "xml":
		return pick("◍", "\uf013", 'c')
	case "csv", "xls", "xlsx", "db", "sqlite":
		return pick("▦", "\uf1c0", 'c')
	case "py":
		return pick("π", "\ue73c", 'p')
	case "sh", "bash", "zsh":
		return pick("❯", "\uf120", 'x')
	case "js", "ts", "jsx", "tsx", "go", "rs", "c", "h", "cpp", "java", "kt", "rb", "php", "lua", "html", "css":
		return pick("◇", "\uf121", 'p')
	case "pem", "key", "lock", "gpg":
		return pick("◆", "\uf023", 'c')
	}
	if isExec && ext == "" {
		return pick("❯", "\uf120", 'x')
	}
	return pick("▫", "\uf016", 'f')
}

func iconStyle(cat byte) lipgloss.Style {
	switch cat {
	case 'd':
		return sAccentB
	case 'l', 'c':
		return sMuted
	case 'x':
		return sOK
	case 'a':
		return sWarn
	case 'm', 'p':
		return sAccent
	}
	return sSoft
}

// encodeIcon prefixes a line with a hidden marker that renderLine turns into
// a coloured icon. Format: \x01 <category> <glyph> \x02 <text>.
func encodeIcon(glyph string, cat byte, line string) string {
	return "\x01" + string(rune(cat)) + glyph + "\x02" + line
}

// plainText removes the icon marker (used when copying output).
func plainText(s string) string {
	if strings.HasPrefix(s, "\x01") {
		if i := strings.Index(s, "\x02"); i >= 0 {
			return s[i+1:]
		}
	}
	return s
}

// decorate returns the line with an icon, plus a colour kind for directories.
func (f *lsFormatter) decorate(line string) (string, string) {
	if line == "" || f.count > 3000 {
		return line, ""
	}
	if f.headers && strings.HasSuffix(line, ":") && !strings.HasPrefix(line, " ") {
		f.base = f.resolve(strings.TrimSuffix(line, ":"), f.cwd)
		return line, "muted"
	}
	if f.long {
		if strings.HasPrefix(line, "total ") {
			return line, "muted"
		}
		m := lsLongRE.FindStringSubmatch(line)
		if m == nil {
			return line, ""
		}
		name := m[3]
		if i := strings.Index(name, " -> "); i >= 0 {
			name = name[:i]
		}
		f.count++
		perms := m[1]
		isDir, isLink := perms[0] == 'd', perms[0] == 'l'
		isExec := strings.ContainsAny(perms[1:10], "xsStT") && !isDir
		kind := ""
		if isDir {
			kind = "path"
		}
		glyph, cat := fileIcon(f.mode, isDir, isLink, isExec, name)
		return encodeIcon(glyph, cat, line), kind
	}
	path := f.resolve(line, f.base)
	info, err := os.Lstat(path)
	if err != nil {
		trimmed := strings.TrimRight(line, "/*@=|>")
		if trimmed == line {
			return line, ""
		}
		if info, err = os.Lstat(f.resolve(trimmed, f.base)); err != nil {
			return line, ""
		}
	}
	f.count++
	isLink := info.Mode()&os.ModeSymlink != 0
	isDir := info.IsDir()
	if isLink {
		if st, err := os.Stat(path); err == nil && st.IsDir() {
			isDir = true
		}
	}
	isExec := info.Mode().IsRegular() && info.Mode()&0111 != 0
	kind := ""
	if isDir {
		kind = "path"
	}
	glyph, cat := fileIcon(f.mode, isDir, isLink && !isDir, isExec, line)
	return encodeIcon(glyph, cat, line), kind
}
