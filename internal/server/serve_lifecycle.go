package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/apiroutes"
	"github.com/nemuio-o/createcode/internal/attach"
	"github.com/nemuio-o/createcode/internal/browser"
	"github.com/nemuio-o/createcode/internal/buildinfo"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/devserver"
	"github.com/nemuio-o/createcode/internal/github"
	"github.com/nemuio-o/createcode/internal/gitops"
	"github.com/nemuio-o/createcode/internal/isolation"
	"github.com/nemuio-o/createcode/internal/opinion"
	"github.com/nemuio-o/createcode/internal/parallel"
	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/release"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/setup"
	"github.com/nemuio-o/createcode/internal/supportbundle"
	"github.com/nemuio-o/createcode/internal/tasktpl"
	"github.com/nemuio-o/createcode/internal/testreport"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/voice"
	"github.com/nemuio-o/createcode/internal/workflow"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
	"github.com/nemuio-o/createcode/internal/worktree"
)

// registerLifecycleRoutes wires the M8 read-only lifecycle views: storage
// usage, about/version, and per-session or global usage counts.
func (s *server) registerLifecycleRoutes(mux *apiroutes.Mux) {
	mux.HandleFunc("/api/v1/storage", s.handleStorage)
	mux.HandleFunc("/api/v1/about", s.handleAbout)
	mux.HandleFunc("/api/v1/usage", s.handleUsage)
	mux.HandleFunc("/api/v1/sessions/{id}/export", s.sessionOwnerGuard(s.handleSessionExport))
	mux.HandleFunc("/api/v1/sessions/import", s.handleSessionImport)
	mux.HandleFunc("/api/v1/backup", s.handleBackup)
	mux.HandleFunc("/api/v1/backup/export", s.handleBackupExport)
	mux.HandleFunc("/api/v1/doctor", s.handleDoctor)
	mux.HandleFunc("/api/v1/diagnostics", s.handleDiagnostics)
	mux.HandleFunc("/api/v1/worktrees", s.handleWorktrees)
	mux.HandleFunc("/api/v1/templates", s.handleTemplates)
	mux.HandleFunc("/api/v1/extensions", s.handleExtensions)
	mux.HandleFunc("/api/v1/workflows", s.handleWorkflows)
	mux.HandleFunc("/api/v1/workflows/{name}", s.handleWorkflow)
	mux.HandleFunc("/api/v1/workflows/{name}/run", s.handleWorkflowRun)
	mux.HandleFunc("/api/v1/search", s.handleSearch)
	mux.HandleFunc("/api/v1/search/check", s.handleSearchCheck)
	mux.HandleFunc("/api/v1/sessions/search", s.handleSessionsSearch)
	mux.HandleFunc("/api/v1/setup", s.handleSetup)
	mux.HandleFunc("/api/v1/devserver", s.handleDevserver)
	mux.HandleFunc("/api/v1/browser", s.handleBrowser)
	mux.HandleFunc("/api/v1/attachments", s.handleAttachments)
	mux.HandleFunc("/api/v1/support", s.handleSupport)
	mux.HandleFunc("/api/v1/releases", s.handleReleases)
	mux.HandleFunc("/api/v1/parallel", s.handleParallel)
	mux.HandleFunc("/api/v1/teams/run", s.handleTeamRun)
	mux.HandleFunc("/api/v1/voice", s.handleVoice)
	mux.HandleFunc("/api/v1/voice/transcribe", s.handleVoiceTranscribe)
	mux.HandleFunc("/api/v1/export", s.handleExportAll)
	mux.HandleFunc("/api/v1/import", s.handleImportAll)
	mux.HandleFunc("/api/v1/backup/verify", s.handleBackupVerify)
	mux.HandleFunc("/api/v1/backup/verify-upload", s.handleBackupVerifyUpload)
	mux.HandleFunc("/api/v1/isolate", s.handleIsolate)
	mux.HandleFunc("/api/v1/opinion", s.handleOpinion)
	mux.HandleFunc("/api/v1/github/runs", s.handleGithubRuns)
	mux.HandleFunc("/api/v1/github/issues", s.handleGithubIssues)
	mux.HandleFunc("/api/v1/test-results", s.handleTestResults)
}

const (
	maxTestReportFiles   = 20
	maxTestReportBytes   = 8 << 20
	maxTestReportsBytes  = 16 << 20
	maxBackupUploadBytes = int64(2 << 30)
)

// handleTestResults reads explicitly selected JUnit XML files from one
// workspace. It never executes a command and never interprets a process exit
// status as a test result.
func (s *server) handleTestResults(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		w.Header().Set("Allow", http.MethodGet)
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	paths := r.URL.Query()["path"]
	if len(paths) == 0 || len(paths) > maxTestReportFiles {
		writeProblem(w, http.StatusBadRequest, "invalid report paths", fmt.Sprintf("provide 1 to %d repeated path parameters", maxTestReportFiles))
		return
	}
	workspace, err := os.OpenRoot(root)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "workspace unavailable", "workspace directory could not be opened")
		return
	}
	defer workspace.Close()

	seen := make(map[string]struct{}, len(paths))
	type reportResponse struct {
		Path string `json:"path"`
		testreport.Report
	}
	reports := make([]reportResponse, 0, len(paths))
	totalBytes := 0
	for _, rawPath := range paths {
		rel := strings.TrimSpace(rawPath)
		if rel == "" || strings.ContainsRune(rel, '\x00') {
			writeProblem(w, http.StatusBadRequest, "invalid report path", "path must be a relative JUnit XML file inside the workspace")
			return
		}
		// Treat either slash style as a separator on every host. This prevents a
		// Windows traversal spelling from being accepted as a literal POSIX name.
		rel = filepath.FromSlash(strings.ReplaceAll(rel, "\\", "/"))
		if _, ok := safeJoin(root, rel); !ok {
			writeProblem(w, http.StatusBadRequest, "invalid report path", "path must be a relative JUnit XML file inside the workspace")
			return
		}
		clean := filepath.Clean(rel)
		if _, exists := seen[clean]; exists {
			writeProblem(w, http.StatusBadRequest, "duplicate report path", "each JUnit report path must be unique")
			return
		}
		seen[clean] = struct{}{}
		file, err := workspace.Open(clean)
		if err != nil {
			writeProblem(w, http.StatusNotFound, "test report not found", "no readable JUnit report exists at that workspace path")
			return
		}
		info, err := file.Stat()
		if err != nil || !info.Mode().IsRegular() {
			_ = file.Close()
			writeProblem(w, http.StatusBadRequest, "invalid test report", "JUnit report path must refer to a regular file")
			return
		}
		if info.Size() > maxTestReportBytes {
			_ = file.Close()
			writeProblem(w, http.StatusRequestEntityTooLarge, "test report too large", fmt.Sprintf("each report is limited to %d bytes", maxTestReportBytes))
			return
		}
		data, readErr := io.ReadAll(io.LimitReader(file, maxTestReportBytes+1))
		closeErr := file.Close()
		if readErr != nil || closeErr != nil || len(data) > maxTestReportBytes {
			writeProblem(w, http.StatusBadRequest, "test report unreadable", "JUnit report could not be read within the size limit")
			return
		}
		totalBytes += len(data)
		if totalBytes > maxTestReportsBytes {
			writeProblem(w, http.StatusRequestEntityTooLarge, "test reports too large", fmt.Sprintf("selected reports are limited to %d bytes total", maxTestReportsBytes))
			return
		}
		if !s.authorizeBackupRead(w, r, data) {
			return
		}
		report, err := testreport.ParseJUnit(filepath.ToSlash(clean), data)
		if err != nil {
			writeProblem(w, http.StatusUnprocessableEntity, "invalid JUnit report", err.Error())
			return
		}
		reports = append(reports, reportResponse{Path: filepath.ToSlash(clean), Report: report})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": reports})
}

// handleIsolate reports whether strict isolation is available (GET) or runs a
// caller-supplied command in an independent clone and Windows AppContainer
// (POST). The POST runner requires the admin scope.
func (s *server) handleIsolate(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		root := strings.TrimSpace(r.URL.Query().Get("cwd"))
		if root == "" {
			var err error
			root, err = os.Getwd()
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "isolate unavailable", err.Error())
				return
			}
		}
		if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
			return
		}
		managedDir, dirErr := worktree.DefaultIsolatedCloneRoot()
		_, repoErr := worktree.RepoRoot(r.Context(), root)
		available := false
		if runtime.GOOS == "windows" && repoErr == nil && dirErr == nil {
			available = worktree.ValidateIsolatedCloneRoot(r.Context(), managedDir, root) == nil
		}
		adminScope := true
		if info, authenticated := authFrom(r.Context()); authenticated {
			adminScope = info.scopes["admin"]
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"available":          available,
			"adminScope":         adminScope,
			"managedDir":         managedDir,
			"platform":           runtime.GOOS,
			"networkAccess":      false,
			"appContainerNeeded": true,
		})
	case http.MethodPost:
		if !s.requireAdmin(w, r) {
			return
		}
		if !requireIdempotencyKey(w, r) {
			return
		}
		var body struct {
			SessionID     string   `json:"sessionID"`
			Cwd           string   `json:"cwd"`
			Name          string   `json:"name"`
			Command       string   `json:"command"`
			Keep          bool     `json:"keep"`
			AllowReadDirs []string `json:"allowReadDirs"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if strings.TrimSpace(body.Command) == "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "command is required")
			return
		}
		root := strings.TrimSpace(body.Cwd)
		if root == "" {
			root, _ = os.Getwd()
		}
		if !s.requireWorkspaceSession(w, r, root, body.SessionID) {
			return
		}
		if _, err := worktree.RepoRoot(r.Context(), root); err != nil {
			writeProblem(w, http.StatusBadRequest, "not a git repository", "isolate requires a git repo")
			return
		}
		if runtime.GOOS != "windows" {
			writeProblem(w, http.StatusNotImplemented, "strict isolation unavailable", "isolate requires Windows AppContainer; no normal-privilege fallback is permitted")
			return
		}
		outcome, err := isolation.Run(r.Context(), root, isolation.Options{
			Name:          body.Name,
			Command:       body.Command,
			Keep:          body.Keep,
			AllowReadDirs: body.AllowReadDirs,
		})
		if err != nil {
			status := http.StatusInternalServerError
			if errors.Is(err, isolation.ErrInvalidInput) {
				status = http.StatusBadRequest
			}
			writeProblem(w, status, "isolate failed", untrustedDetail(w, err))
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"isError":              outcome.IsError(),
			"output":               outcome.Output(),
			"stdout":               outcome.Result.Stdout,
			"stderr":               outcome.Result.Stderr,
			"exitCode":             outcome.Result.ExitCode,
			"timedOut":             outcome.Result.TimedOut,
			"appContainerEnforced": outcome.Result.AppContainerEnforced,
			"allowReadDirs":        outcome.AllowReadDirs,
			"worktree":             outcome.Path,
			"isolationPath":        outcome.Path,
			"created":              outcome.Created,
			"cleaned":              outcome.Cleaned,
		})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleOpinion queries several models with the same prompt and returns their
// opinions (one result per model; a failing model is recorded, not fatal).
func (s *server) handleOpinion(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	var body struct {
		Prompt string   `json:"prompt"`
		Models []string `json:"models"`
		System string   `json:"system"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"prompt\":...,\"models\":[...]}")
		return
	}
	if strings.TrimSpace(body.Prompt) == "" {
		writeProblem(w, http.StatusBadRequest, "prompt required", "the prompt is required")
		return
	}
	if len(body.Models) == 0 {
		writeProblem(w, http.StatusBadRequest, "models required", "at least one model is required")
		return
	}
	cfg := config.Resolve()
	if strings.TrimSpace(cfg.BaseURL) == "" {
		writeProblem(w, http.StatusBadRequest, "opinion not configured", "no provider base URL configured")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	results := opinion.Ask(ctx, provider.NewWithKeys(cfg.BaseURL, configKeyPool(cfg)), body.Models, body.Prompt, body.System)
	writeJSON(w, http.StatusOK, map[string]any{"items": results})
}

// handleGithubRuns lists recent GitHub Actions runs via the gh CLI
// (?repo=owner/name, ?branch=, ?limit=).
func (s *server) handleGithubRuns(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	if repo == "" {
		writeProblem(w, http.StatusBadRequest, "repo required", "the repo parameter (owner/name) is required")
		return
	}
	runs, err := github.Runs(r.Context(), s.gh, workspaceRoot(r), repo, r.URL.Query().Get("branch"), parseLimit(r.URL.Query().Get("limit"), 20, 100))
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": runs})
}

// handleGithubIssues lists issues via the gh CLI (?repo=owner/name, ?state=,
// ?limit=).
func (s *server) handleGithubIssues(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	repo := strings.TrimSpace(r.URL.Query().Get("repo"))
	if repo == "" {
		writeProblem(w, http.StatusBadRequest, "repo required", "the repo parameter (owner/name) is required")
		return
	}
	root, _ := os.Getwd()
	issues, err := github.Issues(r.Context(), s.gh, root, repo, r.URL.Query().Get("state"), parseLimit(r.URL.Query().Get("limit"), 20, 100))
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "github unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": issues})
}

// handleVoiceTranscribe transcribes base64-encoded audio via the configured
// OpenAI-compatible endpoint.
func (s *server) handleVoiceTranscribe(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	cfg := config.Resolve()
	if strings.TrimSpace(cfg.BaseURL) == "" {
		writeProblem(w, http.StatusBadRequest, "voice not configured", "no provider base URL configured")
		return
	}
	var body struct {
		AudioBase64 string `json:"audio_base64"`
		Format      string `json:"format"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 14<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		var maxErr *http.MaxBytesError
		if errors.As(err, &maxErr) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "audio too large", "encoded audio request exceeds 14 MiB")
		} else {
			writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"audio_base64\":...,\"format\":...}")
		}
		return
	}
	audio, err := base64.StdEncoding.DecodeString(strings.TrimSpace(body.AudioBase64))
	if err != nil || len(audio) == 0 {
		writeProblem(w, http.StatusBadRequest, "invalid audio", "audio_base64 must be non-empty base64")
		return
	}
	if len(audio) > 10<<20 {
		writeProblem(w, http.StatusRequestEntityTooLarge, "audio too large", "audio files must be 10 MiB or smaller")
		return
	}
	format := strings.TrimSpace(body.Format)
	if format == "" {
		format = "wav"
	}
	tmp, err := os.CreateTemp("", "createcode-voice-*."+format)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "transcribe failed", err.Error())
		return
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(audio); err != nil {
		tmp.Close()
		writeProblem(w, http.StatusInternalServerError, "transcribe failed", err.Error())
		return
	}
	tmp.Close()
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	text, err := voice.Transcribe(ctx, cfg.BaseURL, cfg.APIKey, cfg.Model, tmp.Name())
	if err != nil {
		writeProblem(w, http.StatusBadGateway, "transcribe failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"text": text})
}

// handleParallel reports configured concurrency and budget limits (GET) or
// runs a dependency-ordered DAG of prompts (POST). Every task prompt is
// executed by the same agent runner that serves /sessions, so the POST path
// requires the admin scope and an idempotency key.
func (s *server) handleParallel(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := config.Resolve()
		writeJSON(w, http.StatusOK, map[string]any{
			"maxConcurrency": s.maxConcurrency(),
			"budgetTokens":   cfg.BudgetTokens,
			"budgetSteps":    cfg.BudgetSteps,
		})
	case http.MethodPost:
		if !s.requireAdmin(w, r) {
			return
		}
		if !requireIdempotencyKey(w, r) {
			return
		}
		var body struct {
			Cwd       string `json:"cwd"`
			SessionID string `json:"sessionID"`
			Max       int    `json:"max"`
			Tasks     []struct {
				ID     string   `json:"id"`
				Deps   []string `json:"deps"`
				Prompt string   `json:"prompt"`
				Mode   string   `json:"mode"`
			} `json:"tasks"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		body.Cwd = strings.TrimSpace(body.Cwd)
		if body.Cwd == "" && strings.TrimSpace(body.SessionID) != "" {
			sess, err := s.st.GetSession(r.Context(), body.SessionID)
			if err != nil {
				writeProblem(w, http.StatusNotFound, "not found", "no session "+body.SessionID)
				return
			}
			body.Cwd = sess.CWD
		}
		if !s.authorizeScheduledWorkspace(w, r, body.SessionID, body.Cwd) {
			return
		}
		if len(body.Tasks) == 0 {
			writeProblem(w, http.StatusBadRequest, "invalid body", "tasks is required")
			return
		}
		tasks := make([]parallel.Task, 0, len(body.Tasks))
		spec := make(map[string]struct{ prompt, mode string }, len(body.Tasks))
		for _, t := range body.Tasks {
			tasks = append(tasks, parallel.Task{ID: t.ID, Deps: t.Deps})
			spec[t.ID] = struct{ prompt, mode string }{t.Prompt, t.Mode}
		}
		runFn := func(ctx context.Context, id string, _ parallel.BudgetHandle) (string, int, error) {
			releaseSlot, err := acquireExecutionSlot(ctx, s.sem, 0)
			if err != nil {
				return "", 0, err
			}
			defer releaseSlot()
			m := spec[id]
			_, reply, err := s.execute(ctx, body.SessionID, body.Cwd, m.prompt, m.mode)
			return reply, 0, err
		}
		max := body.Max
		if max < 1 {
			max = s.maxConcurrency()
		}
		if max < 1 {
			max = 2
		}
		if max > 16 {
			max = 16
		}
		results, err := parallel.Run(r.Context(), tasks, runFn, parallel.Options{MaxConcurrency: max})
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "parallel failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"results": results})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleVoice reports whether voice is configured (GET, no secrets) or
// synthesizes speech (POST) via the CREATECODE_VOICE_CMD template. The POST
// path runs a shell command, so it requires the admin scope; {text} and {out}
// are shell-quoted before substitution and {out} is confined to the workspace.
func (s *server) handleVoice(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		cfg := config.Resolve()
		writeJSON(w, http.StatusOK, map[string]any{
			// Transcription supports local OpenAI-compatible endpoints that do
			// not require a bearer token, so availability follows BaseURL.
			"configured": strings.TrimSpace(cfg.BaseURL) != "",
			"model":      cfg.Model,
		})
	case http.MethodPost:
		if !s.requireAdmin(w, r) {
			return
		}
		if !requireIdempotencyKey(w, r) {
			return
		}
		shellCmd := strings.TrimSpace(os.Getenv("CREATECODE_VOICE_CMD"))
		if shellCmd == "" {
			writeProblem(w, http.StatusNotImplemented, "voice command not configured", "set CREATECODE_VOICE_CMD with {text} and {out} placeholders")
			return
		}
		var body struct {
			Cwd  string `json:"cwd"`
			Text string `json:"text"`
			Out  string `json:"out"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if strings.TrimSpace(body.Text) == "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "text is required")
			return
		}
		root := strings.TrimSpace(body.Cwd)
		if root == "" {
			root, _ = os.Getwd()
		}
		outRel := strings.TrimSpace(body.Out)
		if outRel == "" {
			outRel = "voice.out"
		}
		outFull, ok := safeJoin(root, outRel)
		if !ok {
			writeProblem(w, http.StatusBadRequest, "invalid out", "out must be a relative path inside the workspace")
			return
		}
		cmdStr := strings.ReplaceAll(shellCmd, "{text}", shellSafeValue(body.Text))
		cmdStr = strings.ReplaceAll(cmdStr, "{out}", shellSafeValue(outFull))
		res, err := tool.RunShellWithEnv(r.Context(), root, cmdStr, tool.SanitizedEnv())
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "voice failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"isError": res.IsError, "output": res.Output, "out": outFull})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// shellSafeValue quotes v so that substituting it into a shell command template
// cannot inject additional commands or arguments.
func shellSafeValue(v string) string {
	if runtime.GOOS == "windows" {
		v = strings.NewReplacer(`"`, "", "%", "", "\r", "", "\n", "").Replace(v)
		return `"` + v + `"`
	}
	return "'" + strings.ReplaceAll(v, "'", `'\''`) + "'"
}

// handleReleases returns the running version and parsed release notes from
// CHANGELOG.md (or docs/CHANGELOG.md) when present.
func (s *server) handleReleases(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root, err := os.Getwd()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "releases unavailable", err.Error())
		return
	}
	entries := []release.Entry{}
	for _, name := range []string{"CHANGELOG.md", filepath.Join("docs", "CHANGELOG.md")} {
		content, oerr := os.ReadFile(filepath.Join(root, name))
		if oerr != nil {
			continue
		}
		if !s.authorizeBackupRead(w, r, content) {
			return
		}
		parsed, perr := release.ParseChangelog(bytes.NewReader(content))
		if perr == nil {
			entries = parsed
			break
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"current": buildinfo.Version, "items": entries})
}

// handleSupport returns the redacted support bundle contents (config with
// secrets omitted, versions, DB summary). Read-only; writes no files.
func (s *server) handleSupport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root, err := os.Getwd()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "support unavailable", err.Error())
		return
	}
	files, err := supportbundle.Collect(root)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "support failed", err.Error())
		return
	}
	items := make([]map[string]string, 0, len(files))
	for _, f := range files {
		items = append(items, map[string]string{"name": f.Name, "content": f.Content})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleAttachments resolves requested paths to attachment metadata (path and
// byte size). It never returns file contents. Paths that escape the working
// directory are rejected by internal/attach.
func (s *server) handleAttachments(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Paths []string `json:"paths"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"paths\":[...]}")
		return
	}
	if len(body.Paths) == 0 {
		writeProblem(w, http.StatusBadRequest, "paths required", "at least one path is required")
		return
	}
	root, err := os.Getwd()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "attachments unavailable", err.Error())
		return
	}
	files, err := attach.Load(root, body.Paths)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "attachment failed", err.Error())
		return
	}
	items := make([]map[string]any, 0, len(files))
	for _, f := range files {
		items = append(items, map[string]any{"path": f.Path, "bytes": len(f.Content)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": items})
}

// handleBrowser reports whether a headless browser is available.
func (s *server) handleBrowser(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	path, err := browser.Find()
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"available": false, "error": err.Error()})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"available": true, "path": path})
}

// handleSetup reports detected project setup steps for the working directory.
func (s *server) handleSetup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root, err := os.Getwd()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "setup unavailable", err.Error())
		return
	}
	cwd := strings.TrimSpace(r.URL.Query().Get("cwd"))
	if cwd != "" {
		root = cwd
		if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": setup.Detect(root)})
}

// handleDevserver reports the detected dev server for the working directory.
func (s *server) handleDevserver(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root, err := os.Getwd()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "devserver unavailable", err.Error())
		return
	}
	srv, found := devserver.Detect(root)
	out := map[string]any{"found": found, "server": srv, "workspaceTrusted": workspacetrust.IsTrusted(root)}
	if found {
		out["previewURL"] = srv.PreviewURL()
	}
	writeJSON(w, http.StatusOK, out)
}

// handleSearch searches persisted messages, events, sessions, and projects.
func (s *server) handleSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "search unavailable", "no session store configured")
		return
	}
	q := r.URL.Query().Get("q")
	if strings.TrimSpace(q) == "" {
		writeProblem(w, http.StatusBadRequest, "query required", "the q parameter is required")
		return
	}
	query := r.URL.Query()
	req := session.SearchRequest{
		SessionID: query.Get("session"), Project: query.Get("project"),
		Kinds: query["types"], Speaker: query.Get("speaker"), Status: query.Get("status"),
		Sort: query.Get("sort"), Limit: parseLimit(query.Get("limit"), 50, 200), Cursor: query.Get("cursor"),
	}
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		req.TemporarySessionSubject = info.subject
	}
	if req.Speaker == "" {
		req.Speaker = query.Get("role")
	}
	if scope := query.Get("scope"); scope != "" {
		switch scope {
		case "all":
		case "project":
			if req.Project == "" {
				writeProblem(w, http.StatusBadRequest, "project required", "project scope requires project")
				return
			}
		case "session":
			if req.SessionID == "" {
				writeProblem(w, http.StatusBadRequest, "session required", "session scope requires session")
				return
			}
		default:
			writeProblem(w, http.StatusBadRequest, "invalid scope", "use all, project, or session")
			return
		}
	}
	for key, dst := range map[string]*int64{"since": &req.Since, "until": &req.Until} {
		if raw := query.Get(key); raw != "" {
			v, err := strconv.ParseInt(raw, 10, 64)
			if err != nil || v < 0 {
				writeProblem(w, http.StatusBadRequest, "invalid time filter", key+" must be a non-negative unix millisecond value")
				return
			}
			*dst = v
		}
	}
	hits, next, more, err := s.st.SearchDocuments(r.Context(), q, req)
	if err != nil {
		status := http.StatusInternalServerError
		var validation *session.SearchValidationError
		if errors.As(err, &validation) {
			status = http.StatusBadRequest
		}
		writeProblem(w, status, "search failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": hits, "nextCursor": next, "hasMore": more})
}

// handleSessionsSearch searches session titles and message bodies.
func (s *server) handleSessionsSearch(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "search unavailable", "no session store configured")
		return
	}
	q := r.URL.Query().Get("q")
	if strings.TrimSpace(q) == "" {
		writeProblem(w, http.StatusBadRequest, "query required", "the q parameter is required")
		return
	}
	opts := session.SessionSearchOptions{
		All:   parseQueryBool(r.URL.Query().Get("all")),
		Limit: parseLimit(r.URL.Query().Get("limit"), 50, 200),
	}
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		opts.Subject = info.subject
	}
	hits, err := s.st.SearchSessions(r.Context(), q, opts)
	if err != nil {
		status := http.StatusInternalServerError
		var validation *session.SearchValidationError
		if errors.As(err, &validation) {
			status = http.StatusBadRequest
		}
		writeProblem(w, status, "search failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": hits})
}

func parseQueryBool(raw string) bool {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "1", "true", "yes", "on":
		return true
	default:
		return false
	}
}

// handleWorkflowRun runs a workflow's shell steps in the working directory.
// A dry run lists the steps; a real run requires {"confirm":true}.
func (s *server) handleWorkflowRun(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	root, _ := r.Context().Value(workflowWorkspaceContextKey{}).(string)
	var err error
	if root == "" {
		root, err = os.Getwd()
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "workflows unavailable", err.Error())
		return
	}
	name := r.PathValue("name")
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	wf, err := workflow.Load(root, name)
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", err.Error())
		return
	}
	if len(wf.Steps) == 0 {
		writeProblem(w, http.StatusBadRequest, "no steps", "workflow "+name+" has no steps")
		return
	}
	var body struct {
		DryRun  bool `json:"dry_run"`
		Confirm bool `json:"confirm"`
	}
	if r.Body != nil {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	if body.DryRun {
		writeJSON(w, http.StatusOK, map[string]any{"name": name, "steps": wf.Steps, "dry_run": true})
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if !body.Confirm {
		writeProblem(w, http.StatusBadRequest, "confirmation required", "workflow run executes shell commands; pass confirm=true")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 2*time.Minute)
	defer cancel()
	for i, step := range wf.Steps {
		res, err := tool.RunShellEnv(ctx, root, step, nil)
		if err != nil {
			writeProblem(w, http.StatusBadGateway, "step failed", err.Error())
			return
		}
		if res.IsError {
			writeProblem(w, http.StatusBadGateway, "step failed", fmt.Sprintf("step %d (%s) failed: %s", i+1, step, truncate(res.Output, 500)))
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"name": name, "ran": len(wf.Steps)})
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}

// handleWorkflows lists (GET) or saves (POST) workflow names.
func (s *server) handleWorkflows(w http.ResponseWriter, r *http.Request) {
	root := workspaceRoot(r)
	switch r.Method {
	case http.MethodGet:
		if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
			return
		}
		names, err := workflow.List(root)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "workflows unavailable", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"items": names})
	case http.MethodPost:
		if !s.requireAdmin(w, r) {
			return
		}
		if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
			return
		}
		if !requireIdempotencyKey(w, r) {
			return
		}
		var wf workflow.Workflow
		if err := json.NewDecoder(r.Body).Decode(&wf); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if strings.TrimSpace(wf.Name) == "" || len(wf.Steps) == 0 {
			writeProblem(w, http.StatusBadRequest, "invalid body", "name and steps are required")
			return
		}
		if _, err := workflow.Save(root, wf); err != nil {
			writeProblem(w, http.StatusBadRequest, "save failed", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"name": wf.Name})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

// handleWorkflow reads (GET) or removes (DELETE) one workflow by name.
func (s *server) handleWorkflow(w http.ResponseWriter, r *http.Request) {
	root := workspaceRoot(r)
	name := r.PathValue("name")
	switch r.Method {
	case http.MethodGet:
		if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
			return
		}
		wf, err := workflow.Load(root, name)
		if err != nil {
			writeProblem(w, http.StatusNotFound, "not found", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, wf)
	case http.MethodDelete:
		if !s.requireAdmin(w, r) {
			return
		}
		if err := workflow.Remove(root, name); err != nil {
			writeProblem(w, http.StatusBadRequest, "remove failed", err.Error())
			return
		}
		w.WriteHeader(http.StatusNoContent)
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or DELETE")
	}
}

// handleExtensions lists tools declared in .createcode/plugins.json.
func (s *server) handleExtensions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root, err := os.Getwd()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "extensions unavailable", err.Error())
		return
	}
	cfg := plugin.Load(root)
	writeJSON(w, http.StatusOK, map[string]any{"items": cfg.Tools, "restricted": !workspacetrust.IsTrusted(root)})
}

// handleWorktrees lists (GET) or creates (POST) git worktrees for the repo.
func (s *server) handleWorktrees(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		includeAncestry := r.URL.Query().Get("includeAncestry")
		if includeAncestry != "" && includeAncestry != "0" && includeAncestry != "1" {
			writeProblem(w, http.StatusBadRequest, "invalid query", "includeAncestry must be 0 or 1")
			return
		}
		root := strings.TrimSpace(r.URL.Query().Get("cwd"))
		if root == "" {
			var err error
			root, err = os.Getwd()
			if err != nil {
				writeProblem(w, http.StatusInternalServerError, "worktrees unavailable", "server workspace could not be determined")
				return
			}
		}
		if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
			return
		}
		currentRoot, err := gitops.WorktreeRoot(r.Context(), root)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "not a git repository", "select a workspace inside a git repository")
			return
		}
		entries, err := worktree.List(r.Context(), root)
		if err != nil {
			writeProblem(w, http.StatusConflict, "worktrees unavailable", "the selected repository worktree list could not be read")
			return
		}
		const maxItems = 50
		entries, truncated := prioritizeAndLimitWorktrees(entries, currentRoot, maxItems)
		items := make([]worktreeStatusItem, 0, len(entries))
		for _, entry := range entries {
			item := worktreeStatusItem{
				Path: entry.Path, Branch: entry.Branch, Detached: entry.Detached,
				Current: sameWorktreePath(entry.Path, currentRoot),
			}
			if status, err := worktree.SummarizeChanges(r.Context(), entry.Path); err == nil {
				item.StatusAvailable = true
				item.ChangedFiles = status.ChangedFiles
				item.StagedFiles = status.StagedFiles
				item.UnstagedFiles = status.UnstagedFiles
				item.UntrackedFiles = status.UntrackedFiles
				item.ConflictFiles = status.ConflictFiles
			}
			items = append(items, item)
		}
		response := worktreeStatusResponse{Items: items, Truncated: truncated}
		if includeAncestry == "1" {
			graph, err := worktree.AnalyzeAncestry(r.Context(), root, entries, currentRoot, truncated)
			if err != nil {
				writeProblem(w, http.StatusConflict, "worktree ancestry unavailable", "the selected worktree ancestry could not be read")
				return
			}
			response.Ancestry = &graph
		}
		writeJSON(w, http.StatusOK, response)
	case http.MethodPost:
		var body struct {
			Cwd       string `json:"cwd"`
			Name      string `json:"name"`
			SessionID string `json:"sessionID"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
			return
		}
		if strings.TrimSpace(body.Name) == "" {
			writeProblem(w, http.StatusBadRequest, "invalid body", "name is required")
			return
		}
		root := strings.TrimSpace(body.Cwd)
		if root == "" {
			root, _ = os.Getwd()
		}
		if !s.requireWorkspaceSession(w, r, root, body.SessionID) {
			return
		}
		path, err := worktree.Create(r.Context(), root, body.Name)
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "create failed", err.Error())
			return
		}
		writeJSON(w, http.StatusCreated, map[string]string{"name": body.Name, "path": path})
	default:
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET or POST")
	}
}

func prioritizeAndLimitWorktrees(entries []worktree.Entry, currentRoot string, limit int) ([]worktree.Entry, bool) {
	entries = append([]worktree.Entry(nil), entries...)
	currentIndex := -1
	for index, entry := range entries {
		if sameWorktreePath(entry.Path, currentRoot) {
			currentIndex = index
			break
		}
	}
	if currentIndex > 0 {
		current := entries[currentIndex]
		copy(entries[1:currentIndex+1], entries[:currentIndex])
		entries[0] = current
	}
	truncated := limit >= 0 && len(entries) > limit
	if limit >= 0 && len(entries) > limit {
		entries = entries[:limit]
	}
	return entries, truncated
}

type worktreeStatusItem struct {
	Path            string `json:"path"`
	Branch          string `json:"branch"`
	Detached        bool   `json:"detached"`
	Current         bool   `json:"current"`
	StatusAvailable bool   `json:"status_available"`
	ChangedFiles    int    `json:"changed_files"`
	StagedFiles     int    `json:"staged_files"`
	UnstagedFiles   int    `json:"unstaged_files"`
	UntrackedFiles  int    `json:"untracked_files"`
	ConflictFiles   int    `json:"conflict_files"`
}

type worktreeStatusResponse struct {
	Items     []worktreeStatusItem    `json:"items"`
	Truncated bool                    `json:"truncated"`
	Ancestry  *worktree.AncestryGraph `json:"ancestry,omitempty"`
}

func sameWorktreePath(left, right string) bool {
	canonicalize := func(path string) string {
		absolute, err := filepath.Abs(filepath.Clean(path))
		if err != nil {
			return ""
		}
		if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
			absolute = resolved
		}
		return filepath.Clean(absolute)
	}
	left, right = canonicalize(left), canonicalize(right)
	if left == "" || right == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

// handleTemplates lists available task templates.
func (s *server) handleTemplates(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	root := workspaceRoot(r)
	if !s.requireWorkspaceSession(w, r, root, r.URL.Query().Get("sessionID")) {
		return
	}
	names, err := tasktpl.List(root)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "templates unavailable", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"items": names})
}

type doctorCheck struct {
	Name   string `json:"name"`
	Status string `json:"status"`
	Detail string `json:"detail,omitempty"`
}

// handleExportAll returns one page of retained sessions in portable form.
func (s *server) handleExportAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "export unavailable", "no session store configured")
		return
	}
	limit := parseLimit(r.URL.Query().Get("limit"), 100, 1000)
	offset := 0
	if raw := r.URL.Query().Get("offset"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 0 {
			writeProblem(w, http.StatusBadRequest, "invalid offset", "offset must be a non-negative integer")
			return
		}
		offset = parsed
	}
	var snapshot *int64
	if raw := r.URL.Query().Get("snapshot"); raw != "" {
		parsed, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || parsed <= 0 {
			writeProblem(w, http.StatusBadRequest, "invalid snapshot", "snapshot must be a positive export revision")
			return
		}
		snapshot = &parsed
	}
	var page *session.ExportPage
	var err error
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		page, err = s.st.ExportAllForSubject(r.Context(), limit, offset, snapshot, info.subject)
	} else {
		page, err = s.st.ExportAll(r.Context(), limit, offset, snapshot)
	}
	if err != nil {
		if errors.Is(err, session.ErrExportSnapshotRequired) {
			writeProblem(w, http.StatusBadRequest, "snapshot required", err.Error())
			return
		}
		if errors.Is(err, session.ErrExportSnapshotChanged) {
			writeProblem(w, http.StatusConflict, "export snapshot changed", err.Error())
			return
		}
		writeProblem(w, http.StatusInternalServerError, "export failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, page)
}

// handleImportAll imports a bundle of sessions.
func (s *server) handleImportAll(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "import unavailable", "no session store configured")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Items []*session.Export `json:"items"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"items\":[...]}")
		return
	}
	if len(body.Items) == 0 {
		writeProblem(w, http.StatusBadRequest, "items required", "at least one session is required")
		return
	}
	ids, err := s.st.ImportAll(r.Context(), body.Items)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "import failed", untrustedDetail(w, err))
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"imported": len(ids), "ids": ids})
}

// handleBackupVerify runs a read-only integrity check (VerifySQLite) on a
// backup file within the working directory.
func (s *server) handleBackupVerify(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	var body struct {
		Dest string `json:"dest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"dest\":...}")
		return
	}
	dest := strings.TrimSpace(body.Dest)
	if dest == "" || filepath.IsAbs(dest) {
		writeProblem(w, http.StatusBadRequest, "invalid dest", "dest must be a relative path")
		return
	}
	clean := filepath.Clean(dest)
	if clean == "." || strings.HasPrefix(clean, "..") {
		writeProblem(w, http.StatusBadRequest, "invalid dest", "dest must stay within the working directory")
		return
	}
	abs, err := filepath.Abs(clean)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid dest", err.Error())
		return
	}
	if err := session.VerifySQLite(abs); err != nil {
		writeProblem(w, http.StatusBadGateway, "verify failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "dest": clean})
}

// handleBackupVerifyUpload checks an explicitly uploaded SQLite snapshot
// without retaining it or writing beneath the server workspace.
func (s *server) handleBackupVerifyUpload(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || mediaType != "application/vnd.sqlite3" {
		writeProblem(w, http.StatusUnsupportedMediaType, "unsupported backup format", "upload a SQLite backup file")
		return
	}
	if r.ContentLength > maxBackupUploadBytes {
		writeProblem(w, http.StatusRequestEntityTooLarge, "backup too large", "uploaded backups are limited to 2 GiB")
		return
	}
	r.Body = http.MaxBytesReader(w, r.Body, maxBackupUploadBytes)
	f, err := os.CreateTemp("", "createcode-backup-verify-*.db")
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup verification unavailable", "temporary storage is unavailable")
		return
	}
	path := f.Name()
	defer func() {
		_ = f.Close()
		_ = os.Remove(path)
	}()
	digest := sha256.New()
	bytesWritten, err := io.Copy(io.MultiWriter(f, digest), r.Body)
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeProblem(w, http.StatusRequestEntityTooLarge, "backup too large", "uploaded backups are limited to 2 GiB")
			return
		}
		writeProblem(w, http.StatusBadRequest, "backup upload interrupted", "the selected backup could not be read completely")
		return
	}
	if bytesWritten == 0 {
		writeProblem(w, http.StatusBadRequest, "empty backup", "select a SQLite backup file")
		return
	}
	if err := f.Sync(); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup verification unavailable", "temporary storage could not be synchronized")
		return
	}
	if err := f.Close(); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup verification unavailable", "temporary storage could not be closed")
		return
	}
	if err := session.VerifySQLite(path); err != nil {
		writeProblem(w, http.StatusUnprocessableEntity, "invalid SQLite backup", "the selected file failed SQLite integrity verification")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"ok":     true,
		"bytes":  bytesWritten,
		"sha256": hex.EncodeToString(digest.Sum(nil)),
	})
}

// handleDoctor reports a read-only health summary (no secrets): database
// reachability, ledger presence, workspace access and version.
func (s *server) handleDoctor(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	var checks []doctorCheck
	ok := true
	add := func(name, status, detail string) {
		if status == "fail" {
			ok = false
		}
		checks = append(checks, doctorCheck{Name: name, Status: status, Detail: detail})
	}

	if s.st == nil {
		add("database", "fail", "no session store configured")
	} else if _, err := s.st.StorageStats(r.Context()); err != nil {
		add("database", "fail", err.Error())
	} else {
		add("database", "ok", "")
	}
	if s.ledger == nil {
		add("run_ledger", "warn", "no run ledger configured")
	} else {
		add("run_ledger", "ok", "")
	}
	if wd, err := os.Getwd(); err != nil {
		add("workspace", "fail", err.Error())
	} else {
		add("workspace", "ok", wd)
	}
	add("auth", "ok", authMode(s.token))
	add("version", "ok", buildinfo.Version)

	writeJSON(w, http.StatusOK, map[string]any{"ok": ok, "checks": checks})
}

func authMode(token string) string {
	if token == "" {
		return "open (loopback only)"
	}
	return "token required"
}

// handleSessionExport returns a session in portable export form.
func (s *server) handleSessionExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "export unavailable", "no session store configured")
		return
	}
	exp, err := s.st.Export(r.Context(), r.PathValue("id"))
	if err != nil {
		writeProblem(w, http.StatusNotFound, "not found", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, exp)
}

// handleSessionImport creates a new session from an exported session payload.
func (s *server) handleSessionImport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "import unavailable", "no session store configured")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var exp session.Export
	if err := json.NewDecoder(r.Body).Decode(&exp); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected an exported session JSON")
		return
	}
	id, err := s.st.Import(r.Context(), &exp)
	if err != nil {
		writeProblem(w, http.StatusBadRequest, "import failed", err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": id})
}

// handleBackup writes a consistent DB copy via VACUUM INTO. dest must be a
// non-empty path under the working directory (no traversal, not absolute), so
// the endpoint cannot be used to overwrite arbitrary files.
func (s *server) handleBackup(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "backup unavailable", "no session store configured")
		return
	}
	if !requireIdempotencyKey(w, r) {
		return
	}
	var body struct {
		Dest string `json:"dest"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "expected JSON {\"dest\":...}")
		return
	}
	dest := strings.TrimSpace(body.Dest)
	if dest == "" || filepath.IsAbs(dest) {
		writeProblem(w, http.StatusBadRequest, "invalid dest", "dest must be a relative path")
		return
	}
	clean := filepath.Clean(dest)
	if clean == "." || strings.HasPrefix(clean, "..") {
		writeProblem(w, http.StatusBadRequest, "invalid dest", "dest must stay within the working directory")
		return
	}
	if err := s.st.Backup(r.Context(), clean); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup failed", err.Error())
		return
	}
	abs, _ := filepath.Abs(clean)
	writeJSON(w, http.StatusCreated, map[string]any{"dest": clean, "path": abs})
}

// handleBackupExport streams a verified full SQLite snapshot to an
// administrator without exposing the server-side temporary path.
func (s *server) handleBackupExport(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if !s.requireAdmin(w, r) {
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "backup unavailable", "no session store configured")
		return
	}
	dir, err := os.MkdirTemp("", "createcode-backup-export-")
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup unavailable", err.Error())
		return
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "backup.db")
	if err := s.st.Backup(r.Context(), path); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup failed", err.Error())
		return
	}
	if err := session.VerifySQLite(path); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup verification failed", err.Error())
		return
	}
	f, err := os.Open(path)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup unavailable", err.Error())
		return
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup unavailable", err.Error())
		return
	}
	digest := sha256.New()
	if _, err := io.Copy(digest, f); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup unavailable", err.Error())
		return
	}
	if _, err := f.Seek(0, io.SeekStart); err != nil {
		writeProblem(w, http.StatusInternalServerError, "backup unavailable", err.Error())
		return
	}
	filename := "createcode-backup-" + time.Now().UTC().Format("20060102-150405Z") + ".db"
	w.Header().Set("Cache-Control", "no-store, private")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Content-Type", "application/vnd.sqlite3")
	w.Header().Set("Content-Length", strconv.FormatInt(info.Size(), 10))
	w.Header().Set("X-Content-SHA256", hex.EncodeToString(digest.Sum(nil)))
	w.Header().Set("X-Content-Type-Options", "nosniff")
	http.ServeContent(w, r, filename, info.ModTime(), f)
}

// handleStorage reports database size, reclaimable pages and row counts.
func (s *server) handleStorage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "storage unavailable", "no session store configured")
		return
	}
	stats, err := s.st.StorageStats(r.Context())
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "storage failed", err.Error())
		return
	}
	writeJSON(w, http.StatusOK, stats)
}

// handleAbout reports the build version and API version.
func (s *server) handleAbout(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"version": buildinfo.Version, "apiVersion": apiVersion})
}

// handleUsage reports token usage for a session (?session=) or, without one,
// the store-wide totals plus row counts. ?since= accepts a duration ("7d",
// "24h") or a date and bounds both stored usage and the run count.
func (s *server) handleUsage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	if s.st == nil {
		writeProblem(w, http.StatusNotImplemented, "usage unavailable", "no session store configured")
		return
	}
	bucket := strings.TrimSpace(r.URL.Query().Get("bucket"))
	if bucket != "" {
		if bucket != "day" {
			writeProblem(w, http.StatusBadRequest, "invalid bucket", `bucket must be "day"`)
			return
		}
		if r.URL.Query().Get("session") != "" {
			writeProblem(w, http.StatusBadRequest, "invalid request", "session is not supported with bucket=day")
			return
		}
		days := 14
		if raw := strings.TrimSpace(r.URL.Query().Get("days")); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 90 {
				writeProblem(w, http.StatusBadRequest, "invalid days", "days must be an integer from 1 to 90")
				return
			}
			days = n
		}
		report, err := s.collectDailyUsage(r, days)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "usage failed", err.Error())
			return
		}
		writeJSON(w, http.StatusOK, report)
		return
	}
	since := int64(0)
	if raw := strings.TrimSpace(r.URL.Query().Get("since")); raw != "" {
		ms, err := parseSince(raw, time.Now())
		if err != nil {
			writeProblem(w, http.StatusBadRequest, "invalid since", err.Error())
			return
		}
		since = ms
	}
	if id := r.URL.Query().Get("session"); id != "" {
		if allowed, err := s.apiSubjectOwnsTemporarySession(r, id); err != nil {
			writeProblem(w, http.StatusInternalServerError, "usage failed", "temporary session ownership could not be checked")
			return
		} else if !allowed {
			writeProblem(w, http.StatusNotFound, "not found", "no session "+id)
			return
		}
		report, err := s.collectUsage(r, id, since)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "usage failed", err.Error())
			return
		}
		out := usageFields(report)
		out["session"] = id
		out["tokensIn"] = report.InputTokens
		out["tokensOut"] = report.OutputTokens
		writeJSON(w, http.StatusOK, out)
		return
	}
	var sessions, messages int
	var err error
	if info, authenticated := authFrom(r.Context()); authenticated && !info.scopes["admin"] {
		sessions, messages, err = s.st.CountsForSubject(r.Context(), info.subject)
	} else {
		sessions, messages, err = s.st.Counts(r.Context())
	}
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "usage failed", err.Error())
		return
	}
	report, err := s.collectUsage(r, "", since)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "usage failed", err.Error())
		return
	}
	out := usageFields(report)
	out["sessions"] = sessions
	out["messages"] = messages
	writeJSON(w, http.StatusOK, out)
}
