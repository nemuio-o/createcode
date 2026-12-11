package server

import (
	"fmt"
	"io"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

// pairingQRText renders a URL as a compact terminal QR. It returns "" when the
// URL cannot be encoded.
func pairingQRText(url string) string {
	code, err := qrcode.New(url, qrcode.Medium)
	if err != nil {
		return ""
	}
	return code.ToSmallString(false)
}

// printPairing writes the pairing URL, its expiry and a terminal QR to w. It
// uses fmt only: the token must never reach the log package.
func printPairing(w io.Writer, url string, expires time.Time) {
	fmt.Fprintf(w, "Pairing URL: %s\n", url)
	fmt.Fprintf(w, "Expires: %s (5 minutes)\n", expires.UTC().Format(time.RFC3339))
	if qr := pairingQRText(url); qr != "" {
		fmt.Fprint(w, qr)
	}
}
