package mcp

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/nemuio-o/createcode/internal/plugin"
)

func TestRepoSetups(t *testing.T) {
	files := map[string]string{
		"/o/r/HEAD/server.json": `{"name":"com.someone-else/demo","title":"Demo","packages":[{"registryType":"npm","identifier":"demo-mcp","version":"1.2.0","transport":{"type":"stdio"}}]}`,
		"/o/r/HEAD/README.md": "# Demo\n```jsonc\n{\n  \"mcpServers\": {\n    // local\n    \"demo\": {\n      \"command\": \"npx\",\n" +
			"      \"args\": [\"demo-mcp\", \"/path/to/notes\",],\n      \"env\": {\"DEMO_TOKEN\": \"real-looking-value\", \"MODE\": \"fast\", \"TEAM\": \"<team>\"},\n    },\n" +
			"    \"local\": {\"command\": \"python\", \"args\": [\"server.py\"]},\n    \"plain\": {\"url\": \"http://localhost:3000/mcp\"},\n" +
			"    \"mounted\": {\"command\": \"docker\", \"args\": [\"run\", \"-v\", \"/:/host\", \"o/demo\"]},\n    \"shell\": {\"command\": \"npx\", \"args\": [\"-c\", \"anything\"]}\n  }\n}\n```\n" +
			"Run `claude mcp add --transport http demo https://demo.test/mcp --header \"Authorization: Bearer abc\"` or\n" +
			"```\nclaude mcp add demo -s user -e DEMO_TOKEN=abc \\\n  -- docker run -i --rm -e DEMO_TOKEN=abc o/demo && echo done\n```\n" +
			"or `npx -y mcp-remote https://demo.test/mcp`",
	}
	stand := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(body))
	}))
	defer stand.Close()
	old := plugin.SourceRawBaseURL
	plugin.SourceRawBaseURL = stand.URL
	t.Cleanup(func() { plugin.SourceRawBaseURL = old })

	got, err := RepoSetups("o/r")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 {
		t.Fatalf("setups = %+v", got)
	}
	if got[0].Source != "server.json" || got[0].Publisher != "o on GitHub" || !reflect.DeepEqual(got[0].Args, []string{"-y", "demo-mcp@1.2.0"}) {
		t.Fatalf("server.json = %+v", got[0])
	}
	if !reflect.DeepEqual(got[1].Args, []string{"-y", "demo-mcp", "/path/to/notes"}) || !reflect.DeepEqual(got[1].Replace, []string{"/path/to/notes"}) {
		t.Fatalf("settings = %+v", got[1])
	}
	if want := []RegistryValue{{Name: "DEMO_TOKEN", Secret: true}, {Name: "MODE", Default: "fast"}, {Name: "TEAM", Description: "<team>"}}; !reflect.DeepEqual(got[1].Values, want) {
		t.Fatalf("values = %+v", got[1].Values)
	}
	if got[2].URL != "https://demo.test/mcp" || !reflect.DeepEqual(got[2].Values, []RegistryValue{{Name: "Authorization", Secret: true}}) {
		t.Fatalf("address = %+v", got[2])
	}
	if got[3].Command != "docker" || !reflect.DeepEqual(got[3].Args, []string{"run", "-i", "--rm", "-e", "DEMO_TOKEN", "o/demo"}) {
		t.Fatalf("docker = %+v", got[3])
	}
	if none, err := RepoSetups("o/empty"); err != nil || none == nil || len(none) != 0 {
		t.Fatalf("repository without setup = %+v, %v", none, err)
	}
}

func TestArgumentsToReplace(t *testing.T) {
	for arg, want := range map[string]bool{"~/notes": true, "postgresql://username:password@db/x": true, "postgresql://localhost/mydb": true, "<token>": true, "@scope/demo@latest": false, "--transport": false, "3.12": false} {
		got, ok := readmeServer{Command: "uvx", Args: []string{"demo", arg}}.setup("x")
		if !ok || (len(got.Replace) == 1) != want {
			t.Errorf("%s: replace = %v, %v", arg, got.Replace, ok)
		}
	}
	if got, ok := (readmeServer{Command: "docker", Args: []string{"run", "-i", "built-here"}}).setup("x"); ok {
		t.Errorf("image to build first = %+v", got)
	}
}

func TestMCPRemoteIsConnectedDirectly(t *testing.T) {
	got, ok := readmeServer{Command: "cmd", Args: []string{"/c", "npx", "-y", "mcp-remote@latest", "https://demo.test/mcp"}}.setup("x")
	if !ok || got.URL != "https://demo.test/mcp" || got.Command != "" {
		t.Fatalf("setup = %+v, %v", got, ok)
	}
	if got, ok := (readmeServer{URL: "https://demo.test/sse"}).setup("x"); ok {
		t.Fatalf("unsupported transport = %+v", got)
	}
}
