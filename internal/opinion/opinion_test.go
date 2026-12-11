package opinion

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

type stubRequest struct {
	Model    string             `json:"model"`
	Messages []provider.Message `json:"messages"`
}

func stubServer(t *testing.T, seen map[string][]provider.Message) *httptest.Server {
	t.Helper()
	var mu sync.Mutex
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body stubRequest
		_ = json.NewDecoder(r.Body).Decode(&body)
		if seen != nil {
			mu.Lock()
			seen[body.Model] = body.Messages
			mu.Unlock()
		}
		if body.Model == "bad" {
			http.Error(w, "boom", http.StatusInternalServerError)
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id":    "x",
			"model": body.Model,
			"choices": []map[string]any{{
				"index":         0,
				"message":       map[string]string{"role": "assistant", "content": "answer from " + body.Model},
				"finish_reason": "stop",
			}},
		})
	}))
}

func TestAsk(t *testing.T) {
	seen := map[string][]provider.Message{}
	srv := stubServer(t, seen)
	defer srv.Close()

	c := provider.New(srv.URL, "k")
	res := Ask(context.Background(), c, []string{"m1", "bad", "m2"}, "hello", "")
	if len(res) != 3 {
		t.Fatalf("len=%d, want 3", len(res))
	}
	if res[0].Model != "m1" || res[0].Content != "answer from m1" || res[0].Error != "" {
		t.Fatalf("res[0]=%+v", res[0])
	}
	if res[1].Error == "" || res[1].Content != "" {
		t.Fatalf("res[1]=%+v", res[1])
	}
	if res[2].Model != "m2" || res[2].Content != "answer from m2" || res[2].Error != "" {
		t.Fatalf("res[2]=%+v", res[2])
	}
	for _, m := range []string{"m1", "bad", "m2"} {
		msgs := seen[m]
		if len(msgs) != 1 || msgs[0].Role != provider.RoleUser || msgs[0].Content != "hello" {
			t.Fatalf("messages[%s]=%+v", m, msgs)
		}
	}
}

func TestAskSystem(t *testing.T) {
	seen := map[string][]provider.Message{}
	srv := stubServer(t, seen)
	defer srv.Close()

	c := provider.New(srv.URL, "k")
	_ = Ask(context.Background(), c, []string{"m1"}, "hi", "be terse")
	got := seen["m1"]
	if len(got) != 2 || got[0].Role != provider.RoleSystem || got[0].Content != "be terse" {
		t.Fatalf("messages=%+v", got)
	}
	if got[1].Role != provider.RoleUser || got[1].Content != "hi" {
		t.Fatalf("messages=%+v", got)
	}
}
