package server

import (
	"context"
	"net/http"
	"os"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/nemuio-o/createcode/internal/agentdef"
	"github.com/nemuio-o/createcode/internal/mcp"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/skill"
	"github.com/nemuio-o/createcode/internal/tasktpl"
)

const mcpResourceSessionLimit = 200

// handleMCPPublish exposes read-only MCP resources and prompts over JSON-RPC.
func (s *server) handleMCPPublish(w http.ResponseWriter, r *http.Request) {
	publisher := &mcpPublisher{
		s:         s,
		r:         r,
		root:      workspaceRoot(r),
		sessionID: strings.TrimSpace(r.URL.Query().Get("sessionID")),
	}
	server := mcp.RPCServer{Publisher: publisher, Version: version}
	server.ServeHTTP(w, r)
}

type mcpPublisher struct {
	s         *server
	r         *http.Request
	root      string
	sessionID string
}

func (p *mcpPublisher) Sessions(ctx context.Context) ([]mcp.Resource, error) {
	var list []session.Session
	var err error
	if info, ok := authFrom(ctx); ok && !info.scopes["admin"] {
		list, err = p.s.st.ListSessionsPageForSubject(ctx, mcpResourceSessionLimit, 0, info.subject)
	} else {
		list, err = p.s.st.ListSessionsPage(ctx, mcpResourceSessionLimit, 0)
	}
	if err != nil {
		return nil, err
	}
	out := make([]mcp.Resource, 0, len(list))
	for _, sess := range list {
		name := strings.TrimSpace(sess.Title)
		if name == "" {
			name = sess.ID
		}
		out = append(out, mcp.Resource{
			URI:         "createcode://sessions/" + sess.ID,
			Name:        name,
			Description: "Session " + sess.ID,
			MIMEType:    "application/json",
		})
	}
	return out, nil
}

func (p *mcpPublisher) Agents(ctx context.Context) (any, error) {
	if err := p.s.checkWorkspaceSession(ctx, p.root, p.sessionID); err != nil {
		return nil, mcp.ErrResourceNotFound
	}
	items := []map[string]any{}
	add := func(name, modelName, mode, description, source string) {
		items = append(items, map[string]any{
			"name":        name,
			"model":       modelName,
			"mode":        mode,
			"description": description,
			"source":      source,
		})
	}
	if names, err := agentdef.List(p.root); err == nil {
		for _, name := range names {
			def, err := agentdef.Load(p.root, name)
			if err != nil {
				continue
			}
			add(def.Name, def.Model, def.Mode, def.Description, "file")
		}
	}
	for _, def := range agentdef.ListPlugins(p.root) {
		add(def.Name, def.Model, def.Mode, def.Description, "plugin")
	}
	for _, name := range agentdef.BuiltinNames() {
		if def, ok := agentdef.Builtin(name); ok {
			add(def.Name, def.Model, def.Mode, def.Description, "builtin")
		}
	}
	if p.s.st != nil {
		if stored, err := p.s.st.ListAgents(ctx); err == nil {
			for _, def := range stored {
				add(def.Name, def.Model, def.Mode, "", "stored")
			}
		}
	}
	sort.SliceStable(items, func(i, j int) bool {
		left, _ := items[i]["name"].(string)
		right, _ := items[j]["name"].(string)
		if left != right {
			return left < right
		}
		left, _ = items[i]["source"].(string)
		right, _ = items[j]["source"].(string)
		return left < right
	})
	return map[string]any{"items": items}, nil
}

func (p *mcpPublisher) Models(ctx context.Context) (any, error) {
	return map[string]any{"items": model.All()}, nil
}

func (p *mcpPublisher) Session(ctx context.Context, id string) (any, error) {
	if err := p.authorizeSession(id); err != nil {
		return nil, err
	}
	sess, err := p.s.st.GetSession(ctx, id)
	if err != nil {
		return nil, mcp.ErrResourceNotFound
	}
	return sess, nil
}

func (p *mcpPublisher) Messages(ctx context.Context, id string) (any, error) {
	if err := p.authorizeSession(id); err != nil {
		return nil, err
	}
	msgs, err := p.s.st.Messages(ctx, id)
	if err != nil {
		return nil, mcp.ErrResourceNotFound
	}
	return map[string]any{"session": id, "items": msgs}, nil
}

func (p *mcpPublisher) authorizeSession(id string) error {
	allowed, err := p.s.apiSubjectOwnsTemporarySession(p.r, id)
	if err != nil {
		return err
	}
	if !allowed {
		return mcp.ErrResourceNotFound
	}
	return nil
}

func (p *mcpPublisher) File(ctx context.Context, rel string) ([]byte, error) {
	if err := p.s.checkWorkspaceSession(ctx, p.root, p.sessionID); err != nil {
		return nil, mcp.ErrResourceNotFound
	}
	workspace, err := os.OpenRoot(p.root)
	if err != nil {
		return nil, mcp.ErrResourceNotFound
	}
	defer workspace.Close()
	data, err := workspace.ReadFile(rel)
	if err != nil {
		return nil, mcp.ErrResourceNotFound
	}
	if info, ok := authFrom(ctx); ok && !info.scopes["admin"] && session.ClassifyDatabaseBackupContent(ctx, data) != session.DatabaseBackupUnrelated {
		return nil, mcp.ErrResourceNotFound
	}
	return data, nil
}

func (p *mcpPublisher) Prompts(ctx context.Context) ([]mcp.Prompt, error) {
	if err := p.s.checkWorkspaceSession(ctx, p.root, p.sessionID); err != nil {
		return nil, mcp.ErrResourceNotFound
	}
	out := []mcp.Prompt{}
	seen := map[string]bool{}
	for _, item := range skill.DiscoverWorkspace(p.root) {
		name := "skill:" + item.Name
		if seen[name] {
			continue
		}
		seen[name] = true
		body := item.Body
		description := item.Description
		if strings.TrimSpace(description) == "" {
			description = firstNonEmptyLine(body)
		}
		out = append(out, mcp.Prompt{
			Name:        name,
			Description: description,
			Arguments:   skillPromptArguments(body),
			Render: func(arguments map[string]string) string {
				return renderSkillPrompt(body, arguments)
			},
		})
	}
	names, _ := tasktpl.List(p.root)
	for _, templateName := range names {
		name := "template:" + templateName
		if seen[name] {
			continue
		}
		body, err := tasktpl.Load(p.root, templateName)
		if err != nil {
			continue
		}
		seen[name] = true
		out = append(out, mcp.Prompt{
			Name:        name,
			Description: "Task template " + templateName,
			Arguments:   templatePromptArguments(body),
			Render: func(arguments map[string]string) string {
				return tasktpl.Render(body, arguments)
			},
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}

var (
	skillPlaceholderPattern    = regexp.MustCompile(`\$ARGUMENTS|\$[1-9]`)
	templatePlaceholderPattern = regexp.MustCompile(`\{\{\s*([^{}]+?)\s*\}\}`)
)

func skillPromptArguments(body string) []mcp.PromptArgument {
	seen := map[string]bool{}
	out := []mcp.PromptArgument{}
	for _, match := range skillPlaceholderPattern.FindAllString(body, -1) {
		name := strings.ToLower(strings.TrimPrefix(match, "$"))
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, mcp.PromptArgument{Name: name, Description: "value for " + match})
	}
	return out
}

func renderSkillPrompt(body string, arguments map[string]string) string {
	if value, ok := arguments["arguments"]; ok {
		body = strings.ReplaceAll(body, "$ARGUMENTS", value)
	}
	for i := 1; i <= 9; i++ {
		key := strconv.Itoa(i)
		if value, ok := arguments[key]; ok {
			body = strings.ReplaceAll(body, "$"+key, value)
		}
	}
	return body
}

func templatePromptArguments(body string) []mcp.PromptArgument {
	seen := map[string]bool{}
	out := []mcp.PromptArgument{}
	for _, match := range templatePlaceholderPattern.FindAllStringSubmatch(body, -1) {
		name := strings.TrimSpace(match[1])
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, mcp.PromptArgument{Name: name, Description: "value for {{" + name + "}}"})
	}
	return out
}

func firstNonEmptyLine(body string) string {
	for _, line := range strings.Split(body, "\n") {
		if line = strings.TrimSpace(line); line != "" {
			return line
		}
	}
	return ""
}
