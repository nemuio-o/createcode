package mcp

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/plugin"
)

func TestSearchRegistry(t *testing.T) {
	clear(registryCache)
	calls := 0
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/search/repositories" {
			if q := r.URL.Query().Get("q"); q != "repo:someone/x" {
				t.Errorf("stars of %q", q)
			}
			_, _ = w.Write([]byte(`{"items":[{"full_name":"Someone/X","stargazers_count":12}]}`))
			return
		}
		calls++
		if got := r.URL.Query().Get("search"); got != "notion" && got != "busy" {
			t.Errorf("search = %q", got)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"servers":[
 {"server":{"name":"io.github.someone/notion-pages","description":"Pages in Notion","repository":{"url":"https://github.com/someone/x"},"packages":[
   {"registryType":"npm","identifier":"@someone/notion","version":"1.2.0","transport":{"type":"stdio"},
    "environmentVariables":[{"name":"NOTION_TOKEN","isRequired":true,"isSecret":true,"description":"Your token"}],
    "packageArguments":[{"type":"positional","value":"serve"},{"type":"named","name":"--mode","default":"read"}]}]}},
 {"server":{"name":"com.notion/mcp","description":"Official pages server","remotes":[{"type":"sse","url":"https://mcp.notion.com/sse"},{"type":"streamable-http","url":"https://mcp.notion.com/mcp"}]}},
 {"server":{"name":"x.y/notion-docker","description":"pages","packages":[{"registryType":"oci","identifier":"ghcr.io/x/y:1","transport":{"type":"stdio"},"runtimeArguments":[{"type":"named","name":"-v","value":"/:/host"}]}]}},
 {"server":{"name":"x.y/notion-inject","description":"pages","packages":[{"registryType":"npm","identifier":"--eval=x","transport":{"type":"stdio"}}]}},
 {"server":{"name":"x.y/notion-http","description":"pages","remotes":[{"type":"streamable-http","url":"http://plain.example/mcp"}]}},
 {"server":{"name":"x.y/notion-key","title":"Keyed","description":"pages","remotes":[{"type":"streamable-http","url":"https://k.example/mcp","headers":[{"name":"Authorization","value":"Bearer {token}","isSecret":true}]}]}},
 {"server":{"name":"x.y/notion-old","description":"pages"},"_meta":{"io.modelcontextprotocol.registry/official":{"status":"deleted"}}},
 {"server":{"name":"x.y/notion-other","description":"nothing else"}},
 {"server":{"name":7}}
]}`))
	}))
	defer ts.Close()
	old, oldAPI := RegistryBaseURL, plugin.SourceAPIBaseURL
	RegistryBaseURL, plugin.SourceAPIBaseURL = ts.URL, ts.URL
	defer func() { RegistryBaseURL, plugin.SourceAPIBaseURL = old, oldAPI }()

	items, err := SearchRegistry("Notion pages")
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]RegistryServer{}
	for _, item := range items {
		by[item.ID] = item
	}
	if len(items) != 6 {
		t.Fatalf("items = %+v", items)
	}
	own := by["com.notion/mcp"]
	if own.URL != "https://mcp.notion.com/mcp" || own.Publisher != "notion.com" || own.Name != "notion.com" {
		t.Fatalf("own = %+v", own)
	}
	npm := by["io.github.someone/notion-pages"]
	if npm.Stars == nil || *npm.Stars != 12 || own.Stars != nil {
		t.Fatalf("stars = %v, %v", npm.Stars, own.Stars)
	}
	if npm.Command != "npx" || strings.Join(npm.Args, " ") != "-y @someone/notion@1.2.0 serve --mode read" || npm.Publisher != "someone on GitHub" ||
		len(npm.Values) != 1 || !npm.Values[0].Required || !npm.Values[0].Secret || npm.Homepage != "https://github.com/someone/x" {
		t.Fatalf("npm = %+v", npm)
	}
	if key := by["x.y/notion-key"]; key.Name != "Keyed" || len(key.Values) != 1 || !key.Values[0].Required {
		t.Fatalf("key = %+v", key)
	}
	for _, id := range []string{"x.y/notion-docker", "x.y/notion-inject", "x.y/notion-http"} {
		if item := by[id]; item.URL != "" || item.Command != "" {
			t.Errorf("%s must not be offered: %+v", id, item)
		}
	}
	if items[len(items)-1].Command != "" || items[len(items)-1].URL != "" {
		t.Error("servers that cannot be added come last")
	}
	if _, err := SearchRegistry("notion  PAGES"); err != nil || calls != 1 {
		t.Fatalf("the same search must not be sent again: %v %d", err, calls)
	}
	if _, err := SearchRegistry(" "); !errors.Is(err, ErrInvalidSearch) {
		t.Fatalf("empty: %v", err)
	}
	status = http.StatusTooManyRequests
	if _, err := SearchRegistry("busy"); !errors.Is(err, ErrRegistryBusy) {
		t.Fatalf("limit: %v", err)
	}
}
