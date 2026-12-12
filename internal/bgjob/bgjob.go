package bgjob

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Status string

const (
	StatusRunning Status = "running"
	StatusExited  Status = "exited"
	StatusFailed  Status = "failed"
	StatusTimeout Status = "timeout"
	StatusKilled  Status = "killed"
)

const (
	defaultMax   = 4
	defaultTail  = 20
	maxTail      = 1000
	maxTimeout   = 24 * time.Hour
	maxTailBytes = 1 << 20
)

var (
	ErrNotFound = errors.New("background job not found")
	ErrLimit    = errors.New("background job limit reached")
)

type Job struct {
	ID         string    `json:"id"`
	Command    string    `json:"command"`
	Args       []string  `json:"args,omitempty"`
	Cwd        string    `json:"cwd"`
	PID        int       `json:"pid"`
	ProcStart  string    `json:"-"`
	Status     Status    `json:"status"`
	ExitCode   *int      `json:"exit_code"`
	ElapsedSec float64   `json:"elapsed_sec"`
	TimeoutSec int       `json:"timeout_sec,omitempty"`
	StartedAt  time.Time `json:"started_at"`
}

type StartOptions struct {
	Command string
	Args    []string
	Dir     string
	Env     []string
	Timeout time.Duration
}

type Logs struct {
	ID     string   `json:"id"`
	Stdout []string `json:"stdout"`
	Stderr []string `json:"stderr"`
}

type Manager struct {
	root    string
	rootErr error
	max     int

	mu   sync.Mutex
	jobs map[string]*jobHandle
}

type jobHandle struct {
	dir       string
	pid       int
	procStart string

	mu        sync.Mutex
	finished  bool
	finishing bool
	forced    Status
	timer     *time.Timer
	done      chan struct{}
}

type metaFile struct {
	ID         string    `json:"id"`
	Command    string    `json:"command"`
	Args       []string  `json:"args,omitempty"`
	Cwd        string    `json:"cwd"`
	PID        int       `json:"pid"`
	ProcStart  string    `json:"proc_start,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	TimeoutSec int       `json:"timeout_sec,omitempty"`
}

type exitFile struct {
	Status     Status    `json:"status"`
	ExitCode   *int      `json:"exit_code"`
	FinishedAt time.Time `json:"finished_at"`
}

var (
	defaultOnce    sync.Once
	defaultManager *Manager
)

func Default() *Manager {
	defaultOnce.Do(func() { defaultManager = New("") })
	return defaultManager
}

func DefaultRoot() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".createcode", "bgjobs"), nil
}

func New(root string) *Manager { return newManager(root, limitFromEnv()) }

func NewWithLimit(root string, max int) *Manager {
	if max < 1 {
		max = defaultMax
	}
	return newManager(root, max)
}

func newManager(root string, max int) *Manager {
	m := &Manager{max: max, jobs: map[string]*jobHandle{}}
	if strings.TrimSpace(root) == "" {
		dir, err := DefaultRoot()
		m.root, m.rootErr = dir, err
		return m
	}
	abs, err := filepath.Abs(root)
	m.root, m.rootErr = abs, err
	return m
}

func limitFromEnv() int {
	v := strings.TrimSpace(os.Getenv("CREATECODE_BGJOBS_MAX"))
	if v == "" {
		return defaultMax
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 1 {
		return defaultMax
	}
	return n
}

func (m *Manager) ensureRoot() error {
	if m.rootErr != nil {
		return m.rootErr
	}
	if err := os.MkdirAll(m.root, 0o755); err != nil {
		return fmt.Errorf("create background job dir: %w", err)
	}
	return nil
}

func (m *Manager) Start(opts StartOptions) (*Job, error) {
	if m == nil {
		return nil, errors.New("no background job manager")
	}
	if err := m.ensureRoot(); err != nil {
		return nil, err
	}
	if strings.TrimSpace(opts.Command) == "" {
		return nil, errors.New("background job command is empty")
	}
	if strings.TrimSpace(opts.Dir) == "" {
		return nil, errors.New("background job cwd is empty")
	}
	info, err := os.Stat(opts.Dir)
	if err != nil {
		return nil, fmt.Errorf("background job cwd: %w", err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("background job cwd is not a directory: %s", opts.Dir)
	}
	if opts.Timeout < 0 || opts.Timeout > maxTimeout {
		return nil, fmt.Errorf("background job timeout must be between 0 and %s", maxTimeout)
	}

	id, err := newID()
	if err != nil {
		return nil, fmt.Errorf("generate background job id: %w", err)
	}
	dir := filepath.Join(m.root, id)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("create background job dir: %w", err)
	}
	stdout, err := os.OpenFile(filepath.Join(dir, "stdout.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("open stdout log: %w", err)
	}
	stderr, err := os.OpenFile(filepath.Join(dir, "stderr.log"), os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o644)
	if err != nil {
		_ = stdout.Close()
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("open stderr log: %w", err)
	}
	fail := func(err error) (*Job, error) {
		_ = stdout.Close()
		_ = stderr.Close()
		_ = os.RemoveAll(dir)
		return nil, err
	}

	cmd := exec.Command(opts.Command, opts.Args...)
	cmd.Dir = opts.Dir
	cmd.Env = opts.Env
	cmd.Stdout = stdout
	cmd.Stderr = stderr
	cmd.SysProcAttr = detachAttr()

	startedAt := time.Now()
	m.mu.Lock()
	if running := m.runningLocked(); running >= m.max {
		m.mu.Unlock()
		return fail(fmt.Errorf("%w: %d running, max %d", ErrLimit, running, m.max))
	}
	if err := cmd.Start(); err != nil {
		m.mu.Unlock()
		return fail(fmt.Errorf("start background job: %w", err))
	}
	h := &jobHandle{dir: dir, pid: cmd.Process.Pid, done: make(chan struct{})}
	h.procStart, _ = processStartToken(cmd.Process.Pid)
	m.jobs[id] = h
	m.mu.Unlock()

	meta := metaFile{
		ID:         id,
		Command:    opts.Command,
		Args:       opts.Args,
		Cwd:        opts.Dir,
		PID:        cmd.Process.Pid,
		ProcStart:  h.procStart,
		StartedAt:  startedAt,
		TimeoutSec: int(opts.Timeout / time.Second),
	}
	if err := writeJSON(filepath.Join(dir, "meta.json"), meta); err != nil {
		_ = killTree(cmd.Process.Pid)
		_, _ = cmd.Process.Wait()
		_ = stdout.Close()
		_ = stderr.Close()
		m.mu.Lock()
		delete(m.jobs, id)
		m.mu.Unlock()
		return nil, fmt.Errorf("write background job metadata: %w", err)
	}

	go func() {
		waitErr := cmd.Wait()
		_ = stdout.Close()
		_ = stderr.Close()
		status := StatusExited
		code := 0
		if waitErr != nil {
			status = StatusFailed
			code = -1
			var ee *exec.ExitError
			if errors.As(waitErr, &ee) {
				code = ee.ExitCode()
			}
		}
		_ = h.finish(status, &code)
	}()

	if opts.Timeout > 0 {
		timer := time.AfterFunc(opts.Timeout, func() {
			if h.procStart != "" && !ownsPID(h.pid, h.procStart) {
				return
			}
			if !h.force(StatusTimeout) {
				return
			}
			_ = killTree(h.pid)
			_ = h.finish(StatusTimeout, nil)
		})
		h.setTimer(timer)
	}

	job := &Job{
		ID:         id,
		Command:    opts.Command,
		Args:       opts.Args,
		Cwd:        opts.Dir,
		PID:        cmd.Process.Pid,
		Status:     StatusRunning,
		TimeoutSec: meta.TimeoutSec,
		StartedAt:  startedAt,
	}
	return job, nil
}

func (h *jobHandle) force(status Status) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.finished || h.finishing {
		return false
	}
	h.forced = status
	return true
}

func (h *jobHandle) unforce(status Status) {
	h.mu.Lock()
	if h.forced == status {
		h.forced = ""
	}
	h.mu.Unlock()
}

func (h *jobHandle) setTimer(t *time.Timer) {
	h.mu.Lock()
	if h.finished {
		h.timer = nil
		h.mu.Unlock()
		t.Stop()
		return
	}
	h.timer = t
	h.mu.Unlock()
}

func (h *jobHandle) finish(status Status, code *int) error {
	h.mu.Lock()
	if h.finished || h.finishing {
		done := h.done
		h.mu.Unlock()
		<-done
		return nil
	}
	h.finishing = true
	if h.forced != "" {
		status = h.forced
		code = nil
	}
	timer := h.timer
	h.timer = nil
	h.mu.Unlock()
	if timer != nil {
		timer.Stop()
	}
	err := writeJSON(filepath.Join(h.dir, "exit.json"), exitFile{
		Status:     status,
		ExitCode:   code,
		FinishedAt: time.Now(),
	})
	h.mu.Lock()
	h.finishing = false
	h.finished = true
	close(h.done)
	h.mu.Unlock()
	return err
}

func (m *Manager) Get(id string) (*Job, error) {
	if m == nil {
		return nil, errors.New("no background job manager")
	}
	if err := m.ensureRoot(); err != nil {
		return nil, err
	}
	return m.readJob(id)
}

func (m *Manager) List() ([]*Job, error) {
	if m == nil {
		return nil, errors.New("no background job manager")
	}
	if err := m.ensureRoot(); err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(m.root)
	if err != nil {
		if os.IsNotExist(err) {
			return []*Job{}, nil
		}
		return nil, fmt.Errorf("list background jobs: %w", err)
	}
	jobs := make([]*Job, 0, len(entries))
	for _, entry := range entries {
		if !entry.IsDir() || validID(entry.Name()) != nil {
			continue
		}
		job, err := m.readJob(entry.Name())
		if err != nil {
			continue
		}
		jobs = append(jobs, job)
	}
	sort.Slice(jobs, func(i, j int) bool { return jobs[i].StartedAt.After(jobs[j].StartedAt) })
	return jobs, nil
}

func (m *Manager) Logs(id string, tailLines int) (*Logs, error) {
	if m == nil {
		return nil, errors.New("no background job manager")
	}
	if err := m.ensureRoot(); err != nil {
		return nil, err
	}
	if _, err := m.readJob(id); err != nil {
		return nil, err
	}
	if tailLines <= 0 {
		tailLines = defaultTail
	}
	if tailLines > maxTail {
		tailLines = maxTail
	}
	dir := filepath.Join(m.root, id)
	stdout, err := tailFile(filepath.Join(dir, "stdout.log"), tailLines)
	if err != nil {
		return nil, fmt.Errorf("read stdout log: %w", err)
	}
	stderr, err := tailFile(filepath.Join(dir, "stderr.log"), tailLines)
	if err != nil {
		return nil, fmt.Errorf("read stderr log: %w", err)
	}
	return &Logs{ID: id, Stdout: stdout, Stderr: stderr}, nil
}

func (m *Manager) Stop(id string) (*Job, error) {
	if m == nil {
		return nil, errors.New("no background job manager")
	}
	if err := m.ensureRoot(); err != nil {
		return nil, err
	}
	job, err := m.readJob(id)
	if err != nil {
		return nil, err
	}
	m.mu.Lock()
	h := m.jobs[id]
	m.mu.Unlock()
	if h != nil {
		if h.procStart != "" && !ownsPID(h.pid, h.procStart) {
			if pidAlive(h.pid) {
				return nil, fmt.Errorf("refusing to stop background job %s: process %d no longer matches the job", id, h.pid)
			}
			<-h.done
			return m.readJob(id)
		}
		if !h.force(StatusKilled) {
			<-h.done
			return m.readJob(id)
		}
		if err := killTree(h.pid); err != nil {
			h.unforce(StatusKilled)
			return nil, fmt.Errorf("stop background job: %w", err)
		}
		_ = h.finish(StatusKilled, nil)
		return m.readJob(id)
	}
	if job.Status != StatusRunning {
		return job, nil
	}
	if !ownsPID(job.PID, job.ProcStart) {
		return nil, fmt.Errorf("refusing to stop background job %s: process ownership cannot be verified", id)
	}
	if err := killTree(job.PID); err != nil {
		return nil, fmt.Errorf("stop background job: %w", err)
	}
	_ = writeJSON(filepath.Join(m.root, id, "exit.json"), exitFile{
		Status:     StatusKilled,
		FinishedAt: time.Now(),
	})
	return m.readJob(id)
}

func (m *Manager) runningLocked() int {
	n := 0
	for _, h := range m.jobs {
		h.mu.Lock()
		if !h.finished {
			n++
		}
		h.mu.Unlock()
	}
	entries, err := os.ReadDir(m.root)
	if err != nil {
		return n
	}
	for _, entry := range entries {
		id := entry.Name()
		if !entry.IsDir() || validID(id) != nil {
			continue
		}
		if _, ok := m.jobs[id]; ok {
			continue
		}
		var meta metaFile
		if err := readJSON(filepath.Join(m.root, id, "meta.json"), &meta); err != nil {
			continue
		}
		if _, ok := readExit(filepath.Join(m.root, id, "exit.json")); ok {
			continue
		}
		if jobProcessAlive(meta) {
			n++
		}
	}
	return n
}

func (m *Manager) readJob(id string) (*Job, error) {
	if err := validID(id); err != nil {
		return nil, err
	}
	dir := filepath.Join(m.root, id)
	var meta metaFile
	if err := readJSON(filepath.Join(dir, "meta.json"), &meta); err != nil {
		if os.IsNotExist(err) {
			return nil, fmt.Errorf("%w: %s", ErrNotFound, id)
		}
		return nil, fmt.Errorf("read background job %s: %w", id, err)
	}
	job := &Job{
		ID:         id,
		Command:    meta.Command,
		Args:       meta.Args,
		Cwd:        meta.Cwd,
		PID:        meta.PID,
		ProcStart:  meta.ProcStart,
		TimeoutSec: meta.TimeoutSec,
		StartedAt:  meta.StartedAt,
	}
	if exit, ok := readExit(filepath.Join(dir, "exit.json")); ok {
		job.Status = exit.Status
		job.ExitCode = exit.ExitCode
		job.ElapsedSec = elapsedSeconds(exit.FinishedAt.Sub(meta.StartedAt))
		return job, nil
	}
	if jobProcessAlive(meta) || m.awaitsExit(id) {
		job.Status = StatusRunning
	} else {
		job.Status = StatusFailed
	}
	job.ElapsedSec = elapsedSeconds(time.Since(meta.StartedAt))
	return job, nil
}

func jobProcessAlive(meta metaFile) bool {
	if meta.ProcStart != "" {
		return ownsPID(meta.PID, meta.ProcStart)
	}
	return pidAlive(meta.PID)
}

func (m *Manager) awaitsExit(id string) bool {
	m.mu.Lock()
	h := m.jobs[id]
	m.mu.Unlock()
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	return !h.finished
}

func elapsedSeconds(d time.Duration) float64 {
	if d < 0 {
		d = 0
	}
	return float64(d.Milliseconds()) / 1000
}

func ownsPID(pid int, token string) bool {
	if pid <= 0 {
		return false
	}
	if !startTokenSupported {
		return true
	}
	if token == "" {
		return false
	}
	current, ok := processStartToken(pid)
	return ok && current == token
}

func newID() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func validID(id string) error {
	if id == "" || len(id) > 64 {
		return fmt.Errorf("invalid background job id %q", id)
	}
	for _, r := range id {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') || r == '-' {
			continue
		}
		return fmt.Errorf("invalid background job id %q", id)
	}
	return nil
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	f, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".*.tmp")
	if err != nil {
		return err
	}
	tmp := f.Name()
	if _, err := f.Write(data); err != nil {
		_ = f.Close()
		_ = os.Remove(tmp)
		return err
	}
	if err := f.Close(); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	return nil
}

func readJSON(path string, value any) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	return json.Unmarshal(data, value)
}

func readExit(path string) (exitFile, bool) {
	var exit exitFile
	for attempt := 0; attempt < 3; attempt++ {
		err := readJSON(path, &exit)
		if err == nil {
			return exit, true
		}
		if os.IsNotExist(err) {
			return exitFile{}, false
		}
		time.Sleep(5 * time.Millisecond)
	}
	return exitFile{}, false
}

func tailFile(path string, n int) ([]string, error) {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return []string{}, nil
		}
		return nil, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	size := info.Size()
	const chunk = 64 << 10
	var data []byte
	offset := size
	for offset > 0 && bytes.Count(data, []byte{'\n'}) <= n && int64(len(data)) < maxTailBytes {
		step := int64(chunk)
		if step > offset {
			step = offset
		}
		offset -= step
		buf := make([]byte, step)
		if _, err := f.ReadAt(buf, offset); err != nil && !errors.Is(err, io.EOF) {
			return nil, err
		}
		data = append(buf, data...)
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	if offset > 0 && len(lines) > 0 {
		lines = lines[1:]
	}
	if len(lines) > 0 && lines[len(lines)-1] == "" {
		lines = lines[:len(lines)-1]
	}
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return lines, nil
}
