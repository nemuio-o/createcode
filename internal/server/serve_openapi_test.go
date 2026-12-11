package server

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/apiroutes"
)

type openAPIDoc struct {
	OpenAPI string `json:"openapi"`
	Info    struct {
		Title   string `json:"title"`
		Version string `json:"version"`
	} `json:"info"`
	Paths map[string]map[string]struct {
		OperationID string                     `json:"operationId"`
		Summary     string                     `json:"summary"`
		Parameters  []openAPIParameter         `json:"parameters"`
		Responses   map[string]json.RawMessage `json:"responses"`
	} `json:"paths"`
	Components struct {
		Schemas         map[string]json.RawMessage `json:"schemas"`
		SecuritySchemes map[string]json.RawMessage `json:"securitySchemes"`
		Responses       map[string]json.RawMessage `json:"responses"`
	} `json:"components"`
}

type openAPIParameter struct {
	Name     string `json:"name"`
	In       string `json:"in"`
	Required bool   `json:"required"`
}

func loadOpenAPI(t *testing.T) openAPIDoc {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "docs", "openapi.json"))
	if err != nil {
		t.Fatalf("read docs/openapi.json: %v", err)
	}
	var doc openAPIDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("docs/openapi.json is not valid JSON: %v", err)
	}
	if doc.OpenAPI != "3.1.0" {
		t.Fatalf("openapi = %q, want 3.1.0", doc.OpenAPI)
	}
	if doc.Info.Title != "createcode serve API" {
		t.Fatalf("info.title = %q", doc.Info.Title)
	}
	if doc.Info.Version == "" {
		t.Fatal("info.version is empty")
	}
	if len(doc.Paths) == 0 {
		t.Fatal("paths is empty")
	}
	for _, name := range []string{"Problem", "Session", "Run"} {
		if _, ok := doc.Components.Schemas[name]; !ok {
			t.Fatalf("components.schemas.%s is missing", name)
		}
	}
	if _, ok := doc.Components.SecuritySchemes["bearerAuth"]; !ok {
		t.Fatal("components.securitySchemes.bearerAuth is missing")
	}
	var generic map[string]any
	if err := json.Unmarshal(raw, &generic); err != nil {
		t.Fatalf("docs/openapi.json is not valid JSON: %v", err)
	}
	for _, ref := range collectRefs(generic) {
		switch {
		case strings.HasPrefix(ref, "#/components/schemas/"):
			if _, ok := doc.Components.Schemas[strings.TrimPrefix(ref, "#/components/schemas/")]; !ok {
				t.Fatalf("dangling $ref: %s", ref)
			}
		case strings.HasPrefix(ref, "#/components/responses/"):
			if _, ok := doc.Components.Responses[strings.TrimPrefix(ref, "#/components/responses/")]; !ok {
				t.Fatalf("dangling $ref: %s", ref)
			}
		}
	}
	return doc
}

func collectRefs(v any) []string {
	var refs []string
	switch x := v.(type) {
	case map[string]any:
		for k, child := range x {
			if k == "$ref" {
				if s, ok := child.(string); ok {
					refs = append(refs, s)
				}
				continue
			}
			refs = append(refs, collectRefs(child)...)
		}
	case []any:
		for _, child := range x {
			refs = append(refs, collectRefs(child)...)
		}
	}
	return refs
}

// TestOpenAPISync fails when the spec and the route table drift apart.
func TestOpenAPISync(t *testing.T) {
	doc := loadOpenAPI(t)

	spec := map[string]bool{}
	for path, ops := range doc.Paths {
		if !strings.HasPrefix(path, "/") {
			t.Fatalf("path %q must start with /", path)
		}
		for method := range ops {
			spec[strings.ToUpper(method)+" "+path] = true
		}
	}

	table := map[string]bool{}
	for _, r := range apiroutes.Routes() {
		key := r.Method + " " + r.Path
		if table[key] {
			t.Fatalf("duplicate route in table: %s", key)
		}
		table[key] = true
	}

	for key := range table {
		if !spec[key] {
			t.Errorf("route missing from docs/openapi.json: %s", key)
		}
	}
	for key := range spec {
		if !table[key] {
			t.Errorf("docs/openapi.json documents a route that is not registered: %s", key)
		}
	}

	paths := map[string]bool{}
	ids := map[string]string{}
	for path, ops := range doc.Paths {
		for method, op := range ops {
			key := strings.ToUpper(method) + " " + path
			if op.OperationID == "" {
				t.Errorf("%s has no operationId", key)
			} else if prev, ok := ids[op.OperationID]; ok {
				t.Errorf("duplicate operationId %q for %s and %s", op.OperationID, prev, key)
			} else {
				ids[op.OperationID] = key
			}
			if op.Summary == "" {
				t.Errorf("%s has no summary", key)
			}
			if len(op.Responses) == 0 {
				t.Errorf("%s has no responses", key)
			}
			if _, ok := op.Responses["401"]; !ok && path != "/ui" && path != "/api/v1/ui/login" {
				t.Errorf("%s has no 401 response", key)
			}
			declared := map[string]bool{}
			for _, p := range op.Parameters {
				if p.In == "path" {
					declared[p.Name] = true
					if !p.Required {
						t.Errorf("%s path parameter %q must be required", key, p.Name)
					}
				}
			}
			for _, part := range strings.Split(path, "/") {
				if strings.HasPrefix(part, "{") && strings.HasSuffix(part, "}") {
					name := strings.Trim(part, "{}")
					if !declared[name] {
						t.Errorf("%s does not declare path parameter %q", key, name)
					}
				}
			}
			paths[path] = true
		}
	}
	if len(paths) != len(doc.Paths) {
		t.Fatalf("path count mismatch")
	}
}

// TestRouteTableMatchesRegistration compares Routes() with the patterns the
// serve mux actually registers, so adding a handler without documenting it
// fails here.
func TestRouteTableMatchesRegistration(t *testing.T) {
	mux := apiroutes.NewMux()
	(&server{}).registerRoutes(mux)

	registered := map[string]bool{}
	for _, p := range mux.Patterns() {
		if registered[p] {
			t.Fatalf("pattern registered twice: %s", p)
		}
		registered[p] = true
	}

	table := map[string]bool{}
	for _, r := range apiroutes.Routes() {
		table[r.Path] = true
	}

	for path := range table {
		if !registered[path] {
			t.Errorf("Routes() lists %s but the mux does not register it", path)
		}
	}
	for path := range registered {
		if !table[path] {
			t.Errorf("mux registers %s but Routes() does not list it", path)
		}
	}
}
