package terminal

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const outputLimit = 1 << 20

var ErrNotFound = errors.New("terminal not found")
var ErrInputOutcomeUnknown = errors.New("terminal input outcome is unknown")

type Terminal struct {
	ID        string `json:"id"`
	CWD       string `json:"cwd"`
	SessionID string `json:"sessionID"`
	Status    string `json:"status"`
	Output    string `json:"output"`
	Cols      int    `json:"cols"`
	Rows      int    `json:"rows"`
	CreatedAt int64  `json:"createdAt"`
	Truncated bool   `json:"truncated"`
	ExitCode  *int   `json:"exitCode,omitempty"`
}

type process interface {
	io.Reader
	Write([]byte) (int, error)
	Resize(int, int) error
	Close() error
	Wait() (exitCode int, err error)
}
type entry struct {
	mu      sync.Mutex
	writeMu sync.Mutex
	state   Terminal
	process process
	ready   chan struct{}
}
type Manager struct {
	mu      sync.Mutex
	entries map[string]*entry
	closed  bool
}

func NewManager() *Manager { return &Manager{entries: map[string]*entry{}} }

func validSize(cols, rows int) bool { return cols >= 20 && cols <= 500 && rows >= 5 && rows <= 300 }

func (m *Manager) Create(ctx context.Context, cwd, sessionID string, cols, rows int) (Terminal, error) {
	if err := ctx.Err(); err != nil {
		return Terminal{}, err
	}
	if !validSize(cols, rows) {
		return Terminal{}, errors.New("terminal size must be 20–500 columns and 5–300 rows")
	}
	full, err := filepath.Abs(cwd)
	if err != nil {
		return Terminal{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return Terminal{}, err
	}
	if !info.IsDir() {
		return Terminal{}, errors.New("terminal workspace must be a directory")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closed {
		return Terminal{}, errors.New("terminal manager is closed")
	}
	if len(m.entries) >= 32 {
		oldest := ""
		var at int64
		for id, e := range m.entries {
			e.mu.Lock()
			if e.state.Status != "running" && (oldest == "" || e.state.CreatedAt < at) {
				oldest = id
				at = e.state.CreatedAt
			}
			e.mu.Unlock()
		}
		if oldest == "" {
			return Terminal{}, errors.New("terminal session limit reached")
		}
		delete(m.entries, oldest)
	}
	p, err := startProcess(full, cols, rows)
	if err != nil {
		return Terminal{}, err
	}
	var bytes [16]byte
	if _, err = rand.Read(bytes[:]); err != nil {
		p.Close()
		return Terminal{}, err
	}
	e := &entry{state: Terminal{ID: "term_" + hex.EncodeToString(bytes[:]), CWD: full, SessionID: sessionID, Status: "running", Cols: cols, Rows: rows, CreatedAt: time.Now().UnixMilli()}, process: p, ready: make(chan struct{})}
	m.entries[e.state.ID] = e
	snapshot := e.state
	go func() {
		buffer := make([]byte, 4096)
		ready := promptReady("")
		if ready {
			close(e.ready)
		}
		for {
			n, err := p.Read(buffer)
			if n > 0 {
				e.mu.Lock()
				e.state.Output += string(buffer[:n])
				if !ready && promptReady(e.state.Output) {
					ready = true
					close(e.ready)
				}
				if len(e.state.Output) > outputLimit {
					e.state.Output = e.state.Output[len(e.state.Output)-outputLimit:]
					e.state.Truncated = true
				}
				e.mu.Unlock()
			}
			if err != nil {
				return
			}
		}
	}()
	go func() {
		code, _ := p.Wait()
		e.writeMu.Lock()
		defer e.writeMu.Unlock()
		_ = p.Close()
		e.mu.Lock()
		if e.state.Status == "running" {
			e.state.Status = "exited"
		}
		e.state.ExitCode = &code
		e.mu.Unlock()
	}()
	return snapshot, nil
}

func (m *Manager) lookup(id string) (*entry, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e, ok := m.entries[id]
	if !ok {
		return nil, ErrNotFound
	}
	return e, nil
}
func (m *Manager) Get(id string) (Terminal, bool) {
	e, err := m.lookup(id)
	if err != nil {
		return Terminal{}, false
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	state := e.state
	state.Output = strings.ToValidUTF8(state.Output, "")
	return state, true
}
func (m *Manager) List(cwd, sessionID string) []Terminal {
	m.mu.Lock()
	ids := make([]string, 0, len(m.entries))
	for id := range m.entries {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	items := []Terminal{}
	for _, id := range ids {
		state, ok := m.Get(id)
		if !ok || cwd != "" && !strings.EqualFold(filepath.Clean(cwd), filepath.Clean(state.CWD)) || sessionID != "" && state.SessionID != sessionID {
			continue
		}
		items = append(items, state)
	}
	sort.Slice(items, func(i, j int) bool { return items[i].CreatedAt < items[j].CreatedAt })
	return items
}
func (m *Manager) Input(id, text string) error {
	if text == "" || len(text) > 16<<10 {
		return errors.New("terminal input must be between 1 and 16384 bytes")
	}
	e, err := m.lookup(id)
	if err != nil {
		return err
	}
	select {
	case <-e.ready:
	case <-time.After(5 * time.Second):
		return errors.New("terminal prompt is not ready")
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	e.mu.Lock()
	running := e.state.Status == "running"
	e.mu.Unlock()
	if !running {
		return errors.New("terminal is not running")
	}
	n, err := e.process.Write([]byte(text))
	if err != nil {
		return errors.Join(ErrInputOutcomeUnknown, err)
	}
	if n != len(text) {
		return ErrInputOutcomeUnknown
	}
	return nil
}
func (m *Manager) Resize(id string, cols, rows int) error {
	if !validSize(cols, rows) {
		return errors.New("invalid terminal size")
	}
	e, err := m.lookup(id)
	if err != nil {
		return err
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	e.mu.Lock()
	running := e.state.Status == "running"
	e.mu.Unlock()
	if !running {
		return errors.New("terminal is not running")
	}
	if err = e.process.Resize(cols, rows); err != nil {
		return err
	}
	e.mu.Lock()
	e.state.Cols, e.state.Rows = cols, rows
	e.mu.Unlock()
	return nil
}
func (m *Manager) Stop(id string) error {
	e, err := m.lookup(id)
	if err != nil {
		return err
	}
	e.writeMu.Lock()
	defer e.writeMu.Unlock()
	e.mu.Lock()
	e.state.Status = "stopped"
	e.mu.Unlock()
	return e.process.Close()
}
func (m *Manager) Close() error {
	m.mu.Lock()
	m.closed = true
	ids := make([]string, 0, len(m.entries))
	for id := range m.entries {
		ids = append(ids, id)
	}
	m.mu.Unlock()
	var result error
	for _, id := range ids {
		if err := m.Stop(id); err != nil {
			result = errors.Join(result, err)
		}
	}
	return result
}
