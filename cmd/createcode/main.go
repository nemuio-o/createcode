package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/agentdef"
	"github.com/nemuio-o/createcode/internal/agentrun"
	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/attach"
	"github.com/nemuio-o/createcode/internal/audit"
	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/devserver"
	"github.com/nemuio-o/createcode/internal/diagnostics"
	"github.com/nemuio-o/createcode/internal/github"
	"github.com/nemuio-o/createcode/internal/gitops"
	"github.com/nemuio-o/createcode/internal/hooks"
	"github.com/nemuio-o/createcode/internal/i18n"
	"github.com/nemuio-o/createcode/internal/isolation"
	"github.com/nemuio-o/createcode/internal/memory"
	"github.com/nemuio-o/createcode/internal/model"
	"github.com/nemuio-o/createcode/internal/parallel"
	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/sandbox"
	"github.com/nemuio-o/createcode/internal/sandboxmode"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/search"
	"github.com/nemuio-o/createcode/internal/server"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/setup"
	"github.com/nemuio-o/createcode/internal/taskgraph"
	"github.com/nemuio-o/createcode/internal/tool"
	"github.com/nemuio-o/createcode/internal/toolsconf"
	"github.com/nemuio-o/createcode/internal/update"
	usagepkg "github.com/nemuio-o/createcode/internal/usage"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
	"github.com/nemuio-o/createcode/internal/worktree"
)

var (
	buildVersion = "dev"
	buildCommit  = ""
	buildDate    = ""
	// uiLang is the effective message language for this process. main resolves
	// it from --lang / CREATECODE_LANG / LC_ALL / LANG; individual commands may
	// update it when their own --lang flag appears in their argument list.
	uiLang = i18n.DefaultLang
)

type versionInfo struct {
	Version string `json:"version"`
	Commit  string `json:"commit"`
	Date    string `json:"date"`
}

func versionOutput(args []string) (string, error) {
	jsonOut, check := false, false
	for _, a := range args {
		switch a {
		case "--json":
			jsonOut = true
		case "--check":
			check = true
		}
	}
	if jsonOut && check {
		return "", fmt.Errorf("usage: createcode version [--json | --check]")
	}
	if check {
		return updateCheckLine(context.Background())
	}
	if jsonOut {
		out, err := json.Marshal(versionInfo{Version: buildVersion, Commit: buildCommit, Date: buildDate})
		if err != nil {
			return "", err
		}
		return string(out), nil
	}
	line := "createcode " + buildVersion
	if buildCommit != "" {
		line += " (" + buildCommit + ")"
	}
	if buildDate != "" {
		line += " " + buildDate
	}
	return line, nil
}

func updateCheckLine(ctx context.Context) (string, error) {
	res, err := update.Check(ctx, update.Options{CurrentVersion: buildVersion})
	if err != nil {
		return "", err
	}
	switch {
	case !res.Configured:
		return "update: 未構成（CREATECODE_UPDATE_URL 未設定）", nil
	case res.Incomparable:
		return fmt.Sprintf("update: 比較不能（現在 %s / 最新 %s）", res.Current, res.Latest), nil
	case res.UpdateAvailable:
		return fmt.Sprintf("update: 更新あり（%s）", res.Latest), nil
	default:
		return fmt.Sprintf("update: 最新（%s）", res.Latest), nil
	}
}

func main() {
	uiLang = i18n.Resolve("")
	update.CleanupOldBinaries("")
	if len(os.Args) < 2 {
		if err := startCmd(nil); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		return
	}
	switch os.Args[1] {
	case "start":
		if err := startCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "version", "--version", "-v":
		out, err := versionOutput(os.Args[2:])
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
		fmt.Println(out)
	case "update":
		if err := updateCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "run":
		if err := runCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "plan":
		if err := planCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "commit":
		if err := commitCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "sessions":
		if err := sessionsCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "projects":
		if err := projectsCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "reconcile":
		if err := reconcileCmd(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "orphans":
		if err := orphansCmd(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "audit":
		if err := auditCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "logs":
		if err := logsCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "opinion":
		if err := opinionCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "export":
		if err := exportCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "import":
		if err := importCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "share":
		if err := shareCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "backup":
		if err := backupCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "storage":
		if err := storageCmd(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "verify":
		if err := verifyCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "migrate":
		if err := migrateCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "changes":
		if err := changesCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "revert":
		if err := revertCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "rewind":
		if err := rewindCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "history":
		if err := historyCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "diff":
		if err := diffCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "chat":
		if err := chatCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "init":
		if err := initCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "onboard":
		if err := onboardCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "config":
		if err := configCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "keymap":
		if err := keymapCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "auth":
		if err := authCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "provider":
		if err := providerCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "tools":
		if err := toolsCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "devserver":
		if err := devserverCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "env":
		if err := envCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "serve":
		if err := server.Serve(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "pair":
		if err := pairCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "app-server":
		if err := appServerCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "schedule":
		if err := scheduleCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "scheduled":
		if err := scheduledCmd(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "unschedule":
		if err := unscheduleCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "run-due":
		if err := runDueCmd(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "doctor":
		uiLang = resolveLangFlag(os.Args[2:])
		if err := doctorCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "gh":
		if err := ghCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "github":
		if err := githubCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "ci":
		if err := ciCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "issue":
		if err := issueCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "pr":
		if err := prCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "setup":
		if err := setupCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "isolate":
		if err := isolateCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "sandbox":
		if err := sandboxCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "fork":
		if err := forkCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "rename":
		if err := renameCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "pin":
		if err := pinCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "archive", "unarchive":
		if err := archiveCmd(os.Args[2:], os.Args[1] == "unarchive"); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "archived":
		if err := archivedCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "delete":
		if err := deleteCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "trash":
		if err := trashCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "purge":
		if err := purgeCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "housekeep":
		if err := housekeepCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "usage":
		if err := usageCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "plugins":
		if err := pluginsCmd(); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "trust":
		if err := trustCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "plugin":
		if err := pluginCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "search":
		if err := searchCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "template":
		if err := templateCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "workflow":
		if err := workflowCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "memory":
		if err := memoryCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "support-bundle":
		if err := supportBundleCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "model":
		if err := modelCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "models":
		if err := modelsCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "worktree":
		if err := worktreeCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "parallel":
		if err := parallelCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "agents":
		if err := agentsCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "stop":
		if err := stopCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "queue":
		if err := queueCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "status":
		if err := statusCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "git":
		if err := gitCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "mcp":
		if err := mcpCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "gate":
		if err := gateCmd(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			os.Exit(1)
		}
	case "help", "--help", "-h":
		usage()
	default:
		fmt.Fprintln(os.Stderr, i18n.T(uiLang, "cli.unknown_command", "command", os.Args[1]))
		usage()
		os.Exit(2)
	}
}

// resolveLangFlag resolves --lang from args while keeping CREATECODE_LANG and
// the locale environment variables as fallbacks. Commands that do not embed
// their language while parsing use this in main.
func resolveLangFlag(args []string) string {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--lang" && i+1 < len(args):
			return i18n.Resolve(args[i+1])
		case strings.HasPrefix(args[i], "--lang="):
			return i18n.Resolve(strings.TrimPrefix(args[i], "--lang="))
		}
	}
	return i18n.Resolve("")
}

func store() (*session.Store, error) {
	return session.OpenDefault()
}

type runJSONResult struct {
	SessionID  string         `json:"session_id"`
	RunID      string         `json:"run_id"`
	Status     string         `json:"status"`
	StopReason string         `json:"stop_reason"`
	Turns      int            `json:"turns"`
	Output     string         `json:"output"`
	Events     []runJSONEvent `json:"events,omitempty"`
	Audit      *audit.Result  `json:"audit,omitempty"`
	AuditRunID string         `json:"audit_run_id,omitempty"`
	Plan       *session.Plan  `json:"plan,omitempty"`
}

type runJSONEvent struct {
	Type   string `json:"type"`
	Action string `json:"action,omitempty"`
	Count  int    `json:"count,omitempty"`
	Max    int    `json:"max,omitempty"`
}

type runJSONError struct {
	Status     string        `json:"status"`
	Error      string        `json:"error"`
	Audit      *audit.Result `json:"audit,omitempty"`
	AuditRunID string        `json:"audit_run_id,omitempty"`
	Plan       *session.Plan `json:"plan,omitempty"`
}

func writeRunJSONError(err error, result *audit.Result, auditRunID string, plan *session.Plan) {
	b, _ := json.Marshal(runJSONError{Status: run.StatusFailed, Error: err.Error(), Audit: result, AuditRunID: auditRunID, Plan: plan})
	fmt.Println(string(b))
}

func runCmd(args []string) (err error) {
	jsonOut := false
	var auditResult *audit.Result
	auditRunID := ""
	var runPlan *session.Plan
	defer func() {
		if err != nil && jsonOut {
			writeRunJSONError(err, auditResult, auditRunID, runPlan)
		}
	}()
	auto := false
	autoContinue := false
	yolo := false
	forcePlan := false
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	model, system, sessionID := "", "", ""
	mode, goal, doneCmd := "build", "", ""
	auditPath := ""
	var auditCmds []string
	maxTurns := 1
	maxTurnsSet := false
	resumeID := ""
	agentName := ""
	profile := ""
	serverURL := ""
	forceLocal := false
	modelSet, cwdSet, modeSet, systemSet := false, false, false, false
	var promptParts []string
	var includes []string
	var images []string
	var addDirs []string
	templateName := ""
	autoCommit := false
	searchProviderName := ""
	noSearch := false
	var rawVars []string

	for i := 0; i < len(args); i++ {
		a := args[i]
		value := func(name string) (string, error) {
			if i+1 >= len(args) {
				return "", errors.New(i18n.T(uiLang, "cli.flag_requires_value", "flag", name))
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "--lang":
			if v, verr := value("--lang"); verr != nil {
				return verr
			} else {
				uiLang = i18n.Resolve(v)
			}
		case strings.HasPrefix(a, "--lang="):
			uiLang = i18n.Resolve(strings.TrimPrefix(a, "--lang="))
		case a == "--yes" || a == "-y":
			auto = true
		case a == "--yolo":
			yolo = true
		case a == "--json":
			jsonOut = true
		case a == "--cwd":
			if cwd, err = value("--cwd"); err != nil {
				return err
			}
			cwdSet = true
		case strings.HasPrefix(a, "--cwd="):
			cwd = strings.TrimPrefix(a, "--cwd=")
			cwdSet = true
		case a == "--model":
			if model, err = value("--model"); err != nil {
				return err
			}
			modelSet = true
		case strings.HasPrefix(a, "--model="):
			model = strings.TrimPrefix(a, "--model=")
			modelSet = true
		case a == "--system":
			if system, err = value("--system"); err != nil {
				return err
			}
			systemSet = true
		case strings.HasPrefix(a, "--system="):
			system = strings.TrimPrefix(a, "--system=")
			systemSet = true
		case a == "--session":
			if sessionID, err = value("--session"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--session="):
			sessionID = strings.TrimPrefix(a, "--session=")
		case a == "--mode":
			if mode, err = value("--mode"); err != nil {
				return err
			}
			modeSet = true
		case strings.HasPrefix(a, "--mode="):
			mode = strings.TrimPrefix(a, "--mode=")
			modeSet = true
		case a == "--agent":
			if agentName, err = value("--agent"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--agent="):
			agentName = strings.TrimPrefix(a, "--agent=")
		case a == "--profile":
			if profile, err = value("--profile"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--profile="):
			profile = strings.TrimPrefix(a, "--profile=")
		case a == "--goal":
			if goal, err = value("--goal"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--goal="):
			goal = strings.TrimPrefix(a, "--goal=")
		case a == "--done":
			if doneCmd, err = value("--done"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--done="):
			doneCmd = strings.TrimPrefix(a, "--done=")
		case a == "--audit":
			if auditPath, err = value("--audit"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--audit="):
			auditPath = strings.TrimPrefix(a, "--audit=")
		case a == "--audit-cmd":
			v, verr := value("--audit-cmd")
			if verr != nil {
				return verr
			}
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--audit-cmd requires a value")
			}
			auditCmds = append(auditCmds, v)
		case strings.HasPrefix(a, "--audit-cmd="):
			v := strings.TrimPrefix(a, "--audit-cmd=")
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--audit-cmd requires a value")
			}
			auditCmds = append(auditCmds, v)
		case a == "--max-turns":
			v, verr := value("--max-turns")
			if verr != nil {
				return verr
			}
			n, verr := strconv.Atoi(v)
			if verr != nil || n < 1 {
				return fmt.Errorf("--max-turns requires a positive integer")
			}
			maxTurns = n
			maxTurnsSet = true
		case strings.HasPrefix(a, "--max-turns="):
			n, verr := strconv.Atoi(strings.TrimPrefix(a, "--max-turns="))
			if verr != nil || n < 1 {
				return fmt.Errorf("--max-turns requires a positive integer")
			}
			maxTurns = n
			maxTurnsSet = true
		case a == "--resume":
			if resumeID, err = value("--resume"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--resume="):
			resumeID = strings.TrimPrefix(a, "--resume=")
		case a == "--template":
			if templateName, err = value("--template"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--template="):
			templateName = strings.TrimPrefix(a, "--template=")
		case a == "--var":
			v, verr := value("--var")
			if verr != nil {
				return verr
			}
			rawVars = append(rawVars, v)
		case strings.HasPrefix(a, "--var="):
			rawVars = append(rawVars, strings.TrimPrefix(a, "--var="))
		case a == "--include":
			v, verr := value("--include")
			if verr != nil {
				return verr
			}
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--include requires a value")
			}
			includes = append(includes, v)
		case strings.HasPrefix(a, "--include="):
			v := strings.TrimPrefix(a, "--include=")
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--include requires a value")
			}
			includes = append(includes, v)
		case a == "--image":
			v, verr := value("--image")
			if verr != nil {
				return verr
			}
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--image requires a value")
			}
			images = append(images, v)
		case strings.HasPrefix(a, "--image="):
			v := strings.TrimPrefix(a, "--image=")
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--image requires a value")
			}
			images = append(images, v)
		case a == "--add-dir":
			v, verr := value("--add-dir")
			if verr != nil {
				return verr
			}
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--add-dir requires a value")
			}
			addDirs = append(addDirs, v)
		case strings.HasPrefix(a, "--add-dir="):
			v := strings.TrimPrefix(a, "--add-dir=")
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--add-dir requires a value")
			}
			addDirs = append(addDirs, v)
		case a == "--auto-commit":
			autoCommit = true
		case a == "--server":
			if serverURL, err = value("--server"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--server="):
			serverURL = strings.TrimPrefix(a, "--server=")
		case a == "--local":
			forceLocal = true
		case a == "--auto-continue":
			autoContinue = true
		case a == "--force-plan":
			forcePlan = true
		case a == "--search":
			if searchProviderName, err = value("--search"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--search="):
			searchProviderName = strings.TrimPrefix(a, "--search=")
		case a == "--no-search":
			noSearch = true
		default:
			if strings.HasPrefix(a, "--") {
				return errors.New(i18n.T(uiLang, "cli.unknown_flag", "flag", a))
			}
			promptParts = append(promptParts, a)
		}
	}
	if searchProviderName != "" && noSearch {
		return fmt.Errorf("--search and --no-search cannot be combined")
	}
	prompt := strings.TrimSpace(strings.Join(promptParts, " "))
	var varMap map[string]string
	if len(rawVars) > 0 {
		if templateName == "" {
			return fmt.Errorf("--var requires --template")
		}
		if varMap, err = parseVars(rawVars); err != nil {
			return err
		}
	}
	if templateName != "" {
		if prompt, err = templatePrompt(cwd, templateName, varMap, prompt); err != nil {
			return err
		}
	}
	parentRunID := ""
	if resumeID != "" {
		if prompt != "" || goal != "" || doneCmd != "" || sessionID != "" || agentName != "" ||
			cwdSet || templateName != "" || len(includes) > 0 || len(images) > 0 {
			return fmt.Errorf("--resume cannot be combined with a prompt, --goal, --done, --session, --agent, --cwd, --template, --include or --image")
		}
		plan, perr := loadResumePlan(context.Background(), resumeID, maxTurns, maxTurnsSet)
		if perr != nil {
			return perr
		}
		parentRunID = plan.RunID
		sessionID, goal, doneCmd, maxTurns = plan.SessionID, plan.Goal, plan.DoneCmd, plan.MaxTurns
		cwd = plan.CWD
		cwdSet = true
		if !modeSet && strings.TrimSpace(plan.Mode) != "" {
			mode = plan.Mode
			modeSet = true
		}
		prompt = resumeInstruction
	}
	autoContinue = autoContinue || autoContinueFromEnv()
	autoContinueMax := autoContinueMaxFromEnv()
	// A completion command already drives the --max-turns goal loop; the idle
	// nudge only applies when no external completion condition is configured.
	if strings.TrimSpace(doneCmd) != "" {
		autoContinue = false
	}
	if prompt == "" {
		return errors.New(i18n.T(uiLang, "cli.run.missing_prompt"))
	}
	if len(includes) > 0 {
		files, aerr := attach.Load(cwd, includes)
		if aerr != nil {
			return aerr
		}
		prompt = attach.Render(prompt, files)
	}
	modeFromAgent := false
	if agentName != "" {
		def, err := loadAgent(cwd, agentName)
		if err != nil {
			return err
		}
		modeFromAgent = !modeSet && strings.TrimSpace(def.Mode) != ""
		model, cwd, mode, system = applyAgent(def, model, cwd, mode, system, modelSet, cwdSet, modeSet, systemSet)
	}
	modeProvided := modeSet || modeFromAgent
	if mode, err = agent.NormalizeMode(mode); err != nil {
		return err
	}
	agentModel := ""
	if !modelSet && agentName != "" {
		agentModel = model
	}
	flagModel := ""
	if modelSet {
		flagModel = model
	}
	var imageParts []provider.ContentPart
	if len(images) > 0 {
		loaded, ierr := attach.LoadImages(cwd, images)
		if ierr != nil {
			return ierr
		}
		for _, img := range loaded {
			imageParts = append(imageParts, img.ContentPart())
		}
	}
	systemProvided := systemSet || strings.TrimSpace(system) != ""
	// Stage B: with a server address the prompt goes over HTTP and this process
	// never opens the database or the provider. `--local` keeps the in-process
	// agent for offline use.
	if !forceLocal && (strings.TrimSpace(serverURL) != "" || strings.TrimSpace(os.Getenv("CREATECODE_SERVER_URL")) != "") {
		var unsupported []string
		if strings.TrimSpace(goal) != "" {
			unsupported = append(unsupported, "--goal")
		}
		if strings.TrimSpace(doneCmd) != "" {
			unsupported = append(unsupported, "--done")
		}
		if maxTurns != 1 {
			unsupported = append(unsupported, "--max-turns")
		}
		if systemProvided {
			unsupported = append(unsupported, "--system")
		}
		if autoCommit {
			unsupported = append(unsupported, "--auto-commit")
		}
		if profile != "" {
			unsupported = append(unsupported, "--profile")
		}
		if len(unsupported) > 0 {
			return fmt.Errorf("--server does not support %s yet; run without --server (or with --local) to use the in-process agent", strings.Join(unsupported, ", "))
		}
		return runOverServer(serverRunOptions{
			serverURL: serverURL,
			cwd:       cwd,
			sessionID: sessionID,
			model:     model,
			mode:      mode,
			prompt:    prompt,
		})
	}

	cfg, err := config.LoadProfileFor(cwd, profile)
	if err != nil {
		return err
	}
	baseModel := cfg.Model
	ws, err := tool.NewWorkspaceFor(cwd, cfg.Profile)
	if err != nil {
		return err
	}
	for _, dir := range addDirs {
		if err := ws.AddRoot(dir); err != nil {
			return err
		}
	}
	ws.Profile = cfg.Profile
	if strings.TrimSpace(doneCmd) != "" {
		if err := ws.CheckCommand(doneCmd); err != nil {
			return fmt.Errorf("--done: %w", err)
		}
	}
	toolsCfg, err := loadToolsConfig(ws.Root)
	if err != nil {
		return fmt.Errorf("tools config: %w", err)
	}
	runSearch, err := toolsSearchProvider(toolsCfg, agentName, searchProviderName, noSearch)
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	base, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithCancel(base)
	defer cancel()
	if !jsonOut {
		ctx = tool.WithAsk(ctx, tool.AskOptions{Asker: terminalAsker(os.Stderr)})
	}
	sessionModel := ""
	if sessionID != "" {
		sess, gerr := st.GetSession(ctx, sessionID)
		if gerr != nil {
			return gerr
		}
		sessionModel = sess.Model
		if !modeProvided && strings.TrimSpace(sess.Mode) != "" {
			if m, nerr := agent.NormalizeMode(sess.Mode); nerr == nil {
				mode = m
			}
		}
	}
	envModel := os.Getenv("CREATECODE_MODEL")
	resolved := resolveModelChoice(baseModel, agentModel, sessionModel, flagModel, envModel)
	cfg.Model = resolved.Model
	// A flag-scoped model applies to this run only; a new session keeps the
	// model that the lower layers resolve to.
	persistModel := resolveModelChoice(baseModel, agentModel, sessionModel, "", envModel).Model
	taskRuntime := newSubAgentRuntime(cfg, ws)
	ctx = taskRuntime.Context(ctx)

	if sessionID == "" {
		title := truncateRunes(prompt, 60)
		sessionID, err = st.CreateProjectSession(ctx, title, ws.Root, persistModel)
		if err != nil {
			return err
		}
		_ = st.SetSessionMode(ctx, sessionID, mode)
	}
	var approvedPlan *session.Plan
	if mode == agent.ModeBuild {
		p, gateErr := st.PlanGate(ctx, sessionID)
		runPlan = p
		if gateErr != nil {
			if !forcePlan {
				return gateErr
			}
			fmt.Fprintf(os.Stderr, "warning: --force-plan: %v\n", gateErr)
		} else if p != nil && p.Status == session.PlanStatusApproved {
			approvedPlan = p
		}
	}
	history, err := st.History(ctx, sessionID)
	if err != nil {
		return err
	}
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		return err
	}

	var baseApprover approval.Approver = &approval.CLI{In: os.Stdin, Out: os.Stderr}
	if auto {
		baseApprover = approval.Auto{}
	}
	approvalMode := approval.ModeFromEnv(yolo)
	riskCtx, _ := sandboxmode.Setup(ws, approvalMode, nil)
	approver := approval.WithMode(approval.LoadPolicy(baseApprover, ws.Root), approvalMode, approval.DefaultAuditLog()).WithRisk(riskCtx)
	client := provider.ForModelWithKeys(cfg.BaseURL, configKeyPool(cfg), cfg.Model)
	var parentAgent *agent.Agent
	registry := core.BuildRegistry(core.RegistryOptions{
		WS:         ws,
		Mode:       mode,
		Ctx:        ctx,
		MCP:        true,
		TaskRunner: taskRuntime.Run,
		ParentHistory: func() []provider.Message {
			if parentAgent != nil {
				return parentAgent.History()
			}
			return history
		},
		ExtraTools:     configuredTools(toolsCfg),
		SearchProvider: runSearch,
		SubmitPlanSink: func(sub tool.PlanSubmission) (int, error) {
			p, serr := st.SubmitPlan(ctx, sessionID, session.PlanInput{
				Summary:      sub.Summary,
				Steps:        sub.Steps,
				Files:        sub.Files,
				Verification: sub.Verification,
			}, "agent")
			if serr != nil {
				return 0, serr
			}
			return p.Version, nil
		},
	})
	if noSearch {
		registry = withoutTool(registry, "websearch")
	}
	if !systemProvided {
		system = agent.ModePrompt(mode)
	}
	system = strings.TrimSpace(system + "\n\n" + projectRulesForSession(ws, sessionID))
	if approvedPlan != nil {
		if constraint := session.PlanPromptConstraint(approvedPlan, 2000); constraint != "" {
			system = strings.TrimSpace(system + "\n\n" + constraint)
		}
	}
	var ledger *run.Store
	var lastRunID string
	if l, lerr := run.New(st.DB()); lerr == nil {
		ledger = l
	}
	taskRuntime.ledger = ledger
	resumeRunID := ""
	if parentRunID != "" {
		if ledger == nil {
			return fmt.Errorf("run ledger unavailable; cannot resume %s", parentRunID)
		}
		resumeRunID, err = ledger.AdmitResumeRun(ctx, parentRunID, resumeInstruction, cwd, mode, maxTurns)
		if err != nil {
			return fmt.Errorf("resume run %s: %w", parentRunID, err)
		}
		lastRunID = resumeRunID
	}
	ws.SetBeforeWriteOp(func(rel string, existed bool, old []byte, operation string) {
		_ = cp.SaveOpAtRoot(ctx, sessionID, ws.Root, rel, existed, old, lastRunID, operation)
	})
	var nudgeEvents []runJSONEvent
	ag := core.NewAgent(core.AgentOptions{
		Client:      client,
		Model:       cfg.Model,
		System:      system,
		Registry:    registry,
		Approver:    approver,
		History:     history,
		SessionID:   sessionID,
		Ledger:      ledger,
		Live:        run.Live(),
		Cancel:      cancel,
		AdoptRunID:  resumeRunID,
		ParentRunID: parentRunID,
		OnBegin:     func(id, _ string) { lastRunID = id },
		OnBeginOwned: func(id, leaseID, _ string) {
			if ledger != nil {
				_ = ledger.SetRunPlanOwned(context.WithoutCancel(ctx), id, leaseID, goal, doneCmd, maxTurns)
			}
		},
		Hooks:        hooks.Load(ws.Root),
		BudgetTokens: cfg.BudgetTokens,
		BudgetSteps:  cfg.BudgetSteps,
		Fallback:     os.Getenv("CREATECODE_FALLBACK_MODEL"),
		Retries:      retriesFromEnv(),
		Compact:      compactFromEnv(),
		Goal:         goal,
		Nudge:        autoContinue,
		NudgeMax:     autoContinueMax,
	})
	ag.SetNudgeObserver(func(e agent.NudgeEvent) {
		nudgeEvents = append(nudgeEvents, runJSONEvent{Type: "nudge", Action: e.Action, Count: e.Count, Max: e.Max})
		payload, _ := json.Marshal(e)
		_, _ = st.AppendEvent(context.WithoutCancel(ctx), sessionID, "nudge", string(payload))
		if e.Action == agent.NudgeStopped {
			fmt.Fprintf(os.Stderr, "auto-continue: nudge limit %d reached; stopping\n", e.Max)
		}
	})
	parentAgent = ag

	usageUnknown := false
	firstTurn := true
	runTurn := func(ctx context.Context, p string) turnResult {
		applyPromptStrategy(ag, p, cfg.BudgetSteps)
		if firstTurn && resumeRunID != "" {
			lastRunID = resumeRunID
		} else {
			lastRunID = ""
		}
		var reply string
		var rerr error
		if firstTurn && len(imageParts) > 0 {
			parts := make([]provider.ContentPart, 0, len(imageParts)+1)
			parts = append(parts, provider.TextPart(p))
			parts = append(parts, imageParts...)
			reply, rerr = ag.RunMessage(ctx, provider.Message{Role: provider.RoleUser, Content: p, Parts: parts})
		} else {
			reply, rerr = ag.Run(ctx, p)
		}
		firstTurn = false
		in, out := ag.Usage()
		if ag.UsageUnknown() {
			usageUnknown = true
			_ = st.AddUsageUnknown(ctx, sessionID)
		}
		if in+out > 0 {
			_ = st.AddUsage(ctx, sessionID, in, out)
		}
		if rerr == nil {
			_ = st.AppendMessages(ctx, sessionID, ag.NewMessages())
		}
		return turnResult{reply: reply, in: in, out: out, err: rerr, stopReason: ag.StopReason()}
	}
	var done func(context.Context) bool
	if strings.TrimSpace(doneCmd) != "" {
		spec, serr := loadAuditSpec(ws.Root, goal, auditPath, auditCmds)
		if serr != nil {
			return serr
		}
		doneCmdOK := doneEvaluator(ws, doneCmd)
		if spec == nil {
			warnAuditUndefined("run")
			done = doneCmdOK
		} else {
			done = func(ctx context.Context) bool {
				if !doneCmdOK(ctx) {
					return false
				}
				result := audit.Run(ctx, *spec)
				auditResult = &result
				auditRunID = lastRunID
				return result.Passed
			}
		}
	} else if strings.TrimSpace(auditPath) != "" || len(auditCmds) > 0 {
		return fmt.Errorf("--audit and --audit-cmd require --done")
	}
	reply, turns, _, _, reason, runErr := runTurns(ctx, maxTurns, objectivePrompt(goal, prompt), continuationPrompt(goal), runTurn, done)
	if ledger != nil && lastRunID != "" {
		_ = ledger.SetRunProgress(context.WithoutCancel(ctx), lastRunID, turns, reason)
	}
	if runErr == nil && done != nil && reason == stopMaxTurns {
		runErr = agent.ErrGoalIncomplete
		if ledger != nil && lastRunID != "" {
			_ = ledger.SetRunError(context.WithoutCancel(ctx), lastRunID, runErr.Error())
			_ = ledger.Finish(context.WithoutCancel(ctx), lastRunID, run.StatusFailed)
		}
	}
	if auditResult != nil {
		if aerr := recordAuditEvent(ctx, st, sessionID, auditRunID, goal, *auditResult); aerr != nil {
			fmt.Fprintln(os.Stderr, "warning: audit event not recorded:", aerr)
			if runErr == nil {
				runErr = fmt.Errorf("record audit evidence: %w", aerr)
				if ledger != nil && lastRunID != "" {
					repairCtx := context.WithoutCancel(ctx)
					if rerr := ledger.SetRunProgress(repairCtx, lastRunID, turns, stopError); rerr != nil {
						runErr = errors.Join(runErr, rerr)
					}
					if rerr := ledger.SetRunError(repairCtx, lastRunID, runErr.Error()); rerr != nil {
						runErr = errors.Join(runErr, rerr)
					}
					if rerr := ledger.Finish(repairCtx, lastRunID, run.StatusFailed); rerr != nil {
						runErr = errors.Join(runErr, rerr)
					}
				}
			}
		}
		logAudit(*auditResult)
	}
	if usageUnknown {
		fmt.Fprintln(os.Stderr, "warning: token usage could not be determined for one or more requests; reported usage is a lower bound")
	}
	if runErr != nil {
		return runErr
	}
	if jsonOut && runPlan == nil {
		if p, gerr := st.GetPlan(context.WithoutCancel(ctx), sessionID); gerr == nil {
			runPlan = p
		}
	}
	if jsonOut {
		result := runJSONResult{SessionID: sessionID, RunID: lastRunID, Output: reply, Events: nudgeEvents, Audit: auditResult, AuditRunID: auditRunID, Plan: runPlan}
		if ledger != nil && lastRunID != "" {
			if r, gerr := ledger.GetRun(context.WithoutCancel(ctx), lastRunID); gerr == nil && r != nil {
				result.Status = r.Status
				result.StopReason = r.StopReason
				result.Turns = r.Turns
			}
		}
		b, _ := json.Marshal(result)
		fmt.Println(string(b))
	} else {
		fmt.Fprintln(os.Stderr, "session", sessionID)
		fmt.Println(reply)
	}
	if autoCommit {
		if res, cerr := gitops.Commit(context.WithoutCancel(ctx), ws.Root, commitMessage(goal, prompt)); cerr != nil {
			fmt.Fprintln(os.Stderr, "warning: auto-commit failed:", cerr)
		} else if res.Committed {
			fmt.Fprintln(os.Stderr, "auto-committed", res.Hash)
		}
	}
	return nil
}

func sessionsCmd(args []string) error {
	if len(args) > 0 {
		if args[0] == "search" {
			return sessionsSearchCmd(args[1:])
		}
		return fmt.Errorf("usage: createcode sessions [search <query> [--all] [--limit N] [--json]]")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	list, err := st.ListSessions(context.Background())
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(os.Stderr, "no sessions")
		return nil
	}
	for _, s := range list {
		mark := " "
		if s.Pinned {
			mark = "*"
		}
		fmt.Printf("%s %s  %s  %s\n", mark, s.ID, time.UnixMilli(s.UpdatedAt).Format("2006-01-02 15:04"), s.Title)
	}
	return nil
}

// sessionsSearchCmd searches session titles and message bodies. By default
// archived and trashed sessions are hidden; --all includes them.
func sessionsSearchCmd(args []string) error {
	opts := session.SessionSearchOptions{}
	jsonOut := false
	words := []string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--all":
			opts.All = true
		case a == "--json":
			jsonOut = true
		case a == "--limit":
			if i+1 >= len(args) {
				return fmt.Errorf("--limit requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > 200 {
				return fmt.Errorf("invalid --limit %q (want 1..200)", args[i])
			}
			opts.Limit = n
		case strings.HasPrefix(a, "--limit="):
			raw := strings.TrimPrefix(a, "--limit=")
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 200 {
				return fmt.Errorf("invalid --limit %q (want 1..200)", raw)
			}
			opts.Limit = n
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("unknown flag: %s", a)
		default:
			words = append(words, a)
		}
	}
	query := strings.TrimSpace(strings.Join(words, " "))
	if query == "" {
		return fmt.Errorf("usage: createcode sessions search <query> [--all] [--limit N] [--json]")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	hits, err := st.SearchSessions(context.Background(), query, opts)
	if err != nil {
		return err
	}
	if jsonOut {
		out := hits
		if out == nil {
			out = []session.SessionSearchHit{}
		}
		b, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	if len(hits) == 0 {
		fmt.Fprintln(os.Stderr, "no matches")
		return nil
	}
	for _, h := range hits {
		role := h.Role
		if role == "" {
			role = "title"
		}
		fmt.Printf("%s  %s  %s  %s: %s\n", h.SessionID, time.UnixMilli(h.UpdatedAt).Format("2006-01-02 15:04"), h.Title, role, h.Snippet)
	}
	return nil
}

// projectsCmd lists and manages known workspaces (projects).
//
//	projects
//	projects add <path> [--name N]
//	projects rm <path>
//	projects fav <path> [--off]
func projectsCmd(args []string) error {
	ctx := context.Background()
	switch {
	case len(args) == 0:
		st, err := store()
		if err != nil {
			return err
		}
		defer st.Close()
		list, err := st.ListProjects(ctx)
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Fprintln(os.Stderr, "no projects")
			return nil
		}
		for _, p := range list {
			mark := " "
			if p.Favorite {
				mark = "*"
			}
			name := p.Name
			if name == "" {
				name = filepath.Base(p.Path)
			}
			fmt.Printf("%s %s  %s  %d session(s)  %s\n", mark, name, p.Path, p.Sessions, time.UnixMilli(p.LastUsed).Format("2006-01-02 15:04"))
		}
		return nil
	case args[0] == "add":
		path, name, err := projectArgs("add", args[1:])
		if err != nil {
			return err
		}
		path = normalizeProjectPath(path)
		st, err := store()
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.UpsertProject(ctx, path, name); err != nil {
			return err
		}
		fmt.Printf("added project %s\n", path)
		return nil
	case args[0] == "rm" || args[0] == "remove":
		if len(args) != 2 || strings.HasPrefix(args[1], "-") {
			return fmt.Errorf("usage: createcode projects rm <path>")
		}
		path := normalizeProjectPath(args[1])
		st, err := store()
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.DeleteProject(ctx, path); err != nil {
			return err
		}
		fmt.Printf("removed project %s\n", path)
		return nil
	case args[0] == "fav" || args[0] == "favorite":
		off := false
		path := ""
		for _, a := range args[1:] {
			switch {
			case a == "--off" || a == "--unfav":
				off = true
			case strings.HasPrefix(a, "-"):
				return fmt.Errorf("usage: createcode projects fav [--off] <path>")
			default:
				if path != "" {
					return fmt.Errorf("usage: createcode projects fav [--off] <path>")
				}
				path = a
			}
		}
		if path == "" {
			return fmt.Errorf("usage: createcode projects fav [--off] <path>")
		}
		path = normalizeProjectPath(path)
		st, err := store()
		if err != nil {
			return err
		}
		defer st.Close()
		if err := st.SetProjectFavorite(ctx, path, !off); err != nil {
			return err
		}
		if off {
			fmt.Printf("unfavorited %s\n", path)
		} else {
			fmt.Printf("favorited %s\n", path)
		}
		return nil
	default:
		return fmt.Errorf("usage: createcode projects [add <path> [--name N] | rm <path> | fav [--off] <path>]")
	}
}

// normalizeProjectPath makes a user-supplied path absolute and clean so it
// matches the absolute cwd stored on sessions. Falls back to the raw value.
func normalizeProjectPath(p string) string {
	if abs, err := filepath.Abs(p); err == nil {
		return abs
	}
	return p
}

// projectArgs parses `<path> [--name N]` for `projects add`.
func projectArgs(cmd string, args []string) (path, name string, err error) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--name":
			if i+1 >= len(args) {
				return "", "", fmt.Errorf("--name requires a value")
			}
			i++
			name = args[i]
		case strings.HasPrefix(args[i], "--name="):
			name = strings.TrimPrefix(args[i], "--name=")
		case strings.HasPrefix(args[i], "-"):
			return "", "", fmt.Errorf("usage: createcode projects %s <path> [--name N]", cmd)
		default:
			if path != "" {
				return "", "", fmt.Errorf("usage: createcode projects %s <path> [--name N]", cmd)
			}
			path = args[i]
		}
	}
	if path == "" {
		return "", "", fmt.Errorf("usage: createcode projects %s <path> [--name N]", cmd)
	}
	return path, name, nil
}

// pinCmd pins or unpins a session; pinned sessions sort first in `sessions`.
func pinCmd(args []string) error {
	off := false
	id := ""
	for _, a := range args {
		switch {
		case a == "--off" || a == "--unpin":
			off = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("usage: createcode pin [--off] <sessionID>")
		default:
			if id != "" {
				return fmt.Errorf("usage: createcode pin [--off] <sessionID>")
			}
			id = a
		}
	}
	if id == "" {
		return fmt.Errorf("usage: createcode pin [--off] <sessionID>")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.SetPinned(context.Background(), id, !off); err != nil {
		return err
	}
	if off {
		fmt.Printf("unpinned %s\n", id)
	} else {
		fmt.Printf("pinned %s\n", id)
	}
	return nil
}

// archiveCmd archives a session (restore with `unarchive` or `archive --off`).
// Archived sessions are hidden from `sessions` and listed by `archived`.
func archiveCmd(args []string, restore bool) error {
	off := restore
	id := ""
	for _, a := range args {
		switch {
		case a == "--off" || a == "--unarchive":
			off = true
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("usage: createcode archive [--off] <sessionID>")
		default:
			if id != "" {
				return fmt.Errorf("usage: createcode archive [--off] <sessionID>")
			}
			id = a
		}
	}
	if id == "" {
		return fmt.Errorf("usage: createcode archive [--off] <sessionID>")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.GetSession(ctx, id); err != nil {
		return fmt.Errorf("no such session: %s", id)
	}
	if err := st.SetArchived(ctx, id, !off); err != nil {
		return err
	}
	if off {
		fmt.Printf("unarchived %s\n", id)
	} else {
		fmt.Printf("archived %s\n", id)
	}
	return nil
}

// archivedCmd lists archived sessions (same format as `sessions`).
func archivedCmd(args []string) error {
	if len(args) != 0 {
		return fmt.Errorf("usage: createcode archived")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	list, err := st.ListArchivedSessions(context.Background())
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(os.Stderr, "no archived sessions")
		return nil
	}
	for _, s := range list {
		fmt.Printf("%s  %s  %s\n", s.ID, time.UnixMilli(s.UpdatedAt).Format("2006-01-02 15:04"), s.Title)
	}
	return nil
}

// deleteCmd deletes one session and its messages, or moves it to the trash
// with --trash.
func deleteCmd(args []string) error {
	trash := false
	var id string
	for _, a := range args {
		switch {
		case a == "--trash":
			trash = true
		default:
			if strings.HasPrefix(a, "-") {
				return fmt.Errorf("usage: createcode delete <sessionID> [--trash]")
			}
			if id != "" {
				return fmt.Errorf("usage: createcode delete <sessionID> [--trash]")
			}
			id = a
		}
	}
	if id == "" {
		return fmt.Errorf("usage: createcode delete <sessionID> [--trash]")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	if trash {
		if err := st.SetTrashed(context.Background(), id); err != nil {
			if errors.Is(err, session.ErrSessionNotFound) {
				return fmt.Errorf("no such session: %s", id)
			}
			return err
		}
		fmt.Printf("moved session %s to trash\n", id)
		return nil
	}
	n, err := st.DeleteSession(context.Background(), id)
	if err != nil {
		return err
	}
	if n == 0 {
		return fmt.Errorf("no such session: %s", id)
	}
	fmt.Printf("deleted session %s\n", id)
	return nil
}

// trashCmd lists, restores, or empties trashed sessions.
//
//	trash [list]
//	trash restore <id>
//	trash empty [--yes]
func trashCmd(args []string) error {
	sub := "list"
	if len(args) > 0 && !strings.HasPrefix(args[0], "-") {
		sub = args[0]
		args = args[1:]
	}
	switch sub {
	case "list":
		if len(args) != 0 {
			return fmt.Errorf("usage: createcode trash [list]")
		}
		st, err := store()
		if err != nil {
			return err
		}
		defer st.Close()
		list, err := st.ListTrashedSessions(context.Background())
		if err != nil {
			return err
		}
		if len(list) == 0 {
			fmt.Fprintln(os.Stderr, "trash is empty")
			return nil
		}
		for _, s := range list {
			fmt.Printf("%s  %s  %s\n", s.ID, time.UnixMilli(s.UpdatedAt).Format("2006-01-02 15:04"), s.Title)
		}
		return nil
	case "restore":
		if len(args) != 1 {
			return fmt.Errorf("usage: createcode trash restore <id>")
		}
		st, err := store()
		if err != nil {
			return err
		}
		defer st.Close()
		n, err := st.Untrash(context.Background(), args[0])
		if err != nil {
			return err
		}
		if n == 0 {
			return fmt.Errorf("session %s is not in the trash", args[0])
		}
		fmt.Printf("restored session %s\n", args[0])
		return nil
	case "empty":
		yes := false
		for _, a := range args {
			if a == "--yes" || a == "-y" {
				yes = true
			} else {
				return fmt.Errorf("usage: createcode trash empty [--yes]")
			}
		}
		if !yes {
			return fmt.Errorf("trash empty permanently deletes sessions; pass --yes to confirm")
		}
		st, err := store()
		if err != nil {
			return err
		}
		defer st.Close()
		n, err := st.PurgeTrashed(context.Background())
		if err != nil {
			return err
		}
		fmt.Printf("emptied trash (%d session(s))\n", n)
		return nil
	default:
		return fmt.Errorf("usage: createcode trash [list | restore <id> | empty [--yes]]")
	}
}

// purgeCmd deletes sessions not updated within the last DAYS days. It is
// destructive, so it requires an explicit --older-than and --yes.
func purgeCmd(args []string) error {
	days := -1
	yes := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--yes" || args[i] == "-y":
			yes = true
		case args[i] == "--older-than":
			if i+1 >= len(args) {
				return fmt.Errorf("--older-than requires a value (days)")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 {
				return fmt.Errorf("invalid --older-than %q", args[i])
			}
			days = n
		case strings.HasPrefix(args[i], "--older-than="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--older-than="))
			if err != nil || n < 0 {
				return fmt.Errorf("invalid --older-than %q", args[i])
			}
			days = n
		default:
			return fmt.Errorf("usage: createcode purge --older-than DAYS [--yes]")
		}
	}
	if days < 0 {
		return fmt.Errorf("usage: createcode purge --older-than DAYS [--yes]")
	}
	if !yes {
		return fmt.Errorf("purge deletes sessions; pass --yes to confirm")
	}
	before := time.Now().AddDate(0, 0, -days).UnixMilli()
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	n, err := st.PurgeSessionsBefore(context.Background(), before)
	if err != nil {
		return err
	}
	fmt.Printf("purged %d session(s) not updated in the last %d day(s)\n", n, days)
	return nil
}

func reconcileCmd() error {
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		return err
	}
	runs, intents, err := ledger.Reconcile(context.Background(), time.Now().UnixMilli())
	if err != nil {
		return err
	}
	fmt.Printf("marked interrupted_unknown: %d run(s), %d intent(s)\n", runs, intents)
	fmt.Println("(recovery is manual; nothing is re-executed)")
	return nil
}

func orphansCmd() error {
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		return err
	}
	list, err := ledger.ListUnknown(context.Background())
	if err != nil {
		return err
	}
	fmt.Printf("interrupted (unknown) runs: %d\n", len(list))
	for _, u := range list {
		fmt.Printf("  %s  session=%s  tools=%s\n", u.RunID, u.SessionID, strings.Join(u.Tools, ","))
	}
	fmt.Println("(read-only; nothing is retried)")
	return nil
}

// auditCmd prints the operation log (recorded tool intents) and recent runs for
// review. It is read-only.
func auditCmd(args []string) error {
	limit := 50
	sessionID := ""
	asJSON := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			asJSON = true
		case args[i] == "--session":
			if i+1 >= len(args) {
				return fmt.Errorf("--session requires a value")
			}
			i++
			sessionID = args[i]
		case strings.HasPrefix(args[i], "--session="):
			sessionID = strings.TrimPrefix(args[i], "--session=")
		case args[i] == "--limit":
			if i+1 >= len(args) {
				return fmt.Errorf("--limit requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid --limit %q", args[i])
			}
			limit = n
		case strings.HasPrefix(args[i], "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--limit="))
			if err != nil || n <= 0 {
				return fmt.Errorf("invalid --limit %q", args[i])
			}
			limit = n
		default:
			return fmt.Errorf("usage: createcode audit [--limit N] [--session ID] [--json]")
		}
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		return err
	}
	ctx := context.Background()
	intents, err := ledger.ListIntents(ctx, sessionID, limit)
	if err != nil {
		return err
	}
	runs, err := ledger.ListRuns(ctx, limit)
	if err != nil {
		return err
	}
	if intents == nil {
		intents = []run.Intent{}
	}
	if runs == nil {
		runs = []run.Run{}
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(map[string]any{"intents": intents, "runs": runs})
	}
	fmt.Printf("operation log (tool intents): %d\n", len(intents))
	for _, it := range intents {
		outcome := it.Outcome
		if outcome == "" {
			outcome = "unknown"
		}
		fmt.Printf("  %s  %-8s %-6s session=%s run=%s\n",
			time.UnixMilli(it.StartedAt).Format("2006-01-02 15:04:05"), it.Tool, outcome, it.SessionID, it.RunID)
	}
	fmt.Printf("recent runs: %d\n", len(runs))
	for _, r := range runs {
		fmt.Printf("  %s  %-10s turns=%d stop=%s session=%s\n", r.ID, r.Status, r.Turns, r.StopReason, r.SessionID)
	}
	return nil
}

func exportCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode export <sessionID> [outfile.json]")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	exp, err := st.Export(context.Background(), args[0])
	if err != nil {
		return err
	}
	data, err := json.MarshalIndent(exp, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if len(args) >= 2 {
		// Write directly so the encoding is UTF-8 regardless of the shell.
		return os.WriteFile(args[1], data, 0o644)
	}
	_, err = os.Stdout.Write(data)
	return err
}

func importCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode import <file.json>")
	}
	data, err := os.ReadFile(args[0])
	if err != nil {
		return err
	}
	// Tolerate a UTF-8 BOM (PowerShell redirection) and detect UTF-16.
	if len(data) >= 2 && data[0] == 0xff && data[1] == 0xfe {
		return fmt.Errorf("file looks UTF-16 encoded; use `createcode export <id> <file>` to write UTF-8")
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var exp session.Export
	if err := json.Unmarshal(data, &exp); err != nil {
		return fmt.Errorf("invalid export file: %w", err)
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	id, err := st.Import(context.Background(), &exp)
	if err != nil {
		return err
	}
	fmt.Println("imported session", id)
	return nil
}

func backupCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode backup <file>")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Backup(context.Background(), args[0]); err != nil {
		return err
	}
	if err := session.VerifySQLite(args[0]); err != nil {
		return fmt.Errorf("backup verification failed: %w", err)
	}
	info, err := os.Stat(args[0])
	if err != nil {
		return err
	}
	fmt.Printf("backup written and verified: %s (%d bytes)\n", args[0], info.Size())
	return nil
}

func storageCmd() error {
	path, err := session.DefaultPath()
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	sessions, messages, err := st.Counts(context.Background())
	if err != nil {
		return err
	}
	var size int64
	if info, err := os.Stat(path); err == nil {
		size = info.Size()
	}
	fmt.Printf("database: %s (%d bytes)\n", path, size)
	fmt.Printf("sessions: %d\nmessages: %d\n", sessions, messages)
	return nil
}

// migrateCmd reports the schema state, and with --apply runs the manual
// (destructive) migrations after taking and verifying a backup. Auto migrations
// already run on open; manual steps (e.g. DROP job) never run automatically.
func migrateCmd(args []string) error {
	apply := false
	for _, a := range args {
		if a == "--apply" {
			apply = true
		}
	}
	path, err := session.DefaultPath()
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := run.New(st.DB()); err != nil {
		return err
	}
	if !apply {
		fmt.Println("schema up to date (auto migrations applied on open)")
		fmt.Println("manual migrations (e.g. DROP job) require --apply and a backup")
		return nil
	}
	backup := path + ".bak"
	if err := st.Backup(context.Background(), backup); err != nil {
		return fmt.Errorf("backup failed: %w", err)
	}
	if err := session.VerifySQLite(backup); err != nil {
		return fmt.Errorf("backup verification failed (not applying): %w", err)
	}
	if err := session.ApplyManualMigrations(context.Background(), st.DB()); err != nil {
		return err
	}
	if err := run.ApplyManualMigrations(context.Background(), st.DB()); err != nil {
		return err
	}
	fmt.Println("applied manual migrations; backup at", backup)
	return nil
}

func verifyCmd(args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		}
	}
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return err
	}
	ws.Profile = config.ResolveFor(cwd).Profile
	command := tool.VerifyCommand(ws)
	if command == "" {
		return fmt.Errorf("no verify command configured (set CREATECODE_VERIFY or add .createcode/verify)")
	}
	res, err := tool.RunShellEnv(context.Background(), ws.Root, command, tool.ProjectEnv(ws))
	if err != nil {
		return err
	}
	fmt.Print(res.Output)
	if res.IsError {
		return fmt.Errorf("verification failed")
	}
	fmt.Println("verification passed")
	return nil
}

func changesCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode changes <sessionID>")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		return err
	}
	entries, err := cp.Original(context.Background(), args[0])
	if err != nil {
		return err
	}
	if len(entries) == 0 {
		fmt.Fprintln(os.Stderr, "no changes recorded")
		return nil
	}
	for _, e := range entries {
		mark := "modified"
		if !e.Existed {
			mark = "created"
		}
		fmt.Printf("%-8s %s\n", mark, e.Path)
	}
	return nil
}

func revertCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode revert <sessionID> [--cwd DIR]")
	}
	sessionID := args[0]
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		}
	}
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		return err
	}
	entries, err := cp.Original(context.Background(), sessionID)
	if err != nil {
		return err
	}
	restored, deleted, err := checkpoint.Revert(ws.Root, entries)
	if err != nil {
		return err
	}
	fmt.Printf("reverted %d file(s), deleted %d created file(s)\n", restored, deleted)
	return nil
}

const verifyTemplate = "# Command run by `createcode verify` and the verify tool.\n# Example:\n# go test ./...\n"

const configTemplate = "# CreateCode config (optional; environment variables override)\n# base_url = https://api.commandcode.ai/provider/v1\n# model = deepseek/deepseek-v4.1-flash\n# Custom dev server (used by `createcode devserver`; overrides detection):\n#   dev.command = pnpm dev --host\n#   dev.port = 4321\n# Profile switching (per-project, optional):\n#   profile = work\n#   profile.work.model = other-model\n# Select at runtime with `--profile NAME` or CREATECODE_PROFILE.\n"

// ensureScaffold creates <cwd>/.createcode with the default verify and config
// files when missing and returns the paths it created (never overwrites).
func ensureScaffold(cwd string) ([]string, error) {
	dir := filepath.Join(cwd, ".createcode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	created := []string{}
	verify := filepath.Join(dir, "verify")
	if _, err := os.Stat(verify); err != nil {
		if err := os.WriteFile(verify, []byte(verifyTemplate), 0o644); err != nil {
			return nil, err
		}
		created = append(created, verify)
	}
	configFile := filepath.Join(dir, "config")
	if _, err := os.Stat(configFile); err != nil {
		if err := os.WriteFile(configFile, []byte(configTemplate), 0o644); err != nil {
			return nil, err
		}
		created = append(created, configFile)
	}
	return created, nil
}

func onboardCmd(args []string) error {
	cwd, _ := os.Getwd()
	jsonOut := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--json":
			jsonOut = true
		default:
			return fmt.Errorf("usage: createcode onboard [--cwd DIR] [--json]")
		}
	}
	if strings.TrimSpace(cwd) == "" {
		return fmt.Errorf("--cwd requires a value")
	}
	created, err := ensureScaffold(cwd)
	if err != nil {
		return err
	}
	cfg := config.ResolveFor(cwd)
	keySet := strings.TrimSpace(cfg.APIKey) != ""
	srv, detected := devserver.Detect(cwd)
	project := projectKind(cwd)
	var next []string
	if !keySet {
		next = append(next, "set an API key: export CREATECODE_API_KEY=... (values are not stored in config files)")
	}
	next = append(next, `start working: createcode run "<task>"`)
	if detected {
		next = append(next, "dev server detected: "+srv.Command)
	}
	if jsonOut {
		b, err := json.MarshalIndent(map[string]any{
			"dir":     filepath.Join(cwd, ".createcode"),
			"created": created,
			"api_key": map[bool]string{true: "set", false: "missing"}[keySet],
			"project": project,
			"dev":     detected,
			"next":    next,
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	fmt.Println("createcode onboarding")
	fmt.Println("  workspace:", cwd)
	if len(created) == 0 {
		fmt.Println("  .createcode: present")
	} else {
		fmt.Printf("  .createcode: created %d file(s)\n", len(created))
	}
	if keySet {
		fmt.Println("  api key: set")
	} else {
		fmt.Println("  api key: MISSING")
	}
	if project != "" {
		fmt.Println("  project:", project)
	}
	if detected {
		fmt.Printf("  dev server: %s (port %d)\n", srv.Command, srv.Port)
	} else {
		fmt.Println("  dev server: not detected")
	}
	fmt.Println("next steps:")
	for _, n := range next {
		fmt.Println("  -", n)
	}
	return nil
}

// projectKind reports the project type by marker files.
func projectKind(cwd string) string {
	for _, probe := range []struct{ file, kind string }{
		{"package.json", "node"},
		{"go.mod", "go"},
		{"pyproject.toml", "python"},
		{"manage.py", "python"},
	} {
		if _, err := os.Stat(filepath.Join(cwd, probe.file)); err == nil {
			return probe.kind
		}
	}
	return ""
}

func configCmd(args []string) error {
	switch {
	case len(args) > 0 && args[0] == "set":
		return configSetCmd(args[1:])
	case len(args) > 0 && args[0] == "unset":
		return configUnsetCmd(args[1:])
	case len(args) > 0 && args[0] == "path":
		if len(args) != 1 {
			return fmt.Errorf("usage: createcode config path")
		}
		fmt.Printf("user: %s\nproject: %s\n", config.UserConfigPath(), config.ProjectConfigPath(""))
		return nil
	case len(args) > 0 && args[0] == "validate":
		if len(args) != 1 {
			return fmt.Errorf("usage: createcode config validate")
		}
		return configValidateCmd()
	case len(args) > 0 && !strings.HasPrefix(args[0], "-"):
		return fmt.Errorf("usage: createcode config [--cwd DIR] [--profile NAME] | set KEY VALUE | unset KEY | path | validate")
	}
	cwd, _ := os.Getwd()
	profile := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 < len(args) {
				i++
				cwd = args[i]
			}
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--profile":
			if i+1 >= len(args) {
				return fmt.Errorf("--profile requires a value")
			}
			i++
			profile = args[i]
		case strings.HasPrefix(args[i], "--profile="):
			profile = strings.TrimPrefix(args[i], "--profile=")
		default:
			return fmt.Errorf("usage: createcode config [--cwd DIR] [--profile NAME] | set KEY VALUE | unset KEY | path | validate")
		}
	}
	cfg := config.ResolveProfileFor(cwd, profile)
	path, _ := session.DefaultPath()
	profileName := cfg.Profile
	if cfg.Profile == "" {
		profileName = "(default)"
	}
	fmt.Printf("profile: %s\nbase_url: %s\nmodel: %s\napi_key: %s\ndatabase: %s\n", profileName, cfg.BaseURL, cfg.Model, mask(cfg.APIKey), path)
	fmt.Printf("user config: %s%s\n", config.UserConfigPath(), fileMark(config.UserConfigPath()))
	fmt.Printf("project config: %s%s\n", config.ProjectConfigPath(cwd), fileMark(config.ProjectConfigPath(cwd)))
	fmt.Printf("external directories: %s\n", externalSummary(cwd, profile))
	return nil
}

// externalSummary lists the merged external allowlist for display.
func externalSummary(cwd, profile string) string {
	ws, err := tool.NewWorkspaceFor(cwd, profile)
	if err != nil {
		return "(error: " + err.Error() + ")"
	}
	dirs := ws.ExternalDirectories()
	if len(dirs) == 0 {
		return "(none)"
	}
	return strings.Join(dirs, ", ")
}

// fileMark reports whether a config file exists, for display only.
func fileMark(path string) string {
	if path == "" {
		return ""
	}
	if _, err := os.Stat(path); err == nil {
		return " (found)"
	}
	return " (not found)"
}

func configSetCmd(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: createcode config set KEY VALUE")
	}
	if err := config.SetUserConfig(args[0], args[1]); err != nil {
		return err
	}
	shown := args[1]
	if isSecretKey(args[0]) {
		shown = "(set)"
	}
	fmt.Printf("set %s = %s in %s\n", args[0], shown, config.UserConfigPath())
	return nil
}

// isSecretKey reports whether a config key likely holds a secret, so the set
// confirmation does not echo its value.
func isSecretKey(key string) bool {
	lower := strings.ToLower(key)
	return strings.Contains(lower, "api_key") || strings.Contains(lower, "token") || strings.Contains(lower, "secret") || strings.HasSuffix(lower, "password")
}

func configUnsetCmd(args []string) error {
	if len(args) != 1 {
		return fmt.Errorf("usage: createcode config unset KEY")
	}
	if err := config.UnsetUserConfig(args[0]); err != nil {
		return err
	}
	fmt.Printf("unset %s in %s\n", args[0], config.UserConfigPath())
	return nil
}

func configValidateCmd() error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := loadToolsConfig(cwd)
	if err != nil {
		return err
	}
	fmt.Printf("ok: %d tools, %d providers, %d agents\n", len(cfg.Tools), len(cfg.Providers), len(cfg.Agents))
	return nil
}

// loadToolsConfig loads the merged tools.json for cwd, resolves ${env:} values
// and validates the result. A missing file is a valid empty config.
func loadToolsConfig(cwd string) (toolsconf.Config, error) {
	cfg, err := toolsconf.Load(cwd)
	if err != nil {
		return toolsconf.Config{}, err
	}
	resolved, err := toolsconf.ResolveSecrets(cfg)
	if err != nil {
		return toolsconf.Config{}, err
	}
	if err := resolved.Validate(); err != nil {
		return toolsconf.Config{}, err
	}
	if err := checkSearchSelections(resolved); err != nil {
		return toolsconf.Config{}, err
	}
	return resolved, nil
}

func checkSearchSelections(cfg toolsconf.Config) error {
	agents := make([]string, 0, len(cfg.Agents))
	for name := range cfg.Agents {
		agents = append(agents, name)
	}
	sort.Strings(agents)
	for _, name := range append([]string{""}, agents...) {
		if _, err := search.FromToolsConfig(cfg, name); err != nil {
			return err
		}
	}
	return nil
}

func configuredTools(cfg toolsconf.Config) []tool.Tool {
	if len(cfg.Tools) == 0 {
		return nil
	}
	out := make([]tool.Tool, 0, len(cfg.Tools))
	for _, tc := range cfg.Tools {
		out = append(out, tool.NewHTTPTool(tc))
	}
	return out
}

// toolsSearchProvider selects the run's provider: --search first, then the
// tools.json selection for agentName (global fallback), then the environment.
func toolsSearchProvider(cfg toolsconf.Config, agentName, override string, disabled bool) (search.Provider, error) {
	if disabled {
		return nil, nil
	}
	if override != "" {
		return search.FromToolsConfig(toolsconf.Config{
			Version:   cfg.Version,
			Search:    toolsconf.SearchConfig{Provider: override},
			Providers: cfg.Providers,
		}, "")
	}
	p, err := search.FromToolsConfig(cfg, agentName)
	if err != nil {
		return nil, err
	}
	if p != nil {
		return p, nil
	}
	// A broken environment selection used to leave the run without web search;
	// keep that behavior instead of failing the whole run.
	if envProvider, envErr := search.FromEnv(); envErr == nil {
		return envProvider, nil
	}
	return nil, nil
}

func withoutTool(registry *tool.Registry, name string) *tool.Registry {
	kept := make([]tool.Tool, 0, len(registry.Names()))
	for _, t := range registry.All() {
		if t.Name() != name {
			kept = append(kept, t)
		}
	}
	return tool.NewRegistry(kept...)
}

func toolsCmd(args []string) error {
	if len(args) == 0 || args[0] != "list" {
		return fmt.Errorf("usage: createcode tools list [--json]")
	}
	jsonOut := false
	for _, a := range args[1:] {
		if a != "--json" {
			return fmt.Errorf("usage: createcode tools list [--json]")
		}
		jsonOut = true
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := loadToolsConfig(cwd)
	if err != nil {
		return err
	}
	sources, err := toolSources(cwd, cfg)
	if err != nil {
		return err
	}
	names := make([]string, 0, len(sources))
	for name := range sources {
		names = append(names, name)
	}
	sort.Strings(names)
	if jsonOut {
		type entry struct {
			Name   string `json:"name"`
			Source string `json:"source"`
		}
		out := make([]entry, 0, len(names))
		for _, name := range names {
			out = append(out, entry{Name: name, Source: sources[name]})
		}
		b, err := json.Marshal(out)
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	for _, name := range names {
		fmt.Printf("%s\t%s\n", name, sources[name])
	}
	return nil
}

func toolSources(cwd string, cfg toolsconf.Config) (map[string]string, error) {
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return nil, err
	}
	extra := configuredTools(cfg)
	sources := map[string]string{}
	for _, t := range tool.DefaultRegistryWith(ws, extra).All() {
		sources[t.Name()] = "builtin"
	}
	sources["plan_write"] = "builtin"
	sources["submit_plan"] = "builtin"
	for _, t := range extra {
		sources[t.Name()] = "tools.json"
	}
	provider, err := search.FromToolsConfig(cfg, "")
	if err != nil {
		return nil, err
	}
	if provider == nil {
		if envProvider, envErr := search.FromEnv(); envErr == nil {
			provider = envProvider
		}
	}
	if provider != nil {
		sources["websearch"] = "search:" + provider.Name()
	} else {
		delete(sources, "websearch")
	}
	return sources, nil
}

func devserverCmd(args []string) error {
	cwd, _ := os.Getwd()
	jsonOut := false
	serve, preview := false, false
	allowUntrusted := false
	port := 0
	timeout := 30 * time.Second
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--serve":
			serve = true
		case args[i] == "--allow-untrusted":
			allowUntrusted = true
		case args[i] == "--preview":
			preview = true
		case args[i] == "--port":
			if i+1 >= len(args) {
				return fmt.Errorf("--port requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > 65535 {
				return fmt.Errorf("invalid --port %q", args[i])
			}
			port = n
		case strings.HasPrefix(args[i], "--port="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--port="))
			if err != nil || n < 1 || n > 65535 {
				return fmt.Errorf("invalid --port %q", args[i])
			}
			port = n
		case args[i] == "--timeout":
			if i+1 >= len(args) {
				return fmt.Errorf("--timeout requires a value")
			}
			i++
			secs, err := strconv.Atoi(args[i])
			if err != nil || secs < 1 || secs > 3600 {
				return fmt.Errorf("invalid --timeout %q", args[i])
			}
			timeout = time.Duration(secs) * time.Second
		case strings.HasPrefix(args[i], "--timeout="):
			secs, err := strconv.Atoi(strings.TrimPrefix(args[i], "--timeout="))
			if err != nil || secs < 1 || secs > 3600 {
				return fmt.Errorf("invalid --timeout %q", args[i])
			}
			timeout = time.Duration(secs) * time.Second
		default:
			return fmt.Errorf("usage: createcode devserver [--cwd DIR] [--json] [--serve] [--allow-untrusted] [--preview] [--port N] [--timeout SEC]")
		}
	}
	srv, ok := devserver.Detect(cwd)
	cfg := config.ResolveFor(cwd)
	if cfg.DevCommand != "" {
		srv.Command = cfg.DevCommand
		srv.Manager = ""
		srv.Script = ""
		srv.Source = "config:dev.command"
		ok = true
	}
	if cfg.DevPort != 0 {
		srv.Port = cfg.DevPort
	}
	if port != 0 {
		srv.Port = port
	}
	if jsonOut && (serve || preview) {
		return fmt.Errorf("--json cannot be combined with --serve or --preview")
	}
	if jsonOut {
		return devserverJSON(srv, ok)
	}
	if serve {
		if !ok {
			return fmt.Errorf("no dev server detected to --serve")
		}
		if err := devserverStartAllowed(cwd, allowUntrusted); err != nil {
			return fmt.Errorf("%w\n  command: %s\n  folder:  %s\nRun `createcode trust grant` to trust the folder, or pass --allow-untrusted", err, srv.Command, cwd)
		}
		logPath := filepath.Join(cwd, ".createcode-devserver.log")
		cmd, err := devserver.Start(srv, cwd, logPath)
		if err != nil {
			return err
		}
		fmt.Printf("started: pid %d\nlog: %s\n", cmd.Process.Pid, logPath)
	}
	if preview {
		if srv.Port == 0 {
			return fmt.Errorf("no port known for the dev server; pass --port")
		}
		if err := devserver.WaitPort(srv.Port, timeout); err != nil {
			return err
		}
		fmt.Printf("preview: %s\n", srv.PreviewURL())
		return nil
	}
	if serve {
		return nil
	}
	if !ok {
		fmt.Println("no dev server detected")
		return nil
	}
	portStr := "unknown"
	if srv.Port != 0 {
		portStr = strconv.Itoa(srv.Port)
	}
	fmt.Printf("manager: %s\ncommand: %s\nscript: %s\nport: %s\nsource: %s\n", srv.Manager, srv.Command, srv.Script, portStr, srv.Source)
	return nil
}

// setupCmd detects the project's environment setup steps and can run them.
func setupCmd(args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	jsonOut, runIt, yes := false, false, false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
			if cwd == "" {
				return fmt.Errorf("--cwd requires a value")
			}
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--run":
			runIt = true
		case args[i] == "--yes":
			yes = true
		default:
			return fmt.Errorf("usage: createcode setup [--cwd DIR] [--json] [--run] [--yes]")
		}
	}
	if jsonOut && runIt {
		return fmt.Errorf("--json cannot be combined with --run")
	}
	steps := setup.Detect(cwd)
	if steps == nil {
		steps = []setup.Step{}
	}
	if jsonOut {
		return printJSON(steps)
	}
	if len(steps) == 0 {
		fmt.Println("no setup steps detected")
		return nil
	}
	if !runIt {
		fmt.Println("setup steps (dry run; pass --run --yes to execute):")
		for _, s := range steps {
			fmt.Printf("  %s: %s\n", s.Name, s.Command)
		}
		return nil
	}
	if !yes {
		return fmt.Errorf("setup runs install commands; pass --yes to confirm")
	}
	for _, s := range steps {
		fmt.Printf("== %s: %s\n", s.Name, s.Command)
		res, err := tool.RunShellEnv(context.Background(), cwd, s.Command, config.ResolveEnvFor(cwd, ""))
		if err != nil {
			return err
		}
		if out := strings.TrimRight(res.Output, "\n"); out != "" {
			fmt.Println(out)
		}
		if res.IsError {
			return fmt.Errorf("setup step %q failed", s.Name)
		}
	}
	fmt.Println("setup complete")
	return nil
}

// isolateCmd runs a command in an independent clone under Windows AppContainer.
func isolateCmd(args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	name := "isolate"
	keep := false
	var allowReadDirs []string
	var rest []string
	for i := 0; i < len(args); i++ {
		if args[i] == "--" {
			rest = args[i+1:]
			break
		}
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
			if cwd == "" {
				return fmt.Errorf("--cwd requires a value")
			}
		case args[i] == "--name":
			if i+1 >= len(args) {
				return fmt.Errorf("--name requires a value")
			}
			i++
			name = args[i]
		case strings.HasPrefix(args[i], "--name="):
			name = strings.TrimPrefix(args[i], "--name=")
			if name == "" {
				return fmt.Errorf("--name requires a value")
			}
		case args[i] == "--keep":
			keep = true
		case args[i] == "--allow-read-dir":
			if i+1 >= len(args) {
				return fmt.Errorf("--allow-read-dir requires a value")
			}
			i++
			allowReadDirs = append(allowReadDirs, args[i])
		case strings.HasPrefix(args[i], "--allow-read-dir="):
			value := strings.TrimPrefix(args[i], "--allow-read-dir=")
			if strings.TrimSpace(value) == "" {
				return fmt.Errorf("--allow-read-dir requires a value")
			}
			allowReadDirs = append(allowReadDirs, value)
		default:
			return fmt.Errorf("usage: createcode isolate [--cwd DIR] [--name NAME] [--keep] [--allow-read-dir DIR]... -- <command>")
		}
	}
	cmd := strings.TrimSpace(strings.Join(rest, " "))
	if cmd == "" {
		return fmt.Errorf("usage: createcode isolate [--cwd DIR] [--name NAME] [--keep] [--allow-read-dir DIR]... -- <command>")
	}
	ctx := context.Background()
	if _, err := worktree.RepoRoot(ctx, cwd); err != nil {
		return fmt.Errorf("not a git repository: %s", cwd)
	}
	outcome, err := isolation.Run(ctx, cwd, isolation.Options{
		Name:          name,
		Command:       cmd,
		Keep:          keep,
		AllowReadDirs: allowReadDirs,
	})
	if err != nil {
		return err
	}
	fmt.Printf("isolation clone: %s\n", outcome.Path)
	if out := outcome.Output(); out != "" {
		fmt.Println(out)
	}
	if outcome.IsError() {
		return fmt.Errorf("isolated command failed (exit code %d)", outcome.Result.ExitCode)
	}
	return nil
}

func sandboxCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode sandbox list|run [flags] -- <command>")
	}
	switch args[0] {
	case "list":
		return sandboxListCmd(args[1:])
	case "run":
		return sandboxRunCmd(args[1:])
	case "help", "--help", "-h":
		fmt.Fprintln(os.Stdout, "usage: createcode sandbox list [--json] [--config FILE]")
		fmt.Fprintln(os.Stdout, "       createcode sandbox run [--profile NAME] [--config FILE] [--json] -- <command>")
		return nil
	default:
		return fmt.Errorf("unknown sandbox command %q (want list or run)", args[0])
	}
}

func sandboxListCmd(args []string) error {
	jsonOut := false
	configPath := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--config":
			if i+1 >= len(args) {
				return fmt.Errorf("--config requires a value")
			}
			i++
			configPath = args[i]
		case strings.HasPrefix(args[i], "--config="):
			configPath = strings.TrimPrefix(args[i], "--config=")
		default:
			return fmt.Errorf("usage: createcode sandbox list [--json] [--config FILE]")
		}
	}
	cfg, err := loadSandboxConfig(configPath)
	if err != nil {
		return err
	}
	profiles := cfg.SortedProfiles()
	if jsonOut {
		type profileInfo struct {
			sandbox.Profile
			DenyReadEnforced bool `json:"deny_read_enforced"`
		}
		infos := make([]profileInfo, 0, len(profiles))
		for _, p := range profiles {
			infos = append(infos, profileInfo{Profile: p, DenyReadEnforced: false})
		}
		out := struct {
			Default  string        `json:"default"`
			Profiles []profileInfo `json:"profiles"`
		}{Default: cfg.Default, Profiles: infos}
		return json.NewEncoder(os.Stdout).Encode(out)
	}
	fmt.Fprintln(os.Stdout, "PROFILE\tDEFAULT\tMEMORY_MB\tCPU_PERCENT\tTIMEOUT_SEC\tKILL_ON_CLOSE\tALLOW_WRITE\tINSPECT_DIRS\tDENY_READ_UNENFORCED\tENV_ALLOWLIST")
	for _, p := range profiles {
		def := ""
		if p.Name == cfg.Default {
			def = "yes"
		}
		fmt.Fprintf(os.Stdout, "%s\t%s\t%s\t%s\t%s\t%t\t%s\t%s\t%s\t%s\n",
			p.Name, def, sandboxInt(p.MaxMemoryMB), sandboxInt(p.MaxCPUPercent), sandboxInt(p.TimeoutSec),
			p.KillOnClose, sandboxList(p.AllowWriteDirs), sandboxList(p.InspectDirs), sandboxList(p.DenyReadDirs), sandboxList(p.EnvAllowlist))
	}
	return nil
}

func sandboxRunCmd(args []string) error {
	profileName := ""
	configPath := ""
	jsonOut := false
	var command []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		if a == "--" {
			command = args[i+1:]
			break
		}
		switch {
		case a == "--json":
			jsonOut = true
		case a == "--profile":
			if i+1 >= len(args) {
				return fmt.Errorf("--profile requires a value")
			}
			i++
			profileName = args[i]
		case strings.HasPrefix(a, "--profile="):
			profileName = strings.TrimPrefix(a, "--profile=")
		case a == "--config":
			if i+1 >= len(args) {
				return fmt.Errorf("--config requires a value")
			}
			i++
			configPath = args[i]
		case strings.HasPrefix(a, "--config="):
			configPath = strings.TrimPrefix(a, "--config=")
		default:
			return fmt.Errorf("usage: createcode sandbox run [--profile NAME] [--config FILE] [--json] -- <command>")
		}
	}
	if len(command) == 0 {
		return fmt.Errorf("usage: createcode sandbox run [--profile NAME] [--config FILE] [--json] -- <command>")
	}
	cfg, err := loadSandboxConfig(configPath)
	if err != nil {
		return err
	}
	name := profileName
	if name == "" {
		name = cfg.Default
	}
	profile, ok := cfg.Profiles[name]
	if !ok {
		return fmt.Errorf("sandbox: profile %q not found (available: %s)", name, strings.Join(cfg.Names(), ", "))
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	res, runErr := sandbox.Run(ctx, profile, command)
	if jsonOut {
		if encErr := json.NewEncoder(os.Stdout).Encode(res); encErr != nil {
			return encErr
		}
	} else {
		if res.Stdout != "" {
			fmt.Fprint(os.Stdout, res.Stdout)
		}
		if res.Stderr != "" {
			fmt.Fprint(os.Stderr, res.Stderr)
		}
		for _, warning := range res.Warnings {
			fmt.Fprintf(os.Stderr, "sandbox: warning: %s\n", warning)
		}
		if res.StdoutTruncated {
			fmt.Fprintln(os.Stderr, "sandbox: warning: stdout was truncated")
		}
		if res.StderrTruncated {
			fmt.Fprintln(os.Stderr, "sandbox: warning: stderr was truncated")
		}
		if res.CaptureIncomplete {
			fmt.Fprintln(os.Stderr, "sandbox: warning: output capture did not finish")
		}
		for _, v := range res.WriteViolations {
			fmt.Fprintf(os.Stderr, "sandbox: write outside allowlist (%s): %s\n", v.Change, v.Path)
		}
		if res.InspectionIncomplete {
			fmt.Fprintln(os.Stderr, "sandbox: warning: write inspection was incomplete")
		}
	}
	if errors.Is(runErr, sandbox.ErrTimeout) {
		return fmt.Errorf("sandbox: profile %q timed out after %ds", profile.Name, profile.TimeoutSec)
	}
	if runErr != nil {
		return runErr
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("sandbox: command exited with code %d", res.ExitCode)
	}
	return nil
}

func loadSandboxConfig(path string) (sandbox.Config, error) {
	if path == "" {
		return sandbox.Load()
	}
	return sandbox.LoadFile(path)
}

func sandboxInt(n int) string {
	if n <= 0 {
		return "-"
	}
	return strconv.Itoa(n)
}

func sandboxList(items []string) string {
	if len(items) == 0 {
		return "-"
	}
	return strings.Join(items, ",")
}

func devserverJSON(srv devserver.Server, ok bool) error {
	report := struct {
		Detected bool              `json:"detected"`
		Server   *devserver.Server `json:"server,omitempty"`
	}{Detected: ok}
	if ok {
		report.Server = &srv
	}
	enc := json.NewEncoder(os.Stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(report)
}

// envCmd prints the project-configured environment variables (env.* config keys).
func envCmd(args []string) error {
	cwd, _ := os.Getwd()
	profile := ""
	showSecrets := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--profile":
			if i+1 >= len(args) {
				return fmt.Errorf("--profile requires a value")
			}
			i++
			profile = args[i]
		case strings.HasPrefix(args[i], "--profile="):
			profile = strings.TrimPrefix(args[i], "--profile=")
		case args[i] == "--show-secrets":
			showSecrets = true
		default:
			return fmt.Errorf("usage: createcode env [--cwd DIR] [--profile NAME] [--show-secrets]")
		}
	}
	env := config.ResolveEnvFor(cwd, profile)
	keys := make([]string, 0, len(env))
	for k := range env {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		value := env[k]
		if !showSecrets && isSecretKey(k) {
			value = "(set)"
		}
		fmt.Printf("%s=%s\n", k, value)
	}
	return nil
}

// truncateRunes truncates on a rune boundary so multibyte text is not split.
func truncateRunes(s string, n int) string {
	return core.TruncateRunes(s, n)
}

func mask(s string) string {
	if s == "" {
		return "(none)"
	}
	if len(s) <= 4 {
		return "****"
	}
	return s[:2] + "****" + s[len(s)-2:]
}

func chatCmd(args []string) error {
	auto := false
	yolo := false
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	model, system, sessionID, mode := "", "", "", "build"
	goal := ""
	var images []string
	agentName := ""
	profile := ""
	serverURL := ""
	forceLocal := false
	brief := false
	noStream := false
	modelSet, cwdSet, modeSet, systemSet := false, false, false, false
	for i := 0; i < len(args); i++ {
		a := args[i]
		value := func(name string) (string, error) {
			if i+1 >= len(args) {
				return "", errors.New(i18n.T(uiLang, "cli.flag_requires_value", "flag", name))
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "--lang":
			if v, verr := value("--lang"); verr != nil {
				return verr
			} else {
				uiLang = i18n.Resolve(v)
			}
		case strings.HasPrefix(a, "--lang="):
			uiLang = i18n.Resolve(strings.TrimPrefix(a, "--lang="))
		case a == "--yes" || a == "-y":
			auto = true
		case a == "--yolo":
			yolo = true
		case a == "--cwd":
			if cwd, err = value("--cwd"); err != nil {
				return err
			}
			cwdSet = true
		case strings.HasPrefix(a, "--cwd="):
			cwd = strings.TrimPrefix(a, "--cwd=")
			cwdSet = true
		case a == "--model":
			if model, err = value("--model"); err != nil {
				return err
			}
			modelSet = true
		case strings.HasPrefix(a, "--model="):
			model = strings.TrimPrefix(a, "--model=")
			modelSet = true
		case a == "--system":
			if system, err = value("--system"); err != nil {
				return err
			}
			systemSet = true
		case strings.HasPrefix(a, "--system="):
			system = strings.TrimPrefix(a, "--system=")
			systemSet = true
		case a == "--session":
			if sessionID, err = value("--session"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--session="):
			sessionID = strings.TrimPrefix(a, "--session=")
		case a == "--mode":
			if mode, err = value("--mode"); err != nil {
				return err
			}
			modeSet = true
		case strings.HasPrefix(a, "--mode="):
			mode = strings.TrimPrefix(a, "--mode=")
			modeSet = true
		case a == "--agent":
			if agentName, err = value("--agent"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--agent="):
			agentName = strings.TrimPrefix(a, "--agent=")
		case a == "--profile":
			if profile, err = value("--profile"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--profile="):
			profile = strings.TrimPrefix(a, "--profile=")
		case a == "--goal":
			if goal, err = value("--goal"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--goal="):
			goal = strings.TrimPrefix(a, "--goal=")
		case a == "--server":
			if serverURL, err = value("--server"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--server="):
			serverURL = strings.TrimPrefix(a, "--server=")
		case a == "--local":
			forceLocal = true
		case a == "--brief":
			brief = true
		case a == "--no-stream":
			noStream = true
		case a == "--image":
			v, verr := value("--image")
			if verr != nil {
				return verr
			}
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--image requires a value")
			}
			images = append(images, v)
		case strings.HasPrefix(a, "--image="):
			v := strings.TrimPrefix(a, "--image=")
			if strings.TrimSpace(v) == "" {
				return fmt.Errorf("--image requires a value")
			}
			images = append(images, v)
		}
	}
	modeFromAgent := false
	if agentName != "" {
		def, err := loadAgent(cwd, agentName)
		if err != nil {
			return err
		}
		modeFromAgent = !modeSet && strings.TrimSpace(def.Mode) != ""
		model, cwd, mode, system = applyAgent(def, model, cwd, mode, system, modelSet, cwdSet, modeSet, systemSet)
	}
	modeProvided := modeSet || modeFromAgent
	if mode, err = agent.NormalizeMode(mode); err != nil {
		return err
	}
	agentModel := ""
	if !modelSet && agentName != "" {
		agentModel = model
	}
	flagModel := ""
	if modelSet {
		flagModel = model
	}
	var imageParts []provider.ContentPart
	if len(images) > 0 {
		loaded, ierr := attach.LoadImages(cwd, images)
		if ierr != nil {
			return ierr
		}
		for _, img := range loaded {
			imageParts = append(imageParts, img.ContentPart())
		}
	}
	systemProvided := systemSet || strings.TrimSpace(system) != ""
	// Stage B: an address means the server runs the turns; this process only
	// reads lines and prints replies. `--local` keeps the in-process agent.
	if !forceLocal && (strings.TrimSpace(serverURL) != "" || strings.TrimSpace(os.Getenv("CREATECODE_SERVER_URL")) != "") {
		var unsupported []string
		if systemProvided {
			unsupported = append(unsupported, "--system")
		}
		if profile != "" {
			unsupported = append(unsupported, "--profile")
		}
		if auto {
			unsupported = append(unsupported, "--yes")
		}
		if len(unsupported) > 0 {
			return fmt.Errorf("--server does not support %s yet; run without --server (or with --local) to use the in-process agent", strings.Join(unsupported, ", "))
		}
		return chatOverServer(serverChatOptions{
			serverURL: serverURL,
			cwd:       cwd,
			sessionID: sessionID,
			model:     model,
			mode:      mode,
			goal:      goal,
		})
	}
	cfg, err := config.LoadProfileFor(cwd, profile)
	if err != nil && strings.HasPrefix(err.Error(), "no API key:") && providerSetupCanPrompt() {
		fmt.Fprintln(os.Stderr, "No AI provider is configured yet. Set one up now; the key will be hidden while you type.")
		if setupErr := providerCmd(nil); setupErr != nil {
			return setupErr
		}
		cfg, err = config.LoadProfileFor(cwd, profile)
		if err != nil && strings.HasPrefix(err.Error(), "no API key:") {
			return fmt.Errorf("provider was saved, but project/profile settings still resolve without a key; review the active provider settings: %w", err)
		}
	}
	if err != nil {
		return err
	}
	baseModel := cfg.Model
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return err
	}
	ws.Profile = cfg.Profile
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	base, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	ctx, cancel := context.WithCancel(base)
	defer cancel()
	ctx = tool.WithAsk(ctx, tool.AskOptions{Asker: terminalAsker(chatPromptWriter())})
	sessionModel := ""
	if sessionID != "" {
		sess, gerr := st.GetSession(ctx, sessionID)
		if gerr != nil {
			return gerr
		}
		sessionModel = sess.Model
		if !modeProvided && strings.TrimSpace(sess.Mode) != "" {
			if m, nerr := agent.NormalizeMode(sess.Mode); nerr == nil {
				mode = m
			}
		}
	}
	envModel := os.Getenv("CREATECODE_MODEL")
	cfg.Model = resolveModelChoice(baseModel, agentModel, sessionModel, flagModel, envModel).Model
	persistModel := resolveModelChoice(baseModel, agentModel, sessionModel, "", envModel).Model
	taskRuntime := newSubAgentRuntime(cfg, ws)
	ctx = taskRuntime.Context(ctx)
	if sessionID == "" {
		sessionID, err = st.CreateProjectSession(ctx, "(chat)", ws.Root, persistModel)
		if err != nil {
			return err
		}
		_ = st.SetSessionMode(ctx, sessionID, mode)
	}
	history, err := st.History(ctx, sessionID)
	if err != nil {
		return err
	}
	cp, err := checkpoint.New(st.DB())
	if err != nil {
		return err
	}
	ws.SetBeforeWriteOp(func(rel string, existed bool, old []byte, operation string) {
		_ = cp.SaveOpAtRoot(ctx, sessionID, ws.Root, rel, existed, old, "", operation)
	})
	client := provider.NewWithKeys(cfg.BaseURL, configKeyPool(cfg))
	var parentAgent *agent.Agent
	var ledger *run.Store
	if l, lerr := run.New(st.DB()); lerr == nil {
		ledger = l
	}
	taskRuntime.ledger = ledger
	build := func(modelID, modeID, sessionID string, history []provider.Message) (*agent.Agent, error) {
		var baseApprover approval.Approver = &approval.PromptApprover{
			In:  os.Stdin,
			Out: chatPromptWriter(),
			OnAlways: func(toolName string) error {
				if !workspacetrust.IsTrusted(ws.Root) {
					return fmt.Errorf("Restricted Mode: %s is not trusted, so an always-allow rule would be ignored; run `createcode trust grant` first", ws.Root)
				}
				return approval.AppendPermission(ws.Root, "allow", toolName)
			},
		}
		if auto {
			baseApprover = approval.Auto{}
		} else {
			baseApprover = indicatorPausingApprover{next: baseApprover}
		}
		approvalMode := approval.ModeFromEnv(yolo)
		riskCtx, _ := sandboxmode.Setup(ws, approvalMode, nil)
		approver := approval.WithMode(approval.LoadPolicy(baseApprover, ws.Root), approvalMode, approval.DefaultAuditLog()).WithRisk(riskCtx)
		systemForMode := system
		if !systemProvided {
			systemForMode = agent.ModePrompt(modeID)
		}
		systemForMode = strings.TrimSpace(systemForMode + "\n\n" + projectRulesForSession(ws, sessionID))
		registry := core.BuildRegistry(core.RegistryOptions{
			WS:         ws,
			Mode:       modeID,
			Ctx:        ctx,
			MCP:        true,
			TaskRunner: taskRuntime.Run,
			ParentHistory: func() []provider.Message {
				if parentAgent != nil {
					return parentAgent.History()
				}
				return history
			},
		})
		ag := core.NewAgent(core.AgentOptions{
			Client:       client,
			Model:        modelID,
			System:       systemForMode,
			Registry:     registry,
			Approver:     approver,
			History:      history,
			SessionID:    sessionID,
			Ledger:       ledger,
			Live:         run.Live(),
			Cancel:       cancel,
			Hooks:        hooks.Load(ws.Root),
			BudgetTokens: cfg.BudgetTokens,
			BudgetSteps:  cfg.BudgetSteps,
			Fallback:     os.Getenv("CREATECODE_FALLBACK_MODEL"),
			Retries:      retriesFromEnv(),
			Compact:      compactFromEnv(),
		})
		parentAgent = ag
		return ag, nil
	}
	ag, err := build(cfg.Model, mode, sessionID, history)
	if err != nil {
		return err
	}
	return runChatUI(chatUI{
		ctx:        ctx,
		st:         st,
		ws:         ws,
		cfg:        cfg,
		term:       newChatTerminal(),
		out:        os.Stdout,
		sessionID:  sessionID,
		mode:       mode,
		model:      cfg.Model,
		goal:       goal,
		imageParts: imageParts,
		firstTurn:  true,
		brief:      brief,
		noStream:   noStream,
		timeout:    chatTimeoutFromEnv(),
		build:      build,
		ag:         ag,
		history:    history,
	})
}

// nonInteractiveApprover builds the approver for paths with no human at the
// terminal: deny-unless-allowed by policy, plus async approval when a store is
// available to record and resolve requests.
func nonInteractiveApprover(root string, backend approval.ApprovalBackend) approval.Approver {
	return agentrun.NonInteractiveApprover(root, backend)
}

func subAgentRunner(cfg config.Config, ws *tool.Workspace) func(context.Context, string) (string, error) {
	return agentrun.SubAgentRunner(cfg, ws)
}

// subAgentRuntime owns the child registry shared with the parent agent. The
// task tool starts and finishes one child per delegated prompt so wait_children
// can observe them.
type subAgentRuntime struct {
	cfg      config.Config
	ws       *tool.Workspace
	ledger   *run.Store
	children *parallel.Children
	next     atomic.Int64
}

func newSubAgentRuntime(cfg config.Config, ws *tool.Workspace) *subAgentRuntime {
	return &subAgentRuntime{cfg: cfg, ws: ws, children: parallel.NewChildren()}
}

// Context injects the registry wait_children reads for this parent run.
func (r *subAgentRuntime) Context(ctx context.Context) context.Context {
	if r == nil || r.children == nil {
		return ctx
	}
	return tool.WithChildren(ctx, r.children)
}

// Run delegates one prompt, recording the child as running for the duration and
// finishing it with the status the parent can observe through wait_children.
func (r *subAgentRuntime) Run(ctx context.Context, req tool.TaskRequest) (string, error) {
	if r == nil {
		return "", fmt.Errorf("sub-agent runner is not configured")
	}
	id := fmt.Sprintf("task-%d", r.next.Add(1))
	r.children.Start(id)
	out, err := r.run(ctx, req)
	status := parallel.StatusDone
	summary := out
	if err != nil {
		status = parallel.StatusFailed
		summary = err.Error()
		if ctx.Err() != nil {
			status = parallel.StatusCancelled
		}
	}
	r.children.Finish(id, status, parallel.NoExitCode, truncateRunes(summary, 200))
	return out, err
}

func (r *subAgentRuntime) run(ctx context.Context, req tool.TaskRequest) (string, error) {
	opts, prompt := subAgentSetup(r.cfg, r.ws, req)
	if r.ledger != nil && req.SessionID != "" && req.ParentRunID != "" {
		opts.Ledger = r.ledger
		opts.SessionID = req.SessionID
		opts.ParentRunID = req.ParentRunID
	}
	ag := core.NewAgent(opts)
	applyPromptStrategy(ag, req.Prompt, r.cfg.BudgetSteps)
	// The sub-agent has no task tool; hide the parent registry so it cannot wait
	// on itself through wait_children.
	return ag.Run(tool.WithChildren(ctx, nil), prompt)
}

// readOnlyRegistryForMode keeps non-build modes read-only while giving plan
// mode the Markdown-only plan_write tool.
func readOnlyRegistryForMode(ws *tool.Workspace, mode string) *tool.Registry {
	if canonical, err := agent.NormalizeMode(mode); err == nil && canonical == agent.ModePlan {
		return tool.PlanRegistry(ws)
	}
	return tool.ReadOnlyRegistry(ws)
}

// subAgentSetup applies the persona and context mode to the child agent
// configuration and prompt.
func subAgentSetup(cfg config.Config, ws *tool.Workspace, req tool.TaskRequest) (core.AgentOptions, string) {
	model := cfg.Model
	system := "You are a focused sub-agent. Use only the tools available to you, do not claim actions you could not perform, and reply concisely."
	registry := tool.ReadOnlyRegistry(ws)
	if def := req.Persona; def != nil {
		// Persona modes are honored within the delegated-agent safety boundary:
		// plan gets the Markdown-only plan registry, while build remains read-only
		// until delegated writes have an explicit approval path.
		registry = readOnlyRegistryForMode(ws, def.Mode)
		if def.Model != "" {
			model = def.Model
		}
		if def.System != "" {
			system = def.System
		}
		if canonical, err := agent.NormalizeMode(def.Mode); err == nil {
			switch canonical {
			case agent.ModeAsk:
				system += "\n\nThis delegated ask profile is read-only. Answer from available evidence and report uncertainty."
			case agent.ModePlan:
				registry = withoutTool(registry, "submit_plan")
				system += "\n\nThis delegated plan profile can write bounded Markdown plans with plan_write. Return the plan directly to the parent; submit_plan is unavailable in a child run."
			case agent.ModeArchitect:
				system += "\n\nThis delegated architect profile is read-only. Return a design and its trade-offs to the parent."
			case agent.ModeBuild:
				system += "\n\nThis delegated build profile is currently restricted to read-only tools. Do not claim that files were changed; report findings or a proposed patch instead."
			}
		}
		if len(def.Tools) > 0 {
			registry = registry.Only(def.Tools)
		}
	}
	prompt := req.Prompt
	if req.Context == tool.ContextReference {
		prompt = referencePrompt(req.History, prompt)
	}
	opts := core.AgentOptions{
		Client:       provider.NewWithKeys(cfg.BaseURL, configKeyPool(cfg)),
		Model:        model,
		System:       system,
		Registry:     registry,
		Approver:     nonInteractiveApprover(ws.Root, nil),
		BudgetTokens: cfg.BudgetTokens,
		BudgetSteps:  cfg.BudgetSteps,
		Retries:      retriesFromEnv(),
	}
	if req.Context == tool.ContextFork {
		opts.History = req.History
	}
	return opts, prompt
}

// referencePrompt prepends a read-only transcript to the delegated task.
func referencePrompt(history []provider.Message, prompt string) string {
	if len(history) == 0 {
		return prompt
	}
	var b strings.Builder
	b.WriteString("The parent conversation below is read-only reference. Do not modify it; complete the delegated task.\n\n")
	for i, m := range history {
		content := strings.TrimSpace(m.Content)
		if content == "" && len(m.ToolCalls) == 0 {
			continue
		}
		fmt.Fprintf(&b, "%d. %s:", i+1, m.Role)
		if content != "" {
			b.WriteString(" " + content)
		}
		if len(m.ToolCalls) > 0 {
			names := make([]string, 0, len(m.ToolCalls))
			for _, tc := range m.ToolCalls {
				names = append(names, tc.Function.Name)
			}
			b.WriteString(" [tool calls: " + strings.Join(names, ", ") + "]")
		}
		b.WriteString("\n")
	}
	b.WriteString("\nDelegated task:\n")
	b.WriteString(prompt)
	return b.String()
}

func diffCmd(args []string) error {
	cwd, _ := os.Getwd()
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 < len(args) {
				i++
				cwd = args[i]
			}
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		}
	}
	res, err := tool.RunShell(context.Background(), cwd, "git --no-pager diff")
	if err != nil {
		return err
	}
	fmt.Print(res.Output)
	if res.IsError {
		return fmt.Errorf("git diff failed (is this a git repository?)")
	}
	return nil
}

func scheduleCmd(args []string) error {
	sessionID, cwd, mode, at, prompt := "", "", "plan", "", ""
	cwd, _ = os.Getwd()
	var promptParts []string
	var err error
	take := func(args []string, i *int, name string) (string, error) {
		if *i+1 >= len(args) {
			return "", fmt.Errorf("%s requires a value", name)
		}
		*i++
		return args[*i], nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--session":
			if sessionID, err = take(args, &i, a); err != nil {
				return err
			}
		case a == "--cwd":
			if cwd, err = take(args, &i, a); err != nil {
				return err
			}
		case a == "--mode":
			if mode, err = take(args, &i, a); err != nil {
				return err
			}
		case a == "--at":
			if at, err = take(args, &i, a); err != nil {
				return err
			}
		case a == "--prompt":
			if prompt, err = take(args, &i, a); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--session="):
			sessionID = strings.TrimPrefix(a, "--session=")
		case strings.HasPrefix(a, "--cwd="):
			cwd = strings.TrimPrefix(a, "--cwd=")
		case strings.HasPrefix(a, "--mode="):
			mode = strings.TrimPrefix(a, "--mode=")
		case strings.HasPrefix(a, "--at="):
			at = strings.TrimPrefix(a, "--at=")
		case strings.HasPrefix(a, "--prompt="):
			prompt = strings.TrimPrefix(a, "--prompt=")
		default:
			promptParts = append(promptParts, a)
		}
	}
	if prompt == "" {
		prompt = strings.Join(promptParts, " ")
	}
	if at == "" || strings.TrimSpace(prompt) == "" {
		return fmt.Errorf(`usage: createcode schedule --at <time> [--session ID] [--cwd DIR] [--mode plan] --prompt "..."`)
	}
	runAt, err := schedule.ParseAt(at, time.Now())
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	sch, err := schedule.New(st.DB())
	if err != nil {
		return err
	}
	id, err := sch.Add(context.Background(), schedule.Item{SessionID: sessionID, Cwd: cwd, Prompt: prompt, Mode: mode, RunAt: runAt.UnixMilli()})
	if err != nil {
		return err
	}
	fmt.Printf("scheduled %s at %s\n", id, runAt.Format(time.RFC3339))
	return nil
}

func scheduledCmd() error {
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	sch, err := schedule.New(st.DB())
	if err != nil {
		return err
	}
	list, err := sch.List(context.Background(), "pending")
	if err != nil {
		return err
	}
	if len(list) == 0 {
		fmt.Fprintln(os.Stderr, "no scheduled prompts")
		return nil
	}
	for _, it := range list {
		fmt.Printf("%s  %s  mode=%s  %s\n", it.ID, time.UnixMilli(it.RunAt).Format("2006-01-02 15:04"), it.Mode, it.Prompt)
	}
	return nil
}

func unscheduleCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode unschedule <id>")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	sch, err := schedule.New(st.DB())
	if err != nil {
		return err
	}
	if err := sch.Cancel(context.Background(), args[0]); err != nil {
		return err
	}
	fmt.Println("canceled", args[0])
	return nil
}

func runDueCmd() error {
	n, err := runDueSchedules(context.Background())
	if err != nil {
		return err
	}
	fmt.Printf("ran %d due schedule(s)\n", n)
	return nil
}

// runDueSchedulesWithCapacity skips this tick while all server execution slots
// are occupied. It reserves one slot before Claim so a schedule is never marked
// running while it is only waiting for capacity.
func runDueSchedulesWithCapacity(ctx context.Context, sem chan struct{}) (int, error) {
	release, ok := tryAcquireExecutionSlot(sem)
	if !ok {
		return 0, nil
	}
	defer release()
	return runDueSchedules(ctx)
}

const scheduledPromptClaimLease = schedule.ClaimLease

// runDueSchedules executes pending schedules whose time has arrived.
func runDueSchedules(ctx context.Context) (int, error) {
	return server.RunDueSchedules(ctx)
}

func doctorCmd(args []string) error {
	jsonOut := false
	cwd := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		case args[i] == "--lang":
			if i+1 >= len(args) {
				return fmt.Errorf("--lang requires a value")
			}
			i++
		case strings.HasPrefix(args[i], "--lang="):
		default:
			return fmt.Errorf("usage: createcode doctor [--json] [--cwd DIR] [--lang CODE]")
		}
	}
	if jsonOut {
		if strings.TrimSpace(cwd) == "" {
			cwd, _ = os.Getwd()
		}
		report := diagnostics.Collect(context.Background(), currentDiagnosticsOptions(cwd))
		out, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}
	cfg, err := config.LoadFor(cwd)
	if err != nil {
		fmt.Println(i18n.T(uiLang, "doctor.config.fail", "error", err))
	} else {
		fmt.Println(i18n.T(uiLang, "doctor.config.ok", "model", cfg.Model))
	}
	if path, perr := session.DefaultPath(); perr == nil {
		if st, oerr := session.Open(path); oerr == nil {
			s, m, _ := st.Counts(context.Background())
			st.Close()
			fmt.Println(i18n.T(uiLang, "doctor.database.ok",
				"path", path, "sessions", s, "messages", m))
		} else {
			fmt.Println(i18n.T(uiLang, "doctor.database.fail", "error", oerr))
		}
	}
	if cfg.APIKey != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		if err := provider.NewWithKeys(cfg.BaseURL, configKeyPool(cfg)).Ping(ctx); err != nil {
			fmt.Println("provider: FAIL -", err)
		} else {
			fmt.Println("provider: ok")
		}
	} else {
		fmt.Println("provider: skipped (no API key)")
	}
	if strings.TrimSpace(cwd) == "" {
		cwd, _ = os.Getwd()
	}
	if ws, err := tool.NewWorkspaceFor(cwd, cfg.Profile); err == nil {
		if c := tool.VerifyCommand(ws); c != "" {
			fmt.Println("verify:  ", c)
		} else {
			fmt.Println("verify:   (not configured)")
		}
		if dirs := ws.ExternalDirectories(); len(dirs) > 0 {
			fmt.Println("external:", strings.Join(dirs, ", "))
		} else {
			fmt.Println("external: (none)")
		}
	}
	return nil
}

// ghCmd runs the GitHub CLI in the workspace (thin convenience wrapper).
func ghCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode gh <gh args...>")
	}
	cwd, _ := os.Getwd()
	cmd := exec.Command("gh", args...)
	cmd.Dir = cwd
	out, err := cmd.CombinedOutput()
	_, _ = os.Stdout.Write(out)
	if err != nil {
		return fmt.Errorf("gh failed: %v", err)
	}
	return nil
}

// ciCmd shows recent GitHub Actions runs for the current (or given) branch.
func ciCmd(args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	branch, repo, limit := "", "", 5
	jsonOut, watch := false, false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--branch":
			if i+1 >= len(args) {
				return fmt.Errorf("--branch requires a value")
			}
			i++
			branch = args[i]
		case strings.HasPrefix(args[i], "--branch="):
			branch = strings.TrimPrefix(args[i], "--branch=")
		case args[i] == "--repo":
			if i+1 >= len(args) {
				return fmt.Errorf("--repo requires a value")
			}
			i++
			repo = args[i]
		case strings.HasPrefix(args[i], "--repo="):
			repo = strings.TrimPrefix(args[i], "--repo=")
		case args[i] == "--limit":
			if i+1 >= len(args) {
				return fmt.Errorf("--limit requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 {
				return fmt.Errorf("invalid --limit %q", args[i])
			}
			limit = n
		case strings.HasPrefix(args[i], "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--limit="))
			if err != nil || n < 1 {
				return fmt.Errorf("invalid --limit %q", args[i])
			}
			limit = n
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--watch":
			watch = true
		default:
			return fmt.Errorf("unknown ci flag %q (usage: ci [--branch B] [--repo O/R] [--limit N] [--json] [--watch])", args[i])
		}
	}
	run := github.Exec
	ctx := context.Background()
	if branch == "" {
		if b, err := github.CurrentBranch(ctx, run, cwd); err == nil {
			branch = b
		}
	}
	fetchCtx, cancelFetch := context.WithTimeout(ctx, 60*time.Second)
	runs, err := github.Runs(fetchCtx, run, cwd, repo, branch, limit)
	cancelFetch()
	if err != nil {
		return err
	}
	if watch {
		ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
		defer cancel()
		runs, err = watchLatest(ctx, run, cwd, repo, branch, runs)
		if err != nil {
			return err
		}
	}
	if jsonOut {
		return printJSON(runs)
	}
	printRuns(runs)
	return nil
}

// watchLatest polls until the newest run reaches a terminal status.
func watchLatest(ctx context.Context, run github.Runner, dir, repo, branch string, runs []github.Run) ([]github.Run, error) {
	for {
		if len(runs) > 0 && runs[0].Status == "completed" {
			return runs, nil
		}
		select {
		case <-ctx.Done():
			return runs, fmt.Errorf("timed out waiting for CI to finish")
		case <-time.After(15 * time.Second):
		}
		next, err := github.Runs(ctx, run, dir, repo, branch, 1)
		if err != nil {
			return runs, err
		}
		runs = next
	}
}

func printRuns(runs []github.Run) {
	if len(runs) == 0 {
		fmt.Println("no CI runs found")
		return
	}
	for _, r := range runs {
		state := r.Conclusion
		if state == "" {
			state = r.Status
		}
		sha := r.HeadSha
		if len(sha) > 7 {
			sha = sha[:7]
		}
		fmt.Printf("[%s] %s  %s  %s  %s\n", state, r.WorkflowName, r.DisplayTitle, sha, r.URL)
	}
}

func printJSON(v any) error {
	b, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	fmt.Println(string(b))
	return nil
}

// issueCmd fetches GitHub issues and renders them as agent-ready tasks.
func issueCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode issue list|view <number> [--repo O/R] [--state S] [--limit N] [--json] [--prompt]")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	repo, state := "", ""
	limit := 20
	jsonOut, prompt := false, false
	sub := args[0]
	rest := args[1:]
	number := 0
	switch sub {
	case "view":
		if len(rest) == 0 {
			return fmt.Errorf("usage: createcode issue view <number> [--repo O/R] [--json] [--prompt]")
		}
		n, err := strconv.Atoi(rest[0])
		if err != nil || n < 1 {
			return fmt.Errorf("invalid issue number %q", rest[0])
		}
		number = n
		rest = rest[1:]
	case "list":
	default:
		if n, err := strconv.Atoi(sub); err == nil && n >= 1 {
			sub = "view"
			number = n
		} else {
			return fmt.Errorf("unknown issue subcommand %q (usage: issue list|view <number>)", sub)
		}
	}
	for i := 0; i < len(rest); i++ {
		switch {
		case rest[i] == "--repo":
			if i+1 >= len(rest) {
				return fmt.Errorf("--repo requires a value")
			}
			i++
			repo = rest[i]
		case strings.HasPrefix(rest[i], "--repo="):
			repo = strings.TrimPrefix(rest[i], "--repo=")
		case rest[i] == "--state":
			if i+1 >= len(rest) {
				return fmt.Errorf("--state requires a value")
			}
			i++
			state = rest[i]
		case strings.HasPrefix(rest[i], "--state="):
			state = strings.TrimPrefix(rest[i], "--state=")
		case rest[i] == "--limit":
			if i+1 >= len(rest) {
				return fmt.Errorf("--limit requires a value")
			}
			i++
			n, err := strconv.Atoi(rest[i])
			if err != nil || n < 1 {
				return fmt.Errorf("invalid --limit %q", rest[i])
			}
			limit = n
		case strings.HasPrefix(rest[i], "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(rest[i], "--limit="))
			if err != nil || n < 1 {
				return fmt.Errorf("invalid --limit %q", rest[i])
			}
			limit = n
		case rest[i] == "--json":
			jsonOut = true
		case rest[i] == "--prompt":
			prompt = true
		default:
			return fmt.Errorf("unknown issue flag %q", rest[i])
		}
	}
	if sub == "list" && prompt {
		return fmt.Errorf("--prompt is only valid with 'issue view <number>'")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	if sub == "view" {
		iss, err := github.IssueView(ctx, github.Exec, cwd, repo, number)
		if err != nil {
			return err
		}
		switch {
		case jsonOut:
			return printJSON(iss)
		case prompt:
			fmt.Println(iss.Prompt())
		default:
			printIssue(iss)
		}
		return nil
	}
	issues, err := github.Issues(ctx, github.Exec, cwd, repo, state, limit)
	if err != nil {
		return err
	}
	if jsonOut {
		return printJSON(issues)
	}
	printIssues(issues)
	return nil
}

func issueLabelNames(i github.Issue) string {
	names := make([]string, 0, len(i.Labels))
	for _, l := range i.Labels {
		if l.Name != "" {
			names = append(names, l.Name)
		}
	}
	return strings.Join(names, ",")
}

func printIssue(i github.Issue) {
	fmt.Printf("#%d [%s] %s\n", i.Number, strings.ToLower(i.State), i.Title)
	if lbl := issueLabelNames(i); lbl != "" {
		fmt.Printf("labels: %s\n", lbl)
	}
	if i.URL != "" {
		fmt.Println(i.URL)
	}
	if b := strings.TrimSpace(i.Body); b != "" {
		fmt.Println()
		fmt.Println(b)
	}
}

func printIssues(issues []github.Issue) {
	if len(issues) == 0 {
		fmt.Println("no issues found")
		return
	}
	for _, i := range issues {
		fmt.Printf("#%d [%s] %s  %s  %s\n", i.Number, strings.ToLower(i.State), i.Title, issueLabelNames(i), i.URL)
	}
}

// prCmd lists, views, and creates GitHub pull requests via gh.
func prCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode pr list|view <number>|review <number>|fix <number>|create [flags]")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	sub := args[0]
	rest := args[1:]
	repo, state := "", ""
	limit := 20
	number := 0
	jsonOut := false
	title, body, base, head := "", "", "", ""
	draft, fill := false, false
	yes := false
	prompt := false
	switch sub {
	case "view", "review", "fix":
		if len(rest) == 0 {
			return fmt.Errorf("usage: createcode pr %s <number> [--repo O/R] [--json] [--prompt]", sub)
		}
		n, err := strconv.Atoi(rest[0])
		if err != nil || n < 1 {
			return fmt.Errorf("invalid pr number %q", rest[0])
		}
		number = n
		rest = rest[1:]
	case "list", "create":
	default:
		return fmt.Errorf("unknown pr subcommand %q (usage: pr list|view <number>|review <number>|fix <number>|create)", sub)
	}
	need := func(i int, flag string) (string, error) {
		if i+1 >= len(rest) {
			return "", fmt.Errorf("%s requires a value", flag)
		}
		return rest[i+1], nil
	}
	for i := 0; i < len(rest); i++ {
		switch {
		case rest[i] == "--repo":
			v, err := need(i, "--repo")
			if err != nil {
				return err
			}
			i++
			repo = v
		case strings.HasPrefix(rest[i], "--repo="):
			repo = strings.TrimPrefix(rest[i], "--repo=")
		case rest[i] == "--state":
			v, err := need(i, "--state")
			if err != nil {
				return err
			}
			i++
			state = v
		case strings.HasPrefix(rest[i], "--state="):
			state = strings.TrimPrefix(rest[i], "--state=")
		case rest[i] == "--limit":
			v, err := need(i, "--limit")
			if err != nil {
				return err
			}
			i++
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return fmt.Errorf("invalid --limit %q", v)
			}
			limit = n
		case strings.HasPrefix(rest[i], "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(rest[i], "--limit="))
			if err != nil || n < 1 {
				return fmt.Errorf("invalid --limit %q", rest[i])
			}
			limit = n
		case rest[i] == "--json":
			jsonOut = true
		case rest[i] == "--title":
			v, err := need(i, "--title")
			if err != nil {
				return err
			}
			i++
			title = v
		case strings.HasPrefix(rest[i], "--title="):
			title = strings.TrimPrefix(rest[i], "--title=")
		case rest[i] == "--body":
			v, err := need(i, "--body")
			if err != nil {
				return err
			}
			i++
			body = v
		case strings.HasPrefix(rest[i], "--body="):
			body = strings.TrimPrefix(rest[i], "--body=")
		case rest[i] == "--base":
			v, err := need(i, "--base")
			if err != nil {
				return err
			}
			i++
			base = v
		case strings.HasPrefix(rest[i], "--base="):
			base = strings.TrimPrefix(rest[i], "--base=")
		case rest[i] == "--head":
			v, err := need(i, "--head")
			if err != nil {
				return err
			}
			i++
			head = v
		case strings.HasPrefix(rest[i], "--head="):
			head = strings.TrimPrefix(rest[i], "--head=")
		case rest[i] == "--draft":
			draft = true
		case rest[i] == "--fill":
			fill = true
		case rest[i] == "--yes":
			yes = true
		case rest[i] == "--prompt":
			prompt = true
		default:
			return fmt.Errorf("unknown pr flag %q", rest[i])
		}
	}
	if sub != "create" && (title != "" || body != "" || base != "" || head != "" || draft || fill) {
		return fmt.Errorf("--title/--body/--base/--head/--draft/--fill are only valid with 'pr create'")
	}
	if sub != "list" && state != "" {
		return fmt.Errorf("--state is only valid with 'pr list'")
	}
	if sub != "review" && sub != "fix" && prompt {
		return fmt.Errorf("--prompt is only valid with 'pr review' or 'pr fix'")
	}
	if sub == "create" && !yes {
		return fmt.Errorf("pr create opens a pull request; pass --yes to confirm")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	switch sub {
	case "view":
		d, err := github.PRView(ctx, github.Exec, cwd, repo, number)
		if err != nil {
			return err
		}
		if jsonOut {
			return printJSON(d)
		}
		printPRDetail(d)
	case "list":
		prs, err := github.PRList(ctx, github.Exec, cwd, repo, state, limit)
		if err != nil {
			return err
		}
		if jsonOut {
			return printJSON(prs)
		}
		printPRs(prs)
	case "review":
		d, err := github.PRView(ctx, github.Exec, cwd, repo, number)
		if err != nil {
			return err
		}
		diff, err := github.PRDiff(ctx, github.Exec, cwd, repo, number)
		if err != nil {
			return err
		}
		switch {
		case jsonOut:
			return printJSON(struct {
				PR   github.PRDetail `json:"pr"`
				Diff string          `json:"diff"`
			}{d, diff})
		case prompt:
			fmt.Println(github.ReviewPrompt(d, diff))
		default:
			printPRDetail(d)
			if s := strings.TrimSpace(diff); s != "" {
				fmt.Println()
				fmt.Println(s)
			}
		}
	case "fix":
		d, err := github.PRView(ctx, github.Exec, cwd, repo, number)
		if err != nil {
			return err
		}
		comments, err := github.ReviewComments(ctx, github.Exec, cwd, repo, number)
		if err != nil {
			return err
		}
		switch {
		case jsonOut:
			return printJSON(struct {
				PR       github.PRDetail        `json:"pr"`
				Comments []github.ReviewComment `json:"comments"`
			}{d, comments})
		case prompt:
			fmt.Println(github.FixPrompt(d, comments))
		default:
			printPRDetail(d)
			printReviewComments(comments)
		}
	default:
		url, err := github.CreatePR(ctx, github.Exec, cwd, github.CreatePROptions{
			Title: title, Body: body, Base: base, Head: head, Repo: repo, Draft: draft, Fill: fill,
		})
		if err != nil {
			return err
		}
		if url != "" {
			fmt.Println(url)
		} else {
			fmt.Println("pull request created")
		}
	}
	return nil
}

func printPRs(prs []github.PR) {
	if len(prs) == 0 {
		fmt.Println("no pull requests found")
		return
	}
	for _, p := range prs {
		fmt.Printf("#%d [%s] %s  %s→%s  %s\n", p.Number, strings.ToLower(p.State), p.Title, p.HeadRefName, p.BaseRefName, p.URL)
	}
}

func printReviewComments(comments []github.ReviewComment) {
	if len(comments) == 0 {
		fmt.Println("no review comments")
		return
	}
	fmt.Printf("%d review comment(s):\n", len(comments))
	for _, c := range comments {
		loc := c.Path
		if c.Line > 0 {
			loc = fmt.Sprintf("%s:%d", c.Path, c.Line)
		}
		by := ""
		if c.User.Login != "" {
			by = " (by " + c.User.Login + ")"
		}
		fmt.Printf("- %s%s\n  %s\n", loc, by, strings.TrimSpace(c.Body))
	}
}

func printPRDetail(d github.PRDetail) {
	fmt.Printf("#%d [%s] %s\n", d.Number, strings.ToLower(d.State), d.Title)
	fmt.Printf("%s→%s  +%d -%d  %d files\n", d.HeadRefName, d.BaseRefName, d.Additions, d.Deletions, d.ChangedFiles)
	if d.Mergeable != "" || d.ReviewDecision != "" {
		fmt.Printf("mergeable: %s  review: %s\n", d.Mergeable, d.ReviewDecision)
	}
	if d.URL != "" {
		fmt.Println(d.URL)
	}
	if b := strings.TrimSpace(d.Body); b != "" {
		fmt.Println()
		fmt.Println(b)
	}
}

func forkCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode fork <sessionID> [--title T]")
	}
	id := args[0]
	title := ""
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--title":
			if i+1 < len(args) {
				i++
				title = args[i]
			}
		case strings.HasPrefix(args[i], "--title="):
			title = strings.TrimPrefix(args[i], "--title=")
		}
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	exp, err := st.Export(context.Background(), id)
	if err != nil {
		return err
	}
	if title != "" {
		exp.Session.Title = title
	}
	newID, err := st.Import(context.Background(), exp)
	if err != nil {
		return err
	}
	fmt.Println("forked", id, "->", newID)
	return nil
}

func renameCmd(args []string) error {
	if len(args) < 2 {
		return fmt.Errorf("usage: createcode rename <sessionID> <new title>")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.SetTitle(context.Background(), args[0], strings.Join(args[1:], " ")); err != nil {
		return err
	}
	fmt.Println("renamed", args[0])
	return nil
}

// loadAgent looks up an agent definition by name.
func loadAgent(root, name string) (*session.AgentDef, error) {
	if def, err := agentdef.LoadAgent(root, name); err == nil {
		return &session.AgentDef{Name: def.Name, Model: def.Model, CWD: def.CWD, Mode: def.Mode, System: def.System}, nil
	} else if !errors.Is(err, agentdef.ErrNotFound) {
		return nil, err
	}
	st, err := store()
	if err != nil {
		return nil, err
	}
	defer st.Close()
	a, err := st.GetAgent(context.Background(), name)
	if err == nil {
		return a, nil
	}
	if !errors.Is(err, session.ErrAgentNotFound) {
		return nil, err
	}
	if b, ok := agentdef.Builtin(name); ok {
		return &session.AgentDef{Name: b.Name, Model: b.Model, CWD: b.CWD, Mode: b.Mode, System: b.System}, nil
	}
	return nil, err
}

// applyAgent fills values left unset on the command line from the named agent.
func applyAgent(def *session.AgentDef, model, cwd, mode, system string, modelSet, cwdSet, modeSet, systemSet bool) (string, string, string, string) {
	if !modelSet && def.Model != "" {
		model = def.Model
	}
	if !cwdSet && def.CWD != "" {
		cwd = def.CWD
	}
	if !modeSet && def.Mode != "" {
		mode = def.Mode
	}
	if !systemSet && def.System != "" {
		system = def.System
	}
	return model, cwd, mode, system
}

func agentsCmd(args []string) error {
	if len(args) == 0 {
		return listAgentsCmd(nil)
	}
	switch args[0] {
	case "list":
		return listAgentsCmd(args[1:])
	case "add":
		return agentsAddCmd(args[1:])
	case "rm", "remove":
		return agentsRmCmd(args[1:])
	case "dup", "copy":
		return agentsDupCmd(args[1:])
	default:
		return fmt.Errorf("unknown agents subcommand: %s", args[0])
	}
}

func listAgentsCmd(args []string) error {
	cwd, _ := os.Getwd()
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		default:
			return fmt.Errorf("usage: createcode agents list [--cwd DIR]")
		}
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	list, err := st.ListAgents(context.Background())
	if err != nil {
		return err
	}
	files, err := agentdef.List(cwd)
	if err != nil {
		return err
	}
	plugins := agentdef.ListPlugins(cwd)
	if len(list) == 0 && len(files) == 0 && len(plugins) == 0 && len(agentdef.BuiltinNames()) == 0 {
		fmt.Fprintln(os.Stderr, "no agents")
		return nil
	}
	for _, a := range list {
		fmt.Printf("%s  model=%s  mode=%s  cwd=%s\n", a.Name, agentModelLabel(a.Model), a.Mode, a.CWD)
	}
	for _, name := range files {
		def, err := agentdef.Load(cwd, name)
		if err != nil {
			return err
		}
		fmt.Printf("%s  (file)  model=%s  mode=%s\n", def.Name, agentModelLabel(def.Model), def.Mode)
	}
	for _, def := range plugins {
		fmt.Printf("%s  (plugin)  model=%s  mode=%s\n", def.Name, agentModelLabel(def.Model), def.Mode)
	}
	seen := map[string]bool{}
	for _, a := range list {
		seen[a.Name] = true
	}
	for _, name := range files {
		seen[name] = true
	}
	for _, def := range plugins {
		seen[def.Name] = true
	}
	for _, name := range agentdef.BuiltinNames() {
		if seen[name] {
			continue
		}
		d, _ := agentdef.Builtin(name)
		fmt.Printf("%s  (builtin)  mode=%s\n", d.Name, d.Mode)
	}
	return nil
}

func agentsAddCmd(args []string) error {
	name, model, cwd, mode, system := "", "", "", "build", ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		value := func(n string) (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s requires a value", n)
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "--name":
			var err error
			if name, err = value("--name"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--name="):
			name = strings.TrimPrefix(a, "--name=")
		case a == "--model":
			var err error
			if model, err = value("--model"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--model="):
			model = strings.TrimPrefix(a, "--model=")
		case a == "--cwd":
			var err error
			if cwd, err = value("--cwd"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--cwd="):
			cwd = strings.TrimPrefix(a, "--cwd=")
		case a == "--mode":
			var err error
			if mode, err = value("--mode"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--mode="):
			mode = strings.TrimPrefix(a, "--mode=")
		case a == "--system":
			var err error
			if system, err = value("--system"); err != nil {
				return err
			}
		case strings.HasPrefix(a, "--system="):
			system = strings.TrimPrefix(a, "--system=")
		default:
			return fmt.Errorf("unknown flag: %s", a)
		}
	}
	if strings.TrimSpace(name) == "" {
		return fmt.Errorf(`usage: createcode agents add --name NAME [--model MODEL] [--cwd DIR] [--mode MODE] [--system TEXT]`)
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	if _, err := st.CreateAgent(context.Background(), name, model, cwd, mode, system); err != nil {
		return err
	}
	fmt.Println("added agent", name)
	return nil
}

func agentModelLabel(model string) string {
	if strings.TrimSpace(model) == "" {
		return "inherit conversation model"
	}
	return model
}

// agentsDupCmd clones an existing agent definition under a new name.
func agentsDupCmd(args []string) error {
	if len(args) != 2 {
		return fmt.Errorf("usage: createcode agents dup <src> <dst>")
	}
	src, dst := args[0], args[1]
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	def, err := st.GetAgent(context.Background(), src)
	if err != nil {
		return fmt.Errorf("no such agent: %s", src)
	}
	if _, err := st.CreateAgent(context.Background(), dst, def.Model, def.CWD, def.Mode, def.System); err != nil {
		return err
	}
	fmt.Printf("duplicated agent %s -> %s\n", src, dst)
	return nil
}

func agentsRmCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode agents rm <name>")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.DeleteAgent(context.Background(), args[0]); err != nil {
		return err
	}
	fmt.Println("removed agent", args[0])
	return nil
}

// stopCmd cancels a live run in this process (use the serve /cancel endpoint to
// reach a run in another process).
func stopCmd(args []string) error {
	runID, sessionID := "", ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--session":
			if i+1 >= len(args) {
				return fmt.Errorf("--session requires a value")
			}
			i++
			sessionID = args[i]
		case strings.HasPrefix(a, "--session="):
			sessionID = strings.TrimPrefix(a, "--session=")
		case a == "--run":
			if i+1 >= len(args) {
				return fmt.Errorf("--run requires a value")
			}
			i++
			runID = args[i]
		case strings.HasPrefix(a, "--run="):
			runID = strings.TrimPrefix(a, "--run=")
		default:
			runID = a
		}
	}
	switch {
	case runID != "":
		if !run.Live().Cancel(runID) {
			return fmt.Errorf("no live run %s in this process", runID)
		}
		fmt.Println("cancelled", runID)
	case sessionID != "":
		if !run.Live().CancelBySession(sessionID) {
			return fmt.Errorf("no live run for session %s in this process", sessionID)
		}
		fmt.Println("cancelled session", sessionID)
	default:
		return fmt.Errorf("usage: createcode stop <runID> | stop --session <sessionID>")
	}
	return nil
}

func queueCmd(args []string) error {
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		return err
	}
	if len(args) > 0 && args[0] == "run" {
		n, err := server.RunQueuedJobs(context.Background(), st, ledger)
		if err != nil {
			return err
		}
		fmt.Printf("ran %d queued job(s)\n", n)
		return nil
	}
	jobs, err := ledger.ListJobs(context.Background(), "")
	if err != nil {
		return err
	}
	if len(jobs) == 0 {
		fmt.Fprintln(os.Stderr, "no jobs")
		return nil
	}
	for _, j := range jobs {
		line := fmt.Sprintf("%s  session=%s  %s  %s", j.ID, j.SessionID, jobStatusLabel(j.Status), truncateRunes(j.Prompt, 40))
		if j.Error != "" {
			line += "  error=" + j.Error
		}
		fmt.Println(line)
	}
	return nil
}

func jobStatusLabel(s string) string {
	switch s {
	case run.JobQueued:
		return "waiting"
	case run.JobRunning:
		return "running"
	case run.JobDone:
		return "done"
	case run.JobFailed:
		return "failed"
	case run.JobCancelled:
		return "cancelled"
	}
	return s
}

func statusCmd(args []string) error {
	sessionID, runID := "", ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--session":
			if i+1 >= len(args) {
				return fmt.Errorf("--session requires a value")
			}
			i++
			sessionID = args[i]
		case strings.HasPrefix(a, "--session="):
			sessionID = strings.TrimPrefix(a, "--session=")
		case a == "--run":
			if i+1 >= len(args) {
				return fmt.Errorf("--run requires a value")
			}
			i++
			runID = args[i]
		case strings.HasPrefix(a, "--run="):
			runID = strings.TrimPrefix(a, "--run=")
		}
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	ledger, err := run.New(st.DB())
	if err != nil {
		return err
	}
	ctx := context.Background()
	runs, err := ledger.ListRuns(ctx, 200)
	if err != nil {
		return err
	}
	jobs, err := ledger.ListJobs(ctx, "")
	if err != nil {
		return err
	}
	active := run.Live().Active()

	fmt.Println("runs:")
	shown := 0
	for _, r := range runs {
		if runID != "" && r.ID != runID {
			continue
		}
		if sessionID != "" && r.SessionID != sessionID {
			continue
		}
		mark := ""
		if _, ok := active[r.ID]; ok {
			mark = " [live]"
		}
		line := fmt.Sprintf("  %s  session=%s  %s%s  updated=%s", r.ID, r.SessionID, r.Status, mark, time.UnixMilli(r.UpdatedAt).Format("2006-01-02 15:04:05"))
		if r.MaxTurns > 0 {
			line += fmt.Sprintf("  turns=%d/%d", r.Turns, r.MaxTurns)
		}
		if r.StopReason != "" {
			line += "  stop=" + r.StopReason
		}
		if r.Goal != "" {
			line += "  goal=" + truncateRunes(r.Goal, 40)
		}
		if r.DoneCmd != "" {
			line += "  done=" + truncateRunes(r.DoneCmd, 40)
		}
		fmt.Println(line)
		shown++
	}
	if shown == 0 {
		fmt.Println("  (none)")
	}
	fmt.Println("jobs:")
	shown = 0
	for _, j := range jobs {
		if sessionID != "" && j.SessionID != sessionID {
			continue
		}
		fmt.Printf("  %s  session=%s  %s  %s\n", j.ID, j.SessionID, jobStatusLabel(j.Status), truncateRunes(j.Prompt, 40))
		shown++
	}
	if shown == 0 {
		fmt.Println("  (none)")
	}
	fmt.Printf("live: %d run(s) in this process\n", len(active))
	return nil
}

func budgetFromEnv() int {
	return config.BudgetFromEnv()
}

// compactFromEnv returns the history size at which compaction runs (default 60; 0 disables).
func compactFromEnv() int {
	return config.CompactFromEnv()
}

// retriesFromEnv returns the per-request retry limit for a failing model
// (default 0; negative is treated as 0).
func retriesFromEnv() int {
	n := config.RetriesFromEnv()
	if n > agent.MaxRetriesPerModel {
		n = agent.MaxRetriesPerModel
	}
	return n
}

// autoContinueFromEnv reports whether idle auto-continue was enabled through
// CREATECODE_AUTO_CONTINUE (default off).
func autoContinueFromEnv() bool {
	switch strings.ToLower(strings.TrimSpace(os.Getenv("CREATECODE_AUTO_CONTINUE"))) {
	case "1", "true", "yes", "on":
		return true
	}
	return false
}

// autoContinueMaxFromEnv returns the consecutive-nudge limit (default
// agent.DefaultAutoContinueMax; invalid or non-positive values use the default).
func autoContinueMaxFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_AUTO_CONTINUE_MAX")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return agent.DefaultAutoContinueMax
}

// parseUsageArgs parses `usage` flags plus the legacy positional session id.
func parseUsageArgs(args []string, now time.Time) (usagepkg.Options, bool, error) {
	opts := usagepkg.Options{Now: now}
	jsonOut := false
	positional := ""
	setSession := func(v string) error {
		if v == "" {
			return fmt.Errorf("--session requires a value")
		}
		if opts.SessionID != "" {
			return fmt.Errorf("session specified more than once")
		}
		opts.SessionID = v
		return nil
	}
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func(name string) (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s requires a value", name)
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "--session":
			v, err := val("--session")
			if err != nil {
				return opts, false, err
			}
			if err := setSession(v); err != nil {
				return opts, false, err
			}
		case strings.HasPrefix(a, "--session="):
			if err := setSession(strings.TrimPrefix(a, "--session=")); err != nil {
				return opts, false, err
			}
		case a == "--since":
			v, err := val("--since")
			if err != nil {
				return opts, false, err
			}
			ms, err := parseSince(v, now)
			if err != nil {
				return opts, false, err
			}
			opts.Since = ms
		case strings.HasPrefix(a, "--since="):
			ms, err := parseSince(strings.TrimPrefix(a, "--since="), now)
			if err != nil {
				return opts, false, err
			}
			opts.Since = ms
		case a == "--json":
			jsonOut = true
		case strings.HasPrefix(a, "-"):
			return opts, false, fmt.Errorf("usage: createcode usage [--session ID] [--since DUR|DATE] [--json]")
		default:
			if positional != "" {
				return opts, false, fmt.Errorf("usage: createcode usage [--session ID] [--since DUR|DATE] [--json]")
			}
			positional = a
		}
	}
	if positional != "" {
		if err := setSession(positional); err != nil {
			return opts, false, err
		}
	}
	return opts, jsonOut, nil
}

func usageCmd(args []string) error {
	opts, jsonOut, err := parseUsageArgs(args, time.Now())
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	report, err := usagepkg.Collect(context.Background(), st, opts)
	if err != nil {
		return err
	}
	if jsonOut {
		b, err := json.MarshalIndent(report, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	if report.SessionID != "" {
		fmt.Printf("session %s\n", report.SessionID)
	} else {
		fmt.Println("all sessions")
	}
	since := report.Since
	if since == "" {
		since = "all time"
	}
	fmt.Printf("period: %s .. %s\n", since, report.Until)
	fmt.Printf("input tokens: %d\n", report.InputTokens)
	fmt.Printf("output tokens: %d\n", report.OutputTokens)
	fmt.Printf("unknown: %d\n", report.Unknown)
	fmt.Printf("runs: %d\n", report.Runs)
	if report.Cost != nil {
		fmt.Printf("estimated cost: $%.6f\n", *report.Cost)
	} else {
		fmt.Println("estimated cost: unknown")
	}
	fmt.Printf("pricing: %s\n", report.PricingSource)
	if len(report.UnknownPricing) > 0 {
		fmt.Printf("unknown pricing: %s\n", strings.Join(report.UnknownPricing, ", "))
	}
	if report.PricingError != "" {
		fmt.Fprintln(os.Stderr, "warning: pricing file ignored:", report.PricingError)
	}
	return nil
}

func pluginsCmd() error {
	cwd, _ := os.Getwd()
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return err
	}
	defs := plugin.Load(ws.Root).Tools
	if len(defs) == 0 {
		fmt.Fprintln(os.Stderr, "no plugin tools configured (.createcode/plugins.json)")
		return nil
	}
	for _, d := range defs {
		fmt.Printf("%s  %s  -> %s %s\n", d.Name, d.Description, d.Command, strings.Join(d.Args, " "))
	}
	return nil
}

func projectRules(ws *tool.Workspace) string {
	return projectRulesForSession(ws, "")
}

func projectRulesForSession(ws *tool.Workspace, sessionID string) string {
	seen := map[string]bool{}
	var parts []string
	// Support the common project instruction files used by the surrounding
	// coding-agent ecosystem, plus CreateCode's project-local instructions.
	for _, name := range []string{"AGENTS.md", "CLAUDE.md", filepath.Join(".createcode", "AGENTS.md")} {
		data, err := os.ReadFile(filepath.Join(ws.Root, name))
		if err != nil {
			continue
		}
		text := strings.TrimSpace(string(data))
		if text == "" || seen[text] {
			continue
		}
		seen[text] = true
		parts = append(parts, string(data))
	}
	if notes := memory.FormatForPrompt(ws.Root, sessionID); strings.TrimSpace(notes) != "" {
		parts = append(parts, notes)
	}
	return strings.Join(parts, "\n\n")
}

func searchCmd(args []string) error {
	if len(args) > 0 && args[0] == "test" {
		return searchTestCmd(args[1:])
	}
	query, opts, jsonOut, err := parseSearchArgs(args, time.Now())
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	hits, err := st.SearchFiltered(context.Background(), query, opts)
	if err != nil {
		return err
	}
	if jsonOut {
		type hit struct {
			SessionID string `json:"session_id"`
			Seq       int    `json:"seq"`
			Role      string `json:"role"`
			Snippet   string `json:"snippet"`
		}
		out := make([]hit, 0, len(hits))
		for _, h := range hits {
			out = append(out, hit{h.SessionID, h.Seq, h.Role, h.Snippet})
		}
		b, err := json.MarshalIndent(out, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	if len(hits) == 0 {
		fmt.Fprintln(os.Stderr, "no matches")
		return nil
	}
	for _, h := range hits {
		fmt.Printf("%s#%d %s: %s\n", h.SessionID, h.Seq, h.Role, h.Snippet)
	}
	return nil
}

func searchTestCmd(args []string) error {
	limit := 5
	providerName := ""
	var words []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--limit":
			if i+1 >= len(args) {
				return fmt.Errorf("--limit requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 1 || n > 10 {
				return fmt.Errorf("invalid --limit %q (want 1..10)", args[i])
			}
			limit = n
		case strings.HasPrefix(a, "--limit="):
			n, err := strconv.Atoi(strings.TrimPrefix(a, "--limit="))
			if err != nil || n < 1 || n > 10 {
				return fmt.Errorf("invalid --limit %q (want 1..10)", strings.TrimPrefix(a, "--limit="))
			}
			limit = n
		case a == "--provider":
			if i+1 >= len(args) {
				return fmt.Errorf("--provider requires a value")
			}
			i++
			providerName = args[i]
		case strings.HasPrefix(a, "--provider="):
			providerName = strings.TrimPrefix(a, "--provider=")
		case strings.HasPrefix(a, "--"):
			return fmt.Errorf("unknown flag: %s", a)
		default:
			words = append(words, a)
		}
	}
	query := strings.TrimSpace(strings.Join(words, " "))
	if query == "" {
		return fmt.Errorf("usage: createcode search test <query> [--limit N] [--provider NAME]")
	}
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	cfg, err := loadToolsConfig(cwd)
	if err != nil {
		return err
	}
	var provider search.Provider
	if providerName != "" {
		provider, err = search.FromToolsConfig(toolsconf.Config{
			Version:   cfg.Version,
			Search:    toolsconf.SearchConfig{Provider: providerName},
			Providers: cfg.Providers,
		}, "")
	} else {
		if provider, err = search.FromToolsConfig(cfg, ""); err == nil && provider == nil {
			provider, err = search.FromEnv()
		}
	}
	if err != nil {
		return err
	}
	if provider == nil {
		return fmt.Errorf("web search is not configured: set CREATECODE_SEARCH_PROVIDER or add search.provider to tools.json")
	}
	results, err := provider.Search(context.Background(), query, limit)
	if err != nil {
		return err
	}
	if len(results) == 0 {
		fmt.Fprintln(os.Stderr, "no results")
		return nil
	}
	for i, r := range results {
		fmt.Printf("%d. %s — %s\n", i+1, r.Title, r.URL)
		if snippet := strings.TrimSpace(r.Snippet); snippet != "" {
			for _, line := range strings.Split(snippet, "\n") {
				fmt.Printf("  %s\n", line)
			}
		}
	}
	return nil
}

// parseSearchArgs parses search flags and returns the joined query.
func parseSearchArgs(args []string, now time.Time) (string, session.SearchOptions, bool, error) {
	var opts session.SearchOptions
	var words []string
	jsonOut := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		val := func(name string) (string, error) {
			if i+1 >= len(args) {
				return "", fmt.Errorf("%s requires a value", name)
			}
			i++
			return args[i], nil
		}
		switch {
		case a == "--session":
			v, err := val("--session")
			if err != nil {
				return "", opts, false, err
			}
			if v == "" {
				return "", opts, false, fmt.Errorf("--session requires a value")
			}
			opts.SessionID = v
		case strings.HasPrefix(a, "--session="):
			v := strings.TrimPrefix(a, "--session=")
			if v == "" {
				return "", opts, false, fmt.Errorf("--session requires a value")
			}
			opts.SessionID = v
		case a == "--role":
			v, err := val("--role")
			if err != nil {
				return "", opts, false, err
			}
			if v == "" {
				return "", opts, false, fmt.Errorf("--role requires a value")
			}
			opts.Role = v
		case strings.HasPrefix(a, "--role="):
			v := strings.TrimPrefix(a, "--role=")
			if v == "" {
				return "", opts, false, fmt.Errorf("--role requires a value")
			}
			opts.Role = v
		case a == "--since":
			v, err := val("--since")
			if err != nil {
				return "", opts, false, err
			}
			ms, err := parseSince(v, now)
			if err != nil {
				return "", opts, false, err
			}
			opts.Since = ms
		case strings.HasPrefix(a, "--since="):
			ms, err := parseSince(strings.TrimPrefix(a, "--since="), now)
			if err != nil {
				return "", opts, false, err
			}
			opts.Since = ms
		case a == "--limit":
			v, err := val("--limit")
			if err != nil {
				return "", opts, false, err
			}
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return "", opts, false, fmt.Errorf("invalid --limit %q", v)
			}
			opts.Limit = n
		case strings.HasPrefix(a, "--limit="):
			v := strings.TrimPrefix(a, "--limit=")
			n, err := strconv.Atoi(v)
			if err != nil || n < 1 {
				return "", opts, false, fmt.Errorf("invalid --limit %q", v)
			}
			opts.Limit = n
		case a == "--json":
			jsonOut = true
		case strings.HasPrefix(a, "-"):
			return "", opts, false, fmt.Errorf(`usage: createcode search "<query>" [--session ID] [--role ROLE] [--since DUR|DATE] [--limit N] [--json]`)
		default:
			words = append(words, a)
		}
	}
	query := strings.Join(words, " ")
	if strings.TrimSpace(query) == "" {
		return "", opts, false, fmt.Errorf(`usage: createcode search "<query>" [--session ID] [--role ROLE] [--since DUR|DATE] [--limit N] [--json]`)
	}
	return query, opts, jsonOut, nil
}

// parseSince converts "7d"/"24h"/"90m"/"30s", "YYYY-MM-DD" or RFC3339 to unix millis.
func parseSince(s string, now time.Time) (int64, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, fmt.Errorf("--since requires a value")
	}
	if n, unit := s[:len(s)-1], s[len(s)-1]; strings.IndexByte("dhms", unit) >= 0 && n != "" {
		if d, err := strconv.Atoi(n); err == nil && d >= 0 {
			var dur time.Duration
			switch unit {
			case 'd':
				dur = time.Duration(d) * 24 * time.Hour
			case 'h':
				dur = time.Duration(d) * time.Hour
			case 'm':
				dur = time.Duration(d) * time.Minute
			case 's':
				dur = time.Duration(d) * time.Second
			}
			return now.Add(-dur).UnixMilli(), nil
		}
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UnixMilli(), nil
	}
	if t, err := time.Parse("2006-01-02", s); err == nil {
		return t.UnixMilli(), nil
	}
	return 0, fmt.Errorf("invalid --since %q", s)
}

func modelsCmd(args []string) error {
	cwd, _ := os.Getwd()
	asCSV := false
	outFile := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--csv":
			asCSV = true
		case args[i] == "--out":
			if i+1 < len(args) {
				i++
				outFile = args[i]
			}
		case strings.HasPrefix(args[i], "--out="):
			outFile = strings.TrimPrefix(args[i], "--out=")
		case args[i] == "--cwd":
			if i+1 < len(args) {
				i++
				cwd = args[i]
			}
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		}
	}
	cfg := config.ResolveFor(cwd)
	var live map[string]bool
	var liveIDs []string
	if cfg.APIKey != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		if ids, err := model.FetchIDsForModel(ctx, cfg.BaseURL, cfg.APIKey, cfg.Model); err == nil {
			liveIDs = ids
			live = make(map[string]bool, len(ids))
			for _, id := range ids {
				live[id] = true
			}
		} else if !asCSV {
			fmt.Fprintln(os.Stderr, "note: live model catalog unavailable; showing configured-not-tested")
		}
	} else if !asCSV {
		fmt.Fprintln(os.Stderr, "note: no API key; showing configured-not-tested")
	}

	var sb strings.Builder
	if asCSV {
		sb.WriteString("Group,Name,ID,Free,Vision,Status,Basis\n")
		for _, e := range model.Entries(live) {
			fmt.Fprintf(&sb, "%s,%s,%s,%t,%t,%s,%s\n", e.Group, e.Name, e.ID, e.Free, e.Vision, e.Status, e.Note)
		}
	} else {
		fmt.Fprintf(&sb, "%-9s %-22s %-48s %s\n", "GROUP", "STATUS", "ID", "NAME")
		sb.WriteString("note: status reflects the /models listing only; tool calling is NOT verified per model\n")
		for _, e := range model.Entries(live) {
			vision := ""
			if e.Vision {
				vision = " [vision]"
			}
			free := ""
			if e.Free {
				free = " [free]"
			}
			fmt.Fprintf(&sb, "%-9s %-22s %-48s %s%s%s\n", e.Group, string(e.Status), e.ID, e.Name, vision, free)
		}
		if liveIDs != nil {
			const maxDisplayedProviderModels = 100
			sb.WriteString("\nAvailable IDs returned by the configured provider (model-list access only):\n")
			limit := len(liveIDs)
			if limit > maxDisplayedProviderModels {
				limit = maxDisplayedProviderModels
			}
			for _, id := range liveIDs[:limit] {
				fmt.Fprintf(&sb, "  %s\n", id)
			}
			if len(liveIDs) > limit {
				fmt.Fprintf(&sb, "  ... and %d more\n", len(liveIDs)-limit)
			}
		}
	}
	if outFile != "" {
		return os.WriteFile(outFile, []byte(sb.String()), 0o644)
	}
	fmt.Print(sb.String())
	return nil
}

// resolveModelID maps a catalog display name to its API ID (IDs pass through).
func resolveModelID(nameOrID string) string {
	return model.ResolveID(nameOrID)
}

func worktreeCmd(args []string) error {
	if len(args) < 1 {
		return fmt.Errorf("usage: createcode worktree create|list|remove <name> [--cwd DIR] [--force]")
	}
	sub := args[0]
	cwd, _ := os.Getwd()
	force := false
	name := ""
	for i := 1; i < len(args); i++ {
		switch {
		case args[i] == "--force":
			force = true
		case args[i] == "--cwd":
			if i+1 < len(args) {
				i++
				cwd = args[i]
			}
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		default:
			name = args[i]
		}
	}
	ctx := context.Background()
	switch sub {
	case "list":
		entries, err := worktree.List(ctx, cwd)
		if err != nil {
			return err
		}
		for _, e := range entries {
			branch := e.Branch
			if e.Detached {
				branch = "(detached)"
			}
			fmt.Printf("%s  %s\n", branch, e.Path)
		}
	case "create":
		if name == "" {
			return fmt.Errorf("usage: createcode worktree create <name>")
		}
		dest, err := worktree.Create(ctx, cwd, name)
		if err != nil {
			return err
		}
		fmt.Println("created", dest)
	case "remove":
		if name == "" {
			return fmt.Errorf("usage: createcode worktree remove <name> [--force]")
		}
		if err := worktree.Remove(ctx, cwd, name, force); err != nil {
			return err
		}
		fmt.Println("removed", name)
	default:
		return fmt.Errorf("unknown worktree subcommand: %s", sub)
	}
	return nil
}

// subagentSpec is one entry in a parallel task file.
type subagentSpec struct {
	ID            string   `json:"id"`
	Prompt        string   `json:"prompt"`
	Deps          []string `json:"deps"`
	Mode          string   `json:"mode"`
	Base          string   `json:"base"`
	Done          string   `json:"done"`
	Audit         string   `json:"audit"`
	AuditCmd      string   `json:"audit_cmd"`
	AuditCmdCamel string   `json:"auditCmd"`
	MaxTurns      int      `json:"max_turns"`
}

// runSubagent runs one sub-agent in cwd with the given mode and returns output + tokens.
// When budget is non-nil it is the shared token pool, enforced across all
// concurrent sub-agents; no per-agent budget is set so children cannot each
// spend the whole amount.
func runSubagent(ctx context.Context, cfg config.Config, cwd, mode, prompt, doneCmd string, maxTurns int, budget parallel.BudgetHandle, ledger *run.Store, runID, leaseID string) (string, int, error) {
	return runSubagentAudited(ctx, cfg, cwd, mode, prompt, doneCmd, nil, maxTurns, budget, ledger, nil, runID, leaseID)
}

// runSubagentAudited is runSubagent plus an optional independent completion
// audit. A failing audit is never accepted as child completion.
func runSubagentAudited(ctx context.Context, cfg config.Config, cwd, mode, prompt, doneCmd string, auditSpec *audit.Spec, maxTurns int, budget parallel.BudgetHandle, ledger *run.Store, st *session.Store, runID, leaseID string) (string, int, error) {
	ws, err := tool.NewWorkspace(cwd)
	if err != nil {
		return "", 0, err
	}
	ws.Profile = cfg.Profile
	client := provider.NewWithKeys(cfg.BaseURL, configKeyPool(cfg))
	registry := tool.DefaultRegistry(ws)
	if mode != "build" {
		registry = readOnlyRegistryForMode(ws, mode)
	} else {
		mctx, cancel := context.WithTimeout(ctx, 15*time.Second)
		tool.RegisterMCPTools(mctx, ws, registry)
		cancel()
	}
	if (strings.TrimSpace(doneCmd) != "" || auditSpec != nil) && maxTurns < 1 {
		maxTurns = 1
	}
	if ledger != nil && runID != "" && leaseID != "" {
		if err := ledger.SetRunPromptOwned(context.WithoutCancel(ctx), runID, leaseID, prompt); err != nil {
			return "", 0, fmt.Errorf("record parallel run prompt: %w", err)
		}
		if err := ledger.SetRunPlanOwned(context.WithoutCancel(ctx), runID, leaseID, prompt, doneCmd, maxTurns); err != nil {
			return "", 0, fmt.Errorf("record parallel run plan: %w", err)
		}
	}
	approver := nonInteractiveApprover(ws.Root, nil)
	if mode == "build" {
		approver = approval.LoadPolicy(approval.Auto{}, ws.Root)
	}
	var done func(context.Context) bool
	if strings.TrimSpace(doneCmd) != "" {
		done = doneEvaluator(ws, doneCmd)
	}
	var auditResult *audit.Result
	if auditSpec != nil {
		doneBeforeAudit := done
		done = func(ctx context.Context) bool {
			if doneBeforeAudit != nil && !doneBeforeAudit(ctx) {
				return false
			}
			result := audit.Run(ctx, *auditSpec)
			auditResult = &result
			return result.Passed
		}
	}
	ag := core.NewAgent(core.AgentOptions{
		Client:       client,
		Model:        cfg.Model,
		System:       projectRulesForSession(ws, "parallel"),
		Registry:     registry,
		Approver:     approver,
		SessionID:    "parallel",
		RunID:        runID,
		LeaseID:      leaseID,
		RawLedger:    ledger,
		SharedBudget: budget,
		BudgetSteps:  cfg.BudgetSteps,
		Fallback:     os.Getenv("CREATECODE_FALLBACK_MODEL"),
		Retries:      retriesFromEnv(),
		Done:         done,
		MaxTurns:     maxTurns,
		Continuation: core.ContinuationPrompt(prompt),
		Goal:         prompt,
	})
	applyPromptStrategy(ag, prompt, cfg.BudgetSteps)
	output, err := ag.Run(ctx, prompt)
	in, out := ag.Usage()
	if auditResult != nil {
		if st != nil {
			if recordErr := recordAuditEvent(context.WithoutCancel(ctx), st, "parallel", runID, prompt, *auditResult); recordErr != nil {
				err = errors.Join(err, fmt.Errorf("record parallel audit evidence: %w", recordErr))
			}
		}
		logAudit(*auditResult)
		if err != nil && !auditResult.Passed {
			err = fmt.Errorf("%w: %s", err, auditFailureText(*auditResult))
		}
	}
	return output, in + out, err
}

func parallelCmd(args []string) error {
	cwd, err := os.Getwd()
	if err != nil {
		return err
	}
	max := 2
	reserve := 0
	yes := false
	jsonOut := false
	tasksFile := ""
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--yes" || args[i] == "-y":
			yes = true
		case args[i] == "--json":
			jsonOut = true
		case args[i] == "--max":
			if i+1 >= len(args) {
				return fmt.Errorf("--max requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n <= 0 {
				return fmt.Errorf("--max requires a positive integer")
			}
			max = n
		case strings.HasPrefix(args[i], "--max="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--max="))
			if err != nil || n <= 0 {
				return fmt.Errorf("--max requires a positive integer")
			}
			max = n
		case args[i] == "--reserve":
			if i+1 >= len(args) {
				return fmt.Errorf("--reserve requires a value")
			}
			i++
			n, err := strconv.Atoi(args[i])
			if err != nil || n < 0 {
				return fmt.Errorf("--reserve requires a non-negative integer")
			}
			reserve = n
		case strings.HasPrefix(args[i], "--reserve="):
			n, err := strconv.Atoi(strings.TrimPrefix(args[i], "--reserve="))
			if err != nil || n < 0 {
				return fmt.Errorf("--reserve requires a non-negative integer")
			}
			reserve = n
		case args[i] == "--tasks":
			if i+1 >= len(args) {
				return fmt.Errorf("--tasks requires a value")
			}
			i++
			tasksFile = args[i]
		case strings.HasPrefix(args[i], "--tasks="):
			tasksFile = strings.TrimPrefix(args[i], "--tasks=")
		case args[i] == "--cwd":
			if i+1 >= len(args) {
				return fmt.Errorf("--cwd requires a value")
			}
			i++
			cwd = args[i]
		case strings.HasPrefix(args[i], "--cwd="):
			cwd = strings.TrimPrefix(args[i], "--cwd=")
		default:
			if strings.HasPrefix(args[i], "--") {
				return fmt.Errorf("unknown flag: %s", args[i])
			}
			if tasksFile != "" {
				return fmt.Errorf("unexpected argument: %s", args[i])
			}
			tasksFile = args[i]
		}
	}
	if tasksFile == "" {
		return fmt.Errorf("usage: createcode parallel --tasks <file.json> [--max N] [--reserve N] [--yes] [--json] [--cwd DIR]")
	}
	if abs, err := filepath.Abs(cwd); err == nil {
		cwd = abs
	}
	cfg, err := config.LoadFor(cwd)
	if err != nil {
		return err
	}
	cfg.Model = resolveModelID(cfg.Model)

	data, err := os.ReadFile(tasksFile)
	if err != nil {
		return err
	}
	data = bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf})
	var specs []subagentSpec
	if err := json.Unmarshal(data, &specs); err != nil {
		return fmt.Errorf("invalid tasks file: %w", err)
	}
	if len(specs) == 0 {
		return fmt.Errorf("no tasks in %s", tasksFile)
	}
	// Validate the whole DAG and every mode BEFORE creating any worktree.
	tasks, err := validateSpecs(specs)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()

	// Resolve worktree names for build tasks and reject collisions (including
	// ones against existing worktrees) before creating anything.
	names, err := worktreeNames(specs)
	if err != nil {
		return err
	}
	if len(names) > 0 && worktree.IsRepo(ctx, cwd) {
		for id, n := range names {
			exists, err := worktree.Exists(ctx, cwd, n)
			if err != nil {
				return err
			}
			if exists {
				return fmt.Errorf("task %s: worktree %q already exists; remove it before running", id, n)
			}
		}
	}

	cwds := map[string]string{}
	prompts := map[string]string{}
	modes := map[string]string{}
	dones := map[string]string{}
	maxTurns := map[string]int{}
	var created []buildWorktree
	cleanup := func() {
		for i := len(created) - 1; i >= 0; i-- {
			if err := worktree.Remove(context.Background(), cwd, created[i].name, true); err != nil {
				fmt.Fprintf(os.Stderr, "warning: failed to clean up worktree %s (%s): %v\n", created[i].name, created[i].path, err)
			}
		}
	}
	for _, s := range specs {
		mode := s.Mode
		if mode == "" {
			mode = "plan"
		}
		tcwd := cwd
		if mode == "build" {
			if !yes {
				cleanup()
				return fmt.Errorf("task %s is build mode; pass --yes to allow workspace writes", s.ID)
			}
			if !worktree.IsRepo(ctx, cwd) {
				cleanup()
				return fmt.Errorf("task %s is build mode but %s is not a git repository", s.ID, cwd)
			}
			base := s.Base
			if base == "" {
				base = "HEAD"
			}
			baseSHA, err := worktree.ResolveRef(ctx, cwd, base)
			if err != nil {
				cleanup()
				return fmt.Errorf("task %s: %w", s.ID, err)
			}
			name := names[s.ID]
			dest, err := worktree.Assign(ctx, cwd, name, baseSHA)
			if err != nil {
				cleanup()
				return fmt.Errorf("task %s: worktree assignment failed: %w", s.ID, err)
			}
			tcwd = dest
			created = append(created, buildWorktree{name: name, path: dest, base: baseSHA})
		}
		cwds[s.ID] = tcwd
		prompts[s.ID] = s.Prompt
		modes[s.ID] = mode
		dones[s.ID] = s.Done
		maxTurns[s.ID] = s.MaxTurns
	}

	auditSpecs := map[string]*audit.Spec{}
	for _, s := range specs {
		path := strings.TrimSpace(s.Audit)
		commands := make([]string, 0, 2)
		for _, command := range []string{s.AuditCmd, s.AuditCmdCamel} {
			if strings.TrimSpace(command) != "" {
				commands = append(commands, command)
			}
		}
		if path == "" && len(commands) == 0 {
			if strings.TrimSpace(s.Done) != "" {
				warnAuditUndefined("parallel task " + s.ID)
			}
			continue
		}
		if path != "" && !strings.HasPrefix(path, "{") && !filepath.IsAbs(path) {
			path = filepath.Join(cwd, path)
		}
		spec, aerr := loadAuditSpec(cwds[s.ID], s.Prompt, path, commands)
		if aerr != nil {
			cleanup()
			return fmt.Errorf("task %s: %w", s.ID, aerr)
		}
		auditSpecs[s.ID] = spec
	}

	budget := parallel.NewBudget(cfg.BudgetTokens)
	ledgerDB, err := store()
	if err != nil {
		cleanup()
		return fmt.Errorf("open parallel run ledger: %w", err)
	}
	defer ledgerDB.Close()
	ledger, err := run.New(ledgerDB.DB())
	if err != nil {
		cleanup()
		return fmt.Errorf("open parallel run ledger: %w", err)
	}
	parentRunID, parentLeaseID, err := ledger.Begin(ctx, "parallel")
	if err != nil {
		cleanup()
		return fmt.Errorf("begin parallel run ledger: %w", err)
	}
	finalParentStatus := run.StatusFailed
	defer func() {
		status := finalParentStatus
		if ctx.Err() != nil {
			status = run.StatusCancelled
		}
		_ = ledger.FinishOwned(context.WithoutCancel(ctx), parentRunID, parentLeaseID, status)
	}()
	fmt.Fprintln(os.Stderr, "parallel run", parentRunID)
	results, err := parallel.Run(ctx, tasks, func(c context.Context, id string, h parallel.BudgetHandle) (string, int, error) {
		childRunID, childLeaseID, childErr := ledger.BeginChild(c, "parallel", parentRunID)
		if childErr != nil {
			return "", 0, fmt.Errorf("begin child run for %s: %w", id, childErr)
		}
		return runSubagentAudited(c, cfg, cwds[id], modes[id], prompts[id], dones[id], auditSpecs[id], maxTurns[id], h, ledger, ledgerDB, childRunID, childLeaseID)
	}, parallel.Options{
		MaxConcurrency: max,
		Budget:         budget,
		ReserveTokens:  reserve,
	})
	if err != nil {
		return err
	}

	ids := make([]string, 0, len(results))
	for id := range results {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	// Detection failure is not success: report it and exit non-zero so CI does
	// not mistake an unchecked run for a clean one.
	conflicts, detErr := detectWorktreeConflicts(ctx, created)
	if detErr != nil {
		fmt.Fprintln(os.Stderr, "error: conflict detection failed:", detErr)
		return fmt.Errorf("conflict detection failed: %w", detErr)
	}
	notDone := 0
	for _, r := range results {
		if r.Status != parallel.StatusDone {
			notDone++
		}
	}
	// Budget uncertainty must not read as success: warn and exit non-zero.
	usageIncomplete := budget != nil && budget.Unknown()

	if jsonOut {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		if err := enc.Encode(buildParallelReport(results, modes, cwds, conflicts, created, usageIncomplete)); err != nil {
			return err
		}
	} else {
		for _, id := range ids {
			r := results[id]
			wt := ""
			if modes[id] == "build" {
				wt = "  worktree=" + cwds[id]
			}
			reason := ""
			if r.BlockReason != parallel.BlockReasonNone {
				reason = " reason=" + string(r.BlockReason)
			}
			fmt.Printf("%-16s %-10s tokens=%d%s%s\n", id, r.Status, r.Tokens, reason, wt)
			if r.Err != nil {
				fmt.Printf("    error: %v\n", r.Err)
			}
		}
		if len(conflicts) > 0 {
			fmt.Println("conflicts (same file changed by multiple tasks):")
			for _, c := range conflicts {
				fmt.Println("  ", c)
			}
		}
		if len(created) > 0 {
			fmt.Println("note: build outputs are kept in the worktrees below (review before merging):")
			for _, w := range created {
				fmt.Println("  ", w.path)
			}
		}
		s := parallel.Aggregate(results)
		fmt.Printf("summary: done=%d failed=%d blocked=%d cancelled=%d tokens=%d\n",
			s.Counts[parallel.StatusDone], s.Counts[parallel.StatusFailed],
			s.Counts[parallel.StatusBlocked], s.Counts[parallel.StatusCancelled], s.TotalTokens)
	}
	if usageIncomplete {
		fmt.Fprintln(os.Stderr, "warning: token usage could not be determined for one or more requests; totals are a lower bound and budget enforcement was incomplete")
	}
	if notDone > 0 {
		return fmt.Errorf("%d task(s) did not succeed", notDone)
	}
	if usageIncomplete {
		return fmt.Errorf("token usage could not be determined for one or more requests")
	}
	finalParentStatus = run.StatusCompleted
	return nil
}

// parallelTaskReport is one task's aggregated result in a parallel report.
type parallelTaskReport struct {
	ID          string `json:"id"`
	Status      string `json:"status"`
	BlockReason string `json:"block_reason,omitempty"`
	Tokens      int    `json:"tokens"`
	DurationMS  int64  `json:"duration_ms"`
	Error       string `json:"error,omitempty"`
	Worktree    string `json:"worktree,omitempty"`
}

// parallelReport is the machine-readable aggregation emitted by `parallel --json`.
type parallelReport struct {
	Tasks           []parallelTaskReport `json:"tasks"`
	Summary         parallel.Summary     `json:"summary"`
	Conflicts       []string             `json:"conflicts"`
	Worktrees       []string             `json:"worktrees"`
	UsageIncomplete bool                 `json:"usage_incomplete"`
}

// buildParallelReport aggregates each task's result (status, block reason,
// tokens, duration, error and, for build tasks, the worktree path) together
// with the summary counts, conflicts and created worktrees. Slice fields are
// always non-nil so the JSON schema is stable (keys present even when empty).
func buildParallelReport(results map[string]parallel.Result, modes, cwds map[string]string, conflicts []string, created []buildWorktree, usageIncomplete bool) parallelReport {
	summary := parallel.Aggregate(results)
	tasks := make([]parallelTaskReport, 0, len(summary.IDs))
	for _, id := range summary.IDs {
		r := results[id]
		tr := parallelTaskReport{
			ID:          id,
			Status:      string(r.Status),
			BlockReason: string(r.BlockReason),
			Tokens:      r.Tokens,
			DurationMS:  r.Duration.Milliseconds(),
		}
		if r.Err != nil {
			tr.Error = r.Err.Error()
		}
		if modes[id] == "build" {
			tr.Worktree = cwds[id]
		}
		tasks = append(tasks, tr)
	}
	rep := parallelReport{Tasks: tasks, Summary: summary, UsageIncomplete: usageIncomplete}
	rep.Conflicts = append(rep.Conflicts, conflicts...)
	for _, w := range created {
		rep.Worktrees = append(rep.Worktrees, w.path)
	}
	if rep.Conflicts == nil {
		rep.Conflicts = []string{}
	}
	if rep.Worktrees == nil {
		rep.Worktrees = []string{}
	}
	return rep
}

// buildWorktree records a worktree created for a build-mode task.
type buildWorktree struct {
	name string
	path string
	base string
}

// validateSpecs rejects invalid task specs (empty/duplicate id, empty prompt,
// unknown mode, unknown/self/cyclic deps) before any worktree is created.
func validateSpecs(specs []subagentSpec) ([]parallel.Task, error) {
	tasks := make([]parallel.Task, 0, len(specs))
	for _, s := range specs {
		if strings.TrimSpace(s.ID) == "" {
			return nil, fmt.Errorf("task with empty id")
		}
		if strings.TrimSpace(s.Prompt) == "" {
			return nil, fmt.Errorf("task %s: empty prompt", s.ID)
		}
		if s.MaxTurns < 0 {
			return nil, fmt.Errorf("task %s: max_turns must be non-negative", s.ID)
		}
		switch s.Mode {
		case "", "plan", "build":
		default:
			return nil, fmt.Errorf("task %s: unknown mode %q (want plan or build)", s.ID, s.Mode)
		}
		tasks = append(tasks, parallel.Task{ID: s.ID, Deps: s.Deps})
	}
	if err := taskgraph.Validate(tasks); err != nil {
		return nil, err
	}
	return tasks, nil
}

// sanitizeID maps a task id to a worktree-name-safe token. Allowed characters
// are ASCII letters, digits, '-' and '_'; every other rune (including '/', space,
// '.', ':' and non-ASCII runes) becomes '-'. Distinct ids can therefore collide
// (e.g. "a/b" and "a-b" both become "a-b"); worktreeNames rejects such collisions.
func sanitizeID(id string) string {
	var b strings.Builder
	for _, r := range id {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_':
			b.WriteRune(r)
		default:
			b.WriteRune('-')
		}
	}
	if b.Len() == 0 {
		return "task"
	}
	return b.String()
}

// worktreeNames maps each build-mode task id to its "par-<sanitized>" worktree
// name and rejects two ids that map to the same name before any worktree is
// created.
func worktreeNames(specs []subagentSpec) (map[string]string, error) {
	byName := map[string]string{}
	out := map[string]string{}
	for _, s := range specs {
		mode := s.Mode
		if mode == "" {
			mode = "plan"
		}
		if mode != "build" {
			continue
		}
		name := "par-" + sanitizeID(s.ID)
		if prev, ok := byName[name]; ok {
			return nil, fmt.Errorf("tasks %s and %s map to the same worktree name %q", prev, s.ID, name)
		}
		byName[name] = s.ID
		out[s.ID] = name
	}
	return out, nil
}

// detectWorktreeConflicts finds files changed by more than one build worktree
// (committed diff from the base ref plus uncommitted/untracked changes). It
// returns an error when change detection fails so callers never mistake a
// failure for "no conflicts".
func detectWorktreeConflicts(ctx context.Context, wts []buildWorktree) ([]string, error) {
	if len(wts) < 2 {
		return nil, nil
	}
	owner := map[string][]string{}
	for _, wt := range wts {
		files, err := worktree.ChangedFiles(ctx, wt.path, wt.base)
		if err != nil {
			return nil, fmt.Errorf("worktree %s: %w", wt.name, err)
		}
		for _, f := range files {
			owner[f] = append(owner[f], wt.name)
		}
	}
	var conflicts []string
	for f, o := range owner {
		if len(o) > 1 {
			conflicts = append(conflicts, fmt.Sprintf("%s (%s)", f, strings.Join(o, ", ")))
		}
	}
	sort.Strings(conflicts)
	return conflicts, nil
}

func usage() {
	fmt.Fprintf(os.Stderr, "%s\n\n%s\n", i18n.T(uiLang, "cli.usage.header"), i18n.T(uiLang, "cli.usage.usage"))
	fmt.Fprint(os.Stderr, `Startup:
  createcode                               start: choose CLI or GUI (server auto-start)
  createcode start [--cli|--gui]           same choice without the prompt
  createcode chat                          CLI conversation in the current folder (in-process)
  createcode chat --server URL             CLI conversation through a running server
  createcode serve --addr 127.0.0.1:8090   start the local HTTP API (local token auto-generated)
  createcode-desktop.exe                   open the desktop GUI (local token auto-detected)
  scripts/Start-CreateCode.ps1             packaged launcher (CLI or GUI)
  start-createcode.ps1 [-Browser]          development launcher (server + GUI for this tree)
`)
	fmt.Fprintf(os.Stderr, `  createcode run [flags] "<prompt>"   send a prompt (tools enabled, persisted)
  createcode plan <sessionID> [--json] | plan approve|revise|reject <sessionID> [--comment TEXT] [--json]  review and decide the session plan
  createcode chat [flags]             interactive session (REPL)
  createcode sessions                 list saved sessions
  createcode sessions search <query> [--all] [--limit N] [--json]  search session titles and messages
  createcode projects [add <path> [--name N] | rm <path> | fav [--off] <path>]  list/manage projects
  createcode reconcile                mark runs with expired leases as interrupted
  createcode orphans                  list interrupted (unknown) runs (read-only)
  createcode audit [--limit N] [--session ID] [--json]  operation log: tool intents and recent runs
  createcode export <sessionID> [file]  print a session as JSON (or write to <file>)
  createcode import <file.json>       import a session JSON
  createcode share create <sessionID> [--ttl 7d] | list | revoke <token>  create/list/revoke read-only share links
  createcode backup <file>            write and verify a consistent DB backup
	createcode storage                  show database size and counts (read-only)
	createcode migrate [--apply]        show schema state; --apply runs manual migrations after a verified backup
  createcode usage [--session ID] [--since 7d] [--json]  show token usage, runs and estimated cost (per session or all)
  createcode plugins                  list plugin tools (.createcode/plugins.json)
  createcode plugin search [query] | install <id> [--force] | enable <id> | disable <id> | remove <id> | list | show [name] | trust <name> [--digest SHA256] | untrust <name>  manage catalog plugins (~/.createcode/plugins)
  createcode search "<query>" [--session ID] [--role ROLE] [--since DUR|DATE] [--limit N] [--json]  search messages across sessions
  createcode search test <query> [--limit N] [--provider NAME]  run one web search with the configured provider
  createcode tools list [--json]     list available tools and their source (builtin, search:<provider>, tools.json)
  createcode template list|show <name>|path [--cwd DIR]  manage reusable task templates
  createcode workflow list|show <name>|save <name> <step>...|rm <name>|run <name> [--cwd DIR] [--dry-run] [--yes]  save and replay command sequences
  createcode memory [show [--all] | add <text> | import <file.md> | decisions add <text> | feedback add <text> | path] [--scope global|project|session] [--session ID] [--cwd DIR]  view or add notes (auto-loaded into runs)
  createcode logs [--session ID] [--tail N] [--since 1h] [--json] [--follow]  show run, intent, job and approval audit events
  createcode opinion --model M1 --model M2 ... [--system S] [--cwd DIR] [--profile NAME] [--json] "<prompt>"  ask the same prompt to several models
  createcode support-bundle [--cwd DIR] [--out DIR] [--json]  write a diagnostics bundle (no secrets)
  createcode model [<sessionID>] [provider/model] [--json]  show or set a session's model
  createcode models [--cwd DIR]       list supported models and their status
  createcode worktree create|list|remove <name>  manage isolated git worktrees
  createcode parallel --tasks <file.json> [--max N] [--yes] [--json]  run a task DAG in parallel
  createcode agents [list [--cwd DIR] | add --name N [--model M] [--cwd D] [--mode M] [--system T] | rm <name> | dup <src> <dst>]  (model defaults to the conversation model)
  createcode stop <runID> | --session <S>  cancel a live run in this process
  createcode queue [run]              list work-queue jobs (run drains queued jobs)
  createcode status [--session S | --run ID]  show runs, jobs and live state
  createcode verify [--cwd DIR]       run the configured verification command
  createcode changes <sessionID>      list files changed by a session
  createcode revert <sessionID>       undo a session's file edits
  createcode rewind --session <id> --message <seq> [--cwd DIR] [--no-files] [--dry-run]  rewind a session to a message
  createcode history <path> [--session ID] [--limit N] [--json] [--restore <index|hash> [--yes]]  show/restore a file's checkpoint history
  createcode diff [--cwd DIR]         show the workspace git diff
  createcode commit -m MESSAGE [--cwd DIR] [--json]  commit workspace changes
  createcode init [--cwd DIR] [--provider NAME] [--api-key-env ENV] [--model NAME] [--yes] [--force] [--verify] [--json]  first-run setup: environment, provider, model (keys never come from flags)
  createcode provider setup [PROVIDER]  choose a provider and save its API key without echoing it
  createcode onboard [--cwd DIR] [--json]  quick scaffold check: .createcode and next steps
  createcode config [--profile NAME]  show resolved configuration (no secrets)
  createcode config set KEY VALUE | unset KEY | path  manage the user-level config (default ~/.createcode/config)
  createcode config validate          validate the merged tools.json (no secrets printed)
  createcode keymap list [--cwd DIR] [--json]  list resolved key bindings (user > project > default)
  createcode keymap set <id> <key> [--cwd DIR]  set a user-level binding (e.g. palette.open ctrl+shift+p)
  createcode keymap reset             remove the user-level keymap (~/.createcode/keymap.json)
  createcode keymap validate [--cwd DIR]  validate user/project keymap files and resolution
  createcode auth set [NAME] VALUE | list | remove [NAME]  manage stored API credentials (set VALUE may enter shell history)
  createcode env [--cwd DIR] [--profile NAME] [--show-secrets]  show project-configured environment variables (env.* keys)
  createcode devserver [--cwd DIR] [--json] [--serve] [--allow-untrusted] [--preview] [--port N] [--timeout SEC]  detect/start dev server (config dev.command/dev.port override detection); --serve refuses an untrusted folder unless --allow-untrusted; --preview waits for the URL
  createcode setup [--cwd DIR] [--json] [--run] [--yes]  detect/run project environment setup
  createcode isolate [--cwd DIR] [--name NAME] [--keep] [--allow-read-dir DIR]... -- <command>  run in a Windows AppContainer clone (or worktree)
  createcode sandbox list|run --profile <name> -- <command>  list/run commands under an OS sandbox profile (~/.createcode/sandbox.json)
  createcode serve [--addr HOST:PORT] [--pipe PATH] [--web] [--tailscale] [--max N] [--watch DIR]  start API (default 127.0.0.1:8090; HTTP needs token; Windows pipe is per-user)
  createcode pair [--addr HOST:PORT]  request a one-time web pairing URL and QR from a running server
  createcode app-server [--model NAME]  JSON-RPC 2.0 app-server on stdin/stdout (ACP-style, one message per line)
  createcode schedule --at <time> [--session ID] [--mode plan] --prompt "..."
  createcode scheduled                list pending scheduled prompts
  createcode unschedule <id>          cancel a scheduled prompt
  createcode run-due                  run scheduled prompts that are due
  createcode doctor                   check config, database, provider reachability
  createcode gh <args...>             run the GitHub CLI in the workspace
  createcode gate list|show <id>|record <id> [--cmd CMD] [--note TEXT]  inspect G-PB gates and append same-HEAD evidence (docs/gates/<id>.json)
  createcode github handle <event.json> [--repo-root DIR] [--yes] [--json] [--timeout DUR]  run a @createcode/@cc mention event
  createcode ci [--branch B] [--repo O/R] [--limit N] [--json] [--watch]  show recent CI runs
  createcode issue list|view <n> [--repo O/R] [--state S] [--json] [--prompt]  fetch GitHub issues as tasks
  createcode pr list|view <n>|review <n>|fix <n>|create [flags]  list/view/review/fix/create PRs (create needs --yes)
  createcode fork <sessionID>         duplicate a session
  createcode rename <sessionID> <title>  rename a session
  createcode pin [--off] <sessionID>   pin (or unpin) a session; pinned sessions sort first
  createcode archive [--off] <sessionID>  archive (or restore) a session; hidden from the session list
  createcode archived                 list archived sessions
  createcode delete <sessionID> [--trash]  delete a session and its messages (--trash = move to trash)
  createcode trash [list | restore <id> | empty [--yes]]  view/restore/empty trashed sessions
  createcode purge --older-than DAYS --yes  delete sessions not updated in DAYS days
  createcode housekeep [--dry-run] [--yes]  prune bgjobs, shares, knowledge indexes, audit logs and the update cache
  createcode version [--json | --check]  print version or check for updates (CREATECODE_UPDATE_URL)
  createcode update [--check] [--force] [--dir DIR] [--url URL] [--json]  download and install the latest release (GitHub by default)
  createcode help                     show this help

run flags:
  --yes            auto-approve tool calls (write/edit/bash)
  --yolo           approve everything except deny-list matches (bypass mode)
  --cwd DIR        workspace root (default: current directory)
  --add-dir DIR    allow absolute paths under DIR as well (repeatable)
  --session ID     continue an existing session
  --mode MODE      build (default) | plan | ask | architect (plan/ask/architect
                   block code edits; plan may write Markdown plans/notes with
                   plan_write and submit_plan; act/code are aliases of build)
  --force-plan     run build even when the session plan is not approved (logs a
                   warning; the approval gate is otherwise fail-closed)
  --model NAME     override the model
  --system TEXT    system prompt (overrides the mode's default prompt)
  --agent NAME     use a saved agent's model/cwd/mode/system as defaults
  --profile NAME   apply the config profile profile.<NAME>.* from config files
  --goal TEXT      objective included in the first message and the run ledger
  --done CMD       completion condition: CMD must exit 0 (run only)
  --audit FILE|JSON  independent completion audit spec (run only; .json or .yaml)
  --audit-cmd CMD  extra audit check that must exit 0 (repeatable; run only)
                   without an audit spec --done still runs, but a one-line
                   "audit undefined" warning is printed (not independently verified)
  --max-turns N    max agent turns for auto-continue (run only; default 1)
  --auto-continue  nudge the model to keep working when it stops without DONE
                   (run only; default off, also CREATECODE_AUTO_CONTINUE=1)
  --template NAME  load a reusable template and use it as the prompt
  --var k=v        set a template variable (repeatable; requires --template)
  --include FILE   attach an external file to the prompt (repeatable)
  --image FILE     attach an image to the prompt (repeatable; png/jpeg/webp/gif,
                   PNG/JPEG over 1568px on the long edge are resized)
  --search NAME    override the tools.json web search provider for this run
  --no-search      disable web search for this run
  --auto-commit    commit agent changes after a successful run

chat flags:
  --profile NAME   apply the config profile profile.<NAME>.* from config files
  --goal TEXT      objective included in the first message
  --image FILE     attach an image to the first message (repeatable)

interactive chat:
  /help             list commands and keys
  /model [name|id]  switch model (no argument opens the picker)
  /mode [name]      build | plan | ask | architect (Shift+Tab cycles)
  /sessions [id]    resume a session (Ctrl+S opens the picker)
  /new /clear       start a new session
  /rename <title>   rename the current session
  /status           model, mode, cwd and token usage
  /update [install] check for updates (install: download and replace binaries)
  /compact          compact the conversation now
  /export [file]    write the session JSON
  /exit /quit       exit
  Keys: Enter send · Ctrl+J newline · ↑/↓ history · Tab complete
        Alt+P model · Ctrl+S sessions · Esc clear · Ctrl+C ×2 exit

configuration (environment):
  CREATECODE_BASE_URL   default %s
  CREATECODE_API_KEY    optional; saved keys are used automatically
  CREATECODE_MODEL      default %s
  CREATECODE_PROFILE    config profile to apply (also settable in config files)
  CREATECODE_USER_CONFIG    user-level config file (default ~/.createcode/config)
  CREATECODE_DB         session database (default ~/.createcode/createcode.db)
  CREATECODE_VERIFY     verification command for the verify tool
  CREATECODE_SERVE_TOKEN / CREATECODE_TOKEN  optional bearer override; loopback servers auto-save ~/.createcode/serve-token
  CREATECODE_BUDGET     token usage stop threshold (0/empty = unlimited; one response may exceed it; also budget.tokens)
  CREATECODE_STEPS      executed-tool and agent-turn cap (0/empty = default; also budget.steps)
  CREATECODE_FALLBACK_MODEL   model to retry with once if the primary errors
  CREATECODE_COMPACT    compact history above this many messages (default 60, 0=off)
  CREATECODE_IMAGE_MAX_DIM   image long-edge cap before upload (default 1568, 0=off)
  CREATECODE_AUTO_CONTINUE      enable idle auto-continue nudges (1/0; default off)
  CREATECODE_AUTO_CONTINUE_MAX  max consecutive nudges before stopping (default 3)
  CREATECODE_APPROVAL_MODE  ask (default) | classify | bypass (bypass = --yolo, deny list still wins)
  CREATECODE_APPROVAL_LOG   approval audit log (default ~/.createcode/audit/approvals.log)
  CREATECODE_SECRETS        credential store (default ~/.createcode/secrets.json)
  CREATECODE_SECRETS_LOG    secret-store audit log (default ~/.createcode/audit/secrets.log)
  CREATECODE_SECRETS_BACKEND  where a new store's master key goes: auto (default) | file | wincred | dpapi-file | keychain | secret-service
  CREATECODE_PLUGIN_CATALOG   remote plugin catalog URL (JSON, 1 MiB limit, 10s timeout)
  CREATECODE_PLUGIN_HOME      plugin market directory (default ~/.createcode/plugins)
`, config.DefaultBaseURL, config.DefaultModel)
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, i18n.T(uiLang, "cli.usage.language"))
	fmt.Fprintln(os.Stderr, i18n.T(uiLang, "cli.usage.lang"))
	fmt.Fprintln(os.Stderr)
	fmt.Fprintln(os.Stderr, i18n.T(uiLang, "cli.usage.license"))
}
