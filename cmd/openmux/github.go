package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

// ───────────────────────────── GitHub: data ─────────────────────────────

var (
	ghNameRE   = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)
	ghBranchRE = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,100}$`)
	ghSkipDirs = map[string]bool{".git": true, "node_modules": true, "__pycache__": true, ".cache": true}
)

const (
	ghMaxFiles    = 2000
	ghMaxFileSize = 50 << 20
)

type ghAuth struct {
	Token string `json:"token"`
	Login string `json:"login"`
	Name  string `json:"name"`
}

func ghAuthPath() string {
	h, e := os.UserHomeDir()
	if e != nil {
		return ".openmux_github.json"
	}
	return filepath.Join(h, ".config", "openmux", "github.json")
}

func loadGhAuth() ghAuth {
	var a ghAuth
	if data, err := os.ReadFile(ghAuthPath()); err == nil {
		_ = json.Unmarshal(data, &a)
	}
	return a
}

func saveGhAuth(a ghAuth) {
	p := ghAuthPath()
	_ = os.MkdirAll(filepath.Dir(p), 0700)
	if data, err := json.Marshal(a); err == nil {
		_ = os.WriteFile(p, data, 0600)
		_ = os.Chmod(p, 0600)
	}
}

func clearGhAuth() { _ = os.Remove(ghAuthPath()) }

type ghRepo struct {
	Name          string `json:"name"`
	FullName      string `json:"full_name"`
	Description   string `json:"description"`
	Private       bool   `json:"private"`
	Stars         int    `json:"stargazers_count"`
	HTMLURL       string `json:"html_url"`
	CloneURL      string `json:"clone_url"`
	DefaultBranch string `json:"default_branch"`
}

type ghError struct {
	Status int
	Msg    string
}

func (e *ghError) Error() string { return fmt.Sprintf("%s (%d)", e.Msg, e.Status) }

func ghStatus(err error) int {
	var ge *ghError
	if errors.As(err, &ge) {
		return ge.Status
	}
	return 0
}

var ghHTTP = &http.Client{Timeout: 60 * time.Second}

// ghCall performs one GitHub REST API request.
func ghCall(token, method, path string, body, out any) error {
	var rdr io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rdr = bytes.NewReader(b)
	}
	req, err := http.NewRequest(method, "https://api.github.com"+path, rdr)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "OpenMux")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := ghHTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
	if resp.StatusCode >= 300 {
		var e struct {
			Message string `json:"message"`
		}
		_ = json.Unmarshal(data, &e)
		msg := e.Message
		if msg == "" {
			msg = resp.Status
		}
		return &ghError{Status: resp.StatusCode, Msg: msg}
	}
	if out != nil && len(data) > 0 {
		return json.Unmarshal(data, out)
	}
	return nil
}

type ghUserMsg struct {
	auth ghAuth
	err  error
}
type ghReposMsg struct {
	repos []ghRepo
	err   error
}
type ghLocalMsg struct{ info ghLocal }
type ghProgressMsg struct{ text string }
type ghResultMsg struct {
	ok      bool
	text    string
	url     string
	refresh bool
	repo    *ghRepo
	kind    string
}

func ghFetchUser(token string) tea.Cmd {
	return func() tea.Msg {
		var u struct {
			Login string `json:"login"`
			Name  string `json:"name"`
		}
		err := ghCall(token, "GET", "/user", nil, &u)
		return ghUserMsg{auth: ghAuth{Token: token, Login: u.Login, Name: u.Name}, err: err}
	}
}

func ghFetchRepos(token string) tea.Cmd {
	return func() tea.Msg {
		var all []ghRepo
		for page := 1; page <= 3; page++ {
			var chunk []ghRepo
			path := fmt.Sprintf("/user/repos?per_page=100&sort=updated&affiliation=owner,collaborator&page=%d", page)
			if err := ghCall(token, "GET", path, nil, &chunk); err != nil {
				return ghReposMsg{err: err}
			}
			all = append(all, chunk...)
			if len(chunk) < 100 {
				break
			}
		}
		return ghReposMsg{repos: all}
	}
}

// ─────────────────────────── GitHub: local git info ─────────────────────

type ghLocal struct {
	loaded, hasGit, ok         bool
	root, remote, slug, branch string
	dirty, ahead, behind       int
	name, email                string
}

func gitOut(cwd string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "GIT_OPTIONAL_LOCKS=0", "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

func parseGitStatus(out string) gitInfo {
	lines := strings.Split(out, "\n")
	info := gitInfo{ok: true}
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "## ") {
		return info
	}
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
	for _, l := range lines[1:] {
		if strings.TrimSpace(l) != "" {
			info.dirty++
		}
	}
	return info
}

func ghSlug(remote string) string {
	r := strings.TrimSuffix(strings.TrimSpace(remote), ".git")
	for _, p := range []string{"@github.com/", "https://github.com/", "http://github.com/", "git@github.com:"} {
		if i := strings.Index(r, p); i >= 0 {
			return strings.Trim(r[i+len(p):], "/")
		}
	}
	return ""
}

func ghLocalCmd(cwd string) tea.Cmd {
	return func() tea.Msg {
		info := ghLocal{loaded: true}
		if _, err := exec.LookPath("git"); err != nil {
			return ghLocalMsg{info}
		}
		info.hasGit = true
		info.name, _ = gitOut(cwd, "config", "--get", "user.name")
		info.email, _ = gitOut(cwd, "config", "--get", "user.email")
		root, err := gitOut(cwd, "rev-parse", "--show-toplevel")
		if err != nil {
			return ghLocalMsg{info}
		}
		info.ok, info.root = true, root
		info.remote, _ = gitOut(cwd, "remote", "get-url", "origin")
		info.slug = ghSlug(info.remote)
		st, _ := gitOut(cwd, "status", "--porcelain=v1", "-b")
		g := parseGitStatus(st)
		info.branch, info.dirty, info.ahead, info.behind = g.branch, g.dirty, g.ahead, g.behind
		return ghLocalMsg{info}
	}
}

func ghGitHeader(token string) string {
	return "http.https://github.com/.extraheader=AUTHORIZATION: basic " +
		base64.StdEncoding.EncodeToString([]byte("x-access-token:"+token))
}

// ghRunGit runs git steps one after another and reports their output.
func ghRunGit(dir, token string, steps [][]string, say func(string)) error {
	for _, args := range steps {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
		full := append([]string{"-c", ghGitHeader(token)}, args...)
		cmd := exec.CommandContext(ctx, "git", full...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0", "LC_ALL=C")
		say("$ git " + strings.Join(args, " "))
		out, err := cmd.CombinedOutput()
		cancel()
		for _, l := range strings.Split(string(out), "\n") {
			if l = cleanLine(l); strings.TrimSpace(l) != "" {
				say(l)
			}
		}
		if err != nil {
			if strings.Contains(string(out), "nothing to commit") {
				continue
			}
			return fmt.Errorf("git %s failed", firstNonFlag(args))
		}
	}
	return nil
}

func firstNonFlag(args []string) string {
	for i := 0; i < len(args); i++ {
		if args[i] == "-c" {
			i++
			continue
		}
		return args[i]
	}
	return "command"
}

func ghGitCmd(dir, token string, steps [][]string, okText, url string, refresh bool) tea.Cmd {
	return func() tea.Msg {
		say := func(s string) {
			if program != nil {
				program.Send(ghProgressMsg{text: s})
			}
		}
		if _, err := exec.LookPath("git"); err != nil {
			return ghResultMsg{ok: false, text: "git is not installed. Run: pkg install git"}
		}
		if err := ghRunGit(dir, token, steps, say); err != nil {
			return ghResultMsg{ok: false, text: err.Error()}
		}
		return ghResultMsg{ok: true, text: okText, url: url, refresh: refresh}
	}
}

func openURL(u string) error {
	start := func(name string, args ...string) error {
		c := exec.Command(name, args...)
		if err := c.Start(); err != nil {
			return err
		}
		go func() { _ = c.Wait() }()
		return nil
	}
	for _, name := range []string{"termux-open-url", "xdg-open"} {
		if p, err := exec.LookPath(name); err == nil {
			return start(p, u)
		}
	}
	if p, err := exec.LookPath("am"); err == nil {
		return start(p, "start", "-a", "android.intent.action.VIEW", "-d", u)
	}
	return errors.New("no browser opener found")
}

// ───────────────────────────── GitHub: actions ──────────────────────────

func ghCreateRepoCmd(token, name, desc string, private, readme bool) tea.Cmd {
	return func() tea.Msg {
		body := map[string]any{"name": name, "description": desc, "private": private, "auto_init": readme}
		var r ghRepo
		if err := ghCall(token, "POST", "/user/repos", body, &r); err != nil {
			return ghResultMsg{ok: false, text: err.Error(), kind: "create"}
		}
		return ghResultMsg{ok: true, text: "Repository created", url: r.HTMLURL, refresh: true, repo: &r, kind: "create"}
	}
}

func ghVisibilityCmd(token string, r ghRepo) tea.Cmd {
	return func() tea.Msg {
		err := ghCall(token, "PATCH", "/repos/"+r.FullName, map[string]any{"private": !r.Private}, nil)
		if err != nil {
			return ghResultMsg{ok: false, text: err.Error()}
		}
		return ghResultMsg{ok: true, text: "Visibility changed", refresh: true, kind: "back"}
	}
}

func ghDeleteCmd(token string, r ghRepo) tea.Cmd {
	return func() tea.Msg {
		if err := ghCall(token, "DELETE", "/repos/"+r.FullName, nil, nil); err != nil {
			return ghResultMsg{ok: false, text: err.Error()}
		}
		return ghResultMsg{ok: true, text: "Repository deleted", refresh: true, kind: "back"}
	}
}

type ghFile struct {
	rel, abs string
	size     int64
	exec     bool
}

// ghCollect expands the picked files and folders into a flat list of files.
func ghCollect(base string, picked []string) ([]ghFile, int, error) {
	var files []ghFile
	skipped := 0
	seen := map[string]bool{}
	add := func(abs string, info fs.FileInfo) {
		if seen[abs] {
			return
		}
		seen[abs] = true
		if info.Size() > ghMaxFileSize {
			skipped++
			return
		}
		rel, err := filepath.Rel(base, abs)
		if err != nil || strings.HasPrefix(rel, "..") {
			rel = filepath.Base(abs)
		}
		files = append(files, ghFile{rel: filepath.ToSlash(rel), abs: abs, size: info.Size(), exec: info.Mode()&0111 != 0})
	}
	for _, p := range picked {
		info, err := os.Lstat(p)
		if err != nil {
			continue
		}
		switch {
		case info.Mode()&os.ModeSymlink != 0:
			skipped++
		case info.IsDir():
			_ = filepath.WalkDir(p, func(path string, d fs.DirEntry, err error) error {
				if err != nil {
					return nil
				}
				if d.IsDir() {
					if ghSkipDirs[d.Name()] && path != p {
						return fs.SkipDir
					}
					return nil
				}
				fi, e := d.Info()
				if e != nil || !fi.Mode().IsRegular() {
					skipped++
					return nil
				}
				add(path, fi)
				if len(files) > ghMaxFiles {
					return errors.New("too many files")
				}
				return nil
			})
		case info.Mode().IsRegular():
			add(p, info)
		}
		if len(files) > ghMaxFiles {
			return nil, skipped, fmt.Errorf(tr("Too many files (max %d). Select fewer or split the upload."), ghMaxFiles)
		}
	}
	sort.Slice(files, func(i, j int) bool { return files[i].rel < files[j].rel })
	return files, skipped, nil
}

func ghSize(n int64) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("%d B", n)
	}
	div, exp := int64(unit), 0
	for x := n / unit; x >= unit; x /= unit {
		div *= unit
		exp++
	}
	return fmt.Sprintf("%.1f %ciB", float64(n)/float64(div), "KMGTPE"[exp])
}

// ghUploadCmd sends all files as one commit using the Git Data API.
func ghUploadCmd(a ghAuth, repo ghRepo, branch, message string, files []ghFile) tea.Cmd {
	return func() tea.Msg {
		say := func(s string) {
			if program != nil {
				program.Send(ghProgressMsg{text: s})
			}
		}
		fail := func(err error) tea.Msg { return ghResultMsg{ok: false, text: err.Error()} }
		tok, full := a.Token, repo.FullName
		defBranch := repo.DefaultBranch
		if defBranch == "" {
			defBranch = "main"
		}
		if branch == "" {
			branch = defBranch
		}
		type refResp struct {
			Object struct {
				Sha string `json:"sha"`
			} `json:"object"`
		}
		getRef := func(b string) (string, error) {
			var r refResp
			err := ghCall(tok, "GET", "/repos/"+full+"/git/ref/heads/"+b, nil, &r)
			return r.Object.Sha, err
		}

		say(tr("Preparing the repository…"))
		baseSha, err := getRef(branch)
		switch ghStatus(err) {
		case 0:
			if err != nil {
				return fail(err)
			}
		case 409: // empty repository: create the first commit through the contents API
			say(tr("Initialising an empty repository…"))
			data, e := os.ReadFile(files[0].abs)
			if e != nil {
				return fail(e)
			}
			put := map[string]string{"message": "Initial commit", "content": base64.StdEncoding.EncodeToString(data)}
			if e := ghCall(tok, "PUT", "/repos/"+full+"/contents/"+files[0].rel, put, nil); e != nil {
				return fail(e)
			}
			branch = defBranch
			if baseSha, err = getRef(branch); err != nil {
				return fail(err)
			}
		case 404: // new branch: start from the default branch
			dsha, e := getRef(defBranch)
			if e != nil {
				return fail(e)
			}
			mk := map[string]string{"ref": "refs/heads/" + branch, "sha": dsha}
			if e := ghCall(tok, "POST", "/repos/"+full+"/git/refs", mk, nil); e != nil {
				return fail(e)
			}
			baseSha = dsha
		default:
			return fail(err)
		}

		var base struct {
			Tree struct {
				Sha string `json:"sha"`
			} `json:"tree"`
		}
		if err := ghCall(tok, "GET", "/repos/"+full+"/git/commits/"+baseSha, nil, &base); err != nil {
			return fail(err)
		}

		shas := make([]string, len(files))
		errs := make([]error, len(files))
		var wg sync.WaitGroup
		var mu sync.Mutex
		done := 0
		sem := make(chan struct{}, 4)
		for i, f := range files {
			wg.Add(1)
			sem <- struct{}{}
			go func(i int, f ghFile) {
				defer wg.Done()
				defer func() { <-sem }()
				data, e := os.ReadFile(f.abs)
				if e != nil {
					errs[i] = e
					return
				}
				body := map[string]string{"content": base64.StdEncoding.EncodeToString(data), "encoding": "base64"}
				var out struct {
					Sha string `json:"sha"`
				}
				for try := 0; try < 2; try++ {
					if e = ghCall(tok, "POST", "/repos/"+full+"/git/blobs", body, &out); e == nil {
						break
					}
					time.Sleep(time.Second)
				}
				shas[i], errs[i] = out.Sha, e
				mu.Lock()
				done++
				n := done
				mu.Unlock()
				say(fmt.Sprintf("[%d/%d] %s", n, len(files), f.rel))
			}(i, f)
		}
		wg.Wait()
		for i, e := range errs {
			if e != nil {
				return fail(fmt.Errorf("%s: %v", files[i].rel, e))
			}
		}

		say(tr("Creating the commit…"))
		tree := make([]map[string]string, len(files))
		for i, f := range files {
			mode := "100644"
			if f.exec {
				mode = "100755"
			}
			tree[i] = map[string]string{"path": f.rel, "mode": mode, "type": "blob", "sha": shas[i]}
		}
		var newTree struct {
			Sha string `json:"sha"`
		}
		if err := ghCall(tok, "POST", "/repos/"+full+"/git/trees", map[string]any{"base_tree": base.Tree.Sha, "tree": tree}, &newTree); err != nil {
			return fail(err)
		}
		var commit struct {
			Sha string `json:"sha"`
		}
		cbody := map[string]any{"message": message, "tree": newTree.Sha, "parents": []string{baseSha}}
		if err := ghCall(tok, "POST", "/repos/"+full+"/git/commits", cbody, &commit); err != nil {
			return fail(err)
		}
		if err := ghCall(tok, "PATCH", "/repos/"+full+"/git/refs/heads/"+branch, map[string]any{"sha": commit.Sha}, nil); err != nil {
			return fail(err)
		}
		return ghResultMsg{ok: true, text: fmt.Sprintf(tr("Uploaded %d files to %s"), len(files), full), url: repo.HTMLURL + "/commit/" + commit.Sha, refresh: true}
	}
}

// ───────────────────────────── GitHub: state ────────────────────────────

const (
	ghHome = iota
	ghConnect
	ghRepoMenu
	ghPick
	ghDest
	ghFormMode
	ghConfirm
	ghBusy
)

type ghFormField struct {
	label, hint string
	buf         []rune
	options     []string
	idx         int
	secret      bool
}

type ghForm struct {
	id, title   string
	fields      []ghFormField
	cur, cursor int
}

type ghEntry struct {
	name  string
	isDir bool
}

type ghState struct {
	auth        ghAuth
	mode, back  int
	sel         int
	repos       []ghRepo
	loading     bool
	note        string
	noteOK      bool
	local       ghLocal
	repo        *ghRepo
	fixedRepo   bool
	form        *ghForm
	base, dir   string
	entries     []ghEntry
	picked      map[string]bool
	hidden      bool
	files       []ghFile
	total       int64
	skipped     int
	branch      string
	message     string
	afterCreate string
	log         []string
	running     bool
	hasResult   bool
	result      ghResultMsg
}

type ghRow struct {
	label, hint, act string
	repo             int
}

type ghPickRow struct {
	kind string
	e    ghEntry
}

func (m *model) ghDims() (int, string) {
	left := 2
	if m.width < 32 {
		left = 1
	}
	return max(12, m.width-left*2), strings.Repeat(" ", left)
}

func (m *model) ghNote(text string, ok bool) {
	m.gh.note, m.gh.noteOK = text, ok
}

func padTo(s string, n int) string {
	return s + strings.Repeat(" ", max(0, n-lipgloss.Width(s)))
}

func (m *model) isGitHubKey(msg tea.KeyMsg) bool {
	s := msg.String()
	switch s {
	case "alt+ctrl+g", "ctrl+alt+g", "alt+g", "alt+G":
		return true
	}
	return m.cfg.GithubKey != "" && s == m.cfg.GithubKey
}

// openGitHub shows the GitHub screen and starts loading account data.
func (m *model) openGitHub() tea.Cmd {
	if m.gh == nil {
		m.gh = &ghState{auth: loadGhAuth()}
	}
	g := m.gh
	m.screen = screenGitHub
	g.note, g.sel, g.form = "", 0, nil
	if g.auth.Token == "" {
		g.mode = ghConnect
		return ghLocalCmd(m.cwd)
	}
	g.mode = ghHome
	g.loading = true
	return tea.Batch(ghFetchUser(g.auth.Token), ghFetchRepos(g.auth.Token), ghLocalCmd(m.cwd))
}

func repoVisibility(r ghRepo) string {
	vis := tr("public")
	if r.Private {
		vis = tr("private")
	}
	if r.Stars > 0 {
		vis += fmt.Sprintf("  ★%d", r.Stars)
	}
	return vis
}

func (m *model) ghRows() []ghRow {
	g := m.gh
	switch g.mode {
	case ghConnect:
		return []ghRow{
			{"Connect with a token", "", "connect", -1},
			{"Open the token page in the browser", "", "opentoken", -1},
		}
	case ghHome:
		rows := []ghRow{
			{"Upload files or folders", "", "upload", -1},
			{"New repository", "", "newrepo", -1},
		}
		if g.local.ok && g.local.slug != "" {
			rows = append(rows, ghRow{"Commit and push this folder", "", "sync", -1}, ghRow{"Pull latest changes", "", "pull", -1})
		}
		if g.local.hasGit && (g.local.name == "" || g.local.email == "") {
			rows = append(rows, ghRow{"Set my git name and email", "", "identity", -1})
		}
		rows = append(rows, ghRow{"Refresh", "", "refresh", -1}, ghRow{"Disconnect GitHub", "", "disconnect", -1})
		for i, r := range g.repos {
			rows = append(rows, ghRow{r.Name, repoVisibility(r), "repo", i})
		}
		return rows
	case ghRepoMenu:
		vis := "Make it private"
		if g.repo != nil && g.repo.Private {
			vis = "Make it public"
		}
		return []ghRow{
			{"Open on GitHub", "", "browser", -1},
			{"Upload files here", "", "upload", -1},
			{"Clone into this folder", "", "clone", -1},
			{vis, "", "visibility", -1},
			{"Delete repository", "", "delete", -1},
		}
	case ghDest:
		rows := []ghRow{{"New repository", "", "newrepo", -1}}
		for i, r := range g.repos {
			rows = append(rows, ghRow{r.Name, repoVisibility(r), "repo", i})
		}
		return rows
	case ghConfirm:
		return []ghRow{{"Upload now", "", "go", -1}, {"Go back", "", "back", -1}}
	}
	return nil
}

func (m *model) ghStartForm(id, title string, fields []ghFormField, back int) {
	g := m.gh
	g.form = &ghForm{id: id, title: title, fields: fields, cursor: len(fields[0].buf)}
	g.back = back
	g.mode = ghFormMode
	g.note = ""
}

func (m *model) ghBack() {
	g := m.gh
	g.note = ""
	g.sel = 0
	switch g.mode {
	case ghRepoMenu:
		g.mode = ghHome
	case ghDest:
		g.mode = ghPick
	case ghConfirm:
		m.ghDetailsForm()
	default:
		m.screen = screenMain
	}
}

func (m *model) ghLoadDir() {
	g := m.gh
	g.entries = nil
	items, err := os.ReadDir(g.dir)
	if err != nil {
		m.ghNote(err.Error(), false)
		return
	}
	for _, e := range items {
		name := e.Name()
		if name == ".git" || (!g.hidden && strings.HasPrefix(name, ".")) {
			continue
		}
		isDir := e.IsDir()
		if e.Type()&os.ModeSymlink != 0 {
			if st, err := os.Stat(filepath.Join(g.dir, name)); err == nil && st.IsDir() {
				isDir = true
			}
		}
		g.entries = append(g.entries, ghEntry{name: name, isDir: isDir})
	}
	sort.SliceStable(g.entries, func(i, j int) bool {
		a, b := g.entries[i], g.entries[j]
		if a.isDir != b.isDir {
			return a.isDir
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
}

func (m *model) ghStartPick(back int) {
	g := m.gh
	g.back = back
	g.base, g.dir = m.cwd, m.cwd
	g.picked = map[string]bool{}
	g.note = ""
	g.mode = ghPick
	m.ghLoadDir()
	g.sel = m.ghFirstEntry()
}

func (m *model) ghPickRows() []ghPickRow {
	g := m.gh
	rows := []ghPickRow{{kind: "next"}}
	if g.dir != g.base {
		rows = append(rows, ghPickRow{kind: "up"})
	}
	for _, e := range g.entries {
		rows = append(rows, ghPickRow{kind: "entry", e: e})
	}
	return rows
}

// ghFirstEntry returns the row index of the first file or folder, so the
// cursor starts on something selectable rather than on the upload button.
func (m *model) ghFirstEntry() int {
	for i, r := range m.ghPickRows() {
		if r.kind == "entry" {
			return i
		}
	}
	return 0
}

func (m *model) ghDetailsForm() {
	g := m.gh
	branch := "main"
	if g.repo != nil && g.repo.DefaultBranch != "" {
		branch = g.repo.DefaultBranch
	}
	back := ghDest
	if g.fixedRepo {
		back = ghPick
	}
	m.ghStartForm("details", "Describe this upload", []ghFormField{
		{label: "Description of the changes", hint: "Shown as the commit message on GitHub.", buf: []rune("Upload from OpenMux")},
		{label: "Branch", hint: "Leave as is unless you know you need another branch.", buf: []rune(branch)},
	}, back)
	_ = branch
}

func (m *model) ghNewRepoForm(back int) {
	name := ghNameRE.FindString(filepath.Base(m.cwd))
	m.ghStartForm("newrepo", "New repository", []ghFormField{
		{label: "Repository name", hint: "Letters, numbers, dots, dashes and underscores.", buf: []rune(name)},
		{label: "Description", hint: "Optional. A short sentence about the project."},
		{label: "Visibility", options: []string{"private", "public"}},
		{label: "Add a README", options: []string{"yes", "no"}},
	}, back)
}

func (m *model) ghBusyStart() {
	g := m.gh
	g.mode = ghBusy
	g.running = true
	g.hasResult = false
	g.log = nil
	g.note = ""
}

func (m *model) ghAct(r ghRow) (tea.Model, tea.Cmd) {
	g := m.gh
	tok := g.auth.Token
	switch g.mode {
	case ghConnect:
		switch r.act {
		case "connect":
			m.ghStartForm("token", "Connect GitHub", []ghFormField{
				{label: "Personal access token", hint: "Paste the token you copied. In Termux, long-press the input and choose Paste.", secret: true},
			}, ghConnect)
		case "opentoken":
			if err := openURL("https://github.com/settings/tokens/new?scopes=repo,delete_repo&description=OpenMux"); err != nil {
				m.ghNote(tr("Could not open the browser. Visit github.com/settings/tokens/new"), false)
			} else {
				m.ghNote(tr("Opened in your browser"), true)
			}
		}
		return m, nil
	case ghRepoMenu:
		if g.repo == nil {
			return m, nil
		}
		switch r.act {
		case "browser":
			if err := openURL(g.repo.HTMLURL); err != nil {
				m.ghNote(g.repo.HTMLURL, false)
			} else {
				m.ghNote(tr("Opened in your browser"), true)
			}
		case "upload":
			g.fixedRepo = true
			m.ghStartPick(ghRepoMenu)
		case "clone":
			m.ghBusyStart()
			return m, ghGitCmd(m.cwd, tok, [][]string{{"clone", g.repo.CloneURL}}, "Cloned into this folder", g.repo.HTMLURL, false)
		case "visibility":
			m.ghBusyStart()
			return m, ghVisibilityCmd(tok, *g.repo)
		case "delete":
			m.ghStartForm("delete", "Delete repository", []ghFormField{
				{label: "Type the repository name to confirm", hint: "This permanently deletes " + g.repo.FullName + " from GitHub. It cannot be undone."},
			}, ghRepoMenu)
		}
		return m, nil
	case ghDest:
		if r.act == "newrepo" {
			g.afterCreate = "upload"
			m.ghNewRepoForm(ghDest)
			return m, nil
		}
		if r.act == "repo" && r.repo >= 0 && r.repo < len(g.repos) {
			rp := g.repos[r.repo]
			g.repo = &rp
			m.ghDetailsForm()
		}
		return m, nil
	case ghConfirm:
		if r.act == "go" {
			m.ghBusyStart()
			return m, ghUploadCmd(g.auth, *g.repo, g.branch, g.message, g.files)
		}
		m.ghBack()
		return m, nil
	}

	// home
	switch r.act {
	case "upload":
		g.repo, g.fixedRepo = nil, false
		m.ghStartPick(ghHome)
	case "newrepo":
		g.afterCreate = ""
		m.ghNewRepoForm(ghHome)
	case "sync":
		m.ghStartForm("sync", "Commit and push", []ghFormField{
			{label: "Description of the changes", hint: "Everything that changed in this folder is saved and sent to GitHub.", buf: []rune("Update from OpenMux")},
		}, ghHome)
	case "pull":
		m.ghBusyStart()
		return m, ghGitCmd(g.local.root, tok, [][]string{{"pull"}}, "Up to date", "", true)
	case "identity":
		name := g.auth.Name
		if name == "" {
			name = g.auth.Login
		}
		email := g.auth.Login + "@users.noreply.github.com"
		m.ghBusyStart()
		return m, ghGitCmd(m.cwd, tok, [][]string{{"config", "--global", "user.name", name}, {"config", "--global", "user.email", email}}, "Git name and email saved", "", true)
	case "refresh":
		g.loading = true
		m.ghNote("", true)
		return m, tea.Batch(ghFetchUser(tok), ghFetchRepos(tok), ghLocalCmd(m.cwd))
	case "disconnect":
		clearGhAuth()
		g.auth, g.repos, g.repo = ghAuth{}, nil, nil
		g.mode, g.sel = ghConnect, 0
		m.ghNote(tr("Disconnected. Your token was removed from this device."), true)
	case "repo":
		if r.repo >= 0 && r.repo < len(g.repos) {
			rp := g.repos[r.repo]
			g.repo = &rp
			g.mode, g.sel = ghRepoMenu, 0
			g.note = ""
		}
	}
	return m, nil
}

// ─────────────────────────────── GitHub: keys ───────────────────────────

func (m *model) handleGitHubKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	g := m.gh
	if g == nil {
		m.screen = screenMain
		return m, nil
	}
	if g.mode == ghFormMode {
		return m.ghFormKey(msg)
	}
	if m.isGitHubKey(msg) {
		m.screen = screenMain
		return m, nil
	}
	switch g.mode {
	case ghPick:
		return m.ghPickKey(msg)
	case ghBusy:
		return m.ghBusyKey(msg)
	}
	rows := m.ghRows()
	n := len(rows)
	g.sel = min(g.sel, max(0, n-1))
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC, tea.KeyLeft, tea.KeyBackspace:
		m.ghBack()
	case tea.KeyUp:
		if n > 0 {
			g.sel = (g.sel - 1 + n) % n
		}
		g.note = ""
	case tea.KeyDown, tea.KeyTab:
		if n > 0 {
			g.sel = (g.sel + 1) % n
		}
		g.note = ""
	case tea.KeyEnter, tea.KeyRight:
		if g.sel < n {
			return m.ghAct(rows[g.sel])
		}
	}
	return m, nil
}

func (m *model) ghBusyKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	g := m.gh
	if g.running {
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEnter, tea.KeyEsc, tea.KeyCtrlC:
		g.mode, g.sel, g.note = ghHome, 0, ""
		if g.auth.Token == "" {
			g.mode = ghConnect
		}
	case tea.KeyRunes:
		if strings.ToLower(string(msg.Runes)) == "o" && g.result.url != "" {
			if err := openURL(g.result.url); err != nil {
				m.ghNote(g.result.url, false)
			} else {
				m.ghNote(tr("Opened in your browser"), true)
			}
		}
	}
	return m, nil
}

func (m *model) ghEnterDir(p string) {
	g := m.gh
	g.dir = p
	m.ghLoadDir()
	g.sel = m.ghFirstEntry()
}

func (m *model) ghPickKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	g := m.gh
	rows := m.ghPickRows()
	n := len(rows)
	g.sel = min(g.sel, n-1)
	cur := rows[g.sel]
	toggle := func() {
		abs := filepath.Join(g.dir, cur.e.name)
		if g.picked[abs] {
			delete(g.picked, abs)
		} else {
			g.picked[abs] = true
		}
	}
	proceed := func() (tea.Model, tea.Cmd) {
		if len(g.picked) == 0 {
			m.ghNote(tr("Select at least one file or folder first."), false)
			return m, nil
		}
		g.note = ""
		if g.repo != nil && g.fixedRepo {
			m.ghDetailsForm()
		} else {
			g.mode, g.sel = ghDest, 0
		}
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		g.mode, g.sel, g.note = g.back, 0, ""
	case tea.KeyUp:
		g.sel = (g.sel - 1 + n) % n
		g.note = ""
	case tea.KeyDown, tea.KeyTab:
		g.sel = (g.sel + 1) % n
		g.note = ""
	case tea.KeyLeft, tea.KeyBackspace:
		if g.dir != g.base {
			m.ghEnterDir(filepath.Dir(g.dir))
		} else {
			g.mode, g.sel = g.back, 0
		}
	case tea.KeyRight:
		if cur.kind == "entry" && cur.e.isDir {
			m.ghEnterDir(filepath.Join(g.dir, cur.e.name))
		}
	case tea.KeyEnter, tea.KeySpace:
		switch cur.kind {
		case "up":
			m.ghEnterDir(filepath.Dir(g.dir))
		case "entry":
			toggle()
		case "next":
			return proceed()
		}
	case tea.KeyRunes:
		switch strings.ToLower(string(msg.Runes)) {
		case "u":
			return proceed()
		case "a":
			for _, e := range g.entries {
				g.picked[filepath.Join(g.dir, e.name)] = true
			}
		case "c":
			g.picked = map[string]bool{}
		case "h":
			g.hidden = !g.hidden
			m.ghLoadDir()
			g.sel = m.ghFirstEntry()
		}
	}
	return m, nil
}

func (m *model) ghFormKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	g := m.gh
	f := g.form
	fld := &f.fields[f.cur]
	move := func(d int) {
		f.cur = (f.cur + d + len(f.fields)) % len(f.fields)
		f.cursor = len(f.fields[f.cur].buf)
	}
	switch msg.Type {
	case tea.KeyEsc, tea.KeyCtrlC:
		g.mode, g.form, g.note = g.back, nil, ""
		g.sel = 0
	case tea.KeyUp:
		move(-1)
	case tea.KeyDown, tea.KeyTab:
		move(1)
	case tea.KeyEnter:
		if f.cur < len(f.fields)-1 {
			move(1)
		} else {
			return m.ghFormSubmit()
		}
	case tea.KeyLeft:
		if len(fld.options) > 0 {
			fld.idx = (fld.idx - 1 + len(fld.options)) % len(fld.options)
		} else if f.cursor > 0 {
			f.cursor--
		}
	case tea.KeyRight:
		if len(fld.options) > 0 {
			fld.idx = (fld.idx + 1) % len(fld.options)
		} else if f.cursor < len(fld.buf) {
			f.cursor++
		}
	case tea.KeyBackspace, tea.KeyCtrlH:
		if len(fld.options) == 0 && f.cursor > 0 {
			fld.buf = append(fld.buf[:f.cursor-1], fld.buf[f.cursor:]...)
			f.cursor--
		}
	case tea.KeyDelete:
		if len(fld.options) == 0 && f.cursor < len(fld.buf) {
			fld.buf = append(fld.buf[:f.cursor], fld.buf[f.cursor+1:]...)
		}
	case tea.KeyHome, tea.KeyCtrlA:
		f.cursor = 0
	case tea.KeyEnd, tea.KeyCtrlE:
		f.cursor = len(fld.buf)
	case tea.KeyCtrlU:
		if len(fld.options) == 0 {
			fld.buf, f.cursor = nil, 0
		}
	case tea.KeySpace, tea.KeyRunes:
		rs := msg.Runes
		if msg.Type == tea.KeySpace {
			rs = []rune{' '}
		}
		if len(fld.options) > 0 {
			if msg.Type == tea.KeySpace {
				fld.idx = (fld.idx + 1) % len(fld.options)
			}
		} else if len(fld.buf)+len(rs) <= 300 {
			fld.buf, f.cursor = insertRunes(fld.buf, f.cursor, rs)
		}
	}
	return m, nil
}

func (m *model) ghFormSubmit() (tea.Model, tea.Cmd) {
	g := m.gh
	f := g.form
	val := func(i int) string { return strings.TrimSpace(string(f.fields[i].buf)) }
	tok := g.auth.Token
	switch f.id {
	case "token":
		t := val(0)
		if t == "" {
			m.ghNote(tr("Paste your token first."), false)
			return m, nil
		}
		g.loading = true
		m.ghNote(tr("Checking your token…"), true)
		return m, ghFetchUser(t)
	case "newrepo":
		name := val(0)
		if !ghNameRE.MatchString(name) {
			m.ghNote(tr("Use only letters, numbers, dots, dashes and underscores in the name."), false)
			return m, nil
		}
		private := f.fields[2].idx == 0
		readme := f.fields[3].idx == 0
		g.form = nil
		m.ghBusyStart()
		return m, ghCreateRepoCmd(tok, name, val(1), private, readme)
	case "details":
		msgText, branch := val(0), val(1)
		if msgText == "" {
			m.ghNote(tr("Please describe the changes."), false)
			return m, nil
		}
		if !ghBranchRE.MatchString(branch) {
			m.ghNote(tr("The branch name is not valid."), false)
			return m, nil
		}
		var picked []string
		for p := range g.picked {
			picked = append(picked, p)
		}
		sort.Strings(picked)
		files, skipped, err := ghCollect(g.base, picked)
		if err != nil {
			m.ghNote(err.Error(), false)
			return m, nil
		}
		if len(files) == 0 {
			m.ghNote(tr("No uploadable files were found in your selection."), false)
			return m, nil
		}
		g.files, g.skipped, g.total = files, skipped, 0
		for _, x := range files {
			g.total += x.size
		}
		g.message, g.branch = msgText, branch
		g.form, g.mode, g.sel, g.note = nil, ghConfirm, 0, ""
	case "sync":
		text := val(0)
		if text == "" {
			m.ghNote(tr("Please describe the changes."), false)
			return m, nil
		}
		commit := []string{"commit", "-m", text}
		if g.local.name == "" || g.local.email == "" {
			name := g.auth.Name
			if name == "" {
				name = g.auth.Login
			}
			commit = append([]string{"-c", "user.name=" + name, "-c", "user.email=" + g.auth.Login + "@users.noreply.github.com"}, commit...)
		}
		steps := [][]string{{"add", "-A"}, commit, {"push", "-u", "origin", "HEAD"}}
		g.form = nil
		m.ghBusyStart()
		return m, ghGitCmd(g.local.root, tok, steps, "Pushed to GitHub", "https://github.com/"+g.local.slug, true)
	case "delete":
		if g.repo == nil || val(0) != g.repo.Name {
			m.ghNote(tr("The name does not match. Nothing was deleted."), false)
			return m, nil
		}
		g.form = nil
		m.ghBusyStart()
		return m, ghDeleteCmd(tok, *g.repo)
	}
	return m, nil
}

// ───────────────────────── GitHub: messages from workers ────────────────

func (m *model) ghOnUser(msg ghUserMsg) (tea.Model, tea.Cmd) {
	g := m.gh
	if g == nil {
		return m, nil
	}
	inTokenForm := g.mode == ghFormMode && g.form != nil && g.form.id == "token"
	if msg.err != nil {
		g.loading = false
		switch {
		case inTokenForm && ghStatus(msg.err) == 401:
			m.ghNote(tr("That token was not accepted. Check that you copied all of it."), false)
		case ghStatus(msg.err) == 401:
			clearGhAuth()
			g.auth, g.repos = ghAuth{}, nil
			g.mode, g.sel = ghConnect, 0
			m.ghNote(tr("Your token expired or was revoked. Connect again."), false)
		default:
			m.ghNote(msg.err.Error(), false)
		}
		return m, nil
	}
	g.auth = msg.auth
	saveGhAuth(g.auth)
	if inTokenForm {
		g.form, g.mode, g.sel = nil, ghHome, 0
		g.loading = true
		m.ghNote(tr("Connected as")+" "+g.auth.Login, true)
		return m, tea.Batch(ghFetchRepos(g.auth.Token), ghLocalCmd(m.cwd))
	}
	return m, nil
}

func (m *model) ghOnRepos(msg ghReposMsg) {
	g := m.gh
	if g == nil {
		return
	}
	g.loading = false
	if msg.err != nil {
		if ghStatus(msg.err) != 401 {
			m.ghNote(msg.err.Error(), false)
		}
		return
	}
	g.repos = msg.repos
}

func (m *model) ghOnResult(r ghResultMsg) (tea.Model, tea.Cmd) {
	g := m.gh
	if g == nil {
		return m, nil
	}
	g.running = false
	var cmds []tea.Cmd
	if r.kind == "create" && r.ok && r.repo != nil {
		g.repos = append([]ghRepo{*r.repo}, g.repos...)
		if g.afterCreate == "upload" {
			g.repo, g.afterCreate = r.repo, ""
			m.ghDetailsForm()
			return m, nil
		}
	}
	g.afterCreate = ""
	g.hasResult, g.result = true, r
	g.mode = ghBusy
	if r.refresh && g.auth.Token != "" {
		cmds = append(cmds, ghFetchRepos(g.auth.Token), ghLocalCmd(m.cwd))
	}
	return m, tea.Batch(cmds...)
}

// ───────────────────────────── GitHub: drawing ──────────────────────────

func (m *model) ghInfoRows(cw int, pad string) []string {
	g := m.gh
	kv := func(k, v string) string { return pad + sMuted.Render(padTo(tr(k), 14)) + v }
	acct := sSoft.Render(truncate(g.auth.Login, 24))
	if g.auth.Name != "" {
		acct += sMuted.Render("  " + truncate(g.auth.Name, 20))
	}
	id := sWarn.Render(tr("not set"))
	if g.local.name != "" || g.local.email != "" {
		id = sSoft.Render(truncate(strings.TrimSpace(g.local.name+" <"+g.local.email+">"), max(8, cw-16)))
	} else if !g.local.loaded {
		id = sMuted.Render("…")
	}
	var folder string
	switch l := g.local; {
	case !l.loaded:
		folder = sMuted.Render("…")
	case !l.hasGit:
		folder = sWarn.Render(tr("git is not installed (pkg install git)"))
	case !l.ok:
		folder = sMuted.Render(tr("not a git repository yet"))
	default:
		folder = sAccent.Render(truncate(l.branch, 16))
		if l.dirty > 0 {
			folder += " " + sWarn.Render("±"+strconv.Itoa(l.dirty))
		}
		if l.ahead > 0 {
			folder += " " + sOK.Render("↑"+strconv.Itoa(l.ahead))
		}
		if l.behind > 0 {
			folder += " " + sErr.Render("↓"+strconv.Itoa(l.behind))
		}
		if l.slug != "" {
			folder += sMuted.Render("  → ") + sSoft.Render(truncate(l.slug, max(8, cw-34)))
		} else {
			folder += sMuted.Render("  " + tr("no GitHub remote"))
		}
	}
	count := strconv.Itoa(len(g.repos))
	if g.loading {
		count += " …"
	}
	return []string{
		kv("Account", acct),
		kv("Git identity", id),
		kv("This folder", folder),
		kv("Repositories", sSoft.Render(count)),
	}
}

func (m *model) ghListRows(rows []ghRow, cw int, pad string, sections bool) ([]string, int) {
	g := m.gh
	var out []string
	selStart := 0
	prevRepo := false
	for i, r := range rows {
		if sections && r.act == "repo" && !prevRepo {
			out = append(out, "", pad+sDim.Render(tr("YOUR REPOSITORIES")))
		}
		prevRepo = r.act == "repo"
		lead, st := "  ", sSoft
		if i == g.sel {
			lead, st = sAccentB.Render("› "), sTextB
			selStart = len(out)
		}
		label := r.label
		if r.act != "repo" {
			label = tr(label)
		}
		left := lead + st.Render(truncate(label, max(4, cw-4-lipgloss.Width(r.hint))))
		out = append(out, pad+spread(left, sMuted.Render(r.hint), cw))
	}
	return out, selStart
}

func (m *model) ghPickBody(cw int, pad string) ([]string, int) {
	g := m.gh
	mode := m.cfg.FileIcons
	if mode == "off" {
		mode = "symbols"
	}
	var out []string
	selStart := 0
	for i, pr := range m.ghPickRows() {
		lead, st := "  ", sSoft
		if i == g.sel {
			lead, st = sAccentB.Render("› "), sTextB
			selStart = len(out)
		}
		switch pr.kind {
		case "up":
			out = append(out, pad+lead+st.Render(".."))
		case "next":
			label := fmt.Sprintf(tr("Upload selected (%d)  →  press u"), len(g.picked))
			style := sOKB
			if len(g.picked) == 0 {
				label, style = tr("Upload selected (nothing chosen yet)"), sMuted
			}
			out = append(out, pad+lead+style.Render(truncate(label, max(4, cw-2))))
		default:
			box := sMuted.Render("[ ]")
			if g.picked[filepath.Join(g.dir, pr.e.name)] {
				box = sOKB.Render("[x]")
			}
			glyph, cat := fileIcon(mode, pr.e.isDir, false, false, pr.e.name)
			name := pr.e.name
			if pr.e.isDir {
				name += "/"
			}
			out = append(out, pad+lead+box+" "+iconStyle(cat).Render(glyph)+" "+st.Render(truncate(name, max(4, cw-12))))
		}
	}
	return out, selStart
}

func (m *model) ghFormBody(cw int, pad string) []string {
	f := m.gh.form
	var body []string
	for i, fld := range f.fields {
		active := i == f.cur
		label := tr(fld.label)
		switch {
		case len(fld.options) > 0:
			val := tr(fld.options[fld.idx])
			if active {
				body = append(body, pad+sAccentB.Render("› ")+sTextB.Render(label)+"  "+wrapSel(val, true))
			} else {
				body = append(body, pad+"  "+sSoft.Render(label)+"  "+sAccent.Render(val))
			}
		case active:
			body = append(body, pad+sAccentB.Render("› ")+sTextB.Render(label))
			shown := fld.buf
			if fld.secret {
				shown = []rune(strings.Repeat("•", len(fld.buf)))
			}
			lines := limitRows(wrapInput(shown, f.cursor, cw-2, nil, m.cfg.Prompt), 4)
			for _, l := range strings.Split(renderInputBox(lines, cw, cAccent, false, boxFor(m.cfg.BorderStyle)), "\n") {
				body = append(body, pad+l)
			}
			if fld.hint != "" {
				for _, l := range wrapRunes(tr(fld.hint), cw-2) {
					body = append(body, pad+"  "+sMuted.Render(l))
				}
			}
		default:
			val := string(fld.buf)
			if fld.secret {
				val = strings.Repeat("•", len(fld.buf))
			}
			if val == "" {
				val = tr("(empty)")
			}
			body = append(body, pad+"  "+sSoft.Render(label)+"  "+sMuted.Render(truncate(val, max(4, cw-lipgloss.Width(label)-6))))
		}
	}
	return body
}

func (m *model) githubView() string {
	g := m.gh
	if g == nil {
		return "…"
	}
	cw, pad := m.ghDims()
	title := "GitHub"
	right := ""
	if g.auth.Login != "" {
		right = sMuted.Render(truncate(g.auth.Login, 18))
	}
	var top, body []string
	var hints []string
	selStart := 0
	wrap := func(st lipgloss.Style, text string) {
		for _, l := range wrapRunes(tr(text), cw) {
			top = append(top, pad+st.Render(l))
		}
	}

	switch g.mode {
	case ghHome:
		top = append(m.ghInfoRows(cw, pad), "")
		body, selStart = m.ghListRows(m.ghRows(), cw, pad, true)
		hints = []string{"↑↓ select · Enter open · Esc close", "Enter open · Esc close", "Esc close"}
	case ghConnect:
		top = []string{""}
		wrap(sSoft, "Connect your GitHub account to upload projects, create repositories and more, without typing git commands.")
		top = append(top, "")
		wrap(sMuted, "1. Choose “Open the token page”, scroll down and press “Generate token”.")
		wrap(sMuted, "2. Copy the token (it starts with ghp_).")
		wrap(sMuted, "3. Come back, choose “Connect with a token” and paste it.")
		top = append(top, "")
		body, selStart = m.ghListRows(m.ghRows(), cw, pad, false)
		hints = []string{"↑↓ select · Enter choose · Esc close", "Enter choose · Esc close", "Esc close"}
	case ghRepoMenu:
		title = "GitHub › " + g.repo.Name
		vis := tr("public")
		if g.repo.Private {
			vis = tr("private")
		}
		top = []string{"", pad + sSoft.Render(truncate(g.repo.FullName, cw)) + sMuted.Render("  "+vis)}
		if g.repo.Description != "" {
			for _, l := range wrapRunes(g.repo.Description, cw) {
				top = append(top, pad+sMuted.Render(l))
			}
		}
		top = append(top, "")
		body, selStart = m.ghListRows(m.ghRows(), cw, pad, false)
		hints = []string{"↑↓ select · Enter choose · Esc back", "Enter choose · Esc back", "Esc back"}
	case ghPick:
		title = "GitHub › " + tr("Choose files")
		top = []string{"", pad + sDim.Render(tr("FOLDER")) + "  " + sSoft.Render(tailTruncate(displayPath(g.dir), max(8, cw-10)))}
		if len(g.picked) > 0 {
			top = append(top, pad+sOKB.Render(fmt.Sprintf(tr("%d selected"), len(g.picked)))+sMuted.Render("  "+tr("Press u to upload")))
		} else {
			top = append(top, pad+sMuted.Render(tr("Tick items with Enter, then press u to upload.")))
		}
		top = append(top, "")
		body, selStart = m.ghPickBody(cw, pad)
		hints = []string{"Enter tick · → open folder · ← back · a all · u upload", "Enter tick · u upload · ← back", "u upload · Esc back"}
	case ghDest:
		title = "GitHub › " + tr("Destination")
		top = []string{""}
		wrap(sSoft, "Where should these files go?")
		top = append(top, "")
		body, selStart = m.ghListRows(m.ghRows(), cw, pad, false)
		hints = []string{"↑↓ select · Enter choose · Esc back", "Enter choose · Esc back", "Esc back"}
	case ghFormMode:
		title = "GitHub › " + tr(g.form.title)
		top = []string{""}
		body = m.ghFormBody(cw, pad)
		hints = []string{"Enter next · ↑↓ move · Esc cancel", "Enter next · Esc cancel", "Esc cancel"}
		if g.form.cur == len(g.form.fields)-1 {
			hints = []string{"Enter confirm · ↑↓ move · Esc cancel", "Enter confirm · Esc cancel", "Esc cancel"}
		}
	case ghConfirm:
		title = "GitHub › " + tr("Review")
		vis := tr("public")
		if g.repo.Private {
			vis = tr("private")
		}
		kv := func(k, v string) string { return pad + sMuted.Render(padTo(tr(k), 14)) + sSoft.Render(truncate(v, max(8, cw-16))) }
		top = []string{
			"",
			kv("Repository", g.repo.FullName+" ("+vis+")"),
			kv("Branch", g.branch),
			kv("Description", g.message),
			kv("Files", fmt.Sprintf("%d · %s", len(g.files), ghSize(g.total))),
		}
		if g.skipped > 0 {
			top = append(top, pad+sWarn.Render(fmt.Sprintf(tr("%d items skipped (links or files over 50 MB)"), g.skipped)))
		}
		top = append(top, "")
		for i, f := range g.files {
			if i >= 6 {
				top = append(top, pad+sMuted.Render(fmt.Sprintf("… +%d", len(g.files)-6)))
				break
			}
			top = append(top, pad+sMuted.Render("  "+truncate(f.rel, cw-2)))
		}
		top = append(top, "")
		body, selStart = m.ghListRows(m.ghRows(), cw, pad, false)
		hints = []string{"↑↓ select · Enter choose · Esc back", "Enter choose · Esc back", "Esc back"}
	case ghBusy:
		top = []string{""}
		switch {
		case g.running:
			frame := spinnerFrames[int(time.Now().UnixMilli()/120)%len(spinnerFrames)]
			top = append(top, pad+sAccentB.Render(frame)+" "+sTextB.Render(tr("Working…")))
			hints = []string{"Please wait…"}
		case g.hasResult && g.result.ok:
			top = append(top, pad+sOKB.Render("✓ ")+sTextB.Render(truncate(tr(g.result.text), cw-2)))
			hints = []string{"Enter done · o open on GitHub", "Enter done"}
		default:
			text := g.result.text
			top = append(top, pad+sErrB.Render("✗ ")+sTextB.Render(tr("Something went wrong")))
			for _, l := range wrapRunes(tr(text), cw-2) {
				top = append(top, pad+"  "+sErr.Render(l))
			}
			hints = []string{"Enter close"}
		}
		top = append(top, "")
		for _, l := range g.log {
			body = append(body, pad+sMuted.Render(truncate(l, cw)))
		}
		selStart = max(0, len(body)-1)
		if !g.running && g.hasResult && g.result.ok && g.result.url != "" {
			top = append(top, pad+sAccent.Render(truncate(g.result.url, cw)), "")
		}
	}

	// dock: note + hint
	var dock []string
	note := ""
	if g.note != "" {
		st := sWarn
		if g.noteOK {
			st = sOK
		}
		note = pad + st.Render(truncate(g.note, cw))
	}
	dock = append(dock, note)
	for i := range hints {
		hints[i] = tr(hints[i])
	}
	hint := ""
	if len(hints) > 0 {
		hint = hints[len(hints)-1]
		for _, h := range hints {
			if lipgloss.Width(h) <= cw {
				hint = h
				break
			}
		}
	}
	dock = append(dock, pad+sDim.Render(truncate(hint, cw)))

	head := []string{
		"",
		pad + spread(sAccentB.Render("◈")+" "+sTextB.Render(title), right, cw),
		pad + sLine.Render(strings.Repeat("─", cw)),
	}
	head = append(head, top...)
	avail := max(1, m.height-len(head)-len(dock))
	rows := append([]string(nil), head...)
	rows = append(rows, windowRows(body, selStart, avail)...)
	rows = append(rows, dock...)
	for i := range rows {
		rows[i] = paintRow(rows[i], m.width)
	}
	return strings.Join(rows, "\n")
}
