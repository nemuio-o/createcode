package server

import (
	"testing"
	"time"
)

func TestWebSessionLifecycle(t *testing.T) {
	t.Run("mint and lookup", func(t *testing.T) {
		store := newWebSessionStore()
		now := time.Unix(1_700_000_000, 0)
		store.now = func() time.Time { return now }
		id, csrf, err := store.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
		if err != nil {
			t.Fatal(err)
		}
		if id == "" || csrf == "" || id == csrf {
			t.Fatalf("id=%q csrf=%q", id, csrf)
		}
		view, ok := store.Lookup(id, listenerLoopback, "")
		if !ok {
			t.Fatal("lookup failed")
		}
		if view.csrf != csrf || view.via != "token" || !view.info.operator {
			t.Fatalf("view = %+v", view)
		}
	})

	t.Run("idle expiry", func(t *testing.T) {
		store := newWebSessionStore()
		now := time.Unix(1_700_000_000, 0)
		store.now = func() time.Time { return now }
		id, _, err := store.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
		if err != nil {
			t.Fatal(err)
		}
		now = now.Add(webSessionIdle - time.Second)
		if _, ok := store.Lookup(id, listenerLoopback, ""); !ok {
			t.Fatal("session expired before the idle limit")
		}
		// Lookup refreshed lastSeen; advance past the idle window from there.
		now = now.Add(webSessionIdle + time.Second)
		if _, ok := store.Lookup(id, listenerLoopback, ""); ok {
			t.Fatal("idle session was accepted")
		}
	})

	t.Run("absolute expiry", func(t *testing.T) {
		store := newWebSessionStore()
		now := time.Unix(1_700_000_000, 0)
		store.now = func() time.Time { return now }
		id, _, err := store.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
		if err != nil {
			t.Fatal(err)
		}
		// Keep the session active so only the absolute limit can expire it.
		for i := 0; i < 14; i++ {
			now = now.Add(11*time.Hour + 59*time.Minute)
			if _, ok := store.Lookup(id, listenerLoopback, ""); !ok {
				t.Fatalf("session expired before the absolute limit at step %d", i)
			}
		}
		now = now.Add(time.Hour + time.Second)
		if _, ok := store.Lookup(id, listenerLoopback, ""); ok {
			t.Fatal("absolute limit was not enforced")
		}
	})

	t.Run("eviction at the bound", func(t *testing.T) {
		store := newWebSessionStore()
		now := time.Unix(1_700_000_000, 0)
		store.now = func() time.Time { return now }
		ids := make([]string, 0, webSessionMax)
		for i := 0; i < webSessionMax; i++ {
			id, _, err := store.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
			if err != nil {
				t.Fatal(err)
			}
			ids = append(ids, id)
			now = now.Add(time.Second)
		}
		if store.Len() != webSessionMax {
			t.Fatalf("live sessions = %d, want %d", store.Len(), webSessionMax)
		}
		newest, _, err := store.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
		if err != nil {
			t.Fatal(err)
		}
		if store.Len() != webSessionMax {
			t.Fatalf("live sessions = %d, want %d", store.Len(), webSessionMax)
		}
		if _, ok := store.Lookup(ids[0], listenerLoopback, ""); ok {
			t.Fatal("least recently used session was not evicted")
		}
		if _, ok := store.Lookup(newest, listenerLoopback, ""); !ok {
			t.Fatal("new session is missing")
		}
	})

	t.Run("rotation", func(t *testing.T) {
		store := newWebSessionStore()
		first, firstCSRF, err := store.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
		if err != nil {
			t.Fatal(err)
		}
		second, secondCSRF, err := store.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
		if err != nil {
			t.Fatal(err)
		}
		if first == second || firstCSRF == secondCSRF {
			t.Fatal("a repeated login reused a session identifier or CSRF token")
		}
		for _, id := range []string{first, second} {
			if _, ok := store.Lookup(id, listenerLoopback, ""); !ok {
				t.Fatalf("session %q missing", id)
			}
		}
	})

	t.Run("cross listener rejection", func(t *testing.T) {
		store := newWebSessionStore()
		id, _, err := store.Mint(operatorAuthInfo(), "token", listenerLoopback, "")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := store.Lookup(id, listenerTailnet, ""); ok {
			t.Fatal("loopback session was accepted on the tailnet listener")
		}
		if _, ok := store.Lookup(id, listenerLoopback, ""); !ok {
			t.Fatal("loopback session was rejected on its own listener")
		}
	})

	t.Run("tailnet login binding", func(t *testing.T) {
		store := newWebSessionStore()
		id, _, err := store.Mint(operatorAuthInfo(), "tailscale", listenerTailnet, "alice@example.com")
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := store.Lookup(id, listenerTailnet, "bob@example.com"); ok {
			t.Fatal("session was accepted for a different tailnet login")
		}
		if _, ok := store.Lookup(id, listenerTailnet, "alice@example.com"); !ok {
			t.Fatal("session was rejected for its bound login")
		}
		if _, ok := store.Lookup(id, listenerLoopback, ""); ok {
			t.Fatal("tailnet session was accepted on the loopback listener")
		}
	})

	t.Run("unknown identifier", func(t *testing.T) {
		store := newWebSessionStore()
		if _, ok := store.Lookup("missing", listenerLoopback, ""); ok {
			t.Fatal("unknown session was accepted")
		}
	})
}
