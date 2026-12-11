package tool

// Minimal DevTools protocol client for browser_control: a standard-library
// WebSocket client plus the page calls the tool needs (navigate, click, type,
// read, screenshot). It is isolated here so the tool's argument and allow-list
// logic stay readable.

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/sha1"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"
)

// --- minimal WebSocket client (RFC 6455, client side, text frames) -------

type wsConn struct {
	conn net.Conn
	br   *bufio.Reader
	wmu  sync.Mutex
}

const wsMaxMessage = 64 << 20

func wsDial(ctx context.Context, rawURL string) (*wsConn, error) {
	u, err := url.Parse(rawURL)
	if err != nil {
		return nil, err
	}
	if u.Scheme != "ws" {
		return nil, fmt.Errorf("unsupported websocket url %q", rawURL)
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", u.Host)
	if err != nil {
		return nil, err
	}
	keyBytes := make([]byte, 16)
	_, _ = rand.Read(keyBytes)
	key := base64.StdEncoding.EncodeToString(keyBytes)
	req := "GET " + u.RequestURI() + " HTTP/1.1\r\nHost: " + u.Host +
		"\r\nUpgrade: websocket\r\nConnection: Upgrade\r\nSec-WebSocket-Key: " + key +
		"\r\nSec-WebSocket-Version: 13\r\n\r\n"
	if dl, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(dl)
	}
	if _, err := io.WriteString(conn, req); err != nil {
		conn.Close()
		return nil, err
	}
	br := bufio.NewReader(conn)
	resp, err := http.ReadResponse(br, &http.Request{Method: http.MethodGet})
	if err != nil {
		conn.Close()
		return nil, err
	}
	if resp.StatusCode != http.StatusSwitchingProtocols {
		conn.Close()
		return nil, fmt.Errorf("websocket handshake: %s", resp.Status)
	}
	h := sha1.Sum([]byte(key + "258EAFA5-E914-47DA-95CA-C5AB0DC85B11"))
	if resp.Header.Get("Sec-WebSocket-Accept") != base64.StdEncoding.EncodeToString(h[:]) {
		conn.Close()
		return nil, errors.New("websocket handshake: bad accept key")
	}
	_ = conn.SetDeadline(time.Time{})
	return &wsConn{conn: conn, br: br}, nil
}

func (w *wsConn) writeFrame(opcode byte, payload []byte) error {
	w.wmu.Lock()
	defer w.wmu.Unlock()
	return writeWSFrame(w.conn, opcode, payload)
}

func writeWSFrame(wr io.Writer, opcode byte, payload []byte) error {
	hdr := []byte{0x80 | opcode}
	n := len(payload)
	switch {
	case n < 126:
		hdr = append(hdr, 0x80|byte(n))
	case n <= 0xFFFF:
		hdr = append(hdr, 0x80|126, byte(n>>8), byte(n))
	default:
		hdr = append(hdr, 0x80|127)
		var b [8]byte
		binary.BigEndian.PutUint64(b[:], uint64(n))
		hdr = append(hdr, b[:]...)
	}
	var key [4]byte
	_, _ = rand.Read(key[:])
	hdr = append(hdr, key[:]...)
	data := make([]byte, n)
	for i := range payload {
		data[i] = payload[i] ^ key[i%4]
	}
	_, err := wr.Write(append(hdr, data...))
	return err
}

func readWSFrame(r io.Reader) (fin bool, opcode byte, payload []byte, err error) {
	var h [2]byte
	if _, err = io.ReadFull(r, h[:]); err != nil {
		return
	}
	fin = h[0]&0x80 != 0
	opcode = h[0] & 0x0F
	masked := h[1]&0x80 != 0
	n := uint64(h[1] & 0x7F)
	switch n {
	case 126:
		var b [2]byte
		if _, err = io.ReadFull(r, b[:]); err != nil {
			return
		}
		n = uint64(binary.BigEndian.Uint16(b[:]))
	case 127:
		var b [8]byte
		if _, err = io.ReadFull(r, b[:]); err != nil {
			return
		}
		n = binary.BigEndian.Uint64(b[:])
	}
	if n > wsMaxMessage {
		err = fmt.Errorf("websocket frame too large (%d bytes)", n)
		return
	}
	var key [4]byte
	if masked {
		if _, err = io.ReadFull(r, key[:]); err != nil {
			return
		}
	}
	payload = make([]byte, n)
	if _, err = io.ReadFull(r, payload); err != nil {
		return
	}
	if masked {
		for i := range payload {
			payload[i] ^= key[i%4]
		}
	}
	return
}

func (w *wsConn) readMessage() ([]byte, error) {
	var msg []byte
	for {
		fin, op, payload, err := readWSFrame(w.br)
		if err != nil {
			return nil, err
		}
		switch op {
		case 0x8:
			return nil, io.EOF
		case 0x9:
			_ = w.writeFrame(0xA, payload)
			continue
		case 0xA:
			continue
		}
		msg = append(msg, payload...)
		if len(msg) > wsMaxMessage {
			return nil, errors.New("websocket message too large")
		}
		if fin {
			return msg, nil
		}
	}
}

func (w *wsConn) Close() error {
	_ = w.writeFrame(0x8, nil)
	return w.conn.Close()
}

// --- CDP session --------------------------------------------------------

type cdpEvent struct {
	Method string
	Params json.RawMessage
}

type cdpReply struct {
	ID     int             `json:"id"`
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
	Method string          `json:"method"`
	Params json.RawMessage `json:"params"`
}

type cdpSession struct {
	ws      *wsConn
	mu      sync.Mutex
	nextID  int
	pending map[int]chan cdpReply
	onEvent func(cdpEvent)
	closed  chan struct{}
}

func newCDPSession(ws *wsConn, onEvent func(cdpEvent)) *cdpSession {
	s := &cdpSession{ws: ws, pending: map[int]chan cdpReply{}, onEvent: onEvent, closed: make(chan struct{})}
	go s.readLoop()
	return s
}

func (s *cdpSession) readLoop() {
	defer close(s.closed)
	for {
		msg, err := s.ws.readMessage()
		if err != nil {
			return
		}
		var r cdpReply
		if json.Unmarshal(msg, &r) != nil {
			continue
		}
		if r.ID == 0 {
			if s.onEvent != nil && r.Method != "" {
				s.onEvent(cdpEvent{Method: r.Method, Params: r.Params})
			}
			continue
		}
		s.mu.Lock()
		ch := s.pending[r.ID]
		delete(s.pending, r.ID)
		s.mu.Unlock()
		if ch != nil {
			ch <- r
		}
	}
}

func (s *cdpSession) call(ctx context.Context, method string, params any, out any) error {
	s.mu.Lock()
	s.nextID++
	id := s.nextID
	ch := make(chan cdpReply, 1)
	s.pending[id] = ch
	s.mu.Unlock()
	if params == nil {
		params = struct{}{}
	}
	msg, err := json.Marshal(map[string]any{"id": id, "method": method, "params": params})
	if err != nil {
		return err
	}
	if err := s.ws.writeFrame(0x1, msg); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	select {
	case r := <-ch:
		if r.Error != nil {
			return fmt.Errorf("%s: %s", method, r.Error.Message)
		}
		if out != nil && len(r.Result) > 0 {
			return json.Unmarshal(r.Result, out)
		}
		return nil
	case <-s.closed:
		return fmt.Errorf("%s: browser connection closed", method)
	case <-ctx.Done():
		s.mu.Lock()
		delete(s.pending, id)
		s.mu.Unlock()
		return ctx.Err()
	}
}

// --- page driving -------------------------------------------------------

type cdpPage struct {
	s *cdpSession

	mu       sync.Mutex
	loads    int
	loading  bool
	loadedCh chan struct{}
}

func (p *cdpPage) handle(ev cdpEvent) {
	switch ev.Method {
	case "Page.loadEventFired":
		p.mu.Lock()
		p.loads++
		p.loading = false
		ch := p.loadedCh
		p.loadedCh = make(chan struct{})
		p.mu.Unlock()
		close(ch)
	case "Page.frameStartedLoading":
		p.mu.Lock()
		p.loading = true
		p.mu.Unlock()
	}
}

// settleTime is how long a page gets after its load event for scripts to run.
var settleTime = 1 * time.Second

func sleepCtx(ctx context.Context, d time.Duration) {
	t := time.NewTimer(d)
	defer t.Stop()
	select {
	case <-t.C:
	case <-ctx.Done():
	}
}

func (p *cdpPage) eval(ctx context.Context, expr string, out any) error {
	var r struct {
		Result struct {
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		ExceptionDetails *struct {
			Text      string `json:"text"`
			Exception *struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	if err := p.s.call(ctx, "Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true}, &r); err != nil {
		return err
	}
	if r.ExceptionDetails != nil {
		msg := r.ExceptionDetails.Text
		if r.ExceptionDetails.Exception != nil {
			msg = firstLine(r.ExceptionDetails.Exception.Description)
		}
		return fmt.Errorf("page script failed: %s", msg)
	}
	if out != nil && len(r.Result.Value) > 0 {
		return json.Unmarshal(r.Result.Value, out)
	}
	return nil
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		return s[:i]
	}
	return s
}

func (p *cdpPage) navigate(ctx context.Context, target string) error {
	p.mu.Lock()
	before := p.loads
	p.mu.Unlock()
	var nav struct {
		ErrorText string `json:"errorText"`
	}
	if err := p.s.call(ctx, "Page.navigate", map[string]any{"url": target}, &nav); err != nil {
		return err
	}
	if nav.ErrorText != "" {
		return fmt.Errorf("open %s: %s", target, nav.ErrorText)
	}
	deadline := time.After(30 * time.Second)
	for {
		p.mu.Lock()
		done := p.loads > before
		ch := p.loadedCh
		p.mu.Unlock()
		if done {
			break
		}
		select {
		case <-ch:
		case <-deadline:
			sleepCtx(ctx, settleTime)
			return nil
		case <-ctx.Done():
			return ctx.Err()
		}
	}
	sleepCtx(ctx, settleTime)
	return nil
}

type elementInfo struct {
	Found bool    `json:"found"`
	X     float64 `json:"x"`
	Y     float64 `json:"y"`
	W     float64 `json:"w"`
	H     float64 `json:"h"`
	Tag   string  `json:"tag"`
	Text  string  `json:"text"`
}

func (p *cdpPage) locate(ctx context.Context, selector string, focus bool) (elementInfo, error) {
	sel, _ := json.Marshal(selector)
	expr := `(() => {
  const el = document.querySelector(` + string(sel) + `);
  if (!el) return {found: false};
  el.scrollIntoView({block: "center", inline: "center"});
  if (` + strconv.FormatBool(focus) + `) {
    el.focus();
    if (typeof el.setSelectionRange === "function" && typeof el.value === "string") {
      try { el.setSelectionRange(el.value.length, el.value.length); } catch (e) {}
    }
  }
  const r = el.getBoundingClientRect();
  const t = (el.innerText || el.value || el.getAttribute("aria-label") || "").trim().replace(/\s+/g, " ").slice(0, 80);
  return {found: true, x: r.left + r.width / 2, y: r.top + r.height / 2, w: r.width, h: r.height, tag: el.tagName.toLowerCase(), text: t};
})()`
	var info elementInfo
	if err := p.eval(ctx, expr, &info); err != nil {
		return info, err
	}
	if !info.Found {
		return info, fmt.Errorf("no element matches selector %s", selector)
	}
	return info, nil
}

func (p *cdpPage) click(ctx context.Context, selector string) (elementInfo, error) {
	info, err := p.locate(ctx, selector, false)
	if err != nil {
		return info, err
	}
	if info.W <= 0 || info.H <= 0 {
		sel, _ := json.Marshal(selector)
		if err := p.eval(ctx, `document.querySelector(`+string(sel)+`).click()`, nil); err != nil {
			return info, err
		}
	} else {
		for _, typ := range []string{"mouseMoved", "mousePressed", "mouseReleased"} {
			params := map[string]any{"type": typ, "x": info.X, "y": info.Y}
			if typ != "mouseMoved" {
				params["button"] = "left"
				params["clickCount"] = 1
			}
			if err := p.s.call(ctx, "Input.dispatchMouseEvent", params, nil); err != nil {
				return info, err
			}
		}
	}
	sleepCtx(ctx, 500*time.Millisecond)
	return info, nil
}

func (p *cdpPage) typeText(ctx context.Context, selector, text string) (elementInfo, error) {
	info, err := p.locate(ctx, selector, true)
	if err != nil {
		return info, err
	}
	parts := strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n")
	for i, part := range parts {
		if i > 0 {
			for _, typ := range []string{"keyDown", "keyUp"} {
				params := map[string]any{"type": typ, "key": "Enter", "code": "Enter", "windowsVirtualKeyCode": 13, "nativeVirtualKeyCode": 13}
				if typ == "keyDown" {
					params["text"] = "\r"
				}
				if err := p.s.call(ctx, "Input.dispatchKeyEvent", params, nil); err != nil {
					return info, err
				}
			}
		}
		if part != "" {
			if err := p.s.call(ctx, "Input.insertText", map[string]any{"text": part}, nil); err != nil {
				return info, err
			}
		}
	}
	sleepCtx(ctx, 500*time.Millisecond)
	return info, nil
}

// readText returns the visible text of the page, or of a selector when given.
func (p *cdpPage) readText(ctx context.Context, selector string, maxText int) (string, error) {
	var text string
	if strings.TrimSpace(selector) == "" {
		if err := p.eval(ctx, `document.body ? document.body.innerText : ""`, &text); err != nil {
			return "", err
		}
	} else {
		sel, _ := json.Marshal(selector)
		if err := p.eval(ctx, `(() => { const el = document.querySelector(`+string(sel)+`); return el ? (el.innerText || el.value || "") : ""; })()`, &text); err != nil {
			return "", err
		}
	}
	text = strings.TrimSpace(text)
	if rs := []rune(text); len(rs) > maxText {
		text = string(rs[:maxText]) + "\n... (cut)"
	}
	return text, nil
}

func (p *cdpPage) summary(ctx context.Context) (string, string, error) {
	var r struct {
		URL   string `json:"url"`
		Title string `json:"title"`
	}
	err := p.eval(ctx, `({url: location.href, title: document.title})`, &r)
	return r.URL, r.Title, err
}

func (p *cdpPage) screenshot(ctx context.Context, path string) error {
	var r struct {
		Data string `json:"data"`
	}
	if err := p.s.call(ctx, "Page.captureScreenshot", map[string]any{"format": "png"}, &r); err != nil {
		return err
	}
	b, err := base64.StdEncoding.DecodeString(r.Data)
	if err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o644)
}
