package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

const schemaVersion = 1

const (
	statusPassed     = "passed"
	statusFailed     = "failed"
	statusIncomplete = "incomplete"
)

type stepDef struct {
	name    string
	kind    string
	command string
	args    []string
	dir     string
	env     []string
	retry   bool
}

type jobDef struct {
	id    string
	title string
	steps []stepDef
}

type stepReport struct {
	Name     string  `json:"name"`
	Command  string  `json:"command"`
	ExitCode int     `json:"exitCode"`
	Seconds  float64 `json:"seconds"`
	Skipped  bool    `json:"skipped"`
	Flaky    bool    `json:"flaky,omitempty"`
	Note     string  `json:"note,omitempty"`
}

type jobReport struct {
	ID            string       `json:"id"`
	Status        string       `json:"status"`
	StartedAtUTC  string       `json:"startedAtUtc"`
	FinishedAtUTC string       `json:"finishedAtUtc"`
	Seconds       float64      `json:"seconds"`
	Flaky         bool         `json:"flaky,omitempty"`
	Steps         []stepReport `json:"steps"`
}

type flakyPackage struct {
	Package    string   `json:"package"`
	Tests      []string `json:"tests"`
	FirstError string   `json:"firstError"`
}

type report struct {
	SchemaVersion int            `json:"schemaVersion"`
	StartedAtUTC  string         `json:"startedAtUtc"`
	FinishedAtUTC string         `json:"finishedAtUtc"`
	Commit        string         `json:"commit"`
	Dirty         bool           `json:"dirty"`
	Result        string         `json:"result"`
	Error         string         `json:"error,omitempty"`
	Flaky         bool           `json:"flaky,omitempty"`
	FlakyPackages []flakyPackage `json:"flakyPackages"`
	Jobs          []jobReport    `json:"jobs"`
}

type runState struct {
	root         string
	logsDir      string
	timeout      time.Duration
	npmInstalled bool
	retry        bool
}

func main() {
	list := flag.Bool("list", false, "list jobs and their steps")
	jobsFlag := flag.String("jobs", "", "comma-separated job ids (go,desktop,frontend,safety)")
	reportPath := flag.String("report", "ci-report.json", "path of the JSON report")
	logsDir := flag.String("logs", ".ci-logs", "directory for per-job step logs")
	keepGoing := flag.Bool("keep-going", false, "continue with later steps and jobs after a failure")
	timeout := flag.Duration("timeout", 30*time.Minute, "per-step timeout (0 disables)")
	requireClean := flag.Bool("require-clean", false, "fail unless the tree is clean and HEAD is known")
	noRetry := flag.Bool("no-retry", false, "disable the single retry of failed go test packages")
	flag.Parse()

	defs := jobDefs()
	if *list {
		printList(defs)
		return
	}

	root, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	rep := report{
		SchemaVersion: schemaVersion,
		StartedAtUTC:  nowUTC(),
		Commit:        gitOutput(root, "rev-parse", "HEAD"),
		FlakyPackages: []flakyPackage{},
		Jobs:          []jobReport{},
	}
	rep.Dirty = gitDirty(root)

	selected, err := selectJobs(defs, *jobsFlag)
	if err != nil {
		rep.Result = statusFailed
		rep.Error = err.Error()
		rep.FinishedAtUTC = nowUTC()
		if err := writeReport(*reportPath, rep); err != nil {
			fmt.Fprintln(os.Stderr, err)
		}
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}

	state := &runState{root: root, logsDir: *logsDir, timeout: *timeout, retry: !*noRetry}
	for _, job := range selected {
		jr, flaky := runJob(job, state, *keepGoing)
		rep.Jobs = append(rep.Jobs, jr)
		rep.FlakyPackages = append(rep.FlakyPackages, flaky...)
		if jr.Status != statusPassed && !*keepGoing {
			break
		}
	}
	if len(rep.FlakyPackages) > 0 {
		rep.Flaky = true
	}

	if *requireClean && (rep.Dirty || rep.Commit == "") {
		rep.Result = statusIncomplete
	} else {
		rep.Result = finalResult(rep.Jobs)
	}
	rep.FinishedAtUTC = nowUTC()
	if err := writeReport(*reportPath, rep); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	printSummary(rep, *reportPath, *logsDir)
	if rep.Result != statusPassed {
		os.Exit(1)
	}
}

func jobDefs() []jobDef {
	frontendNpmCi := stepDef{
		name:    "npm-ci",
		kind:    "npmci",
		command: "npm",
		args:    []string{"ci"},
		dir:     "desktop/frontend",
	}
	return []jobDef{
		{
			id:    "go",
			title: "Go",
			steps: []stepDef{
				{name: "gofmt", kind: "gofmt", command: "gofmt -l .", dir: "."},
				{name: "build", command: "go", args: []string{"build", "./..."}, dir: "."},
				{name: "vet", command: "go", args: []string{"vet", "./..."}, dir: "."},
				{name: "test", kind: "test", command: "go", args: []string{"test", "-count=1", "./..."}, dir: ".", retry: true},
				{name: "test-race", kind: "race", command: "go", args: []string{"test", "-race", "-count=1", "-timeout=1200s", "./..."}, dir: ".", env: []string{"CGO_ENABLED=1"}, retry: true},
			},
		},
		{
			id:    "desktop",
			title: "Desktop (Windows)",
			steps: []stepDef{
				frontendNpmCi,
				{name: "frontend-build", command: "npm", args: []string{"run", "build"}, dir: "desktop/frontend"},
				{name: "gofmt", kind: "gofmt", command: "gofmt -l .", dir: "desktop"},
				{name: "build", command: "go", args: []string{"build", "./..."}, dir: "desktop"},
				{name: "vet", command: "go", args: []string{"vet", "./..."}, dir: "desktop"},
				{name: "test", command: "go", args: []string{"test", "-count=1", "./..."}, dir: "desktop"},
				{name: "windows-exe", kind: "exe", command: "go build -o <tempdir>/createcode-desktop.exe .", dir: "desktop"},
			},
		},
		{
			id:    "frontend",
			title: "Frontend",
			steps: []stepDef{
				{
					name:    "npm-ci",
					kind:    "npmci",
					command: "npm",
					args:    []string{"ci"},
					dir:     "desktop/frontend",
				},
				{name: "test", command: "npm", args: []string{"test"}, dir: "desktop/frontend"},
				{name: "build", command: "npm", args: []string{"run", "build"}, dir: "desktop/frontend"},
				{name: "check", command: "npm", args: []string{"run", "check"}, dir: "desktop/frontend"},
			},
		},
		{
			id:    "safety",
			title: "Isolated Safety Regression",
			steps: []stepDef{
				{
					name:    "go-test",
					command: "go",
					args:    []string{"test", "-count=1", "./internal/session", "./internal/terminal", "./internal/gitops", "./internal/approval", "./internal/run"},
					dir:     ".",
				},
				{
					name:    "npm-ci",
					kind:    "npmci",
					command: "npm",
					args:    []string{"ci"},
					dir:     "desktop/frontend",
				},
				{
					name:    "safety-tests",
					command: "npx",
					args: []string{
						"tsx", "--test", "--test-concurrency=1",
						"src/newSectionApp.test.tsx",
						"src/state.test.ts",
						"src/features/workspace/newSectionRecovery.test.ts",
						"src/features/workspace/safety.test.ts",
						"src/features/workspace/shell-input-remount.test.ts",
						"src/features/workspace/connection-status.test.ts",
						"src/features/workspace/api-failures.test.ts",
						"src/features/workspace/workspace-save.test.ts",
						"src/features/settings/SessionManagement.test.tsx",
					},
					dir: "desktop/frontend",
				},
			},
		},
	}
}

func selectJobs(defs []jobDef, csv string) ([]jobDef, error) {
	if strings.TrimSpace(csv) == "" {
		return defs, nil
	}
	want := map[string]bool{}
	for _, part := range strings.Split(csv, ",") {
		id := strings.ToLower(strings.TrimSpace(part))
		if id == "" {
			continue
		}
		want[id] = true
	}
	known := map[string]bool{}
	for _, def := range defs {
		known[def.id] = true
	}
	var unknown []string
	for id := range want {
		if !known[id] {
			unknown = append(unknown, id)
		}
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		return nil, fmt.Errorf("unknown job(s): %s (valid: go, desktop, frontend, safety)", strings.Join(unknown, ", "))
	}
	var selected []jobDef
	for _, def := range defs {
		if want[def.id] {
			selected = append(selected, def)
		}
	}
	return selected, nil
}

func runJob(job jobDef, st *runState, keepGoing bool) (jobReport, []flakyPackage) {
	start := time.Now()
	jr := jobReport{
		ID:           job.id,
		StartedAtUTC: start.UTC().Format(time.RFC3339),
		Steps:        []stepReport{},
	}
	var flaky []flakyPackage
	jobLogDir := filepath.Join(st.logsDir, job.id)
	if err := os.MkdirAll(jobLogDir, 0o755); err != nil {
		jr.Status = statusFailed
		jr.Seconds = secondsSince(start)
		jr.FinishedAtUTC = nowUTC()
		fmt.Fprintf(os.Stderr, "[%s] cannot create log directory: %v\n", job.id, err)
		return jr, nil
	}

	status := statusPassed
	for i, sd := range job.steps {
		sr, hardSkip := runStep(sd, i, st, jobLogDir)
		if sr.ExitCode != 0 && sd.retry && st.retry {
			retried, retrySeconds, attempted := retryFailedPackages(sd, i, st, jobLogDir)
			sr.Seconds += retrySeconds
			if len(retried) > 0 {
				sr.ExitCode = 0
				sr.Flaky = true
				sr.Note = "flaky: passed after retrying " + retriedPackages(retried)
				jr.Flaky = true
				flaky = append(flaky, retried...)
			} else if attempted {
				sr.Note = "retry failed: package(s) still failing"
			}
		}
		jr.Steps = append(jr.Steps, sr)
		fmt.Printf("[%s] %-16s %s\n", job.id, sd.name, stepSummary(sr))
		if hardSkip {
			if status == statusPassed {
				status = statusIncomplete
			}
			if !keepGoing {
				break
			}
			continue
		}
		if sr.ExitCode != 0 {
			status = statusFailed
			if !keepGoing {
				break
			}
		}
	}
	jr.Status = status
	jr.Seconds = secondsSince(start)
	jr.FinishedAtUTC = nowUTC()
	return jr, flaky
}

func runStep(sd stepDef, index int, st *runState, jobLogDir string) (stepReport, bool) {
	display := stepCommand(sd)
	if sd.kind == "npmci" && st.npmInstalled {
		sr := stepReport{
			Name:    sd.name,
			Command: display,
			Skipped: true,
			Note:    "reused: npm ci already ran in this CI invocation",
		}
		writeNoteLog(jobLogDir, index, sd.name, sr.Note)
		return sr, false
	}
	if sd.kind == "race" {
		if _, err := resolveCommand("gcc"); err != nil {
			sr := stepReport{
				Name:    sd.name,
				Command: display,
				Skipped: true,
				Note:    "gcc not found; go test -race requires CGO_ENABLED=1 and a C compiler",
			}
			writeNoteLog(jobLogDir, index, sd.name, sr.Note)
			return sr, true
		}
	}

	start := time.Now()
	var (
		exit int
		err  error
	)
	switch sd.kind {
	case "gofmt":
		exit, err = runGofmt(st.root, sd, index, st, jobLogDir)
	case "exe":
		exit, err = runExe(st.root, sd, index, st, jobLogDir)
	default:
		exit, err = runCommand(st.root, sd, index, st, jobLogDir, display)
	}

	sr := stepReport{
		Name:     sd.name,
		Command:  display,
		ExitCode: exit,
		Seconds:  secondsSince(start),
	}
	if exit == 0 && sd.kind == "npmci" {
		st.npmInstalled = true
	}
	if exit == -1 {
		sr.Skipped = true
		if err != nil {
			sr.Note = err.Error()
		} else {
			sr.Note = "command could not be started"
		}
		return sr, true
	}
	return sr, false
}

func runCommand(root string, sd stepDef, index int, st *runState, jobLogDir, display string) (int, error) {
	logPath := stepLogPath(jobLogDir, index, sd.name)
	f, err := os.Create(logPath)
	if err != nil {
		return -1, err
	}
	defer f.Close()
	return runProcess(root, st, f, sd.dir, sd.command, sd.args, sd.env, display)
}

func runProcess(root string, st *runState, out io.Writer, dir, command string, args, env []string, display string) (int, error) {
	fmt.Fprintf(out, "$ %s\n\n", display)

	resolved, err := resolveCommand(command)
	if err != nil {
		fmt.Fprintf(out, "%v\n", err)
		return -1, err
	}
	ctx, cancel := commandContext(st)
	defer cancel()
	cmd := exec.CommandContext(ctx, resolved, args...)
	cmd.Dir = filepath.Join(root, filepath.FromSlash(dir))
	cmd.Stdout = out
	cmd.Stderr = out
	if len(env) > 0 {
		cmd.Env = append(os.Environ(), env...)
	}
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			fmt.Fprintf(out, "timed out after %s\n", st.timeout)
			return 124, nil
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), nil
		}
		fmt.Fprintf(out, "%v\n", err)
		return -1, err
	}
	return 0, nil
}

func retryFailedPackages(sd stepDef, index int, st *runState, jobLogDir string) ([]flakyPackage, float64, bool) {
	logPath := stepLogPath(jobLogDir, index, sd.name)
	data, err := os.ReadFile(logPath)
	if err != nil {
		return nil, 0, false
	}
	failed := parseFailedPackages(string(data))
	if len(failed) == 0 {
		return nil, 0, false
	}
	f, err := os.OpenFile(logPath, os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, 0, false
	}
	defer f.Close()

	start := time.Now()
	fmt.Fprintf(f, "\n--- retry: %d package(s), one attempt each ---\n", len(failed))
	failedAgain := false
	for _, fp := range failed {
		args := retryTestArgs(sd, fp.Package)
		display := "go " + strings.Join(args, " ")
		exit, runErr := runProcess(st.root, st, f, sd.dir, "go", args, sd.env, display)
		if runErr != nil || exit != 0 {
			fmt.Fprintf(f, "retry failed: %s (exit=%d)\n", fp.Package, exit)
			failedAgain = true
		}
	}
	if failedAgain {
		return nil, secondsSince(start), true
	}
	return failed, secondsSince(start), true
}

func retryTestArgs(sd stepDef, pkg string) []string {
	args := []string{"test", pkg, "-count=1"}
	if sd.kind == "race" {
		args = append(args, "-race", "-timeout=1200s")
	}
	return args
}

func retriedPackages(pkgs []flakyPackage) string {
	names := make([]string, 0, len(pkgs))
	for _, pkg := range pkgs {
		names = append(names, pkg.Package)
	}
	return strings.Join(names, ", ")
}

func parseFailedPackages(output string) []flakyPackage {
	lines := strings.Split(strings.ReplaceAll(output, "\r\n", "\n"), "\n")
	var result []flakyPackage
	seen := map[string]int{}
	var tests []string
	var firstError string
	flush := func(pkg string) {
		tests = dedupeStrings(tests)
		errText := firstError
		if errText == "" {
			if len(tests) > 0 {
				errText = "test failed: " + strings.Join(tests, ", ")
			} else {
				errText = "package failed"
			}
		}
		if i, ok := seen[pkg]; ok {
			result[i].Tests = dedupeStrings(append(result[i].Tests, tests...))
			if result[i].FirstError == "" {
				result[i].FirstError = errText
			}
		} else {
			seen[pkg] = len(result)
			result = append(result, flakyPackage{Package: pkg, Tests: tests, FirstError: errText})
		}
		tests = nil
		firstError = ""
	}
	for _, raw := range lines {
		line := strings.TrimSpace(raw)
		if line == "" {
			continue
		}
		if name, ok := failedTestName(line); ok {
			tests = append(tests, name)
			continue
		}
		if pkg := failedPackage(line); pkg != "" {
			flush(pkg)
			continue
		}
		if strings.HasPrefix(line, "# ") {
			if firstError == "" || strings.HasPrefix(firstError, "# ") {
				firstError = line
			}
			continue
		}
		if strings.Contains(line, ".go:") && (firstError == "" || strings.HasPrefix(firstError, "# ")) {
			firstError = line
		}
	}
	return result
}

func failedTestName(line string) (string, bool) {
	const prefix = "--- FAIL: "
	if !strings.HasPrefix(line, prefix) {
		return "", false
	}
	name := strings.TrimSpace(strings.TrimPrefix(line, prefix))
	if i := strings.LastIndex(name, " ("); i >= 0 {
		name = strings.TrimSpace(name[:i])
	}
	if name == "" {
		return "", false
	}
	return name, true
}

func failedPackage(line string) string {
	fields := strings.Fields(line)
	if len(fields) < 2 || fields[0] != "FAIL" {
		return ""
	}
	pkg := fields[1]
	if pkg == "FAIL" || pkg == "ok" || pkg == "?" || strings.HasPrefix(pkg, "#") || strings.HasPrefix(pkg, "[") {
		return ""
	}
	return pkg
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" || seen[s] {
			continue
		}
		seen[s] = true
		out = append(out, s)
	}
	return out
}

func commandContext(st *runState) (context.Context, context.CancelFunc) {
	if st.timeout <= 0 {
		return context.Background(), func() {}
	}
	return context.WithTimeout(context.Background(), st.timeout)
}

func runGofmt(root string, sd stepDef, index int, st *runState, jobLogDir string) (int, error) {
	logPath := stepLogPath(jobLogDir, index, sd.name)
	f, err := os.Create(logPath)
	if err != nil {
		return -1, err
	}
	defer f.Close()
	fmt.Fprintf(f, "$ %s (line endings normalized for comparison)\n\n", sd.command)

	gofmtPath, err := resolveCommand("gofmt")
	if err != nil {
		fmt.Fprintf(f, "%v\n", err)
		return -1, err
	}
	base := filepath.Join(root, filepath.FromSlash(sd.dir))
	var files []string
	walkErr := filepath.WalkDir(base, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			switch d.Name() {
			case ".git", "node_modules", "vendor", ".ci-logs", "work":
				return filepath.SkipDir
			}
			return nil
		}
		if strings.EqualFold(filepath.Ext(path), ".go") {
			files = append(files, path)
		}
		return nil
	})
	if walkErr != nil {
		fmt.Fprintf(f, "walk failed: %v\n", walkErr)
		return -1, walkErr
	}
	sort.Strings(files)

	var unformatted []string
	for _, path := range files {
		data, err := os.ReadFile(path)
		if err != nil {
			fmt.Fprintf(f, "%s: %v\n", path, err)
			return -1, err
		}
		normalized := bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		cmd := exec.Command(gofmtPath)
		cmd.Dir = root
		cmd.Stdin = bytes.NewReader(normalized)
		var out bytes.Buffer
		var errBuf bytes.Buffer
		cmd.Stdout = &out
		cmd.Stderr = &errBuf
		if err := cmd.Run(); err != nil {
			fmt.Fprintf(f, "%s: %v\n%s", path, err, errBuf.String())
			return -1, err
		}
		if !bytes.Equal(normalized, out.Bytes()) {
			rel, relErr := filepath.Rel(root, path)
			if relErr != nil {
				rel = path
			}
			unformatted = append(unformatted, rel)
		}
	}
	if len(unformatted) > 0 {
		fmt.Fprintf(f, "gofmt found unformatted files:\n")
		for _, path := range unformatted {
			fmt.Fprintf(f, "%s\n", path)
		}
		return 1, nil
	}
	fmt.Fprintf(f, "ok (%d files)\n", len(files))
	return 0, nil
}

func runExe(root string, sd stepDef, index int, st *runState, jobLogDir string) (int, error) {
	logPath := stepLogPath(jobLogDir, index, sd.name)
	f, err := os.Create(logPath)
	if err != nil {
		return -1, err
	}
	defer f.Close()

	tmp, err := os.MkdirTemp("", "createcode-ci-desktop-")
	if err != nil {
		fmt.Fprintf(f, "%v\n", err)
		return -1, err
	}
	defer os.RemoveAll(tmp)
	out := filepath.Join(tmp, "createcode-desktop.exe")
	display := fmt.Sprintf("go build -o %s .", out)
	fmt.Fprintf(f, "$ %s\n\n", display)

	goPath, err := resolveCommand("go")
	if err != nil {
		fmt.Fprintf(f, "%v\n", err)
		return -1, err
	}
	ctx, cancel := commandContext(st)
	defer cancel()
	cmd := exec.CommandContext(ctx, goPath, "build", "-o", out, ".")
	cmd.Dir = filepath.Join(root, filepath.FromSlash(sd.dir))
	cmd.Stdout = f
	cmd.Stderr = f
	if err := cmd.Run(); err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			fmt.Fprintf(f, "timed out after %s\n", st.timeout)
			return 124, nil
		}
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			return exitErr.ExitCode(), nil
		}
		fmt.Fprintf(f, "%v\n", err)
		return -1, err
	}
	return 0, nil
}

func writeNoteLog(jobLogDir string, index int, name, note string) {
	f, err := os.Create(stepLogPath(jobLogDir, index, name))
	if err != nil {
		return
	}
	defer f.Close()
	fmt.Fprintf(f, "skipped: %s\n", note)
}

func stepLogPath(jobLogDir string, index int, name string) string {
	return filepath.Join(jobLogDir, fmt.Sprintf("%02d-%s.log", index+1, slug(name)))
}

func slug(name string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(name) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
		} else {
			b.WriteByte('-')
		}
	}
	s := strings.Trim(b.String(), "-")
	if s == "" {
		return "step"
	}
	return s
}

func stepCommand(sd stepDef) string {
	if sd.kind == "gofmt" || sd.kind == "exe" {
		return sd.command
	}
	parts := append([]string{sd.command}, sd.args...)
	return strings.Join(parts, " ")
}

func stepSummary(sr stepReport) string {
	if sr.Skipped {
		if sr.Note != "" {
			return fmt.Sprintf("skipped (%.2fs) - %s", sr.Seconds, sr.Note)
		}
		return fmt.Sprintf("skipped (%.2fs)", sr.Seconds)
	}
	return fmt.Sprintf("exit=%d (%.2fs)", sr.ExitCode, sr.Seconds)
}

func finalResult(jobs []jobReport) string {
	if len(jobs) == 0 {
		return statusFailed
	}
	result := statusPassed
	for _, jr := range jobs {
		switch jr.Status {
		case statusFailed:
			return statusFailed
		case statusIncomplete:
			result = statusIncomplete
		}
	}
	return result
}

func writeReport(path string, rep report) error {
	dir := filepath.Dir(path)
	if dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	data, err := json.MarshalIndent(rep, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if err := os.WriteFile(path, data, 0o644); err != nil {
		return err
	}
	return nil
}

func printList(defs []jobDef) {
	for _, job := range defs {
		fmt.Printf("%s\t%s\n", job.id, job.title)
		for _, sd := range job.steps {
			note := ""
			if sd.kind == "npmci" {
				note = " (shared, runs once per invocation)"
			}
			fmt.Printf("  %s\t%s%s\n", sd.name, stepCommand(sd), note)
		}
	}
}

func printSummary(rep report, reportPath, logsDir string) {
	fmt.Println()
	for _, jr := range rep.Jobs {
		fmt.Printf("%-8s %-10s %.2fs\n", jr.ID, jr.Status, jr.Seconds)
	}
	fmt.Printf("result: %s\n", rep.Result)
	fmt.Printf("report: %s\n", reportPath)
	fmt.Printf("logs:   %s\n", logsDir)
}

func gitOutput(root string, args ...string) string {
	cmd := exec.Command("git", args...)
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(out))
}

func gitDirty(root string) bool {
	cmd := exec.Command("git", "status", "--porcelain")
	cmd.Dir = root
	out, err := cmd.Output()
	if err != nil {
		return true
	}
	return strings.TrimSpace(string(out)) != ""
}

func resolveCommand(name string) (string, error) {
	if runtime.GOOS == "windows" && filepath.Ext(name) == "" {
		for _, candidate := range []string{name + ".cmd", name + ".exe", name + ".bat", name} {
			if path, err := exec.LookPath(candidate); err == nil {
				return path, nil
			}
		}
		return "", fmt.Errorf("command not found: %s", name)
	}
	path, err := exec.LookPath(name)
	if err != nil {
		return "", fmt.Errorf("command not found: %s", name)
	}
	return path, nil
}

func nowUTC() string {
	return time.Now().UTC().Format(time.RFC3339)
}

func secondsSince(start time.Time) float64 {
	return float64(time.Since(start).Milliseconds()) / 1000
}
