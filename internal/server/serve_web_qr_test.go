package server

import (
	"bytes"
	"log"
	"strings"
	"testing"
	"time"
)

func TestPrintPairingOutputsURLExpiryAndQR(t *testing.T) {
	var out bytes.Buffer
	expires := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	printPairing(&out, "https://createcode.tailnet.ts.net/?pair=abc", expires)

	text := out.String()
	if strings.TrimSpace(text) == "" {
		t.Fatal("pairing output is empty")
	}
	if !strings.Contains(text, "https://createcode.tailnet.ts.net/?pair=abc") {
		t.Fatalf("pairing output missing URL: %q", text)
	}
	if !strings.Contains(text, expires.UTC().Format(time.RFC3339)) {
		t.Fatalf("pairing output missing expiry: %q", text)
	}
	if !strings.Contains(text, pairingQRText("https://createcode.tailnet.ts.net/?pair=abc")) {
		t.Fatal("pairing output missing QR block")
	}
}

func TestPrintPairingNeverWritesToLog(t *testing.T) {
	var logBuf bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(previous)

	var out bytes.Buffer
	printPairing(&out, "https://createcode.tailnet.ts.net/?pair=secret-token", time.Now())
	if logBuf.Len() != 0 {
		t.Fatalf("pairing helper wrote to log: %q", logBuf.String())
	}
}
