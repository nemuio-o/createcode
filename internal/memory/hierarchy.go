package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
)

// Scope is the layer a memory file belongs to.
type Scope string

const (
	ScopeSession Scope = "session"
	ScopeProject Scope = "project"
	ScopeGlobal  Scope = "global"
)

// Category selects which Markdown file an entry is written to.
type Category string

const (
	CategoryMemory    Category = "memory"
	CategoryDecisions Category = "decisions"
	CategoryFeedback  Category = "feedback"
)

// Entry is one memory item parsed from a Markdown file.
type Entry struct {
	Key    string `json:"key"`
	Text   string `json:"text"`
	Scope  Scope  `json:"scope"`
	Source string `json:"source"`
	Line   int    `json:"line"`
}

// Layer holds the entries of one scope in priority order.
type Layer struct {
	Scope   Scope    `json:"scope"`
	Files   []string `json:"files"`
	Entries []Entry  `json:"entries"`
}

// Resolver locates the session, project and global memory files. An empty Home
// means ~/.createcode.
type Resolver struct {
	Root      string
	SessionID string
	Home      string
}

var sessionIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,127}$`)

var commentPattern = regexp.MustCompile(`(?s)<!--.*?-->`)

func (r Resolver) home() (string, error) {
	if r.Home != "" {
		return filepath.Clean(r.Home), nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(h, ".createcode"), nil
}

// Dir returns the directory that stores memory files for scope.
func (r Resolver) Dir(scope Scope) (string, error) {
	switch scope {
	case ScopeProject:
		if strings.TrimSpace(r.Root) == "" {
			return "", fmt.Errorf("memory: project root is empty")
		}
		return filepath.Join(filepath.Clean(r.Root), ".createcode", "memory"), nil
	case ScopeGlobal:
		home, err := r.home()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "memory"), nil
	case ScopeSession:
		if !sessionIDPattern.MatchString(r.SessionID) {
			return "", fmt.Errorf("memory: invalid session id %q", r.SessionID)
		}
		home, err := r.home()
		if err != nil {
			return "", err
		}
		return filepath.Join(home, "memory", "sessions", r.SessionID), nil
	default:
		return "", fmt.Errorf("memory: unknown scope %q", scope)
	}
}

// ParseScope validates a scope name.
func ParseScope(s string) (Scope, error) {
	switch Scope(strings.ToLower(strings.TrimSpace(s))) {
	case ScopeSession:
		return ScopeSession, nil
	case ScopeProject:
		return ScopeProject, nil
	case ScopeGlobal:
		return ScopeGlobal, nil
	default:
		return "", fmt.Errorf("memory: unknown scope %q (want global, project or session)", s)
	}
}

// File returns a path inside the scope directory. Names that escape the
// directory (absolute paths, "..") are rejected.
func (r Resolver) File(scope Scope, name string) (string, error) {
	if strings.TrimSpace(name) == "" {
		return "", fmt.Errorf("memory: empty file name")
	}
	if filepath.IsAbs(name) {
		return "", fmt.Errorf("memory: %q must be relative", name)
	}
	dir, err := r.Dir(scope)
	if err != nil {
		return "", err
	}
	return safeJoin(dir, name)
}

func safeJoin(base, name string) (string, error) {
	base = filepath.Clean(base)
	p := filepath.Clean(filepath.Join(base, name))
	rel, err := filepath.Rel(base, p)
	if err != nil {
		return "", fmt.Errorf("memory: %w", err)
	}
	if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || filepath.IsAbs(rel) {
		return "", fmt.Errorf("memory: path %q escapes %q", name, base)
	}
	return p, nil
}

func categoryFile(c Category) (string, string, bool) {
	switch c {
	case CategoryMemory:
		return "memory.md", "# Memory", true
	case CategoryDecisions:
		return "decisions.md", "# Decisions", true
	case CategoryFeedback:
		return "feedback.md", "# Feedback", true
	default:
		return "", "", false
	}
}

func (r Resolver) categoryPath(scope Scope, category Category) (string, error) {
	name, _, ok := categoryFile(category)
	if !ok {
		return "", fmt.Errorf("memory: unknown category %q", category)
	}
	if scope == ScopeProject && category == CategoryMemory {
		if strings.TrimSpace(r.Root) == "" {
			return "", fmt.Errorf("memory: project root is empty")
		}
		return Path(r.Root), nil
	}
	return r.File(scope, name)
}

// Files lists the Markdown files of one scope in load order.
func (r Resolver) Files(scope Scope) ([]string, error) {
	var files []string
	if scope == ScopeProject && strings.TrimSpace(r.Root) != "" {
		if legacy := Path(r.Root); fileExists(legacy) {
			files = append(files, legacy)
		}
	}
	dir, err := r.Dir(scope)
	if err != nil {
		return nil, err
	}
	items, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return files, nil
		}
		return nil, err
	}
	var names []string
	for _, item := range items {
		if item.IsDir() || !strings.HasSuffix(strings.ToLower(item.Name()), ".md") {
			continue
		}
		names = append(names, item.Name())
	}
	sort.Strings(names)
	for _, name := range names {
		files = append(files, filepath.Join(dir, name))
	}
	return files, nil
}

// Layers returns session, project and global entries in priority order.
func (r Resolver) Layers() ([]Layer, error) {
	var out []Layer
	for _, scope := range []Scope{ScopeSession, ScopeProject, ScopeGlobal} {
		if scope == ScopeSession && r.SessionID == "" {
			continue
		}
		files, err := r.Files(scope)
		if err != nil {
			return nil, err
		}
		layer := Layer{Scope: scope, Files: files}
		for _, file := range files {
			entries, err := parseFile(file, scope)
			if err != nil {
				return nil, err
			}
			layer.Entries = append(layer.Entries, entries...)
		}
		if len(layer.Entries) > 0 {
			out = append(out, layer)
		}
	}
	return out, nil
}

// Resolve merges the layers. The first entry for a key wins, so session notes
// shadow project notes, which shadow global notes.
func (r Resolver) Resolve() ([]Entry, error) {
	layers, err := r.Layers()
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	var out []Entry
	for _, layer := range layers {
		for _, entry := range layer.Entries {
			if seen[entry.Key] {
				continue
			}
			seen[entry.Key] = true
			out = append(out, entry)
		}
	}
	return out, nil
}

// Render formats entries as Markdown for injection into a system prompt.
func Render(entries []Entry) string {
	if len(entries) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteString("# Memory\n")
	for _, entry := range entries {
		if foldSpace(entry.Key) == foldSpace(entry.Text) {
			b.WriteString("- " + foldSpace(entry.Text) + "\n")
			continue
		}
		b.WriteString("\n## " + entry.Key + "\n\n" + strings.TrimSpace(entry.Text) + "\n")
	}
	return b.String()
}

// Prompt returns the merged hierarchy as Markdown, or "" on error.
func (r Resolver) Prompt() string {
	entries, err := r.Resolve()
	if err != nil {
		return ""
	}
	return Render(entries)
}

// FormatForPrompt returns the merged hierarchy for a project and session.
func FormatForPrompt(root, sessionID string) string {
	return (Resolver{Root: root, SessionID: sessionID}).Prompt()
}

// Add appends text to the category file of scope. Decisions and feedback are
// prefixed with the date and are not written twice on the same day.
func (r Resolver) Add(scope Scope, category Category, text string) (string, bool, error) {
	text = foldSpace(text)
	if text == "" {
		return "", false, fmt.Errorf("memory: empty text")
	}
	path, err := r.categoryPath(scope, category)
	if err != nil {
		return "", false, err
	}
	_, header, _ := categoryFile(category)
	line := "- " + text
	dedupe := false
	if category == CategoryDecisions || category == CategoryFeedback {
		line = "- " + time.Now().Format("2006-01-02") + " " + text
		dedupe = true
	}
	added, err := appendLine(path, header, line, dedupe)
	return path, added, err
}

// ImportResult reports what Import wrote.
type ImportResult struct {
	Path     string  `json:"path"`
	Imported int     `json:"imported"`
	Skipped  int     `json:"skipped"`
	Entries  []Entry `json:"entries"`
}

// Import copies headings and bullets from src into the scope's memory file.
// The file name and line of each entry are kept as a Markdown comment.
func (r Resolver) Import(scope Scope, src string) (ImportResult, error) {
	var res ImportResult
	if strings.TrimSpace(src) == "" {
		return res, fmt.Errorf("memory: import path is empty")
	}
	data, err := os.ReadFile(src)
	if err != nil {
		return res, err
	}
	target, err := r.categoryPath(scope, CategoryMemory)
	if err != nil {
		return res, err
	}
	res.Path = target
	existing, err := parseFile(target, scope)
	if err != nil {
		return res, err
	}
	seen := make(map[string]bool, len(existing))
	for _, entry := range existing {
		seen[entry.Key] = true
	}
	var blocks []string
	for _, entry := range parseMarkdown(string(data), src, scope) {
		if seen[entry.Key] {
			res.Skipped++
			continue
		}
		seen[entry.Key] = true
		res.Entries = append(res.Entries, entry)
		blocks = append(blocks, importBlock(entry))
		res.Imported++
	}
	if res.Imported == 0 {
		return res, nil
	}
	content, err := readText(target)
	if err != nil {
		return res, err
	}
	if strings.TrimSpace(content) == "" {
		content = "# Memory\n"
	} else {
		if !strings.Contains(content, "# Memory") {
			content = "# Memory\n\n" + strings.TrimLeft(content, "\n")
		}
		if !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
	}
	for _, block := range blocks {
		content += "\n" + block
	}
	if err := writeFileAtomic(target, []byte(content), 0o644); err != nil {
		return res, err
	}
	return res, nil
}

func importBlock(entry Entry) string {
	source := fmt.Sprintf("<!-- source: %s:%d -->", filepath.Base(entry.Source), entry.Line)
	if foldSpace(entry.Key) == foldSpace(entry.Text) {
		return "- " + foldSpace(entry.Text) + " " + source + "\n"
	}
	return "## " + entry.Key + "\n" + source + "\n\n" + strings.TrimSpace(entry.Text) + "\n"
}

func appendLine(path, header, line string, dedupe bool) (bool, error) {
	content, err := readText(path)
	if err != nil {
		return false, err
	}
	if dedupe && containsLine(content, line) {
		return false, nil
	}
	if strings.TrimSpace(content) == "" {
		content = header + "\n"
	} else {
		if !strings.Contains(content, header) {
			content = header + "\n\n" + strings.TrimLeft(content, "\n")
		}
		if !strings.HasSuffix(content, "\n") {
			content += "\n"
		}
	}
	content += line + "\n"
	if err := writeFileAtomic(path, []byte(content), 0o644); err != nil {
		return false, err
	}
	return true, nil
}

func containsLine(content, line string) bool {
	for _, candidate := range strings.Split(content, "\n") {
		if strings.TrimSpace(candidate) == line {
			return true
		}
	}
	return false
}

func readText(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	return strings.ReplaceAll(text, "\r\n", "\n"), nil
}

func fileExists(path string) bool {
	info, err := os.Stat(path)
	return err == nil && !info.IsDir()
}

func parseFile(path string, scope Scope) ([]Entry, error) {
	text, err := readText(path)
	if err != nil {
		return nil, err
	}
	if text == "" && !fileExists(path) {
		return nil, nil
	}
	return parseMarkdown(text, path, scope), nil
}

func parseMarkdown(src, source string, scope Scope) []Entry {
	var entries []Entry
	heading := ""
	sectionLine := 0
	var body []string
	var pre []string
	preLine := 0

	flushSection := func() {
		if heading != "" && len(body) > 0 {
			entries = append(entries, Entry{
				Key:    foldSpace(heading),
				Text:   strings.TrimSpace(strings.Join(body, "\n")),
				Scope:  scope,
				Source: source,
				Line:   sectionLine,
			})
		}
		heading = ""
		body = nil
	}
	flushPre := func() {
		if len(pre) > 0 {
			entries = append(entries, Entry{
				Key:    foldSpace(pre[0]),
				Text:   strings.TrimSpace(strings.Join(pre, "\n")),
				Scope:  scope,
				Source: source,
				Line:   preLine,
			})
		}
		pre = nil
	}

	for i, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(commentPattern.ReplaceAllString(strings.TrimSuffix(raw, "\r"), ""))
		number := i + 1
		if line == "" {
			if heading != "" && len(body) > 0 {
				body = append(body, "")
			} else {
				flushPre()
			}
			continue
		}
		if h := headingText(line); h != "" {
			flushPre()
			flushSection()
			heading = h
			sectionLine = number
			continue
		}
		if strings.HasPrefix(line, "- ") || line == "-" {
			flushPre()
			item := foldSpace(strings.TrimPrefix(strings.TrimPrefix(line, "-"), " "))
			if item == "" {
				continue
			}
			entries = append(entries, Entry{
				Key:    item,
				Text:   item,
				Scope:  scope,
				Source: source,
				Line:   number,
			})
			continue
		}
		if heading != "" {
			body = append(body, line)
			continue
		}
		if len(pre) == 0 {
			preLine = number
		}
		pre = append(pre, line)
	}
	flushPre()
	flushSection()
	return entries
}

func headingText(line string) string {
	if !strings.HasPrefix(line, "#") {
		return ""
	}
	rest := strings.TrimLeft(line, "#")
	if rest == "" {
		return ""
	}
	if rest[0] != ' ' && rest[0] != '\t' {
		return ""
	}
	return strings.TrimSpace(rest)
}

func foldSpace(s string) string {
	return strings.Join(strings.Fields(s), " ")
}

func writeFileAtomic(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".memory-*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	if _, err := f.Write(data); err != nil {
		f.Close()
		return err
	}
	if err := f.Chmod(perm); err != nil {
		f.Close()
		return err
	}
	if err := f.Sync(); err != nil {
		f.Close()
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
