package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type serverEvent struct {
	ID   string
	Type string
	Data string
}

// readServerEvents parses an SSE response and retains the cursor even when an
// event has no data field, matching the EventSource Last-Event-ID behavior.
func readServerEvents(reader io.Reader, lastEventID *string, emit func(serverEvent)) error {
	scanner := bufio.NewScanner(reader)
	scanner.Buffer(make([]byte, 4096), 4<<20)
	eventType := ""
	data := make([]string, 0, 1)
	dispatch := func() {
		if len(data) > 0 {
			typeName := eventType
			if typeName == "" {
				typeName = "message"
			}
			emit(serverEvent{ID: *lastEventID, Type: typeName, Data: strings.Join(data, "\n")})
		}
		eventType = ""
		data = data[:0]
	}
	for scanner.Scan() {
		line := strings.TrimSuffix(scanner.Text(), "\r")
		if line == "" {
			dispatch()
			continue
		}
		if strings.HasPrefix(line, ":") {
			continue
		}
		field, value, found := strings.Cut(line, ":")
		if !found {
			value = ""
		} else {
			value = strings.TrimPrefix(value, " ")
		}
		switch field {
		case "id":
			if !strings.ContainsRune(value, '\x00') {
				*lastEventID = value
			}
		case "event":
			eventType = value
		case "data":
			data = append(data, value)
		}
	}
	dispatch()
	return scanner.Err()
}

// relayNativeEvents forwards the authenticated API SSE stream through Wails'
// native event bus. Windows WebView2's Wails response writer buffers responses
// and does not support http.Flusher, so a page EventSource cannot consume a
// long-lived response through the asset handler.
func (b *bridge) relayNativeEvents(ctx context.Context, emit func(kind string, fields map[string]string)) {
	lastEventID := ""
	eventGeneration := uint64(0)
	retryDelay := 500 * time.Millisecond
	firstAttempt := true
	for ctx.Err() == nil {
		b.mu.RLock()
		base, token, changed, generation := b.baseURL, b.token, b.eventsChanged, b.eventGeneration
		b.mu.RUnlock()
		if generation != eventGeneration {
			lastEventID = ""
			eventGeneration = generation
		}
		if base == "" {
			base = "http://127.0.0.1:8090"
		}
		reqCtx, cancelRequest := context.WithCancel(ctx)
		requestFinished := make(chan struct{})
		requestChanged := changed
		go func(changed <-chan struct{}) {
			select {
			case <-ctx.Done():
				cancelRequest()
			case <-changed:
				cancelRequest()
			case <-requestFinished:
			}
		}(requestChanged)
		req, err := http.NewRequestWithContext(reqCtx, http.MethodGet, base+"/api/v1/events", nil)
		if err != nil {
			close(requestFinished)
			cancelRequest()
			return
		}
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		if lastEventID != "" {
			req.Header.Set("Last-Event-ID", lastEventID)
		}
		started := time.Now()
		resp, requestErr := b.client.Do(req)
		status := 0
		if requestErr == nil {
			status = resp.StatusCode
			mediaType := strings.ToLower(strings.TrimSpace(strings.SplitN(resp.Header.Get("Content-Type"), ";", 2)[0]))
			if resp.StatusCode == http.StatusOK && mediaType == "text/event-stream" {
				emit("state", map[string]string{"state": "live"})
				firstAttempt = false
				retryDelay = 500 * time.Millisecond
				requestErr = readServerEvents(resp.Body, &lastEventID, func(event serverEvent) {
					emit("event", map[string]string{"id": event.ID, "type": event.Type, "data": event.Data})
				})
			} else {
				requestErr = fmt.Errorf("event endpoint returned %d", resp.StatusCode)
			}
			_ = resp.Body.Close()
		}
		// Keep watching connection changes for the full response body lifetime.
		// Closing this signal immediately after Do returns would leave an active
		// SSE stream attached to the previous server until that stream ends.
		close(requestFinished)
		cancelRequest()
		if ctx.Err() != nil {
			return
		}
		if requestErr != nil && status == http.StatusOK {
			b.recordAPI(http.MethodGet, "/api/v1/events", "", status, 0, 0, time.Since(started), "event stream interrupted")
		} else if requestErr != nil {
			b.recordAPI(http.MethodGet, "/api/v1/events", "", status, 0, 0, time.Since(started), "event stream unavailable")
		} else if status != http.StatusOK {
			b.recordAPI(http.MethodGet, "/api/v1/events", "", status, 0, 0, time.Since(started), "event stream returned an error response")
		}
		if !firstAttempt {
			emit("state", map[string]string{"state": "reconnecting"})
		} else {
			emit("state", map[string]string{"state": "connecting"})
		}
		b.mu.RLock()
		changed = b.eventsChanged
		b.mu.RUnlock()
		timer := time.NewTimer(retryDelay)
		select {
		case <-ctx.Done():
			if !timer.Stop() {
				<-timer.C
			}
			return
		case <-changed:
			if !timer.Stop() {
				<-timer.C
			}
		case <-timer.C:
		}
		if retryDelay < 8*time.Second {
			retryDelay *= 2
		}
	}
}
