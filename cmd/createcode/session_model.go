package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"unicode"

	"github.com/nemuio-o/createcode/internal/config"
	modelcatalog "github.com/nemuio-o/createcode/internal/model"
)

const (
	modelSourceConfig  = "config"
	modelSourceAgent   = "agent"
	modelSourceSession = "session"
	modelSourceFlag    = "flag"
	modelSourceEnv     = "env"
)

type modelResolution struct {
	Model  string
	Source string
}

func resolveModelChoice(configModel, agentModel, sessionModel, flagModel, envModel string) modelResolution {
	choice := modelResolution{Model: resolveModelID(strings.TrimSpace(configModel)), Source: modelSourceConfig}
	for _, layer := range []struct {
		model  string
		source string
	}{
		{agentModel, modelSourceAgent},
		{sessionModel, modelSourceSession},
		{flagModel, modelSourceFlag},
		{envModel, modelSourceEnv},
	} {
		if strings.TrimSpace(layer.model) != "" {
			choice = modelResolution{Model: resolveModelID(strings.TrimSpace(layer.model)), Source: layer.source}
		}
	}
	return choice
}

func resolveConfiguredModel(configured, stored string) modelResolution {
	return resolveModelChoice(configured, "", stored, "", os.Getenv("CREATECODE_MODEL"))
}

func normalizeSessionModel(raw string) (string, error) {
	name := strings.TrimSpace(raw)
	if name == "" {
		return "", fmt.Errorf("model is required")
	}
	if provider, rest, ok := strings.Cut(name, "::"); ok {
		if provider == "" {
			return "", fmt.Errorf("model must be a provider/model identifier")
		}
		for _, r := range provider {
			switch {
			case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '-':
			default:
				return "", fmt.Errorf("model provider must match [a-z0-9-]+")
			}
		}
		normalized, err := normalizeModelPart(rest, provider != "commandcode")
		if err != nil {
			return "", err
		}
		return provider + "::" + normalized, nil
	}
	return normalizeModelPart(name, false)
}

// normalizeModelPart checks a model name. Only the default provider uses the
// catalog; the names of the others are their own and stay as they are.
func normalizeModelPart(name string, own bool) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return "", fmt.Errorf("model is required")
	}
	if _, ok := modelcatalog.Resolve(name); ok && !own {
		return modelcatalog.ResolveID(name), nil
	}
	if len(name) > 200 {
		return "", fmt.Errorf("model must be at most 200 characters")
	}
	if strings.Contains(name, "::") {
		return "", fmt.Errorf("model must be a provider/model identifier")
	}
	if strings.HasPrefix(name, "/") || strings.HasSuffix(name, "/") ||
		strings.HasPrefix(name, ":") || strings.HasSuffix(name, ":") ||
		strings.Contains(name, "//") {
		return "", fmt.Errorf("model must be a provider/model identifier")
	}
	for _, r := range name {
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			return "", fmt.Errorf("model must not contain whitespace or control characters")
		}
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '-', r == '_', r == '.', r == '/', r == ':', r == '@', r == '+':
		default:
			return "", fmt.Errorf("model contains an unsupported character %q", r)
		}
	}
	return name, nil
}

func modelCmd(args []string) error {
	const usageLine = "usage: createcode model [<sessionID>] [provider/model] [--json]"
	jsonOut := false
	positional := make([]string, 0, 2)
	for _, a := range args {
		switch {
		case a == "--json":
			jsonOut = true
		case strings.HasPrefix(a, "--"):
			return fmt.Errorf(usageLine)
		default:
			positional = append(positional, a)
		}
	}
	if len(positional) > 2 {
		return fmt.Errorf(usageLine)
	}
	ctx := context.Background()
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()

	cwd, _ := os.Getwd()
	sessionID := ""
	storedModel := ""
	if len(positional) > 0 {
		sessionID = positional[0]
		sess, err := st.GetSession(ctx, sessionID)
		if err != nil {
			return fmt.Errorf("session not found: %s", sessionID)
		}
		storedModel = sess.Model
		if strings.TrimSpace(sess.CWD) != "" {
			cwd = sess.CWD
		}
	}
	cfg := config.ResolveProfileFor(cwd, "")

	if len(positional) == 2 {
		model, err := normalizeSessionModel(positional[1])
		if err != nil {
			return err
		}
		if err := st.UpdateSessionMeta(ctx, sessionID, nil, &model, nil, nil); err != nil {
			return err
		}
		if jsonOut {
			writeModelJSON(model, modelSourceSession, sessionID)
		} else {
			fmt.Printf("saved model %s for session %s\n", model, sessionID)
		}
		return nil
	}

	resolved := resolveModelChoice(cfg.Model, "", storedModel, "", os.Getenv("CREATECODE_MODEL"))
	if jsonOut {
		writeModelJSON(resolved.Model, resolved.Source, sessionID)
	} else {
		fmt.Printf("model: %s (source: %s)\n", resolved.Model, resolved.Source)
	}
	return nil
}

func writeModelJSON(model, source, sessionID string) {
	out := struct {
		Model     string `json:"model"`
		Source    string `json:"source"`
		SessionID string `json:"sessionID,omitempty"`
	}{Model: model, Source: source, SessionID: sessionID}
	data, _ := json.Marshal(out)
	fmt.Println(string(data))
}
