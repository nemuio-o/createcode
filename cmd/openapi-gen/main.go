package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"sort"
	"strings"

	"github.com/nemuio-o/createcode/internal/apiroutes"
)

const (
	apiVersion    = "0.0.3"
	defaultOutput = "docs/openapi.json"
)

type spec struct {
	OpenAPI    string                `json:"openapi"`
	Info       info                  `json:"info"`
	Servers    []server              `json:"servers"`
	Tags       []tag                 `json:"tags"`
	Security   []map[string][]string `json:"security"`
	Paths      map[string]pathItem   `json:"paths"`
	Components components            `json:"components"`
}

type info struct {
	Title       string `json:"title"`
	Version     string `json:"version"`
	Description string `json:"description"`
}

type server struct {
	URL         string `json:"url"`
	Description string `json:"description"`
}

type tag struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
}

type pathItem map[string]operation

type operation struct {
	Tags        []string               `json:"tags"`
	OperationID string                 `json:"operationId"`
	Summary     string                 `json:"summary"`
	Description string                 `json:"description,omitempty"`
	Security    *[]map[string][]string `json:"security,omitempty"`
	Parameters  []parameter            `json:"parameters,omitempty"`
	RequestBody *requestBody           `json:"requestBody,omitempty"`
	Responses   map[string]response    `json:"responses"`
}

type parameter struct {
	Name        string         `json:"name"`
	In          string         `json:"in"`
	Required    bool           `json:"required,omitempty"`
	Description string         `json:"description,omitempty"`
	Schema      map[string]any `json:"schema"`
}

type requestBody struct {
	Required bool                 `json:"required"`
	Content  map[string]mediaType `json:"content"`
}

type mediaType struct {
	Schema map[string]any `json:"schema"`
}

type response struct {
	Description string               `json:"description"`
	Content     map[string]mediaType `json:"content,omitempty"`
}

type components struct {
	SecuritySchemes map[string]any      `json:"securitySchemes"`
	Schemas         map[string]any      `json:"schemas"`
	Responses       map[string]response `json:"responses"`
}

type opDetail struct {
	summary        string
	description    string
	params         []parameter
	body           *requestBody
	successCode    string
	successType    string
	successSchema  string
	successContent map[string]map[string]any
	extras         []string
}

func main() {
	out := flag.String("out", defaultOutput, "output path")
	flag.Parse()

	s := build()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	data = append(data, '\n')
	if err := os.WriteFile(*out, data, 0o644); err != nil {
		log.Fatal(err)
	}
	fmt.Printf("wrote %s (%d paths, %d operations)\n", *out, len(s.Paths), countOps(s.Paths))
}

func countOps(paths map[string]pathItem) int {
	n := 0
	for _, item := range paths {
		n += len(item)
	}
	return n
}

func build() spec {
	s := spec{
		OpenAPI: "3.1.0",
		Info: info{
			Title:   "createcode serve API",
			Version: apiVersion,
			Description: "HTTP API exposed by `createcode serve`. Errors use RFC 9457 " +
				"problem+json. Mutating POSTs may require the Idempotency-Key header.",
		},
		Servers:  []server{{URL: "http://127.0.0.1:8090", Description: "Default loopback listener"}},
		Security: []map[string][]string{{"bearerAuth": {}}, {"uiSessionCookie": {}}},
		Paths:    map[string]pathItem{},
		Components: components{
			SecuritySchemes: securitySchemes(),
			Schemas:         schemas(),
			Responses:       commonResponses(),
		},
	}

	details := operations()

	for _, route := range apiroutes.Routes() {
		item := s.Paths[route.Path]
		if item == nil {
			item = pathItem{}
			s.Paths[route.Path] = item
		}
		key := route.Method + " " + route.Path
		d := details[key]
		op := operation{
			Tags:        []string{tagFor(route.Path)},
			OperationID: operationID(route.Method, route.Path),
			Summary:     d.summary,
			Description: d.description,
			Parameters:  withPathParams(route.Path, d.params),
			RequestBody: d.body,
			Responses:   responsesFor(d),
		}
		if op.Summary == "" {
			op.Summary = route.Method + " " + route.Path
		}
		if route.Public {
			empty := []map[string][]string{}
			op.Security = &empty
		}
		item[strings.ToLower(route.Method)] = op
	}

	seen := map[string]string{}
	for _, route := range apiroutes.Routes() {
		op := s.Paths[route.Path][strings.ToLower(route.Method)]
		if prev, ok := seen[op.OperationID]; ok {
			panic("duplicate operationId " + op.OperationID + " for " + prev)
		}
		seen[op.OperationID] = keyOf(route)
	}

	s.Tags = buildTags(s.Paths)
	sort.Slice(s.Tags, func(i, j int) bool { return s.Tags[i].Name < s.Tags[j].Name })
	return s
}

func keyOf(r apiroutes.Route) string { return r.Method + " " + r.Path }

func buildTags(paths map[string]pathItem) []tag {
	set := map[string]bool{}
	for p := range paths {
		set[tagFor(p)] = true
	}
	out := make([]tag, 0, len(set))
	for name := range set {
		out = append(out, tag{Name: name})
	}
	return out
}

func tagFor(path string) string {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if path == "/health" {
		return "health"
	}
	if path == "/ui" {
		return "ui"
	}
	if len(parts) >= 3 && parts[0] == "api" && parts[1] == "v1" {
		return parts[2]
	}
	return "default"
}

func operationID(method, path string) string {
	var b strings.Builder
	b.WriteString(strings.ToLower(method))
	for _, part := range strings.Split(strings.Trim(path, "/"), "/") {
		part = strings.Trim(part, "{}")
		for _, word := range strings.FieldsFunc(part, func(r rune) bool {
			return r == '-' || r == '_' || r == '.'
		}) {
			if word == "" {
				continue
			}
			b.WriteString(strings.ToUpper(word[:1]) + word[1:])
		}
	}
	return b.String()
}

func withPathParams(path string, declared []parameter) []parameter {
	have := map[string]bool{}
	for _, p := range declared {
		have[p.In+" "+p.Name] = true
	}
	out := append([]parameter{}, declared...)
	for _, part := range strings.Split(path, "/") {
		if !strings.HasPrefix(part, "{") || !strings.HasSuffix(part, "}") {
			continue
		}
		name := strings.Trim(part, "{}")
		if have["path "+name] {
			continue
		}
		out = append(out, parameter{
			Name:     name,
			In:       "path",
			Required: true,
			Schema:   map[string]any{"type": "string"},
		})
	}
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].In != out[j].In {
			return out[i].In == "path"
		}
		return false
	})
	return out
}

var errorCodes = []struct{ code, component, description string }{
	{"401", "Unauthorized", "Missing or invalid bearer token"},
	{"403", "Forbidden", "The token lacks the required scope, or the origin is not allowed"},
	{"405", "MethodNotAllowed", "The method is not supported by this endpoint"},
	{"429", "TooManyRequests", "Per-subject rate limit exceeded"},
	{"500", "InternalServerError", "Unexpected server failure"},
}

func responsesFor(d opDetail) map[string]response {
	code := d.successCode
	if code == "" {
		code = "200"
	}
	contentType := d.successType
	if contentType == "" {
		contentType = "application/json"
	}
	var success response
	success.Description = "Success"
	if code != "204" {
		if len(d.successContent) > 0 {
			success.Content = make(map[string]mediaType, len(d.successContent))
			for media, schema := range d.successContent {
				success.Content[media] = mediaType{Schema: schema}
			}
		} else {
			schema := map[string]any{"$ref": "#/components/schemas/" + d.successSchema}
			if d.successSchema == "" {
				schema = map[string]any{"type": "object", "additionalProperties": true}
			}
			success.Content = map[string]mediaType{contentType: {Schema: schema}}
		}
	}
	out := map[string]response{code: success}
	for _, code := range d.extras {
		out[code] = responseRef(code)
	}
	for _, e := range errorCodes {
		if _, ok := out[e.code]; !ok {
			out[e.code] = responseRef(e.code)
		}
	}
	return out
}

func responseRef(code string) response {
	name := extras[code]
	if name == "" {
		for _, e := range errorCodes {
			if e.code == code {
				name = e.component
			}
		}
	}
	if name == "" {
		name = "Error"
	}
	return response{Description: responseDescriptions[name], Content: map[string]mediaType{
		"application/problem+json": {Schema: ref("Problem")},
	}}
}

var responseDescriptions = map[string]string{
	"BadRequest":           "Malformed request",
	"Unauthorized":         "Missing or invalid credentials",
	"Forbidden":            "Insufficient scope or disallowed origin",
	"NotFound":             "Resource not found",
	"MethodNotAllowed":     "Method not supported by the endpoint",
	"Conflict":             "Conflicting state or in-flight request",
	"Gone":                 "Share link expired",
	"PreconditionFailed":   "If-Match validator does not match",
	"PreconditionRequired": "If-Match header is required",
	"UnprocessableEntity":  "Request failed semantic validation",
	"TooManyRequests":      "Rate limit exceeded",
	"InternalServerError":  "Unexpected server failure",
	"PayloadTooLarge":      "Request body exceeds the endpoint limit",
	"NotImplemented":       "Feature unavailable in this server configuration",
	"ServiceUnavailable":   "Server busy or safety record unavailable",
	"Error":                "Error",
}

var extras = map[string]string{
	"400": "BadRequest",
	"404": "NotFound",
	"409": "Conflict",
	"410": "Gone",
	"412": "PreconditionFailed",
	"413": "PayloadTooLarge",
	"422": "UnprocessableEntity",
	"428": "PreconditionRequired",
	"501": "NotImplemented",
	"503": "ServiceUnavailable",
}

func securitySchemes() map[string]any {
	return map[string]any{
		"bearerAuth": map[string]any{
			"type":        "http",
			"scheme":      "bearer",
			"description": "Token from CREATECODE_TOKEN or a stored API token. HTTP Basic is not accepted.",
		},
		"uiSessionCookie": map[string]any{
			"type":        "apiKey",
			"in":          "cookie",
			"name":        "createcode_session",
			"description": "Session cookie set by POST /api/v1/ui/login after a token check. Mutations require X-CreateCode-CSRF.",
		},
	}
}

func commonResponses() map[string]response {
	problem := func(desc string) response {
		return response{Description: desc, Content: map[string]mediaType{
			"application/problem+json": {Schema: ref("Problem")},
		}}
	}
	return map[string]response{
		"BadRequest":           problem("Malformed request"),
		"Unauthorized":         problem("Missing or invalid credentials"),
		"Forbidden":            problem("Insufficient scope or disallowed origin"),
		"NotFound":             problem("Resource not found"),
		"MethodNotAllowed":     problem("Method not supported by the endpoint"),
		"Conflict":             problem("Conflicting state or in-flight request"),
		"Gone":                 problem("Share link expired"),
		"PreconditionFailed":   problem("If-Match validator does not match"),
		"PreconditionRequired": problem("If-Match header is required"),
		"PayloadTooLarge":      problem("Request or selected input exceeds the endpoint limit"),
		"UnprocessableEntity":  problem("Request failed semantic validation"),
		"TooManyRequests":      problem("Rate limit exceeded"),
		"InternalServerError":  problem("Unexpected server failure"),
		"NotImplemented":       problem("Feature unavailable in this server configuration"),
		"ServiceUnavailable":   problem("Server busy or safety record unavailable"),
	}
}

func ref(name string) map[string]any {
	return map[string]any{"$ref": "#/components/schemas/" + name}
}

func object(props map[string]any, required ...string) map[string]any {
	out := map[string]any{"type": "object", "properties": props}
	if len(required) > 0 {
		out["required"] = required
	}
	return out
}

func array(items map[string]any) map[string]any {
	return map[string]any{"type": "array", "items": items}
}

func str() map[string]any { return map[string]any{"type": "string"} }

func strEnum(values ...string) map[string]any {
	return map[string]any{"type": "string", "enum": values}
}

func dateTime() map[string]any {
	return map[string]any{"type": "string", "format": "date-time"}
}

func anyJSON() map[string]any { return map[string]any{} }

func integer() map[string]any { return map[string]any{"type": "integer"} }

func boolean() map[string]any { return map[string]any{"type": "boolean"} }

func runActiveRule(verb string) string {
	return "Answers 409 with code run_active and changes nothing while a session it would remove has a pending or " +
		"running run. With stopRunning it stops those runs, waits for them to end, and then " + verb + "."
}

func schemas() map[string]any {
	problem := object(map[string]any{
		"type":     map[string]any{"type": "string", "description": "URI reference identifying the problem type"},
		"title":    str(),
		"status":   integer(),
		"detail":   str(),
		"instance": map[string]any{"type": "string", "description": "Request id (X-Request-Id)"},
		"code":     map[string]any{"type": "string", "description": "Machine-readable code such as insufficient_scope"},
	}, "type", "title", "status")

	session := object(map[string]any{
		"id":         str(),
		"title":      str(),
		"cwd":        str(),
		"model":      str(),
		"mode":       str(),
		"pinned":     boolean(),
		"archived":   boolean(),
		"tokens_in":  integer(),
		"tokens_out": integer(),
		"created_at": integer(),
		"updated_at": integer(),
	}, "id")

	message := object(map[string]any{
		"role":         str(),
		"content":      str(),
		"tool_calls":   array(object(map[string]any{"id": str(), "name": str(), "arguments": str()})),
		"tool_call_id": str(),
		"name":         str(),
	}, "role")

	storedMessage := object(map[string]any{
		"Seq":     integer(),
		"Message": ref("Message"),
		"Meta":    ref("MessageMeta"),
	}, "Seq", "Message")

	uncertainReason := object(map[string]any{
		"code": strEnum("truncated", "filtered", "tool_failed"),
	}, "code")
	messageMeta := object(map[string]any{
		"finish_reason": str(),
		"uncertain":     array(ref("UncertainReason")),
		"is_error":      boolean(),
		"exit_code":     integer(),
	})

	testResultCounts := object(map[string]any{
		"total": integer(), "passed": integer(), "failed": integer(), "errors": integer(), "skipped": integer(),
	}, "total", "passed", "failed", "errors", "skipped")
	testResultCase := object(map[string]any{
		"name": str(), "className": str(), "status": strEnum("passed", "failed", "error", "skipped"),
		"durationSeconds": map[string]any{"type": "number", "minimum": 0}, "message": str(), "failureType": str(),
	}, "name", "status")
	var testResultSuite map[string]any
	testResultSuite = object(map[string]any{
		"name": str(), "timestamp": dateTime(), "hasTimestamp": boolean(), "totals": ref("TestResultCounts"),
		"cases": array(ref("TestResultCase")), "suites": array(ref("TestResultSuite")),
	}, "name", "hasTimestamp", "totals", "cases")
	testResultsResponse := object(map[string]any{
		"items": array(object(map[string]any{
			"path": str(), "id": str(), "name": str(), "timestamp": dateTime(), "hasTimestamp": boolean(),
			"totals": ref("TestResultCounts"), "suites": array(ref("TestResultSuite")),
		}, "path", "id", "name", "hasTimestamp", "totals", "suites")),
	}, "items")

	run := object(map[string]any{
		"ID": str(), "SessionID": str(), "ParentRunID": str(), "Status": str(),
		"Kind": str(), "Prompt": str(), "Mode": str(), "CWD": str(),
		"AgentName": str(), "Error": str(), "Response": str(), "Goal": str(),
		"DoneCmd": str(), "MaxTurns": integer(), "Turns": integer(),
		"StopReason": str(), "TimeoutMS": integer(), "CreatedAt": integer(), "UpdatedAt": integer(), "EndedAt": integer(),
	}, "ID", "Status")

	job := object(map[string]any{
		"id": str(), "session_id": str(), "prompt": str(), "mode": str(), "cwd": str(),
		"agent_name": str(), "effort": str(), "status": str(), "error": str(),
		"created_at": integer(), "started_at": integer(), "finished_at": integer(),
	}, "id", "status")

	planEvent := object(map[string]any{
		"id": integer(), "session_id": str(), "version": integer(),
		"decision": strEnum("submit", "approve", "revise", "reject", "supersede"),
		"status":   strEnum("draft", "awaiting_approval", "approved", "rejected", "superseded"),
		"comment":  str(), "actor": str(), "at": integer(),
	}, "id", "session_id", "version", "decision", "status", "comment", "actor", "at")
	plan := object(map[string]any{
		"session_id": str(), "version": integer(), "kind": str(), "summary": str(),
		"steps": array(str()), "files": array(str()), "verification": array(str()),
		"status":  strEnum("draft", "awaiting_approval", "approved", "rejected", "superseded"),
		"comment": str(), "decision": strEnum("", "submit", "approve", "revise", "reject", "supersede"),
		"decided_by": str(), "created_at": integer(), "updated_at": integer(),
		"decided_at": integer(), "history": array(ref("PlanEvent")),
	}, "session_id", "version", "kind", "summary", "steps", "files", "verification",
		"status", "comment", "decision", "decided_by", "created_at", "updated_at", "decided_at")
	planDecisionRequest := object(map[string]any{
		"decision": strEnum("approve", "revise", "reject"),
		"comment":  str(),
		"version":  integer(),
	}, "decision")

	shareMessage := object(map[string]any{
		"role":  str(),
		"text":  str(),
		"tools": array(str()),
	}, "role")
	shareDiffFile := object(map[string]any{
		"path":   str(),
		"status": str(),
	}, "path", "status")
	shareDiffSummary := object(map[string]any{
		"files":         array(ref("ShareDiffFile")),
		"files_changed": integer(),
	}, "files_changed")
	shareSnapshot := object(map[string]any{
		"token":      str(),
		"session_id": str(),
		"title":      str(),
		"created_at": integer(),
		"expires_at": integer(),
		"messages":   array(ref("ShareMessage")),
		"diff":       ref("ShareDiffSummary"),
	}, "token", "session_id", "title", "created_at", "expires_at", "messages", "diff")
	shareEntry := object(map[string]any{
		"token":      str(),
		"session_id": str(),
		"title":      str(),
		"created_at": integer(),
		"expires_at": integer(),
	}, "token", "session_id", "title", "created_at", "expires_at")
	shareCreateRequest := object(map[string]any{
		"session_id": str(),
		"session":    str(),
		"ttl":        str(),
	})
	shareCreateRequest["anyOf"] = []any{
		map[string]any{"required": []string{"session_id"}},
		map[string]any{"required": []string{"session"}},
	}

	diagnosticVersion := object(map[string]any{
		"version": str(), "commit": str(), "date": str(),
	}, "version", "commit", "date")
	diagnosticCheck := object(map[string]any{
		"id":     str(),
		"name":   str(),
		"status": strEnum("ok", "warn", "fail"),
		"detail": str(),
		"remedy": str(),
	}, "id", "name", "status", "detail", "remedy")
	diagnosticReport := object(map[string]any{
		"generatedAt": dateTime(),
		"version":     ref("DiagnosticVersion"),
		"checks":      array(ref("DiagnosticCheck")),
	}, "generatedAt", "version", "checks")

	questionOption := object(map[string]any{
		"label": str(), "description": str(),
	}, "label")
	question := object(map[string]any{
		"question":     str(),
		"header":       str(),
		"options":      array(ref("QuestionOption")),
		"allow_custom": boolean(),
		"multi_select": map[string]any{"type": "boolean", "description": "Allow more than one label. Default false: exactly one label."},
	}, "question")
	pendingQuestion := object(map[string]any{
		"id":         str(),
		"session":    str(),
		"run_id":     map[string]any{"type": "string", "description": "Run or queue job that asked; empty when unknown."},
		"questions":  array(ref("Question")),
		"status":     strEnum("pending", "answered", "expired", "cancelled"),
		"created_at": integer(),
		"expires_at": map[string]any{"type": "integer", "format": "int64", "description": "Unix milliseconds when the question stops accepting answers."},
	}, "id", "session", "run_id", "questions", "status", "created_at", "expires_at")
	questionsResponse := object(map[string]any{
		"items": array(ref("PendingQuestion")),
	}, "items")
	waitingPlan := object(map[string]any{
		"session":    str(),
		"version":    integer(),
		"summary":    str(),
		"steps":      map[string]any{"type": "integer", "description": "Number of steps in the plan."},
		"created_at": map[string]any{"type": "integer", "format": "int64", "description": "When the plan was submitted, in the unit of the plan's own created_at."},
	}, "session", "version", "summary", "steps", "created_at")
	waitingPlansResponse := object(map[string]any{
		"items": array(ref("WaitingPlan")),
	}, "items")
	questionAnswerRequest := object(map[string]any{
		"answers": array(array(str())),
	}, "answers")
	questionAnswerResponse := object(map[string]any{
		"id":      str(),
		"answers": array(array(str())),
	}, "id", "answers")

	updateEntry := object(map[string]any{
		"version": str(),
		"date":    str(),
		"notes":   array(str()),
	}, "version", "date", "notes")
	updatesResponse := object(map[string]any{
		"current":    str(),
		"apiVersion": str(),
		"notes":      array(ref("UpdateEntry")),
	}, "current", "apiVersion", "notes")

	checkpointChange := object(map[string]any{
		"path": str(), "action": str(),
	}, "path", "action")
	rewindRequest := object(map[string]any{
		"message": integer(),
		"noFiles": boolean(),
		"mode":    strEnum("both", "conversation", "code"),
		"dryRun":  boolean(),
	}, "message")
	promoteRequest := object(map[string]any{
		"projectPath": str(),
		"dryRun":      boolean(),
		"overwrite":   array(str()),
	}, "projectPath")
	promoteResponse := object(map[string]any{
		"sessionID":         str(),
		"projectPath":       str(),
		"dryRun":            boolean(),
		"files":             array(str()),
		"conflicts":         array(str()),
		"overwritten":       array(str()),
		"copied":            array(str()),
		"destinationHasGit": boolean(),
		"cleanupWarning":    str(),
	}, "sessionID", "projectPath", "dryRun", "files", "conflicts", "destinationHasGit")
	rewindResult := object(map[string]any{
		"session_id":        str(),
		"message_seq":       integer(),
		"removed_messages":  integer(),
		"conversation_only": boolean(),
		"files_skipped":     boolean(),
		"files_restored":    integer(),
		"files_deleted":     integer(),
		"changed_files":     array(ref("CheckpointChange")),
		"mode":              strEnum("both", "conversation", "code"),
		"code_only":         boolean(),
		"dry_run":           boolean(),
	}, "session_id", "message_seq", "removed_messages", "conversation_only",
		"files_skipped", "files_restored", "files_deleted", "mode", "code_only", "dry_run")

	mcpRequest := object(map[string]any{
		"jsonrpc": strEnum("2.0"),
		"id":      map[string]any{"type": []string{"string", "number", "null"}},
		"method":  str(),
		"params":  map[string]any{"type": "object", "additionalProperties": true},
	}, "jsonrpc", "method")
	mcpError := object(map[string]any{
		"code":    integer(),
		"message": str(),
		"data":    anyJSON(),
	}, "code", "message")
	mcpResponse := object(map[string]any{
		"jsonrpc": strEnum("2.0"),
		"id":      map[string]any{"type": []string{"string", "number", "null"}},
		"result":  anyJSON(),
		"error":   ref("MCPError"),
	}, "jsonrpc", "id")
	page := func(item map[string]any) map[string]any {
		return object(map[string]any{
			"items":      array(item),
			"nextCursor": map[string]any{"type": []string{"string", "null"}},
		}, "items")
	}
	sourcePluginView := object(map[string]any{
		"name": str(), "description": str(), "category": str(), "author": str(), "version": str(),
		"homepage": str(), "installable": boolean(), "reason": str(), "installed": boolean(),
		"kind": map[string]any{"type": "string", "enum": []string{"", "skill"}, "description": "skill: one skill folder, installed as a plugin that holds only it."},
	}, "name", "description", "category", "author", "version", "installable", "reason", "installed", "kind")
	pluginSourceView := object(map[string]any{
		"id": str(), "repo": str(), "name": str(), "owner": str(), "updatedAt": dateTime(),
		"plugins": array(ref("PluginSourcePlugin")),
	}, "id", "repo", "name", "owner", "updatedAt", "plugins")
	claudePluginView := object(map[string]any{
		"name": str(), "description": str(), "version": str(), "dir": str(),
		"enabled": boolean(), "trusted": boolean(), "digest": str(),
		"commands": integer(), "skills": integer(), "agents": integer(),
		"warnings": array(str()), "shared": boolean(), "hasHooks": boolean(), "hasMCPServers": boolean(),
		"source": str(), "commandNames": array(str()), "skillNames": array(str()),
		"agentNames": array(str()), "hookCommands": array(str()), "mcpServers": array(str()),
	}, "name", "description", "version", "dir", "enabled", "trusted", "digest",
		"commands", "skills", "agents", "warnings", "shared", "hasHooks", "hasMCPServers",
		"source", "commandNames", "skillNames", "agentNames", "hookCommands", "mcpServers")

	return map[string]any{
		"PluginSourcePlugin": sourcePluginView,
		"PluginSource":       pluginSourceView,
		"ClaudePluginView":   claudePluginView,
		"Problem":            problem,
		"Session":            session,
		"SessionPage":        page(ref("Session")),
		"SessionCreateRequest": object(map[string]any{
			"title":         str(),
			"cwd":           str(),
			"model":         str(),
			"workspaceType": map[string]any{"type": "string", "enum": []string{"temporary"}, "description": "Omit for a project session; temporary workspaces are assigned by the server and cwd must be omitted."},
		}),
		"SessionCreateResponse": object(map[string]any{
			"id": str(), "cwd": str(), "workspaceType": str(),
		}, "id"),
		"SessionRevertRequest": object(map[string]any{
			"cwd":              map[string]any{"type": "string", "description": "Optional verification only; must match the recorded session workspace."},
			"expectedRevision": map[string]any{"type": "string", "description": "Opaque revision returned by the latest checkpoint preview. A changed checkpointed file makes it stale."},
		}, "expectedRevision"),
		"SessionUpdateRequest": object(map[string]any{
			"title": str(), "model": str(), "pinned": boolean(), "archived": boolean(),
		}),
		"SessionModelRequest": object(map[string]any{
			"model": str(),
		}, "model"),
		"SessionModelResponse": object(map[string]any{
			"sessionID": str(), "model": str(), "source": str(), "stored": str(),
		}, "sessionID", "model", "source", "stored"),
		"IsolateRequest": object(map[string]any{
			"sessionID": str(), "cwd": str(), "name": str(), "command": str(),
			"keep": boolean(), "allowReadDirs": array(str()),
		}, "command"),
		"IsolateResponse": object(map[string]any{
			"isError": boolean(), "output": str(), "stdout": str(), "stderr": str(),
			"exitCode": integer(), "timedOut": boolean(), "appContainerEnforced": boolean(),
			"allowReadDirs": array(str()), "worktree": str(), "isolationPath": str(),
			"created": boolean(), "cleaned": boolean(),
		}, "isError", "output", "exitCode", "appContainerEnforced", "created", "cleaned"),
		"Message":             message,
		"StoredMessage":       storedMessage,
		"UncertainReason":     uncertainReason,
		"MessageMeta":         messageMeta,
		"TestResultCounts":    testResultCounts,
		"TestResultCase":      testResultCase,
		"TestResultSuite":     testResultSuite,
		"TestResultsResponse": testResultsResponse,
		"GitHubPRAuthor":      object(map[string]any{"login": str()}, "login"),
		"GitHubPR": object(map[string]any{
			"number": integer(), "title": str(), "state": strEnum("OPEN", "CLOSED", "MERGED"), "url": str(),
			"headRefName": str(), "baseRefName": str(), "isDraft": boolean(), "author": ref("GitHubPRAuthor"),
			"createdAt": dateTime(), "closedAt": dateTime(), "mergedAt": dateTime(),
		}, "number", "title", "state", "url", "headRefName", "baseRefName", "isDraft", "author"),
		"GitHubPRListResponse": object(map[string]any{"items": array(ref("GitHubPR"))}, "items"),
		"GitHubPRHistoryResponse": object(map[string]any{
			"repo": str(), "items": array(ref("GitHubPR")), "limit": integer(), "truncated": boolean(),
		}, "repo", "items", "limit", "truncated"),
		"GitHubRelease": object(map[string]any{
			"isDraft": boolean(), "isPrerelease": boolean(), "name": str(), "publishedAt": str(), "tagName": str(),
			"body": str(), "bodyTruncated": boolean(), "url": str(),
		}, "isDraft", "isPrerelease", "name", "publishedAt", "tagName"),
		"GitHubReleaseListResponse": object(map[string]any{
			"repo": str(), "items": array(ref("GitHubRelease")), "limit": integer(), "truncated": boolean(),
		}, "repo", "items", "limit", "truncated"),
		"MessagesResponse": object(map[string]any{"items": array(ref("StoredMessage"))}, "items"),
		"AppendMessagesRequest": object(map[string]any{
			"messages": array(object(map[string]any{"role": str(), "content": str()}, "role", "content")),
		}, "messages"),
		"AppendMessagesResponse": object(map[string]any{"appended": integer()}, "appended"),
		"MessageEditRequest":     object(map[string]any{"content": str()}, "content"),
		"PromptRequest": object(map[string]any{
			"sessionID": str(), "cwd": str(), "prompt": str(), "command": str(),
			"arguments": str(), "mode": str(), "effort": str(), "agentName": str(),
			"goal": str(), "done": str(), "maxTurns": integer(), "timeoutSeconds": integer(), "async": boolean(),
		}),
		"PromptAccepted": object(map[string]any{"runID": str(), "location": str()}, "runID", "location"),
		"PromptReply":    object(map[string]any{"sessionID": str(), "reply": str(), "jobID": str()}, "sessionID", "reply"),
		"InjectRequest":  object(map[string]any{"session": str(), "text": str()}, "session", "text"),
		"InjectResponse": object(map[string]any{"session": str(), "pending": integer()}, "session", "pending"),
		"InjectListResponse": object(map[string]any{
			"runID": str(), "session": str(), "pending": array(str()),
		}, "runID", "session", "pending"),
		"RunLimitsResponse": object(map[string]any{
			"defaultTimeoutSeconds": integer(), "maxTimeoutSeconds": integer(),
		}, "defaultTimeoutSeconds", "maxTimeoutSeconds"),
		"CancelRequest": object(map[string]any{"runID": str(), "session": str()}),
		"Run":           run,
		"RunPage":       page(ref("Run")),
		"RunIntent": object(map[string]any{
			"id": str(), "run_id": str(), "session_id": str(), "tool": str(),
			"outcome": str(), "started_at": integer(), "ended_at": integer(),
		}, "id", "run_id", "session_id", "tool", "started_at"),
		"ChildRunSummary": object(map[string]any{
			"id": str(), "agent_name": str(), "status": str(),
			"prompt": str(), "prompt_truncated": boolean(),
			"error": str(), "error_truncated": boolean(),
			"response": str(), "response_truncated": boolean(),
			"created_at": integer(), "updated_at": integer(), "ended_at": integer(),
		}, "id", "status", "created_at", "updated_at"),
		"RunResume": object(map[string]any{
			"eligible": boolean(),
			"reason": strEnum("not_agent", "no_goal", "completed", "unknown_outcome", "not_failed",
				"not_turn_limit", "already_resumed", "open_intents", "stopped", "session_busy",
				"active", "workspace_missing"),
			"resumed_run_id": map[string]any{"type": "string", "description": "Child run id, set only when reason is already_resumed."},
		}, "eligible"),
		"RunRetryRequest": object(map[string]any{}),
		"RunRetry": object(map[string]any{
			"eligible": boolean(),
			"reason": strEnum("not_agent", "already_retried", "completed", "unknown_outcome", "not_failed",
				"use_resume", "open_intents", "newer_run", "session_busy", "active", "workspace_missing"),
			"retried_run_id": map[string]any{"type": "string", "description": "Child run id, set only when reason is already_retried."},
			"failed_tool":    map[string]any{"type": "string", "description": "Tool name of the last intent that did not succeed, when retry is eligible."},
		}, "eligible"),
		"RunDetail": object(map[string]any{
			"run":                ref("Run"),
			"intents":            array(ref("RunIntent")),
			"duration_ms":        integer(),
			"pending":            integer(),
			"tool_counts":        map[string]any{"type": "object", "additionalProperties": integer()},
			"children":           array(ref("ChildRunSummary")),
			"children_truncated": boolean(),
			"resume":             ref("RunResume"),
			"retry":              ref("RunRetry"),
		}, "run", "intents", "duration_ms", "pending", "tool_counts", "children", "children_truncated"),
		"Plan":                plan,
		"PlanEvent":           planEvent,
		"PlanDecisionRequest": planDecisionRequest,
		"Job":                 job,
		"ExecutionCapacityRun": object(map[string]any{
			"runID": str(), "sessionID": str(), "prompt": str(), "cwd": str(),
		}, "runID", "sessionID"),
		"ExecutionCapacitySnapshot": object(map[string]any{
			"limit": integer(), "occupied": integer(), "observedAt": integer(),
			"activeRuns": array(ref("ExecutionCapacityRun")),
		}, "limit", "occupied", "observedAt", "activeRuns"),
		"StatusSnapshot": object(map[string]any{
			"runs": array(ref("Run")), "jobs": array(ref("Job")),
			"live":              array(object(map[string]any{"runID": str(), "session": str(), "pending": integer()})),
			"executionCapacity": ref("ExecutionCapacitySnapshot"),
		}),
		"EventRow": object(map[string]any{
			"id": integer(), "session": str(), "type": str(), "payload": str(), "ts": integer(),
		}, "id", "type"),
		"EventsResponse": object(map[string]any{"items": array(ref("EventRow"))}, "items"),
		"RunAuditCheckSummary": object(map[string]any{
			"name": str(), "exit_code": integer(), "expected_exit": integer(), "passed": boolean(),
			"timed_out": boolean(), "duration_ms": integer(),
		}, "name", "exit_code", "expected_exit", "passed", "duration_ms"),
		"RunAuditEventSummary": object(map[string]any{
			"id": integer(), "session": str(), "passed": boolean(),
			"checks": array(ref("RunAuditCheckSummary")), "ts": integer(), "evidence_available": boolean(),
		}, "id", "session", "passed", "checks", "ts", "evidence_available"),
		"RunAuditResultsResponse": object(map[string]any{
			"items": array(ref("RunAuditEventSummary")), "truncated": boolean(),
		}, "items", "truncated"),
		"WorktreeStatusItem": object(map[string]any{
			"path": str(), "branch": str(), "detached": boolean(), "current": boolean(),
			"status_available": boolean(), "changed_files": integer(), "staged_files": integer(),
			"unstaged_files": integer(), "untracked_files": integer(), "conflict_files": integer(),
		}, "path", "branch", "detached", "current", "status_available", "changed_files", "staged_files", "unstaged_files", "untracked_files", "conflict_files"),
		"WorktreeAncestryNode": object(map[string]any{
			"id": str(), "path": str(), "branch": str(), "head": str(), "detached": boolean(), "current": boolean(),
		}, "id", "path", "branch", "head", "detached", "current"),
		"WorktreeAncestryEdge": object(map[string]any{
			"from": str(), "to": str(), "relation": strEnum("same_head", "current_ancestor", "other_ancestor", "diverged", "unrelated", "unknown"),
			"base_commit": str(), "current_ahead": integer(), "other_ahead": integer(), "overlap_paths": array(str()),
			"overlap_truncated": boolean(), "partial_reason": str(),
		}, "from", "to", "relation", "current_ahead", "other_ahead", "overlap_paths", "overlap_truncated"),
		"WorktreeAncestryGraph": object(map[string]any{
			"observed_at": dateTime(), "nodes": array(ref("WorktreeAncestryNode")), "edges": array(ref("WorktreeAncestryEdge")),
			"truncated": boolean(), "partial": boolean(), "partial_reason": str(), "source": str(),
		}, "observed_at", "nodes", "edges", "truncated", "partial", "source"),
		"WorktreeStatusResponse": object(map[string]any{
			"items": array(ref("WorktreeStatusItem")), "truncated": boolean(), "ancestry": ref("WorktreeAncestryGraph"),
		}, "items", "truncated"),
		"GitFileStatus": object(map[string]any{
			"Path": str(), "OrigPath": str(), "Index": integer(), "Worktree": integer(),
		}, "Path", "Index", "Worktree"),
		"GitFileLineStat": object(map[string]any{
			"Path": str(), "Added": map[string]any{"anyOf": []any{integer(), map[string]any{"type": "null"}}},
			"Deleted": map[string]any{"anyOf": []any{integer(), map[string]any{"type": "null"}}},
			"Kind":    strEnum("text", "binary", "untracked", "unavailable"),
		}, "Path", "Added", "Deleted", "Kind"),
		"GitDiffPreviewLine": object(map[string]any{
			"Kind": strEnum("context", "add", "delete"), "Text": str(),
			"OldLine": map[string]any{"type": "integer"}, "NewLine": map[string]any{"type": "integer"},
		}, "Kind", "Text"),
		"GitDiffHunk": object(map[string]any{
			"Header": str(), "OldStart": integer(), "OldCount": integer(), "NewStart": integer(), "NewCount": integer(),
			"Lines": array(ref("GitDiffPreviewLine")),
		}, "Header", "OldStart", "OldCount", "NewStart", "NewCount", "Lines"),
		"GitDiffPreviewFile": object(map[string]any{
			"Path": str(), "OrigPath": str(), "Status": str(),
			"Kind":  strEnum("text", "binary", "untracked", "conflicted", "unsupported-path", "truncated", "no-text-hunks"),
			"Hunks": array(ref("GitDiffHunk")),
		}, "Path", "Status", "Kind", "Hunks"),
		"GitDiffPreview": object(map[string]any{
			"Available": boolean(), "Reason": str(), "Truncated": boolean(), "Files": array(ref("GitDiffPreviewFile")),
		}, "Available", "Truncated", "Files"),
		"GitStageHunkPreview": object(map[string]any{
			"Available": boolean(), "Reason": str(), "Path": str(), "Layer": str(), "State": str(), "Hunks": array(ref("GitDiffHunk")),
		}, "Available", "Path", "Layer", "State", "Hunks"),
		"GitStageHunksRequest": object(map[string]any{
			"cwd": str(), "sessionID": str(), "path": str(), "hunks": array(integer()),
			"expectedState": str(), "confirmed": boolean(),
		}, "path", "hunks", "expectedState", "confirmed"),
		"GitStageHunksResponse": object(map[string]any{
			"status": ref("GitStatusResponse"), "output": str(),
		}, "status", "output"),
		"GitFileHistoryItem": object(map[string]any{
			"hash": str(), "subject": str(), "author": str(), "date": str(),
			"kind":  strEnum("text", "binary", "unknown"),
			"added": map[string]any{"type": "integer"}, "deleted": map[string]any{"type": "integer"},
		}, "hash", "subject", "author", "date", "kind"),
		"GitFileHistoryResponse": object(map[string]any{
			"path": str(), "items": array(ref("GitFileHistoryItem")), "truncated": boolean(),
		}, "path", "items", "truncated"),
		"GitStatusResponse": object(map[string]any{
			"state": str(), "Branch": str(), "Upstream": str(), "Ahead": integer(), "Behind": integer(),
			"Files": array(ref("GitFileStatus")), "LineStatsAvailable": boolean(),
			"LineStats": array(ref("GitFileLineStat")), "LineStatsTruncated": boolean(), "DiffPreview": ref("GitDiffPreview"),
		}, "state", "Branch", "Upstream", "Ahead", "Behind", "Files"),
		"GitBranchAdminItem": object(map[string]any{
			"name": str(), "local": boolean(), "remote": boolean(), "commit": str(),
			"lastCommitAt": str(), "subject": str(), "upstream": str(),
			"ahead":        map[string]any{"anyOf": []any{integer(), map[string]any{"type": "null"}}},
			"behind":       map[string]any{"anyOf": []any{integer(), map[string]any{"type": "null"}}},
			"protected":    map[string]any{"anyOf": []any{boolean(), map[string]any{"type": "null"}}},
			"remoteCommit": str(), "remoteLastCommitAt": str(), "remoteSubject": str(),
		}, "name", "local", "remote", "commit", "lastCommitAt", "subject", "upstream", "ahead", "behind", "protected"),
		"GitBranchAdminResponse": object(map[string]any{
			"items": array(ref("GitBranchAdminItem")), "localTruncated": boolean(), "remoteTruncated": boolean(),
			"remoteAvailable": boolean(), "repository": str(), "defaultBranch": str(),
		}, "items", "localTruncated", "remoteTruncated", "remoteAvailable", "repository", "defaultBranch"),
		"HealthResponse":  object(map[string]any{"status": str()}, "status"),
		"VersionResponse": object(map[string]any{"version": str(), "apiVersion": str(), "admin": boolean()}, "version", "apiVersion", "admin"),
		"DailyUsageDay": object(map[string]any{
			"day":            map[string]any{"type": "string", "description": "Local calendar day (YYYY-MM-DD)"},
			"input_tokens":   integer(),
			"output_tokens":  integer(),
			"unknown":        integer(),
			"cost":           map[string]any{"anyOf": []any{map[string]any{"type": "number"}, map[string]any{"type": "null"}}},
			"pricing_source": str(),
		}, "day", "input_tokens", "output_tokens", "unknown", "cost", "pricing_source"),
		"DailyUsageReport": object(map[string]any{
			"bucket":          strEnum("day"),
			"recording_since": map[string]any{"type": "string", "description": "First recorded local day (YYYY-MM-DD); empty when nothing is recorded"},
			"days":            array(ref("DailyUsageDay")),
		}, "bucket", "recording_since", "days"),
		"FileWriteResponse": object(map[string]any{"path": str(), "bytes": integer()}, "path", "bytes"),
		"FileTreeEntry": object(map[string]any{
			"name": str(), "path": str(),
			"type": map[string]any{"type": "string", "enum": []string{"file", "dir"}},
			"size": integer(), "mtime": str(),
		}, "name", "path", "type", "size", "mtime"),
		"FileTreeResponse": object(map[string]any{
			"items": array(ref("FileTreeEntry")), "truncated": boolean(),
		}, "items", "truncated"),
		"WorkspaceTreeEntry": object(map[string]any{
			"path": str(), "name": str(), "directory": boolean(),
		}, "path", "name", "directory"),
		"WorkspaceTreePage": object(map[string]any{
			"items": array(ref("WorkspaceTreeEntry")), "nextCursor": str(), "rootPath": str(),
		}, "items", "nextCursor", "rootPath"),
		"FileContentResponse": object(map[string]any{
			"path": str(), "content": str(), "etag": str(), "content_hash": str(), "size": integer(),
		}, "path", "content", "etag", "content_hash", "size"),
		"FileInlineEditRequest": object(map[string]any{
			"content": str(), "base_etag": str(),
		}, "content", "base_etag"),
		"FileInlineEditResponse": object(map[string]any{
			"path": str(), "bytes": integer(), "etag": str(), "content_hash": str(),
		}, "path", "bytes", "etag", "content_hash"),
		"FileProposal": object(map[string]any{
			"available":       boolean(),
			"index":           integer(),
			"run_id":          str(),
			"created_at":      integer(),
			"matches_current": boolean(),
			"reason":          strEnum("", "none", "too_large", "legacy"),
			"etag":            str(),
		}, "available", "matches_current"),
		"FileHistoryItem": object(map[string]any{
			"index": integer(), "path": str(), "session_id": str(), "run_id": str(),
			"created_at": integer(), "time": str(), "size": integer(), "hash": str(),
			"operation": str(), "existed": boolean(), "binary": boolean(),
			"added": integer(), "removed": integer(),
			"origin": strEnum("agent", "user", "restore"),
		}, "index", "path", "created_at", "operation", "existed", "origin"),
		"FileHistoryResponse": object(map[string]any{
			"items": array(ref("FileHistoryItem")), "proposal": ref("FileProposal"),
		}, "items", "proposal"),
		"FileHistoryRestoreRequest": object(map[string]any{
			"path": str(), "target": strEnum("proposal"), "expected_etag": str(),
		}, "path", "target", "expected_etag"),
		"FileHistoryRestoreResponse": object(map[string]any{
			"path": str(), "restored": boolean(), "etag": str(),
		}, "path", "restored", "etag"),
		"BranchesResponse": object(map[string]any{"items": array(str())}, "items"),
		"GitStageRequest": object(map[string]any{
			"cwd": str(), "sessionID": str(), "paths": array(str()),
		}, "paths"),
		"GitStageResponse": object(map[string]any{"staged": integer(), "output": str()}, "staged"),
		"GitCommitRequest": object(map[string]any{
			"cwd": str(), "sessionID": str(), "message": str(),
		}, "message"),
		"GitCommitResponse": object(map[string]any{"commit": str(), "output": str()}),
		"IdempotencyStatus": object(map[string]any{
			"operation": str(), "key": str(), "status": str(), "requestHash": str(), "response": map[string]any{},
		}),
		"KeymapBinding": object(map[string]any{
			"id": str(), "key": str(), "when": str(), "command": str(),
			"args": map[string]any{"type": "object", "additionalProperties": true},
		}, "id", "key", "command"),
		"KeymapConfig": object(map[string]any{
			"version": integer(), "bindings": array(ref("KeymapBinding")),
		}, "version", "bindings"),
		"KeymapResolution": object(map[string]any{
			"version":  integer(),
			"bindings": array(ref("KeymapBinding")),
			"defaults": array(ref("KeymapBinding")),
			"paths": object(map[string]any{
				"user": str(), "project": str(),
			}, "user", "project"),
		}, "version", "bindings", "defaults", "paths"),
		"CommandArg": object(map[string]any{
			"name": str(), "type": str(), "required": boolean(), "description": str(),
		}, "name", "type"),
		"PaletteCommand": object(map[string]any{
			"id": str(), "title": str(), "category": str(), "description": str(),
			"args": array(ref("CommandArg")),
		}, "id", "title", "category"),
		"CommandsResponse": object(map[string]any{
			"items":    array(map[string]any{"type": "object", "additionalProperties": true}),
			"catalog":  array(ref("PaletteCommand")),
			"warnings": array(str()),
		}, "items", "catalog"),
		"ShareMessage":       shareMessage,
		"ShareDiffFile":      shareDiffFile,
		"ShareDiffSummary":   shareDiffSummary,
		"ShareSnapshot":      shareSnapshot,
		"ShareEntry":         shareEntry,
		"ShareListResponse":  object(map[string]any{"items": array(ref("ShareEntry"))}, "items"),
		"ShareCreateRequest": shareCreateRequest,
		"ShareCreateResponse": object(map[string]any{
			"token": str(), "session_id": str(), "expires_at": integer(), "url": str(),
		}, "token", "session_id", "expires_at", "url"),
		"ShareRevokeResponse":    object(map[string]any{"token": str(), "revoked": boolean()}, "token", "revoked"),
		"DiagnosticVersion":      diagnosticVersion,
		"DiagnosticCheck":        diagnosticCheck,
		"DiagnosticReport":       diagnosticReport,
		"QuestionOption":         questionOption,
		"Question":               question,
		"PendingQuestion":        pendingQuestion,
		"QuestionsResponse":      questionsResponse,
		"WaitingPlan":            waitingPlan,
		"WaitingPlansResponse":   waitingPlansResponse,
		"QuestionAnswerRequest":  questionAnswerRequest,
		"QuestionAnswerResponse": questionAnswerResponse,
		"UpdateEntry":            updateEntry,
		"UpdatesResponse":        updatesResponse,
		"CheckpointChange":       checkpointChange,
		"RewindRequest":          rewindRequest,
		"RewindResult":           rewindResult,
		"PromoteRequest":         promoteRequest,
		"PromoteResponse":        promoteResponse,
		"MCPRequest":             mcpRequest,
		"MCPError":               mcpError,
		"MCPResponse":            mcpResponse,
	}
}

func operations() map[string]opDetail {
	pathID := func(desc string) parameter {
		return parameter{Name: "id", In: "path", Required: true, Description: desc, Schema: str()}
	}
	query := func(name string, schema map[string]any, required bool, desc string) parameter {
		return parameter{Name: name, In: "query", Required: required, Description: desc, Schema: schema}
	}
	header := func(name, desc string) parameter {
		return parameter{Name: name, In: "header", Required: true, Description: desc, Schema: str()}
	}
	optionalHeader := func(name, desc string) parameter {
		return parameter{Name: name, In: "header", Description: desc, Schema: str()}
	}
	jsonBody := func(name string) *requestBody {
		return &requestBody{Required: true, Content: map[string]mediaType{
			"application/json": {Schema: ref(name)},
		}}
	}
	limit := query("limit", integer(), false, "Page size (default 50, max 200)")
	cursor := query("cursor", str(), false, "Opaque pagination cursor from nextCursor")
	sessionIDQ := query("sessionID", str(), false, "Session that owns the workspace association")
	cwd := query("cwd", str(), false, "Workspace root (default: server cwd)")
	searchSetupResponse := func() map[string]any {
		return object(map[string]any{
			"provider": str(), "problem": str(), "selected": str(), "fixedBy": str(),
			"services": array(object(map[string]any{
				"id": str(), "name": str(), "keyURL": str(), "keySource": strEnum("environment", "saved", ""),
				"custom": object(map[string]any{
					"url": str(), "format": strEnum("searxng", "brave", "tavily", "exa", "serper", "json"),
					"method": strEnum("GET", "POST", ""), "queryParam": str(), "keyIn": strEnum("header", "query", ""),
					"keyName": str(), "resultsPath": str(), "titleField": str(), "urlField": str(), "snippetField": str(),
				}, "url", "format"),
			}, "id", "name", "keyURL", "keySource")),
			"searxng": object(map[string]any{
				"runtime": str(), "runtimeReady": boolean(), "method": str(), "canSetUp": boolean(), "managed": boolean(), "running": boolean(),
				"state": str(), "step": str(), "error": str(),
			}, "runtime", "runtimeReady", "managed", "running", "state"),
		}, "provider", "problem", "searxng")
	}

	return map[string]opDetail{
		"GET /health":         {summary: "Liveness probe", successSchema: "HealthResponse"},
		"GET /api/v1/version": {summary: "Report the API and build version", successSchema: "VersionResponse"},
		"POST /api/v1/web/pairings": {
			summary: "Issue a one-time browser pairing link (operator only)",
			description: "Returns a single-use URL that mints a browser session when opened. " +
				"The link expires after five minutes and only the operator may create it.",
			successCode: "201",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"url": str(), "expiresAt": integer()}, "url", "expiresAt"),
			},
			extras: []string{"403", "409"},
		},
		"POST /api/v1/uploads": {
			summary: "Upload a file into the session workspace",
			description: "Stores the raw request body under .createcode/uploads in the session workspace. " +
				"The name comes from the percent-encoded X-Filename header and must be a safe base name. " +
				"Files are limited to 25 MiB and oversized uploads are rejected before the body is read. " +
				"The returned path is workspace-relative with forward slashes and can be passed to " +
				"POST /api/v1/prompt images when image is true.",
			params: []parameter{
				query("sessionID", str(), true, "Session whose workspace receives the upload"),
				header("X-Filename", "Percent-encoded UTF-8 base file name"),
			},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/octet-stream": {Schema: map[string]any{"type": "string", "format": "binary"}},
			}},
			successCode: "201",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"path": str(), "bytes": integer(), "mediaType": str(), "image": boolean()}, "path", "bytes", "mediaType", "image"),
			},
			extras: []string{"400", "403", "409", "413"},
		},
		"GET /api/v1/usage": {
			summary: "Read token usage and estimated cost",
			description: "Without bucket, returns aggregate token usage. bucket=day returns one entry per local day " +
				"from max(recording_since, today-days+1) to today inclusive, filling unused days with zeroes; days before " +
				"recording_since are omitted and days is empty when nothing has been recorded. cost is null when any model " +
				"used on that day has no price. ?session= is not supported with bucket=day.",
			params: []parameter{
				query("since", str(), false, "Lower time bound for aggregate usage (for example 7d, 24h, or an RFC 3339 timestamp)"),
				query("session", str(), false, "Limit aggregate usage to one session"),
				query("bucket", strEnum("day"), false, "day returns per-day usage buckets"),
				query("days", integer(), false, "Days covered by bucket=day (1-90, default 14)"),
			},
			successContent: map[string]map[string]any{
				"application/json": {"oneOf": []any{
					object(map[string]any{
						"input_tokens": integer(), "output_tokens": integer(),
						"totalIn": integer(), "totalOut": integer(), "unknown": integer(), "runs": integer(),
						"cost":           map[string]any{"anyOf": []any{map[string]any{"type": "number"}, map[string]any{"type": "null"}}},
						"pricing_source": str(), "unknown_pricing": array(str()),
						"models": array(anyJSON()), "since": str(), "until": str(),
						"sessions": integer(), "messages": integer(),
					}),
					ref("DailyUsageReport"),
				}},
			},
			extras: []string{"400"},
		},
		"GET /api/v1/diagnostics": {
			summary: "Run read-only diagnostic checks",
			params:  []parameter{query("format", strEnum("json", "text"), false, "json (default) or text")},
			successContent: map[string]map[string]any{
				"application/json": ref("DiagnosticReport"),
				"text/plain":       str(),
			},
		},
		"GET /api/v1/github/prs": {
			summary:     "List GitHub pull requests or read selected-repository history",
			description: "The history=1 mode requires an explicit cwd whose origin is a GitHub repository. It returns timestamped PR records bounded to 100; truncated=true means event and open counts are partial. A repo override must match the selected workspace origin.",
			params: []parameter{
				query("repo", str(), false, "owner/repository for the normal list; history mode is bound to the selected workspace origin"),
				query("state", str(), false, "PR state filter for the normal list (for example open, closed, or all)"),
				query("history", strEnum("1"), false, "Set to 1 to return timestamped history for an explicitly selected workspace"),
				query("cwd", str(), false, "Explicit workspace root; required when history=1"), sessionIDQ,
				query("limit", integer(), false, "Maximum records (1-100 in history mode; default 100)"),
			},
			successContent: map[string]map[string]any{
				"application/json": {"oneOf": []any{ref("GitHubPRListResponse"), ref("GitHubPRHistoryResponse")}},
			},
			extras: []string{"400", "502"},
		},
		"GET /api/v1/github/releases": {
			summary:     "List published GitHub releases for a selected workspace",
			description: "Requires an explicit cwd whose origin identifies a GitHub owner/repository. Without tag parameters, the response is bounded to 100 metadata-only releases. With 2-4 repeated tag parameters, returns only those selected release notes, capped at 8192 characters per note; bodyTruncated marks an incomplete note.",
			params: []parameter{
				query("cwd", str(), true, "Explicit workspace root; the repository is resolved from its origin remote"),
				sessionIDQ,
				query("limit", integer(), false, "Maximum releases (1-100; default 100)"),
				query("tag", array(str()), false, "Repeat 2-4 times to compare specific release tags; unique tags only"),
			},
			successSchema: "GitHubReleaseListResponse",
			extras:        []string{"400", "409", "502"},
		},
		"GET /api/v1/diagnostics/requests": {
			summary: "Read temporary server API capture state (admin only)",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"enabled": boolean(), "entries": array(anyJSON())}, "enabled", "entries"),
			},
		},
		"PUT /api/v1/diagnostics/requests": {
			summary: "Enable or disable temporary server API capture (admin only)",
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{"enabled": boolean()}, "enabled")},
			}},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"enabled": boolean(), "entries": array(anyJSON())}, "enabled", "entries"),
			},
			extras: []string{"400", "403"},
		},
		"GET /api/v1/updates": {
			summary:       "Read version and release notes",
			params:        []parameter{query("path", str(), false, "Changelog path (default CHANGELOG.md)")},
			successSchema: "UpdatesResponse",
		},
		"GET /api/v1/shares": {
			summary: "List live share links", successSchema: "ShareListResponse",
			extras: []string{"503"},
		},
		"POST /api/v1/shares": {
			summary: "Create a read-only share link",
			description: "session_id or session names the session. ttl accepts values such as " +
				"7d or 168h; the default is 7d and the maximum is 30d.",
			body: jsonBody("ShareCreateRequest"), successCode: "201", successSchema: "ShareCreateResponse",
			extras: []string{"400", "404", "503"},
		},
		"DELETE /api/v1/shares/{token}": {
			summary:       "Revoke a share link",
			params:        []parameter{{Name: "token", In: "path", Required: true, Description: "Share token", Schema: str()}},
			successSchema: "ShareRevokeResponse", extras: []string{"404", "503"},
		},
		"GET /share/{token}": {
			summary: "Read a public share link",
			description: "Returns text/markdown by default, or the sanitized snapshot JSON " +
				"with ?format=json. Expired links return 410 and are pruned.",
			params: []parameter{
				{Name: "token", In: "path", Required: true, Description: "Share token", Schema: str()},
				query("format", strEnum("markdown", "json"), false, "markdown (default) or json"),
			},
			successContent: map[string]map[string]any{
				"text/markdown":    str(),
				"application/json": ref("ShareSnapshot"),
			},
			extras: []string{"404", "410", "503"},
		},

		"GET /api/v1/commands": {
			summary: "List slash commands and the palette catalog",
			description: "items contains workspace slash commands; catalog is the stable " +
				"command-palette action index used by key bindings.",
			params: []parameter{cwd}, successSchema: "CommandsResponse",
		},
		"GET /api/v1/plugins/github": {
			summary:     "Search GitHub for plugin, skill or MCP server repositories (admin only)",
			description: "Searches public repositories: plugins and skills by the topics their owners gave them, connections by the words and mcp. Only the words are sent to GitHub. Answers are kept for ten minutes.",
			params:      []parameter{query("q", str(), true, "Words to look for (maximum 120 bytes)"), query("kind", map[string]any{"type": "string", "enum": []string{"connections", "plugins", "skills"}}, true, "What to look for")},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"items": array(object(map[string]any{"repo": str(), "description": str(), "stars": integer(), "updatedAt": str()}, "repo", "description", "stars", "updatedAt")),
				}, "items"),
			},
			extras: []string{"400", "403", "429", "502"},
		},
		"GET /api/v1/plugins/github/{owner}/{repo}": {
			summary:     "List the plugins and skills of a GitHub repository (admin only)",
			description: "Reads the repository's marketplace file and folders without saving anything.",
			params: []parameter{
				{Name: "owner", In: "path", Required: true, Description: "Repository owner", Schema: str()},
				{Name: "repo", In: "path", Required: true, Description: "Repository name", Schema: str()},
			},
			successSchema: "PluginSource",
			extras:        []string{"400", "403", "404", "422", "429", "502"},
		},
		"GET /api/v1/mcp-registry": {
			summary:     "Search the official MCP registry (admin only)",
			description: "Sends one word of the search to registry.modelcontextprotocol.io, and the names of the repositories found to GitHub for their stars. Each item has the URL or the command to connect with; neither means it cannot be added here.",
			params:      []parameter{query("q", str(), true, "Words to look for (maximum 120 bytes)")},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"items": array(object(map[string]any{
						"id": str(), "name": str(), "description": str(), "publisher": str(), "version": str(), "homepage": str(), "stars": integer(),
						"url": str(), "command": str(), "args": array(str()),
						"values": array(object(map[string]any{"name": str(), "description": str(), "required": boolean(), "secret": boolean(), "default": str()}, "name", "description", "required", "secret")),
					}, "id", "name", "description", "publisher", "version", "values")),
				}, "items"),
			},
			extras: []string{"400", "403", "429", "502"},
		},
		"GET /api/v1/mcp-github/{owner}/{repo}": {
			summary:     "Read how to connect to the MCP server of a GitHub repository (admin only)",
			description: "Reads server.json and the settings shown in the README; nothing is run or saved. Empty when neither can be read. source names the file, and replace lists arguments that stand for the reader's own value. Values of secrets are never taken from the README.",
			params: []parameter{
				{Name: "owner", In: "path", Required: true, Description: "Repository owner", Schema: str()},
				{Name: "repo", In: "path", Required: true, Description: "Repository name", Schema: str()},
			},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"items": array(object(map[string]any{
						"id": str(), "name": str(), "description": str(), "publisher": str(), "version": str(), "homepage": str(),
						"source": str(), "replace": array(str()), "url": str(), "command": str(), "args": array(str()),
						"values": array(object(map[string]any{"name": str(), "description": str(), "required": boolean(), "secret": boolean(), "default": str()}, "name", "description", "required", "secret")),
					}, "id", "name", "description", "publisher", "version", "values")),
				}, "items"),
			},
			extras: []string{"400", "403", "429", "502"},
		},
		"GET /api/v1/plugins/sources": {
			summary:     "List saved GitHub plugin marketplace sources",
			description: "Reads saved marketplace metadata without making any network request.",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"sources": array(ref("PluginSource")),
				}, "sources"),
			},
		},
		"POST /api/v1/plugins/sources": {
			summary:     "Add a GitHub plugin marketplace source (admin only)",
			description: "Reads .claude-plugin/marketplace.json and the plugin and skill folders of the GitHub repository, and saves the list under the plugin home.",
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{"repo": str()}, "repo")},
			}},
			successCode: "201", successSchema: "PluginSource",
			extras: []string{"400", "403", "404", "409", "422", "429", "502"},
		},
		"DELETE /api/v1/plugins/sources/{source}": {
			summary:     "Remove a saved plugin marketplace source (admin only)",
			description: "Installed plugins from the source are kept.",
			params:      []parameter{{Name: "source", In: "path", Required: true, Description: "Source id (owner~repo)", Schema: str()}},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"id": str(), "removed": boolean()}, "id", "removed"),
			},
			extras: []string{"403", "404"},
		},
		"POST /api/v1/plugins/sources/{source}/refresh": {
			summary:       "Refresh a saved plugin marketplace source (admin only)",
			description:   "Fetches the latest marketplace.json and replaces the saved plugin list.",
			params:        []parameter{{Name: "source", In: "path", Required: true, Description: "Source id (owner~repo)", Schema: str()}},
			successSchema: "PluginSource",
			extras:        []string{"403", "404", "422", "429", "502"},
		},
		"POST /api/v1/plugins/sources/{source}/plugins/{plugin}/install": {
			summary:     "Install or update a plugin from a marketplace source (admin only)",
			description: "Downloads the plugin folder from the repository archive, installs it untrusted, and returns its view for review before trust.",
			params: []parameter{
				{Name: "source", In: "path", Required: true, Description: "Source id (owner~repo)", Schema: str()},
				{Name: "plugin", In: "path", Required: true, Description: "Plugin name", Schema: str()},
			},
			successSchema: "ClaudePluginView",
			extras:        []string{"403", "404", "409", "422", "502"},
		},
		"DELETE /api/v1/plugins/sources/{source}/plugins/{plugin}/install": {
			summary:     "Uninstall a plugin installed from a marketplace source (admin only)",
			description: "Removes the installed plugin folder, installed record, and trust entries. Works even when the source was removed.",
			params: []parameter{
				{Name: "source", In: "path", Required: true, Description: "Source id (owner~repo)", Schema: str()},
				{Name: "plugin", In: "path", Required: true, Description: "Plugin name", Schema: str()},
			},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"name": str(), "uninstalled": boolean()}, "name", "uninstalled"),
			},
			extras: []string{"403", "404"},
		},
		"GET /api/v1/plugins/marketplace": {
			summary:     "Search configured plugin marketplace catalogs",
			description: "Returns plugin metadata and installed-version status. Catalog source URLs and installation paths are never returned.",
			params:      []parameter{query("q", str(), false, "Case-insensitive terms matched against ID, name, version and description (maximum 120 bytes)")},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"items": array(object(map[string]any{
						"id": str(), "name": str(), "version": str(), "description": str(),
						"installed": boolean(), "enabled": boolean(), "installedVersion": str(), "updateAvailable": boolean(),
					}, "id", "name", "version", "description", "installed", "updateAvailable")),
				}, "items"),
			},
			extras: []string{"400", "502"},
		},
		"POST /api/v1/plugins/marketplace/{id}/install": {
			summary:        "Install a plugin from the configured catalog (admin only)",
			description:    "Requires an Idempotency-Key. Installation does not enable the plugin; enabling remains a separate explicit action.",
			params:         []parameter{pathID("Plugin catalog ID"), header("Idempotency-Key", "Unique key for safe retries")},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{"id": str(), "name": str(), "version": str(), "installed": boolean(), "enabled": boolean(), "updated": boolean()}, "id", "name", "version", "installed", "enabled", "updated")},
			extras:         []string{"400", "403", "404", "409", "502"},
		},
		"POST /api/v1/plugins/marketplace/{id}/update": {
			summary:        "Update an installed plugin from the configured catalog (admin only)",
			description:    "Requires an Idempotency-Key. Existing enabled state is preserved; the installed package manifest is revalidated before replacement.",
			params:         []parameter{pathID("Installed plugin catalog ID"), header("Idempotency-Key", "Unique key for safe retries")},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{"id": str(), "name": str(), "version": str(), "installed": boolean(), "enabled": boolean(), "updated": boolean()}, "id", "name", "version", "installed", "enabled", "updated")},
			extras:         []string{"400", "403", "404", "409", "502"},
		},
		"POST /api/v1/plugins/marketplace/{id}/enable": {
			summary:        "Enable an installed marketplace plugin (admin only)",
			description:    "Requires an Idempotency-Key. New installations remain disabled until this explicit operation is used.",
			params:         []parameter{pathID("Installed plugin catalog ID"), header("Idempotency-Key", "Unique key for safe retries")},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{"id": str(), "enabled": boolean()}, "id", "enabled")},
			extras:         []string{"400", "403", "404"},
		},
		"POST /api/v1/plugins/marketplace/{id}/disable": {
			summary:        "Disable an installed marketplace plugin (admin only)",
			params:         []parameter{pathID("Installed plugin catalog ID"), header("Idempotency-Key", "Unique key for safe retries")},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{"id": str(), "enabled": boolean()}, "id", "enabled")},
			extras:         []string{"400", "403", "404"},
		},
		"GET /api/v1/notify/webhook": {
			summary:     "Read Slack-compatible webhook configuration status (admin only)",
			description: "Returns only whether a webhook is configured and its source. The URL is never returned.",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"configured": boolean(), "source": strEnum("environment", "secret-store", "none")}, "configured", "source"),
			},
			extras: []string{"403", "500"},
		},
		"PUT /api/v1/notify/webhook": {
			summary:     "Save Slack-compatible webhook configuration (admin only)",
			description: "Accepts HTTPS only and stores the URL in the current user's protected secret store. The secret is not returned and saving does not send a message. CREATECODE_NOTIFY_WEBHOOK takes precedence; workspace .createcode/notify.json may override the user default.",
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{"webhookSecret": str()}, "webhookSecret")},
			}},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"configured": boolean(), "source": strEnum("environment", "secret-store", "none")}, "configured", "source"),
			},
			extras: []string{"400", "403", "500"},
		},
		"DELETE /api/v1/notify/webhook": {
			summary:     "Remove Slack-compatible webhook from the protected secret store (admin only)",
			description: "Environment and workspace-level configuration are not removed.",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"configured": boolean(), "source": strEnum("environment", "secret-store", "none")}, "configured", "source"),
			},
			extras: []string{"403", "500"},
		},
		"GET /api/v1/isolate": {
			summary:     "Report strict isolated execution availability",
			description: "Availability requires a Windows host, a Git workspace, and a usable managed clone root. Commands require Windows AppContainer and have no network capability.",
			params:      []parameter{sessionIDQ},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"available": boolean(), "managedDir": str(), "platform": str(),
					"networkAccess": boolean(), "appContainerNeeded": boolean(),
				}, "available", "managedDir", "platform", "networkAccess", "appContainerNeeded"),
			},
		},
		"POST /api/v1/isolate": {
			summary:     "Run a command in an independent isolated clone",
			description: "Requires admin scope and an Idempotency-Key. The clone starts at the workspace HEAD; uncommitted workspace changes are excluded. Only explicitly supplied allowReadDirs are added to its read access, and the command runs in a Windows AppContainer with network access disabled. There is no normal-privilege fallback.",
			params:      []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body:        jsonBody("IsolateRequest"), successSchema: "IsolateResponse",
			extras: []string{"400", "409", "501"},
		},
		"PUT /api/v1/settings": {
			summary:     "Update allowlisted user-level runtime settings (admin only)",
			description: "Atomically updates only model, baseURL, budgetTokens, budgetSteps, and maxConcurrency in the user config file. Requires the current file ETag in If-Match. Null removes a user-level override. Secrets, profile/auth settings, project files, and environment variables cannot be changed here. Environment, project, or profile values continue to take precedence; maxConcurrency requires a server restart.",
			params:      []parameter{header("If-Match", "ETag returned by GET /api/v1/settings")},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: func() map[string]any {
					schema := object(map[string]any{
						"model":          map[string]any{"anyOf": []any{str(), map[string]any{"type": "null"}}},
						"baseURL":        map[string]any{"anyOf": []any{str(), map[string]any{"type": "null"}}},
						"budgetTokens":   map[string]any{"anyOf": []any{map[string]any{"type": "integer", "minimum": 0}, map[string]any{"type": "null"}}},
						"budgetSteps":    map[string]any{"anyOf": []any{map[string]any{"type": "integer", "minimum": 0}, map[string]any{"type": "null"}}},
						"maxConcurrency": map[string]any{"anyOf": []any{map[string]any{"type": "integer", "minimum": 1}, map[string]any{"type": "null"}}},
					})
					schema["additionalProperties"] = false
					return schema
				}()},
			}},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"baseURL": str(), "model": str(), "profile": str(), "maxConcurrency": integer(),
					"budgetTokens": integer(), "budgetSteps": integer(), "apiKeySet": boolean(),
					"userConfig": anyJSON(), "configSources": anyJSON(), "canEditUserConfig": boolean(),
				}, "baseURL", "model", "maxConcurrency", "budgetTokens", "budgetSteps", "userConfig", "configSources", "canEditUserConfig"),
			},
			extras: []string{"400", "403", "412", "413", "428"},
		},
		"GET /api/v1/keymap": {
			summary: "Resolve key bindings",
			description: "Applies user > project > default precedence and returns the " +
				"effective bindings together with the built-in defaults.",
			params: []parameter{cwd}, successSchema: "KeymapResolution",
		},
		"PUT /api/v1/keymap": {
			summary: "Save user key bindings",
			description: "Validates the whole keymap and atomically replaces " +
				"~/.createcode/keymap.json. Duplicate keys in the same when scope are 409; " +
				"unknown commands, unsupported when expressions and bad keys are 422. " +
				"Complex when expressions beyond `field == \"value\"` are not supported.",
			params: []parameter{cwd}, body: jsonBody("KeymapConfig"),
			successSchema: "KeymapResolution", extras: []string{"400", "409", "422"},
		},

		"GET /api/v1/sessions": {
			summary: "List sessions", params: []parameter{limit, cursor}, successSchema: "SessionPage",
		},
		"GET /api/v1/sessions/search": {
			summary: "Search sessions by title or message body",
			params: []parameter{
				query("q", str(), true, "Search text"),
				query("limit", integer(), false, "Maximum results (default 50, max 200)"),
				query("all", boolean(), false, "Include archived and trashed sessions"),
			},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"items": array(object(map[string]any{
						"sessionId": str(),
						"title":     str(),
						"updatedAt": integer(),
						"snippet":   str(),
						"role":      str(),
					}, "sessionId", "title", "updatedAt", "snippet", "role")),
				}, "items"),
			},
			extras: []string{"400"},
		},
		"POST /api/v1/sessions": {
			summary: "Create a session",
			description: "Requires an Idempotency-Key. workspaceType=temporary allocates a " +
				"server-owned workspace and rejects cwd.",
			params: []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body:   jsonBody("SessionCreateRequest"), successCode: "201", successSchema: "SessionCreateResponse",
			extras: []string{"400", "409", "422"},
		},
		"GET /api/v1/sessions/{id}": {
			summary: "Read a session", params: []parameter{pathID("Session id")},
			successSchema: "Session", extras: []string{"404"},
		},
		"GET /api/v1/sessions/{id}/checkpoints": {
			summary:     "Preview files that a checkpoint restore would change",
			description: "Returns the saved pre-session state for each checkpointed path, its current action (restored, modified, deleted, or empty when unchanged), and an opaque revision. Send that revision as expectedRevision to POST /revert. A change to a checkpointed file after this preview causes the restore to return 409 and requires a new preview. An optional cwd only verifies the session's recorded workspace.",
			params: []parameter{
				pathID("Session id"),
				query("cwd", str(), false, "Optional verification only; must match the recorded session workspace"),
			},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"items": array(object(map[string]any{
						"path": str(), "existed": boolean(), "action": str(),
					}, "path", "existed", "action")),
					"revision": str(),
				}, "items", "revision"),
			},
			extras: []string{"404", "409"},
		},
		"POST /api/v1/sessions/{id}/revert": {
			summary: "Restore session files to their recorded pre-session state",
			description: "Restores checkpointed files only inside the workspace recorded for the session. " +
				"An optional cwd in the JSON body or query must match that workspace; it cannot select a different target. " +
				"Sessions without a recorded workspace are rejected. Temporary sessions are restricted to their assigned workspace. " +
				"expectedRevision from the latest GET /api/v1/sessions/{id}/checkpoints preview is required. The restore is rejected with 409 if a run is active or any checkpointed file changed since preview, which also prevents stale restore requests from being replayed.",
			params: []parameter{
				pathID("Session id"),
				query("cwd", str(), false, "Optional verification only; must match the recorded session workspace"),
			},
			body:   &requestBody{Required: true, Content: map[string]mediaType{"application/json": {Schema: ref("SessionRevertRequest")}}},
			extras: []string{"400", "404", "409"},
		},
		"PATCH /api/v1/sessions/{id}": {
			summary: "Update session metadata", params: []parameter{
				pathID("Session id"), header("If-Match", "ETag returned by GET; * forces the update"),
			},
			body: jsonBody("SessionUpdateRequest"), successSchema: "Session",
			extras: []string{"400", "404", "412", "428"},
		},
		"DELETE /api/v1/sessions/{id}": {
			summary:     "Permanently delete a session",
			description: "Answers 409 with code run_active and changes nothing while the session has a pending or running run. With stopRunning=true it stops the run, waits for it to end, and then deletes.",
			params:      []parameter{pathID("Session id"), query("stopRunning", boolean(), false, "Stop an active run first")},
			successCode: "204", extras: []string{"404", "409"},
		},
		"GET /api/v1/sessions/{id}/model": {
			summary: "Read a session's effective model", params: []parameter{pathID("Session id")},
			successSchema: "SessionModelResponse", extras: []string{"404"},
		},
		"PUT /api/v1/sessions/{id}/model": {
			summary: "Set a session's model", params: []parameter{pathID("Session id")},
			description: "Catalog names are normalized to their API ID. Unknown identifiers are " +
				"accepted when they are well formed; malformed values are 422.",
			body: jsonBody("SessionModelRequest"), successSchema: "SessionModelResponse",
			extras: []string{"400", "404", "422"},
		},
		"GET /api/v1/sessions/{id}/messages": {
			summary: "List session messages", params: []parameter{pathID("Session id")},
			successSchema: "MessagesResponse",
		},
		"POST /api/v1/sessions/{id}/messages": {
			summary: "Append messages to a session", params: []parameter{
				pathID("Session id"), header("Idempotency-Key", "Unique key for safe retries"),
			},
			body: jsonBody("AppendMessagesRequest"), successCode: "201",
			successSchema: "AppendMessagesResponse", extras: []string{"400", "404"},
		},
		"GET /api/v1/sessions/{id}/messages/{seq}": {
			summary: "Read one stored message", successSchema: "StoredMessage", extras: []string{"400", "404"},
		},
		"PATCH /api/v1/sessions/{id}/messages/{seq}": {
			summary: "Edit a user or assistant message", params: []parameter{
				header("If-Match", "ETag returned by GET; * forces the update"),
			},
			body: jsonBody("MessageEditRequest"), successSchema: "StoredMessage",
			extras: []string{"400", "404", "412", "428"},
		},
		"PUT /api/v1/sessions/{id}/messages/{seq}": {
			summary: "Replace a user or assistant message", params: []parameter{
				header("If-Match", "ETag returned by GET; * forces the update"),
			},
			body: jsonBody("MessageEditRequest"), successSchema: "StoredMessage",
			extras: []string{"400", "404", "412", "428"},
		},
		"GET /api/v1/sessions/{id}/plan": {
			summary:       "Read the newest plan version and its decision history",
			params:        []parameter{pathID("Session id")},
			successSchema: "Plan", extras: []string{"404"},
		},
		"POST /api/v1/sessions/{id}/plan/decision": {
			summary: "Approve, request revision of, or reject the current plan",
			description: "A plan must be submitted first (422), a second approval is 409, " +
				"and an unknown decision is 400. With version set, a plan that has a newer version is 409 and stays undecided.",
			params: []parameter{pathID("Session id")},
			body:   jsonBody("PlanDecisionRequest"), successSchema: "Plan",
			extras: []string{"400", "404", "409", "422"},
		},

		"POST /api/v1/prompt": {
			summary: "Run a prompt",
			description: "Synchronous by default; async=true (or ?async=1) admits a run and " +
				"returns 202 with a Location. Requires an Idempotency-Key.",
			params: []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body:   jsonBody("PromptRequest"), successSchema: "PromptReply",
			extras: []string{"400", "403", "404", "409", "422", "501", "503"},
		},
		"POST /api/v1/attachments/render": {
			summary:     "Read workspace text, images, and bounded PDF previews for a session composer",
			description: "Requires the owning session/workspace association. Text/code is limited to 1 MiB per file; PDFs are limited to 10 MiB each, 4 files and 20 MiB combined. PDF bytes are returned as base64 only to the authenticated local UI for bundled PDF.js extraction and page preview. Scanned PDFs attach only the rendered first page as an image; no OCR is performed.",
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{
					"cwd": str(), "sessionID": str(), "paths": array(str()), "images": array(str()), "pdfs": array(str()), "prompt": str(),
				}, "sessionID")},
			}},
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"rendered": str(),
					"parts":    array(anyJSON()),
					"pdfs":     array(object(map[string]any{"path": str(), "data": str()}, "path", "data")),
				}, "rendered", "parts", "pdfs"),
			},
			extras: []string{"400", "403", "404", "413"},
		},
		"POST /api/v1/inject": {
			summary: "Inject text into a running agent", body: jsonBody("InjectRequest"),
			successSchema: "InjectResponse", extras: []string{"400", "404"},
		},
		"GET /api/v1/inject": {
			summary:     "List queued instructions for an active run",
			description: "Returns the injected instruction texts that have not been consumed yet. When no run is active for the session, runID is empty and pending is an empty array.",
			params: []parameter{
				query("session", str(), true, "Session to inspect"),
				query("runID", str(), false, "Active run id (default: the session's active run)"),
			},
			successSchema: "InjectListResponse", extras: []string{"400", "404"},
		},
		"POST /api/v1/cancel": {
			summary: "Cancel a run or a session's run", body: jsonBody("CancelRequest"),
			successSchema: "PromptReply", extras: []string{"400", "404", "409"},
		},
		"GET /api/v1/status": {summary: "Snapshot runs, jobs, live agents and execution capacity", successSchema: "StatusSnapshot"},
		"GET /api/v1/events": {
			summary: "Stream events (Server-Sent Events)",
			params: []parameter{
				query("session", str(), false, "Only events for this session"),
				query("since", integer(), false, "Resume after this event id"),
				header("Last-Event-ID", "Resume point emitted by a previous stream"),
			},
			successType: "text/event-stream",
		},
		"GET /api/v1/events/history": {
			summary: "Read persisted events",
			params: []parameter{
				query("session", str(), false, "Only events for this session"),
				query("since", integer(), false, "Only events after this id"),
				query("limit", integer(), false, "Page size (default 200, max 1000)"),
			},
			successSchema: "EventsResponse",
		},
		"GET /api/v1/run-audits": {
			summary:     "Read bounded, redacted completion-audit results for one session",
			description: "Read-only. Requires an explicit session. Returns at most 50 newest audit summaries; goal text, run IDs, command lines and captured stdout/stderr are excluded. Individual audit payloads larger than 64 KiB or inconsistent audit results are marked as unavailable.",
			params: []parameter{
				query("session", str(), true, "Selected session ID"),
				query("limit", integer(), false, "Page size (default 20, max 50)"),
			},
			successSchema: "RunAuditResultsResponse", extras: []string{"400", "404"},
		},
		"GET /api/v1/test-results": {
			summary:     "Read explicitly selected workspace JUnit reports",
			description: "Read-only. This endpoint never runs tests. Supply 1–20 workspace-relative report paths; each file is limited to 8 MiB and the combined input to 16 MiB. Temporary workspaces require their owning session ID.",
			params: []parameter{
				cwd, sessionIDQ,
				query("path", map[string]any{"type": "array", "items": str(), "minItems": 1, "maxItems": 20}, true, "Repeated workspace-relative JUnit XML report path; each path must identify a regular file inside the workspace"),
			},
			successSchema: "TestResultsResponse", extras: []string{"400", "403", "404", "409", "413", "422"},
		},
		"GET /api/v1/worktrees": {
			summary:       "Read worktrees and bounded per-worktree status for an explicitly selected repository",
			description:   "Read-only. Returns at most 50 worktrees with path, branch, detached/current identity, and status file-entry counts. Staged and unstaged counts may overlap. status_available=false means status could not be read and all counts must be treated as unknown, not zero. No diff contents are returned. includeAncestry=1 adds a bounded comparison of committed HEAD ancestry and changed path names against the selected worktree; uncommitted changes are excluded, and path overlap is not a merge-conflict prediction.",
			params:        []parameter{cwd, sessionIDQ, query("includeAncestry", strEnum("0", "1"), false, "Include bounded committed worktree ancestry and shared changed-path candidates")},
			successSchema: "WorktreeStatusResponse", extras: []string{"400", "409"},
		},

		"POST /api/v1/teams/run": {
			summary:     "Run a Plan-only prompt through independent agent profiles",
			description: "Requires admin scope and an Idempotency-Key. Creates one persistent project conversation per selected profile and returns each response. Runs are Plan-only and support persistent project workspaces; temporary workspaces are rejected.",
			params:      []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{
					"sessionID": str(), "cwd": str(), "prompt": str(),
					"agents": map[string]any{"type": "array", "minItems": 2, "maxItems": 8, "items": str()},
				}, "sessionID", "prompt", "agents")},
			}},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{
				"mode": strEnum("plan"), "results": map[string]any{"type": "array", "items": object(map[string]any{
					"name": str(), "model": str(), "sessionID": str(), "output": str(), "error": str(),
				}, "name", "sessionID")},
			}, "mode", "results")},
			extras: []string{"400", "403", "404", "409", "413", "500", "503"},
		},
		"GET /api/v1/runs": {summary: "List runs", params: []parameter{limit, cursor}, successSchema: "RunPage"},
		"GET /api/v1/runs/limits": {
			summary:       "Read the run wall-clock limits",
			description:   "defaultTimeoutSeconds is the server default (0 means no limit); maxTimeoutSeconds is the largest value a run may request.",
			successSchema: "RunLimitsResponse",
		},
		"GET /api/v1/runs/{id}": {
			summary: "Read a run", params: []parameter{pathID("Run id")},
			successSchema: "Run", extras: []string{"404"},
		},
		"GET /api/v1/runs/{id}/detail": {
			summary:       "Read a run with tool intents, children, resume and retry eligibility",
			description:   "resume reports whether POST /api/v1/runs/{id}/resume would accept this run, using the same conditions without writing. reason is one of not_agent, no_goal, completed, unknown_outcome, not_failed, not_turn_limit, already_resumed, open_intents, stopped, session_busy, active or workspace_missing. resumed_run_id is set only when reason is already_resumed. retry reports whether POST /api/v1/runs/{id}/retry would accept this run: not_agent, already_retried, completed, unknown_outcome, not_failed, use_resume, open_intents, newer_run, session_busy, active or workspace_missing.",
			params:        []parameter{pathID("Run id")},
			successSchema: "RunDetail", extras: []string{"404"},
		},
		"POST /api/v1/runs/{id}/cancel": {
			summary: "Cancel a run", params: []parameter{pathID("Run id")},
			extras: []string{"404", "409"},
		},
		"POST /api/v1/runs/{id}/retry": {
			summary:     "Retry a failed run from its failed step",
			description: "Requires an Idempotency-Key and an empty JSON object. Admits a new run in the same session that continues from the step that failed. Returns 409 with the reason code when the run is not retryable or was already retried.",
			params:      []parameter{pathID("Run id"), header("Idempotency-Key", "Unique key for safe retries")},
			body:        jsonBody("RunRetryRequest"),
			successContent: map[string]map[string]any{"application/json": object(map[string]any{
				"runID": str(), "location": str(), "retriedFrom": str(),
			}, "runID", "location", "retriedFrom")},
			extras: []string{"400", "403", "404", "409", "501", "503"},
		},

		"GET /api/v1/fs": {
			summary: "Read a workspace file",
			params: []parameter{
				query("path", str(), true, "Path relative to the workspace root"),
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				sessionIDQ,
			},
			successType: "text/plain", extras: []string{"400", "404"},
		},
		"GET /api/v1/fs/tree": {
			summary:     "List directories for project selection",
			description: "Returns one directory level and the absolute root path. Use home=1 to start at the connected server user's home directory; home and cwd are mutually exclusive. This is the server filesystem, not the browser device's local folders.",
			params: []parameter{
				query("cwd", str(), false, "Explicit workspace root"),
				query("home", strEnum("1"), false, "Use the connected server user's home directory as the root"),
				query("path", str(), false, "Directory relative to the selected root (default .)"),
				query("limit", integer(), false, "Page size (default 100, max 500)"),
				query("cursor", str(), false, "Opaque cursor for the next page"),
				sessionIDQ,
			},
			successSchema: "WorkspaceTreePage", extras: []string{"400", "403"},
		},
		"PUT /api/v1/fs": {
			summary: "Write a workspace file",
			params: []parameter{
				query("path", str(), true, "Path relative to the workspace root"),
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				sessionIDQ,
				header("If-Match", "ETag returned by GET; * forces the write"),
			},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"text/plain": {Schema: str()},
			}},
			successSchema: "FileWriteResponse", extras: []string{"400", "412", "428"},
		},
		"POST /api/v1/fs/operations": {
			summary:     "Create a workspace file or folder, or rename a regular file",
			description: "File and folder creation are exclusive. Rename supports regular files and never replaces an existing destination. All paths must remain inside the workspace; parent directories must already exist and cannot be symlinks. Filesystems without hard-link support may reject rename.",
			params:      []parameter{query("cwd", str(), false, "Workspace root (default: server cwd)"), sessionIDQ},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{
					"action": strEnum("create-file", "create-folder", "rename-file"),
					"path":   str(), "new_path": str(),
				}, "action", "path")},
			}},
			extras: []string{"400", "403", "404", "409", "413", "500"},
		},
		"GET /api/v1/files": {
			summary: "Read a workspace file",
			params: []parameter{
				query("path", str(), true, "Path relative to the workspace root"),
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				sessionIDQ,
			},
			successType: "text/plain", extras: []string{"400", "404"},
		},
		"PUT /api/v1/files": {
			summary: "Write a workspace file",
			params: []parameter{
				query("path", str(), true, "Path relative to the workspace root"),
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				sessionIDQ,
				header("If-Match", "ETag returned by GET; * forces the write"),
			},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"text/plain": {Schema: str()},
			}},
			successSchema: "FileWriteResponse", extras: []string{"400", "412", "428"},
		},
		"GET /api/v1/files/tree": {
			summary: "List a workspace directory tree",
			description: "Returns files and directories only. Excludes .git, node_modules and " +
				".createcode. depth is clamped to 1..5 and results stop at 2000 entries with truncated=true.",
			params: []parameter{
				query("path", str(), false, "Directory relative to the workspace root (default .)"),
				query("depth", integer(), false, "Recursion depth (default 1, max 5)"),
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				sessionIDQ,
			},
			successSchema: "FileTreeResponse", extras: []string{"400", "404"},
		},
		"GET /api/v1/files/content": {
			summary: "Read a workspace file with its ETag",
			params: []parameter{
				query("path", str(), true, "Path relative to the workspace root"),
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				sessionIDQ,
			},
			successSchema: "FileContentResponse", extras: []string{"400", "404"},
		},
		"PUT /api/v1/files/content": {
			summary: "Inline-edit a workspace file with conflict detection",
			description: "Requires base_etag or If-Match (If-Match wins when both are supplied). " +
				"A stale validator returns 409 with current_etag and current_content_hash. " +
				"Bodies are limited to 2 MiB and NUL bytes are rejected. Writes are atomic and do " +
				"not run the agent auto-format hook, so the user's content is preserved verbatim.",
			params: []parameter{
				query("path", str(), true, "Path relative to the workspace root"),
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				sessionIDQ,
				optionalHeader("If-Match", "ETag returned by GET; wins over base_etag; * forces the write"),
			},
			body:          jsonBody("FileInlineEditRequest"),
			successSchema: "FileInlineEditResponse", extras: []string{"400", "409", "413", "428"},
		},
		"GET /api/v1/files/history": {
			summary:     "Read a file's saved versions and the AI's last proposal",
			description: "Returns checkpoint snapshots newest first, each with origin agent, user or restore. proposal describes the newest agent (or legacy) row: available=false with reason none (never written), too_large (after-content over 1 MiB, not stored) or legacy (recorded before after-content existed). etag is the current file's ETag, for POST /files/history/restore.",
			params: []parameter{
				query("path", str(), true, "Path relative to the workspace root"),
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				query("session", str(), false, "Only versions from this session"),
				sessionIDQ,
				query("limit", integer(), false, "Page size (default 50, max 500)"),
			},
			successSchema: "FileHistoryResponse", extras: []string{"400"},
		},
		"POST /api/v1/files/history/restore": {
			summary:     "Restore a file to the AI's last proposal",
			description: "Writes the newest agent proposal over the file after saving the current content as an origin restore row. expected_etag is required: a mismatch returns 409 with the current etag so a concurrent edit is not overwritten. 404 when the AI never wrote the file, 422 when the proposal is too large or legacy. Deletes the file when the proposal was a deletion.",
			params: []parameter{
				query("cwd", str(), false, "Workspace root (default: server cwd)"),
				query("session", str(), false, "Labels the saved restore row"),
				sessionIDQ,
			},
			body:          jsonBody("FileHistoryRestoreRequest"),
			successSchema: "FileHistoryRestoreResponse", extras: []string{"400", "404", "409", "422"},
		},
		"POST /api/v1/search/check": {
			summary:     "Check a web search service",
			description: "With url, requests <url>/search?q=createcode&format=json for SearXNG with an 8s timeout through the shared network guard. An empty url checks SEARXNG_URL, then the searxngURL setting. With service, runs one search for createcode (limit 3) against that service's key. Returns HTTP 200 with ok=false and a message when the service is misconfigured or unreachable. url and service together are 400. Requires admin scope.",
			body: &requestBody{Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{"url": str(), "service": str()})},
			}},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{
				"ok": boolean(), "status": integer(), "results": integer(), "message": str(), "url": str(),
			}, "ok", "status", "results", "message", "url")},
			extras: []string{"400", "403"},
		},
		"GET /api/v1/search/setup": {
			summary:        "Web search status",
			description:    "Names the service the websearch tool uses now (empty when none), the saved selected service, whether the environment or tools configuration fixes the provider, the available keyed services, and the state of the SearXNG CreateCode manages. searxng.method says how it runs or would run: container (Docker or Podman) or native (a child process of this server); canSetUp is false when neither is possible here. Changes nothing.",
			successContent: map[string]map[string]any{"application/json": searchSetupResponse()},
		},
		"POST /api/v1/search/setup": {
			summary:        "Set up web search",
			description:    "Downloads SearXNG and starts it on a loopback port, in Docker or Podman when one is running and otherwise as a child process of this server with its own Python, runs one test search, and saves its address. Returns before the download finishes; poll GET until searxng.state is no longer working. Requires admin scope.",
			successCode:    "202",
			successContent: map[string]map[string]any{"application/json": searchSetupResponse()},
			extras:         []string{"403", "409"},
		},
		"DELETE /api/v1/search/setup": {
			summary:        "Remove the managed web search",
			description:    "Removes the SearXNG CreateCode set up (its container, or its folder and process) and clears the saved address if it points there. Requires admin scope.",
			successContent: map[string]map[string]any{"application/json": searchSetupResponse()},
			extras:         []string{"403", "409"},
		},
		"PUT /api/v1/search/services/{service}": {
			summary:     "Select a web search service",
			description: "Saves an optional API key for the service, then saves it as the chosen web search service. SearXNG takes no key and needs a saved or environment address. A keyed service needs a saved or environment key. A custom service may be chosen without a key; a key is accepted only for an https or local address. Requires admin scope.",
			params:      []parameter{{Name: "service", In: "path", Required: true, Description: "searxng, brave, tavily, exa, serper, or a custom service id", Schema: str()}},
			body: &requestBody{Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{"apiKey": str()})},
			}},
			successContent: map[string]map[string]any{"application/json": searchSetupResponse()},
			extras:         []string{"400", "403", "404", "409"},
		},
		"DELETE /api/v1/search/services/{service}": {
			summary:        "Remove a search service key",
			description:    "Removes the saved API key for a keyed service and clears the saved choice when it was selected and no environment key remains. Requires admin scope.",
			params:         []parameter{{Name: "service", In: "path", Required: true, Description: "brave, tavily, exa, or serper", Schema: str()}},
			successContent: map[string]map[string]any{"application/json": searchSetupResponse()},
			extras:         []string{"403", "404"},
		},
		"POST /api/v1/search/custom": {
			summary:     "Add a web search service",
			description: "Defines a service by URL: compatible with brave, tavily, exa, or serper, a SearXNG instance, or any JSON search API. Creates an id from the name, saves the optional key, and selects the service in one settings update. A duplicate address and format is 409. A key over plain http to a remote host is 400 and nothing is saved. Requires admin scope.",
			body: &requestBody{Required: true, Content: map[string]mediaType{"application/json": {Schema: object(map[string]any{
				"name": str(), "url": str(), "format": strEnum("searxng", "brave", "tavily", "exa", "serper", "json"),
				"method": strEnum("GET", "POST"), "queryParam": str(), "keyIn": strEnum("header", "query"), "keyName": str(),
				"resultsPath": str(), "titleField": str(), "urlField": str(), "snippetField": str(), "apiKey": str(),
			}, "name", "url", "format")}}},
			successCode:    "201",
			successContent: map[string]map[string]any{"application/json": searchSetupResponse()},
			extras:         []string{"400", "403", "409"},
		},
		"PUT /api/v1/search/custom/{service}": {
			summary:     "Change a web search service",
			description: "Replaces the fields of a custom service. A change of scheme, host, or port removes its saved key before the new URL is stored. A duplicate address and format is 409. Requires admin scope.",
			params:      []parameter{{Name: "service", In: "path", Required: true, Description: "Custom search service id", Schema: str()}},
			body: &requestBody{Required: true, Content: map[string]mediaType{"application/json": {Schema: object(map[string]any{
				"name": str(), "url": str(), "format": strEnum("searxng", "brave", "tavily", "exa", "serper", "json"),
				"method": strEnum("GET", "POST"), "queryParam": str(), "keyIn": strEnum("header", "query"), "keyName": str(),
				"resultsPath": str(), "titleField": str(), "urlField": str(), "snippetField": str(),
			}, "name", "url", "format")}}},
			successContent: map[string]map[string]any{"application/json": searchSetupResponse()},
			extras:         []string{"400", "403", "404", "409"},
		},
		"DELETE /api/v1/search/custom/{service}": {
			summary:        "Remove a web search service",
			description:    "Removes the custom service and its saved key, and clears the saved choice when it was selected. Requires admin scope.",
			params:         []parameter{{Name: "service", In: "path", Required: true, Description: "Custom search service id", Schema: str()}},
			successContent: map[string]map[string]any{"application/json": searchSetupResponse()},
			extras:         []string{"403", "404"},
		},

		"GET /api/v1/search": {
			summary: "Full-text session search",
			params: []parameter{
				query("q", str(), true, "Search text"),
				query("session", str(), false, "Limit to one session"),
				query("project", str(), false, "Limit to one project path"),
				query("scope", str(), false, "all, project or session"),
				query("role", str(), false, "Speaker filter"),
				query("status", str(), false, "Status filter"),
				query("sort", str(), false, "Sort order"),
				limit, cursor,
			},
			extras: []string{"400"},
		},

		"GET /api/v1/git/status": {
			summary: "Workspace git status",
			params: []parameter{
				query("cwd", str(), false, "Workspace root"), sessionIDQ,
				query("includeLineStats", boolean(), false, "Opt in to bounded per-file added/deleted line counts. Returns no diff text; binary and untracked counts are null."),
				query("includeDiffPreview", boolean(), false, "Opt in to a bounded, read-only HEAD-to-worktree text hunk preview for the explicitly selected workspace. Requires backup authorization and revalidates repository state."),
			},
			successSchema: "GitStatusResponse", extras: []string{"400", "409", "413", "500"},
		},
		"GET /api/v1/git/stage-preview": {
			summary: "Preview unstaged Git hunks for one tracked file",
			params: []parameter{
				query("cwd", str(), false, "Workspace root"), sessionIDQ,
				query("path", str(), true, "Exact path within the selected repository"),
				query("layer", str(), true, "worktree for unstaged changes or index for staged changes"),
				query("expectedState", str(), true, "Repository state shown by the Git status snapshot"),
			},
			successSchema: "GitStageHunkPreview", extras: []string{"400", "403", "409", "413"},
		},
		"GET /api/v1/git/history": {
			summary: "Workspace git history",
			params: []parameter{
				query("cwd", str(), false, "Workspace root"), sessionIDQ,
				query("cursor", integer(), false, "Nonnegative offset"), query("limit", integer(), false, "Page size"),
				query("branches", boolean(), false, "Include commits reachable from local and fetched remote-tracking branches"),
			},
			extras: []string{"400"},
		},
		"GET /api/v1/git/file-history": {
			summary: "Read commit history for one selected workspace file",
			params: []parameter{
				query("cwd", str(), false, "Selected workspace root"), sessionIDQ,
				query("path", str(), true, "Workspace-relative file path; follows Git rename detection heuristics"),
				query("limit", integer(), false, "Recent commit page size, 1-100 (default 50)"),
			},
			successSchema: "GitFileHistoryResponse", extras: []string{"400", "403", "405", "413"},
		},
		"GET /api/v1/git/branch-admin": {
			summary: "Read local branch tips and GitHub protection metadata",
			params: []parameter{
				query("cwd", str(), false, "Explicit workspace or repository root"), sessionIDQ,
				query("limit", integer(), false, "Maximum local and GitHub branches to return (1-100; default 100)"),
			},
			successSchema: "GitBranchAdminResponse", extras: []string{"400", "403", "405"},
		},
		"GET /api/v1/git/show": {
			summary: "Show a revision or file",
			params: []parameter{
				query("cwd", str(), false, "Workspace root"), sessionIDQ,
				query("revision", str(), false, "Git revision"), query("path", str(), false, "Path within the revision"),
			},
			extras: []string{"400"},
		},
		"GET /api/v1/git/branches": {
			summary: "List branches", params: []parameter{query("cwd", str(), false, "Workspace root"), sessionIDQ},
			successSchema: "BranchesResponse", extras: []string{"400"},
		},
		"POST /api/v1/git/stage": {
			summary: "Stage paths", params: []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body: jsonBody("GitStageRequest"), successSchema: "GitStageResponse", extras: []string{"400"},
		},
		"POST /api/v1/git/stage-hunks": {
			summary: "Stage selected hunks after explicit review",
			params:  []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body:    jsonBody("GitStageHunksRequest"), successSchema: "GitStageHunksResponse", extras: []string{"400", "403", "409"},
		},
		"POST /api/v1/git/commit": {
			summary: "Create a commit", params: []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body: jsonBody("GitCommitRequest"), successSchema: "GitCommitResponse", extras: []string{"400", "409"},
		},

		"GET /api/v1/schedules": {summary: "List schedules", params: []parameter{query("status", str(), false, "Status filter")}},
		"GET /api/v1/triggers": {
			summary:     "List file triggers for a workspace",
			description: "With sessionID, reads the configuration for that session's workspace. cwd, when supplied, must match it. Without sessionID, only the legacy server working directory is used. A configured rule queues a Plan task when a matching file changes.",
			params:      []parameter{query("sessionID", str(), false, "Session that selects and authorizes the trigger workspace"), query("cwd", str(), false, "Must match the selected session workspace; omitted for legacy server working directory")},
			extras:      []string{"400", "403", "404", "409", "422"},
		},
		"PUT /api/v1/triggers": {
			summary:     "Replace file trigger rules for a workspace",
			description: "With sessionID, replaces only the selected session workspace configuration and updates its watcher without replaying prior file changes. cwd, when supplied, must match it. Without sessionID, only the legacy server working directory is used.",
			params:      []parameter{query("sessionID", str(), false, "Session that selects and authorizes the trigger workspace"), query("cwd", str(), false, "Must match the selected session workspace; omitted for legacy server working directory")},
			body:        &requestBody{Required: true, Content: map[string]mediaType{"application/json": {Schema: object(map[string]any{"triggers": array(object(map[string]any{"name": str(), "glob": str(), "prompt": str()}, "name", "glob", "prompt"))}, "triggers")}}},
			extras:      []string{"400", "403", "404", "409", "422"},
		},
		"POST /api/v1/triggers": {
			summary:     "Replace file trigger rules for a workspace",
			description: "Legacy POST alias for PUT. With sessionID, replaces only the selected session workspace configuration and updates its watcher. cwd, when supplied, must match it.",
			params:      []parameter{query("sessionID", str(), false, "Session that selects and authorizes the trigger workspace"), query("cwd", str(), false, "Must match the selected session workspace; omitted for legacy server working directory"), optionalHeader("Idempotency-Key", "Unique key for safe retries")},
			body:        &requestBody{Required: true, Content: map[string]mediaType{"application/json": {Schema: object(map[string]any{"triggers": array(object(map[string]any{"name": str(), "glob": str(), "prompt": str()}, "name", "glob", "prompt"))}, "triggers")}}},
			extras:      []string{"400", "403", "404", "409", "422"},
		},
		"DELETE /api/v1/triggers/{name}": {
			summary: "Delete a file trigger",
			params:  []parameter{{Name: "name", In: "path", Required: true, Description: "Trigger name", Schema: str()}, query("sessionID", str(), false, "Session that selects and authorizes the trigger workspace"), query("cwd", str(), false, "Must match the selected session workspace; omitted for legacy server working directory")},
			extras:  []string{"400", "403", "404", "409", "422"},
		},
		"POST /api/v1/schedules": {
			summary: "Create a one-time or recurring schedule", description: "Recurring schedules support daily, weekly, and monthly cadences in an IANA timezone. Stop after a bounded occurrence count or at a timestamp. Missed occurrences are skipped rather than replayed.", params: []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{"session": str(), "cwd": str(), "prompt": str(), "mode": str(), "model": str(), "agentName": str(), "run_at": integer(), "recurrence": map[string]any{"type": "string", "enum": []string{"", "daily", "weekly", "monthly"}}, "every": map[string]any{"type": "integer", "minimum": 1, "maximum": 30}, "timezone": str(), "stopAfter": map[string]any{"type": "integer", "minimum": 0, "maximum": 10000}, "stopAt": integer()}, "session", "cwd", "prompt", "run_at")},
			}},
			successCode: "201", extras: []string{"400", "422"},
		},
		"GET /api/v1/operations/{operation}/{key}": {
			summary: "Read idempotency operation status", successSchema: "IdempotencyStatus",
			extras: []string{"404"},
		},
		"POST /api/v1/approvals/{id}/{action}": {
			summary:     "Decide a pending approval",
			description: "action is allow, deny, allow-always or allow-session. Repeating the same decision returns 200 with the current approval and X-CreateCode-Idempotent-Replay: true; a different decision returns 409.",
			params: []parameter{
				{Name: "action", In: "path", Required: true, Schema: map[string]any{
					"type": "string", "enum": []string{"allow", "deny", "allow-always", "allow-session"},
				}},
			},
			extras: []string{"404", "409"},
		},
		"GET /api/v1/push/vapid-public-key": {
			summary: "Read the VAPID public key (admin only)",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"publicKey": str()}, "publicKey"),
			},
			extras: []string{"403", "503"},
		},
		"GET /api/v1/push/subscriptions": {
			summary:     "List stored push subscriptions (admin only)",
			description: "Returns only the id, endpoint host, label, timestamps and failure count. Endpoint paths and subscription keys are never returned.",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{
					"items": array(object(map[string]any{
						"id": str(), "host": str(), "label": str(),
						"createdAt": integer(), "lastSuccessAt": integer(), "failures": integer(),
					}, "id", "host", "label", "createdAt", "lastSuccessAt", "failures")),
				}, "items"),
			},
			extras: []string{"403"},
		},
		"POST /api/v1/push/subscriptions": {
			summary:     "Register a browser push subscription (admin only)",
			description: "Stores the endpoint and its RFC 8291 keys. The endpoint must be an HTTPS URL on a known push service. Returns 201 for a new endpoint and 200 when it already existed. The body is limited to 8 KiB and at most 32 devices are stored.",
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{
					"endpoint": str(), "expirationTime": anyJSON(),
					"keys":  object(map[string]any{"p256dh": str(), "auth": str()}, "p256dh", "auth"),
					"label": str(),
				}, "endpoint", "keys")},
			}},
			successCode: "201",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"id": str()}, "id"),
			},
			extras: []string{"400", "403", "409", "413"},
		},
		"DELETE /api/v1/push/subscriptions/{id}": {
			summary:     "Delete a push subscription (admin only)",
			successCode: "204",
			extras:      []string{"403", "404"},
		},
		"POST /api/v1/push/test": {
			summary:     "Send a test push notification to every device (admin only)",
			successCode: "202",
			successContent: map[string]map[string]any{
				"application/json": object(map[string]any{"sent": integer()}, "sent"),
			},
			extras: []string{"403", "503"},
		},

		"POST /api/v1/workflows/{name}/run": {
			summary: "Run a workflow",
			params: []parameter{
				header("Idempotency-Key", "Unique key for safe retries"),
				sessionIDQ,
			},
			body: &requestBody{Required: false, Content: map[string]mediaType{
				"application/json": {Schema: map[string]any{"type": "object", "additionalProperties": true}},
			}},
			extras: []string{"400", "404", "409", "422"},
		},
		"GET /api/v1/sessions/{id}/export": {
			summary: "Export one session as JSON", params: []parameter{pathID("Session id")},
			extras: []string{"404"},
		},
		"POST /api/v1/backup": {
			summary: "Create a store backup", params: []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			extras: []string{"409", "503"},
		},
		"POST /api/v1/restore": {
			summary:     "Restore a verified backup into a separate database file",
			description: "Requires admin authorization and an Idempotency-Key. Upload application/vnd.sqlite3 with dest and confirm=true query parameters to create a new workspace-relative database file. Existing files, the active database, and paths outside the server workspace are never overwritten. The legacy JSON path form remains available for server-local backup files.",
			params: []parameter{
				header("Idempotency-Key", "Unique key for safe retries"),
				query("dest", str(), false, "Required for binary upload: new workspace-relative database path"),
				query("confirm", boolean(), false, "Required for binary upload; must be true"),
			},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/vnd.sqlite3": {Schema: map[string]any{"type": "string", "format": "binary"}},
				"application/json": {Schema: map[string]any{"type": "object", "required": []string{"path", "dest", "confirm"}, "properties": map[string]any{
					"path": str(), "dest": str(), "confirm": boolean(),
				}}},
			}},
			extras: []string{"400", "403", "409", "413", "415", "422", "500", "503"},
		},
		"GET /api/v1/backup/export": {
			summary: "Download a verified full SQLite backup",
			successContent: map[string]map[string]any{
				"application/vnd.sqlite3": {"type": "string", "format": "binary"},
			},
			extras: []string{"403", "500", "501"},
		},
		"POST /api/v1/backup/verify-upload": {
			summary: "Verify an uploaded SQLite backup without retaining it",
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/vnd.sqlite3": {Schema: map[string]any{"type": "string", "format": "binary"}},
			}},
			successContent: map[string]map[string]any{
				"application/json": {"type": "object", "properties": map[string]any{
					"ok": map[string]any{"type": "boolean"}, "bytes": map[string]any{"type": "integer", "format": "int64"}, "sha256": map[string]any{"type": "string"},
				}},
			},
			extras: []string{"400", "403", "413", "415", "422", "500"},
		},
		"POST /api/v1/mcp": {
			summary:     "Add a user-level MCP server (admin only)",
			description: "Creates a createcode-user definition in ~/.createcode/mcp.json. Header and env values are stored as secrets and never written to mcp.json. The name must be unique across all resolved sources. Requires admin scope.",
			body: &requestBody{Required: true, Content: map[string]mediaType{"application/json": {Schema: object(map[string]any{
				"name": str(), "url": str(), "command": str(), "args": array(str()),
				"headers": map[string]any{"type": "object", "additionalProperties": str()},
				"env":     map[string]any{"type": "object", "additionalProperties": str()},
			}, "name")}}},
			successCode: "201",
			extras:      []string{"400", "403", "409", "413", "415"},
		},
		"DELETE /api/v1/mcp/{name}": {
			summary:     "Remove a native MCP server (admin only)",
			description: "Removes a createcode or createcode-user definition with its saved secrets, trust entry, sign-in tokens, client registration and pending sign-in. Other sources return 409 defined elsewhere naming the source. Requires admin scope.",
			params: []parameter{
				{Name: "name", In: "path", Required: true, Description: "MCP server name", Schema: str()},
				query("source", str(), false, "Definition source to confirm; omitted uses the resolved source"),
			},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{"name": str(), "removed": boolean()}, "name", "removed")},
			extras:         []string{"400", "403", "404", "409"},
		},
		"POST /api/v1/mcp/check": {
			summary:     "Test an MCP server connection (admin only)",
			description: "Connects once with a 30 second timeout and lists tools. Requires the server to be enabled and trusted, otherwise 409. Connection failures return 200 with ok=false and a short message that never includes saved header or env values. Descriptions are cut to 300 characters. Requires admin scope.",
			body:        &requestBody{Required: true, Content: map[string]mediaType{"application/json": {Schema: object(map[string]any{"name": str()}, "name")}}},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{
				"ok": boolean(), "needsSignIn": boolean(), "message": str(),
				"tools": array(object(map[string]any{"name": str(), "description": str(), "enabled": boolean()}, "name", "description", "enabled")),
			}, "ok", "needsSignIn", "message", "tools")},
			extras: []string{"400", "403", "404", "409", "415"},
		},
		"POST /mcp": {
			summary: "Serve MCP resources and prompts over JSON-RPC",
			description: "Read-only MCP endpoint. Accepts JSON-RPC requests for initialize, ping, " +
				"resources/list, resources/read, resources/templates/list, prompts/list and prompts/get. " +
				"Notifications return 202 with no body.",
			params: []parameter{query("sessionID", str(), false, "Restrict session resources to one session")},
			body:   jsonBody("MCPRequest"),
			successContent: map[string]map[string]any{
				"application/json": {"oneOf": []any{ref("MCPResponse"), array(ref("MCPResponse"))}},
			},
			extras: []string{"400"},
		},
		"GET /api/v1/plans": {
			summary:       "List plans waiting for a decision",
			description:   "One item per thread whose newest plan awaits approval, oldest first. Archived and trashed threads are left out, and temporary-session ownership filtering matches the plan endpoint.",
			successSchema: "WaitingPlansResponse",
		},
		"GET /api/v1/questions": {
			summary:     "List persisted ask_user questions",
			description: "Defaults to pending questions and returns them newest first. Each item carries the asking run_id, its status and the expires_at unix-millisecond deadline. Temporary-session ownership filtering matches the answer endpoint.",
			params: []parameter{
				query("status", strEnum("pending", "answered", "expired", "cancelled"), false, "Status filter (default pending)"),
				query("session", str(), false, "Only questions for this session"),
			},
			successSchema: "QuestionsResponse",
		},
		"POST /api/v1/questions/{id}/answer": {
			summary:     "Answer a pending ask_user question",
			description: "The first accepted answer wins; a concurrent or repeated answer returns 409. A question whose waiting tool call no longer exists (for example after a server restart) also returns 409 instead of hanging.",
			params:      []parameter{{Name: "id", In: "path", Required: true, Description: "Question id", Schema: str()}},
			body:        jsonBody("QuestionAnswerRequest"), successSchema: "QuestionAnswerResponse",
			extras: []string{"400", "404", "409"},
		},
		"POST /api/v1/sessions/{id}/promote": {
			summary: "Move a temporary thread and its files into a project",
			description: "dryRun lists the temporary folder's files and reports which already exist in the " +
				"project folder without changing anything. A real run copies the files, switches the thread's " +
				"working folder to the project, and removes the temporary folder. Existing files are replaced " +
				"only when listed in overwrite. Symbolic links and .git folders in the temporary folder stop " +
				"the operation. If copying fails, a run starts, or files change meanwhile, the thread stays in " +
				"its temporary folder and copied lists the files already written.",
			params: []parameter{pathID("Session id")},
			body:   jsonBody("PromoteRequest"), successSchema: "PromoteResponse",
			extras: []string{"400", "404", "409", "422"},
		},
		"POST /api/v1/sessions/{id}/trash": {
			summary:     "Move a session to the trash",
			description: runActiveRule("moves the session"),
			params: []parameter{
				pathID("Session id"), query("stopRunning", boolean(), false, "Stop an active run first"),
				header("Idempotency-Key", "Unique key for safe retries"),
			},
			successCode: "204", extras: []string{"400", "404", "409"},
		},
		"DELETE /api/v1/trash": {
			summary:        "Permanently delete every session in the trash",
			description:    runActiveRule("deletes"),
			params:         []parameter{query("stopRunning", boolean(), false, "Stop active runs first")},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{"purged": integer()}, "purged")},
			extras:         []string{"409"},
		},
		"POST /api/v1/trash/purge": {
			summary:     "Permanently delete every session in the trash, with a confirmation",
			description: runActiveRule("deletes"),
			params:      []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{"confirm": boolean(), "stopRunning": boolean()}, "confirm")},
			}},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{"purged": integer()}, "purged")},
			extras:         []string{"400", "409"},
		},
		"POST /api/v1/purge": {
			summary: "Permanently delete sessions that were not updated for a number of days",
			description: runActiveRule("deletes") + " A session that a stopped run has just written to is no longer " +
				"old, so it stays.",
			params: []parameter{header("Idempotency-Key", "Unique key for safe retries")},
			body: &requestBody{Required: true, Content: map[string]mediaType{
				"application/json": {Schema: object(map[string]any{
					"older_than_days": integer(), "confirm": boolean(), "stopRunning": boolean(),
				}, "older_than_days", "confirm")},
			}},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{"purged": integer()}, "purged")},
			extras:         []string{"400", "409"},
		},
		"GET /api/v1/sessions/{id}/context": {
			summary: "Read what the next run of a session starts with",
			description: "historyTokens estimates the conversation after compaction. model and windowTokens describe the " +
				"model the next run would use; windowKnown is false when the size is only a fallback.",
			params: []parameter{pathID("Session id")},
			successContent: map[string]map[string]any{"application/json": object(map[string]any{
				"sessionID": str(), "messageCount": integer(), "totalTokens": integer(), "historyTokens": integer(),
				"model": str(), "windowTokens": integer(), "windowKnown": boolean(),
				"parts": array(object(map[string]any{
					"kind": str(), "name": str(), "path": str(), "text": str(), "tokens": integer(),
				}, "kind", "name", "text", "tokens")),
			}, "sessionID", "messageCount", "totalTokens", "historyTokens", "model", "windowTokens", "windowKnown", "parts")},
			extras: []string{"404"},
		},
		"POST /api/v1/sessions/{id}/rewind": {
			summary: "Rewind a session to a message",
			description: "Truncates the transcript at the message and restores files from the " +
				"checkpoint taken before it. noFiles skips file restoration. dryRun reports the " +
				"planned changes without applying them.",
			params: []parameter{pathID("Session id")},
			body:   jsonBody("RewindRequest"), successSchema: "RewindResult",
			extras: []string{"400", "404", "409"},
		},
	}
}
