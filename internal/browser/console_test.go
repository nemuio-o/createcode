package browser

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestParseConsole(t *testing.T) {
	stderr := "[2936:13292:1012/204013.823:INFO:CONSOLE:1] \"boom-error-xyz\", source: file:///C:/x/p.html:1\n" +
		"[2936:13292:1012/204013.834:INFO:CONSOLE:1] \"Uncaught Error: thrown-xyz\", source: file:///C:/x/p.html:1\n" +
		"[2936:13292:1012/204013.900:ERROR:other.cc:1] unrelated noise\n"
	got := parseConsole(stderr)
	if len(got) != 2 {
		t.Fatalf("parseConsole = %+v, want 2 messages", got)
	}
	if got[0].Text != "boom-error-xyz" || got[0].Source != "file:///C:/x/p.html:1" || got[0].Uncaught {
		t.Fatalf("msg0 = %+v", got[0])
	}
	if !got[1].Uncaught || got[1].Text != "Uncaught Error: thrown-xyz" {
		t.Fatalf("msg1 = %+v", got[1])
	}
}

func TestConsoleCapture(t *testing.T) {
	if _, err := Find(); err != nil {
		t.Skipf("no headless browser: %v", err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html><body><script>
			console.error("marker-console-error");
			setTimeout(function(){ throw new Error("marker-thrown"); }, 10);
		</script></body></html>`))
	}))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	msgs, err := Console(ctx, srv.URL, Options{Wait: time.Second})
	if err != nil {
		t.Fatalf("Console: %v", err)
	}
	var sawError, sawThrown bool
	for _, m := range msgs {
		if strings.Contains(m.Text, "marker-console-error") {
			sawError = true
		}
		if m.Uncaught && strings.Contains(m.Text, "marker-thrown") {
			sawThrown = true
		}
	}
	if !sawError || !sawThrown {
		t.Fatalf("messages = %+v, want both markers (error=%v thrown=%v)", msgs, sawError, sawThrown)
	}
}
