package server

import (
	"encoding/json"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/diagnostics"
	"github.com/nemuio-o/createcode/internal/github"
	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/release"
	"github.com/nemuio-o/createcode/internal/rewind"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/share"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/worktree"
)

// TestOpenAPISchemasMatchStructs keeps the documented schemas aligned with the
// structs the server actually encodes and decodes.
func TestOpenAPISchemasMatchStructs(t *testing.T) {
	doc := loadOpenAPI(t)
	cases := map[string]any{
		"ShareMessage":           share.Message{},
		"ShareDiffFile":          share.DiffFile{},
		"ShareDiffSummary":       share.DiffSummary{},
		"ShareSnapshot":          share.Snapshot{},
		"ShareEntry":             share.Entry{},
		"ShareListResponse":      share.ListResponse{},
		"ShareCreateRequest":     share.CreateRequest{},
		"ShareCreateResponse":    share.CreateResponse{},
		"ShareRevokeResponse":    share.RevokeResponse{},
		"DiagnosticVersion":      diagnostics.Version{},
		"DiagnosticCheck":        diagnostics.Check{},
		"DiagnosticReport":       diagnostics.Report{},
		"QuestionOption":         tool.QuestionOption{},
		"Question":               tool.Question{},
		"PendingQuestion":        questionItem{},
		"QuestionsResponse":      questionsResponse{},
		"QuestionAnswerRequest":  questionAnswerRequest{},
		"QuestionAnswerResponse": questionAnswerResponse{},
		"UpdateEntry":            release.Entry{},
		"UpdatesResponse":        updatesResponse{},
		"CheckpointChange":       checkpoint.Change{},
		"RewindRequest":          rewindRequest{},
		"RewindResult":           rewind.Result{},
		"MCPRequest":             mcp.Request{},
		"MCPError":               mcp.RPCError{},
		"MCPResponse":            mcp.Response{},
		"Plan":                   session.Plan{},
		"PlanEvent":              session.PlanEvent{},
		"WorktreeStatusItem":     worktreeStatusItem{},
		"WorktreeStatusResponse": worktreeStatusResponse{},
		"WorktreeAncestryNode":   worktree.AncestryNode{},
		"WorktreeAncestryEdge":   worktree.AncestryEdge{},
		"WorktreeAncestryGraph":  worktree.AncestryGraph{},
	}
	cases["GitHubRelease"] = github.Release{}
	cases["GitHubReleaseListResponse"] = github.ReleaseListResponse{}
	cases["GitHubPR"] = github.PR{}
	cases["GitHubPRHistoryResponse"] = github.PRHistoryListResponse{}
	cases["RunAuditCheckSummary"] = runAuditCheckSummary{}
	cases["RunAuditEventSummary"] = runAuditEventSummary{}
	cases["RunAuditResultsResponse"] = runAuditResultsResponse{}

	for name, sample := range cases {
		raw, ok := doc.Components.Schemas[name]
		if !ok {
			t.Errorf("components.schemas.%s is missing", name)
			continue
		}
		var schema struct {
			Type       string                     `json:"type"`
			Properties map[string]json.RawMessage `json:"properties"`
			Required   []string                   `json:"required"`
		}
		if err := json.Unmarshal(raw, &schema); err != nil {
			t.Errorf("components.schemas.%s: %v", name, err)
			continue
		}
		if schema.Type != "object" {
			t.Errorf("components.schemas.%s type = %q, want object", name, schema.Type)
			continue
		}
		wantProperties, wantRequired := structJSONFields(reflect.TypeOf(sample))
		gotProperties := sortedKeys(schema.Properties)
		gotRequired := sortedCopy(schema.Required)
		if !slices.Equal(gotProperties, wantProperties) {
			t.Errorf("components.schemas.%s properties = %v, want %v", name, gotProperties, wantProperties)
		}
		if !slices.Equal(gotRequired, wantRequired) {
			t.Errorf("components.schemas.%s required = %v, want %v", name, gotRequired, wantRequired)
		}
	}
}

func TestGitHubPRsOpenAPIDocumentsBothResponseModes(t *testing.T) {
	doc := loadOpenAPI(t)
	operation, ok := doc.Paths["/api/v1/github/prs"]["get"]
	if !ok {
		t.Fatal("GET /api/v1/github/prs is missing")
	}
	var response struct {
		Content map[string]struct {
			Schema struct {
				OneOf []struct {
					Ref string `json:"$ref"`
				} `json:"oneOf"`
			} `json:"schema"`
		} `json:"content"`
	}
	if err := json.Unmarshal(operation.Responses["200"], &response); err != nil {
		t.Fatalf("decode PR list response: %v", err)
	}
	content, ok := response.Content["application/json"]
	if !ok {
		t.Fatal("PR response has no application/json content")
	}
	want := []string{"#/components/schemas/GitHubPRListResponse", "#/components/schemas/GitHubPRHistoryResponse"}
	got := make([]string, 0, len(content.Schema.OneOf))
	for _, item := range content.Schema.OneOf {
		got = append(got, item.Ref)
	}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("PR response oneOf = %v, want %v", got, want)
	}
}

func structJSONFields(t reflect.Type) ([]string, []string) {
	if t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	properties := make([]string, 0, t.NumField())
	required := make([]string, 0, t.NumField())
	for i := 0; i < t.NumField(); i++ {
		field := t.Field(i)
		if field.PkgPath != "" {
			continue
		}
		tag, ok := field.Tag.Lookup("json")
		if !ok {
			continue
		}
		name, options, _ := strings.Cut(tag, ",")
		if name == "" || name == "-" {
			continue
		}
		properties = append(properties, name)
		if !hasJSONOption(options, "omitempty") {
			required = append(required, name)
		}
	}
	sort.Strings(properties)
	sort.Strings(required)
	return properties, required
}

func hasJSONOption(options, want string) bool {
	for _, option := range strings.Split(options, ",") {
		if option == want {
			return true
		}
	}
	return false
}

func sortedKeys(values map[string]json.RawMessage) []string {
	keys := make([]string, 0, len(values))
	for key := range values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

func sortedCopy(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}
