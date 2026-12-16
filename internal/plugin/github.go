package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	pathpkg "path"
	"regexp"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"
)

// SourceAPIBaseURL is a variable so tests can point it at an httptest server.
var SourceAPIBaseURL = "https://api.github.com"

const (
	githubSearchMaxBytes   int64 = 4 << 20
	githubTreeMaxBytes     int64 = 32 << 20
	githubSkillMaxBytes    int64 = 256 << 10
	githubTimeout                = 20 * time.Second
	githubSearchCacheTime        = 10 * time.Minute
	githubSearchCacheMax         = 100
	githubSearchPerTopic         = 100 // the most GitHub gives for one search
	githubMaxSkills              = 300
	githubMaxDescriptions        = 60
	githubReadsAtOnce            = 8
	githubDescriptionRunes       = 400
)

var (
	ErrGitHubBusy        = errors.New("GitHub search limit reached")
	ErrGitHubUnreachable = errors.New("GitHub unreachable")
	ErrInvalidSearch     = errors.New("invalid search")
)

// EntrySkill marks a marketplace entry that is one skill folder rather than a
// plugin. It is installed as a plugin holding only that skill, so the approval,
// update and removal of plugins cover it too.
const EntrySkill = "skill"

// Owners mark their repositories with these; GitHub cannot search for any of
// several topics at once.
var githubTopics = map[string][]string{
	"plugins": {"claude-code-plugin"},
	"skills":  {"agent-skills", "claude-skills"},
	// Many well-known MCP servers carry no topic, so they are found by the word.
	"connections": {""},
}

type GitHubRepo struct {
	Repo        string `json:"repo"`
	Description string `json:"description"`
	Stars       int    `json:"stars"`
	UpdatedAt   string `json:"updatedAt"`
}

type githubSearchResult struct {
	at    time.Time
	items []GitHubRepo
}

// skillNameRE is the form a skill's name must have to be loaded.
var skillNameRE = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

var (
	githubSearchMu    sync.Mutex
	githubSearchCache = map[string]githubSearchResult{}
)

// searchWords keeps the words of a search and drops what GitHub would read as
// a filter, so a search always stays within the chosen topic.
func searchWords(raw string) string {
	return strings.Join(strings.FieldsFunc(raw, func(r rune) bool {
		return r <= ' ' || strings.ContainsRune(`:"'()<>\*`, r)
	}), " ")
}

// SearchGitHub finds public repositories that their owners marked as holding
// plugins or skills, or that name MCP. Nothing but the words is sent.
func SearchGitHub(kind, words string) ([]GitHubRepo, error) {
	topics, ok := githubTopics[kind]
	if !ok {
		return nil, fmt.Errorf("%w: kind must be connections, plugins or skills", ErrInvalidSearch)
	}
	if len(words) > 120 {
		return nil, fmt.Errorf("%w: at most 120 bytes", ErrInvalidSearch)
	}
	words = searchWords(words)
	if words == "" {
		return nil, fmt.Errorf("%w: enter a word to look for", ErrInvalidSearch)
	}
	key := kind + "\x00" + strings.ToLower(words)
	githubSearchMu.Lock()
	cached, hit := githubSearchCache[key]
	githubSearchMu.Unlock()
	if hit && time.Since(cached.at) < githubSearchCacheTime {
		return cached.items, nil
	}
	lists := make([][]GitHubRepo, 0, len(topics))
	for _, topic := range topics {
		list, err := searchGitHubTopic(topic, words)
		if err != nil {
			return nil, err
		}
		lists = append(lists, list)
	}
	items := mergeRepos(lists)
	githubSearchMu.Lock()
	if len(githubSearchCache) >= githubSearchCacheMax {
		clear(githubSearchCache)
	}
	githubSearchCache[key] = githubSearchResult{at: time.Now(), items: items}
	githubSearchMu.Unlock()
	return items, nil
}

func searchGitHubTopic(topic, words string) ([]GitHubRepo, error) {
	q := words + " topic:" + topic
	if topic == "" {
		q = words
		if !slices.Contains(strings.Fields(strings.ToLower(words)), "mcp") {
			q += " mcp"
		}
	}
	query := url.Values{"q": {q}, "per_page": {fmt.Sprint(githubSearchPerTopic)}}
	var doc struct {
		Items []struct {
			FullName    string `json:"full_name"`
			Description string `json:"description"`
			Stars       int    `json:"stargazers_count"`
			PushedAt    string `json:"pushed_at"`
			Archived    bool   `json:"archived"`
		} `json:"items"`
	}
	if err := getGitHubJSON("/search/repositories?"+query.Encode(), githubSearchMaxBytes, &doc); err != nil {
		return nil, err
	}
	out := make([]GitHubRepo, 0, len(doc.Items))
	for _, item := range doc.Items {
		_, _, display, err := ParseGitHubRepo(item.FullName)
		if err != nil || item.Archived {
			continue
		}
		out = append(out, GitHubRepo{Repo: display, Description: shorten(item.Description), Stars: item.Stars, UpdatedAt: item.PushedAt})
	}
	return out, nil
}

// RepoStars reads the stars of up to 100 repositories with one request. Those
// GitHub does not know are left out of the answer, whose keys are lower case.
func RepoStars(repos []string) (map[string]int, error) {
	var q strings.Builder
	for _, raw := range repos[:min(len(repos), githubSearchPerTopic)] {
		if _, _, display, err := ParseGitHubRepo(raw); err == nil {
			q.WriteString("repo:" + display + " ")
		}
	}
	out := map[string]int{}
	if q.Len() == 0 {
		return out, nil
	}
	var doc struct {
		Items []struct {
			FullName string `json:"full_name"`
			Stars    int    `json:"stargazers_count"`
		} `json:"items"`
	}
	query := url.Values{"q": {strings.TrimSpace(q.String())}, "per_page": {fmt.Sprint(githubSearchPerTopic)}}
	if err := getGitHubJSON("/search/repositories?"+query.Encode(), githubSearchMaxBytes, &doc); err != nil {
		return nil, err
	}
	for _, item := range doc.Items {
		out[strings.ToLower(item.FullName)] = item.Stars
	}
	return out, nil
}

// mergeRepos takes the best of each list in turn and names a repository once.
func mergeRepos(lists [][]GitHubRepo) []GitHubRepo {
	out := []GitHubRepo{}
	seen := map[string]bool{}
	for rank := 0; ; rank++ {
		more := false
		for _, list := range lists {
			if rank >= len(list) {
				continue
			}
			more = true
			if key := strings.ToLower(list[rank].Repo); !seen[key] {
				seen[key] = true
				out = append(out, list[rank])
			}
		}
		if !more {
			return out
		}
	}
}

func getGitHubJSON(path string, limit int64, v any) error {
	data, status, err := getLimited(SourceAPIBaseURL+path, SourceAPIBaseURL, limit, githubTimeout)
	switch {
	case err != nil:
		return fmt.Errorf("%w: %v", ErrGitHubUnreachable, err)
	case status == http.StatusForbidden || status == http.StatusTooManyRequests:
		return ErrGitHubBusy
	case status == http.StatusNotFound:
		return ErrMarketplaceNotFound
	case status != http.StatusOK:
		return fmt.Errorf("%w: unexpected status %d", ErrGitHubUnreachable, status)
	}
	if err := json.Unmarshal(data, v); err != nil {
		return fmt.Errorf("%w: unreadable answer", ErrGitHubUnreachable)
	}
	return nil
}

func shorten(s string) string {
	r := []rune(strings.Join(strings.Fields(s), " "))
	if len(r) > githubDescriptionRunes {
		return string(r[:githubDescriptionRunes-1]) + "…"
	}
	return string(r)
}

// ReadRepoFile reads one file of a public repository as it is now.
func ReadRepoFile(owner, repo, path string, limit int64) ([]byte, error) {
	base := SourceRawBaseURL + "/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/HEAD/"
	data, status, err := getLimited(base+escapeRefPath(path), SourceRawBaseURL, limit, githubTimeout)
	switch {
	case err != nil:
		return nil, fmt.Errorf("%w: %v", ErrGitHubUnreachable, err)
	case status == http.StatusNotFound:
		return nil, ErrMarketplaceNotFound
	case status == http.StatusForbidden || status == http.StatusTooManyRequests:
		return nil, ErrGitHubBusy
	case status != http.StatusOK:
		return nil, fmt.Errorf("%w: unexpected status %d", ErrGitHubUnreachable, status)
	}
	return data, nil
}

// PreviewGitHubRepo lists what a repository offers without saving anything.
func PreviewGitHubRepo(rawRepo string) (MarketplaceSource, error) {
	owner, repo, display, err := ParseGitHubRepo(rawRepo)
	if err != nil {
		return MarketplaceSource{}, err
	}
	name, ownerName, plugins, err := fetchSource(owner, repo, nil)
	if err != nil {
		return MarketplaceSource{}, err
	}
	return MarketplaceSource{ID: SourceID(owner, repo), Repo: display, Name: name, Owner: ownerName, UpdatedAt: time.Now().UTC(), Plugins: plugins}, nil
}

// fetchSource lists the plugins of a repository's marketplace file, and the
// plugins and skills found in its folders. before is what was known of it, kept
// when GitHub does not let the folders be listed right now.
func fetchSource(owner, repo string, before []MarketplacePlugin) (string, string, []MarketplacePlugin, error) {
	name, ownerName, listed, listErr := fetchMarketplace(owner, repo)
	if listErr != nil && !errors.Is(listErr, ErrMarketplaceNotFound) {
		return "", "", nil, listErr
	}
	found, err := findInRepo(owner, repo, listed, listErr == nil)
	if err != nil {
		if listErr != nil {
			return "", "", nil, err
		}
		found = nil
		taken := entryNames(listed)
		for _, p := range before {
			if p.Kind == EntrySkill && !taken[strings.ToLower(p.Name)] {
				found = append(found, p)
			}
		}
	}
	all := append(listed, found...)
	if len(all) == 0 && listErr != nil {
		return "", "", nil, ErrMarketplaceNotFound
	}
	if listErr != nil {
		name, ownerName = repo, owner
	}
	return name, ownerName, all, nil
}

func entryNames(entries []MarketplacePlugin) map[string]bool {
	names := make(map[string]bool, len(entries))
	for _, p := range entries {
		names[strings.ToLower(p.Name)] = true
	}
	return names
}

// findInRepo looks through the folders. With a marketplace file only skills are
// added, and none that already belongs to a plugin in it.
func findInRepo(owner, repo string, listed []MarketplacePlugin, hasList bool) ([]MarketplacePlugin, error) {
	var doc struct {
		Tree []struct {
			Path string `json:"path"`
			Type string `json:"type"`
			Mode string `json:"mode"`
		} `json:"tree"`
	}
	if err := getGitHubJSON("/repos/"+url.PathEscape(owner)+"/"+url.PathEscape(repo)+"/git/trees/HEAD?recursive=1", githubTreeMaxBytes, &doc); err != nil {
		return nil, err
	}
	full := owner + "/" + repo
	var plugins []MarketplacePlugin
	var pluginDirs []string
	for _, p := range listed {
		if p.Spec != nil && strings.EqualFold(p.Spec.Repo, full) && p.Spec.Path != "" {
			pluginDirs = append(pluginDirs, p.Spec.Path)
		}
	}
	taken := entryNames(listed)
	files := make([]string, 0, len(doc.Tree))
	for _, f := range doc.Tree {
		// 120000 is a symbolic link; its file holds only a path.
		if f.Type == "blob" && f.Mode != "120000" && !hiddenCopy(f.Path) {
			files = append(files, f.Path)
		}
	}
	// The shortest path first: copies of a skill tend to lie deeper.
	sort.SliceStable(files, func(i, j int) bool {
		a, b := strings.Count(files[i], "/"), strings.Count(files[j], "/")
		return a < b || a == b && files[i] < files[j]
	})
	entry := func(dir, kind string) (MarketplacePlugin, bool) {
		sub, err := cleanSubpath(dir, true)
		if err != nil {
			return MarketplacePlugin{}, false
		}
		name := pathpkg.Base(sub)
		if sub == "" {
			name = repo
		}
		key := strings.ToLower(name)
		if !validPluginName(name) || taken[key] {
			return MarketplacePlugin{}, false
		}
		taken[key] = true
		return MarketplacePlugin{Name: name, Author: owner, Kind: kind, Installable: true, Spec: &PluginSourceSpec{Repo: full, Path: sub}}, true
	}
	if !hasList {
		for _, f := range files {
			dir, ok := strings.CutSuffix("/"+f, "/.claude-plugin/plugin.json")
			if !ok {
				continue
			}
			if p, ok := entry(strings.TrimPrefix(dir, "/"), ""); ok {
				plugins = append(plugins, p)
				if p.Spec.Path != "" {
					pluginDirs = append(pluginDirs, p.Spec.Path)
				}
			}
		}
	}
	var skills []MarketplacePlugin
	for _, f := range files {
		dir, ok := strings.CutSuffix("/"+f, "/SKILL.md")
		if !ok || len(skills) >= githubMaxSkills {
			continue
		}
		dir = strings.TrimPrefix(dir, "/")
		if insideAny(dir, pluginDirs) {
			continue
		}
		if p, ok := entry(dir, EntrySkill); ok {
			skills = append(skills, p)
		}
	}
	readDescriptions(owner, repo, plugins, func(p MarketplacePlugin) string { return ".claude-plugin/plugin.json" }, func(p *MarketplacePlugin, data []byte) {
		var manifest struct {
			Description string `json:"description"`
			Version     string `json:"version"`
		}
		if json.Unmarshal(data, &manifest) == nil {
			p.Description, p.Version = shorten(manifest.Description), shorten(manifest.Version)
		}
	})
	readDescriptions(owner, repo, skills, func(p MarketplacePlugin) string { return "SKILL.md" }, func(p *MarketplacePlugin, data []byte) {
		meta := ReadSkillMeta(string(data))
		p.Description = shorten(meta.Description)
		if meta.HasName && !skillNameRE.MatchString(meta.Name) {
			p.Installable, p.Reason = false, "invalid skill name"
		}
	})
	return append(plugins, skills...), nil
}

// hiddenCopy reports paths not meant for use: under a dot folder, which holds
// copies made for other tools, or among tests. Claude's own folders count.
func hiddenCopy(path string) bool {
	for _, part := range strings.Split(path, "/") {
		switch part {
		case ".claude", ".claude-plugin":
		case "node_modules", "test", "tests", "testdata", "fixtures", "__tests__":
			return true
		default:
			if strings.HasPrefix(part, ".") {
				return true
			}
		}
	}
	return false
}

func insideAny(dir string, parents []string) bool {
	for _, parent := range parents {
		if dir == parent || strings.HasPrefix(dir, parent+"/") {
			return true
		}
	}
	return false
}

// readDescriptions fills in what the first entries say about themselves. One
// that cannot be read stays without a description.
func readDescriptions(owner, repo string, entries []MarketplacePlugin, file func(MarketplacePlugin) string, use func(*MarketplacePlugin, []byte)) {
	base := SourceRawBaseURL + "/" + url.PathEscape(owner) + "/" + url.PathEscape(repo) + "/HEAD/"
	slots := make(chan struct{}, githubReadsAtOnce)
	var wg sync.WaitGroup
	for i := range entries[:min(len(entries), githubMaxDescriptions)] {
		wg.Go(func() {
			slots <- struct{}{}
			defer func() { <-slots }()
			p := &entries[i]
			data, status, err := getLimited(base+escapeRefPath(pathpkg.Join(p.Spec.Path, file(*p))), SourceRawBaseURL, githubSkillMaxBytes, githubTimeout)
			if err == nil && status == http.StatusOK {
				use(p, data)
			}
		})
	}
	wg.Wait()
}
