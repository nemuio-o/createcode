package config

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateSearchServicesConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config")
	t.Setenv("CREATECODE_USER_CONFIG", path)
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	return path
}

func TestNormalizeCustomSearchDefaultsAndValidation(t *testing.T) {
	valid := []struct {
		name string
		in   CustomSearch
		want CustomSearch
	}{
		{
			name: "json defaults",
			in:   CustomSearch{ID: "custom-a", Name: "A", URL: "https://Search.Example/", Format: "JSON"},
			want: CustomSearch{
				ID: "custom-a", Name: "A", URL: "https://search.example/", Format: "json",
				Method: "GET", QueryParam: "q", KeyIn: "header", KeyName: "Authorization",
				ResultsPath: "results", TitleField: "title", URLField: "url", SnippetField: "snippet",
			},
		},
		{
			name: "json top level array",
			in:   CustomSearch{Name: "A", URL: "https://x.example/search", Format: "json", ResultsPath: "."},
			want: CustomSearch{
				Name: "A", URL: "https://x.example/search", Format: "json",
				Method: "GET", QueryParam: "q", KeyIn: "header", KeyName: "Authorization",
				ResultsPath: ".", TitleField: "title", URLField: "url", SnippetField: "snippet",
			},
		},
		{
			name: "json dotted fields and query key",
			in: CustomSearch{
				Name: "A", URL: "https://x.example/search?engine=1", Format: "json",
				Method: "post", QueryParam: "query", KeyIn: "Query", KeyName: "api_key",
				ResultsPath: "data.items", TitleField: "a.b", URLField: "link.href", SnippetField: "meta.description",
			},
			want: CustomSearch{
				Name: "A", URL: "https://x.example/search?engine=1", Format: "json",
				Method: "POST", QueryParam: "query", KeyIn: "query", KeyName: "api_key",
				ResultsPath: "data.items", TitleField: "a.b", URLField: "link.href", SnippetField: "meta.description",
			},
		},
		{
			name: "searxng strips trailing search",
			in:   CustomSearch{Name: "S", URL: "https://sx.example/search/", Format: "searxng", Method: "POST", QueryParam: "q"},
			want: CustomSearch{Name: "S", URL: "https://sx.example", Format: "searxng"},
		},
		{
			name: "brave clears json fields",
			in:   CustomSearch{Name: "B", URL: "https://b.example/res/v1/web/search", Format: "brave", Method: "POST", ResultsPath: "x"},
			want: CustomSearch{Name: "B", URL: "https://b.example/res/v1/web/search", Format: "brave"},
		},
	}
	for _, c := range valid {
		t.Run(c.name, func(t *testing.T) {
			got, err := NormalizeCustomSearch(c.in)
			if err != nil {
				t.Fatalf("NormalizeCustomSearch: %v", err)
			}
			if got != c.want {
				t.Fatalf("got %+v, want %+v", got, c.want)
			}
		})
	}

	invalid := []struct {
		name string
		in   CustomSearch
		want string
	}{
		{"relative URL", CustomSearch{Name: "A", URL: "x.example", Format: "json"}, "HTTP or HTTPS"},
		{"credentials", CustomSearch{Name: "A", URL: "https://u:p@x.example", Format: "json"}, "credentials"},
		{"fragment", CustomSearch{Name: "A", URL: "https://x.example/#f", Format: "json"}, "fragment"},
		{"query on brave", CustomSearch{Name: "A", URL: "https://x.example/?q=1", Format: "brave"}, "query parameters"},
		{"key name in URL", CustomSearch{Name: "A", URL: "https://x.example/?token=1", Format: "json", KeyIn: "query", KeyName: "token"}, "key field"},
		{"query param in URL", CustomSearch{Name: "A", URL: "https://x.example/?q=1", Format: "json"}, "search text"},
		{"bad method", CustomSearch{Name: "A", URL: "https://x.example", Format: "json", Method: "PUT"}, "GET or POST"},
		{"bad keyIn", CustomSearch{Name: "A", URL: "https://x.example", Format: "json", KeyIn: "body"}, "header or query"},
		{"reserved header", CustomSearch{Name: "A", URL: "https://x.example", Format: "json", KeyIn: "header", KeyName: "Host"}, "cannot be used"},
		{"bad name", CustomSearch{Name: strings.Repeat("a", 61), URL: "https://x.example", Format: "json"}, "1 to 60"},
		{"newline name", CustomSearch{Name: "a\nb", URL: "https://x.example", Format: "json"}, "1 to 60"},
		{"bad format", CustomSearch{Name: "A", URL: "https://x.example", Format: "duck"}, "format must be"},
		{"bad id", CustomSearch{ID: "search-a", Name: "A", URL: "https://x.example", Format: "json"}, "id is invalid"},
	}
	for _, c := range invalid {
		t.Run(c.name, func(t *testing.T) {
			if _, err := NormalizeCustomSearch(c.in); err == nil || !strings.Contains(err.Error(), c.want) {
				t.Fatalf("error = %v, want %q", err, c.want)
			}
		})
	}
}

func TestCustomSearchesReadsOnlyUserConfigAndSkipsUnusable(t *testing.T) {
	path := isolateSearchServicesConfig(t)
	encoded, err := EncodeCustomSearches([]CustomSearch{
		{ID: "custom-good", Name: "Good", URL: "https://good.example", Format: "json"},
		{ID: "custom-bad", Name: "Bad", URL: "not-a-url", Format: "json"},
	})
	if err != nil {
		t.Fatal(err)
	}
	// A project file in the current tree must not add to the list.
	project := filepath.Join(t.TempDir(), ".createcode")
	if err := os.MkdirAll(project, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "config"), []byte(`search.custom = [{"id":"custom-project","name":"Project","url":"https://project.example","format":"json"}]`+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("search.custom = "+encoded+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	got := CustomSearches()
	if len(got) != 1 || got[0].ID != "custom-good" || got[0].Method != "GET" {
		t.Fatalf("custom searches = %+v, want only the normalized user entry", got)
	}
	if err := os.WriteFile(path, []byte("search.custom = not-json\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := CustomSearches(); len(got) != 0 {
		t.Fatalf("malformed JSON produced %+v", got)
	}
}

func TestDecodeCustomSearchesCapsTheList(t *testing.T) {
	items := make([]CustomSearch, 0, MaxCustomSearches+5)
	for i := 0; i < MaxCustomSearches+5; i++ {
		items = append(items, CustomSearch{
			ID:     "custom-" + string(rune('a'+i)),
			Name:   "S",
			URL:    "https://s" + string(rune('a'+i)) + ".example",
			Format: "json",
		})
	}
	raw, err := json.Marshal(items)
	if err != nil {
		t.Fatal(err)
	}
	if got := DecodeCustomSearches(string(raw)); len(got) != MaxCustomSearches {
		t.Fatalf("decoded %d entries, want %d", len(got), MaxCustomSearches)
	}
}

func TestCustomSearchSurvivesStorage(t *testing.T) {
	in, err := NormalizeCustomSearch(CustomSearch{ID: "custom-a", Name: "A", URL: "https://x.example/api%2Fv1/search/", Format: "json", ResultsPath: "."})
	if err != nil {
		t.Fatal(err)
	}
	if in.URL != "https://x.example/api%2Fv1/search/" {
		t.Fatalf("URL = %q, want it as written", in.URL)
	}
	raw, err := EncodeCustomSearches([]CustomSearch{in})
	if err != nil {
		t.Fatal(err)
	}
	out := DecodeCustomSearches(raw)
	if len(out) != 1 || out[0] != in {
		t.Fatalf("read back %+v, want %+v", out, in)
	}
}
