package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/voice"
)

// VoiceTool transcribes a workspace audio file using the configured provider.
type VoiceTool struct{ WS *Workspace }

func (VoiceTool) Name() string { return "voice" }
func (VoiceTool) Description() string {
	return "Transcribe an audio file in the workspace to text via the provider's /audio/transcriptions endpoint (model defaults to whisper-1)."
}
func (VoiceTool) RequiresApproval() bool { return true }
func (VoiceTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"model":{"type":"string"}},"required":["path"]}`)
}

func (t VoiceTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path  string `json:"path"`
		Model string `json:"model"`
	}
	if err := json.Unmarshal(raw, &a); err != nil {
		return Result{}, err
	}
	abs, err := t.WS.Resolve(a.Path)
	if err != nil {
		return Result{}, err
	}
	if err := t.WS.checkDenied(abs); err != nil {
		return Result{}, err
	}
	if _, err := os.Stat(abs); err != nil {
		return Result{}, err
	}
	cfg := config.ResolveFor(t.WS.Root)
	text, err := voice.Transcribe(ctx, cfg.BaseURL, cfg.APIKey, a.Model, abs)
	if err != nil {
		return Result{}, err
	}
	if text == "" {
		return Result{}, fmt.Errorf("provider returned an empty transcription")
	}
	return Result{Title: "voice", Output: text}, nil
}
