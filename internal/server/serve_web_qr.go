package server

import (
	"fmt"
	"io"
	"time"

	qrcode "github.com/skip2/go-qrcode"
)

func pairingQRText(url string) string {
	code, err := qrcode.New(url, qrcode.Medium)
	if err != nil {
		return ""
	}
	return code.ToSmallString(false)
}

func printPairing(w io.Writer, url string, expires time.Time) {
	fmt.Fprintf(w, "Pairing URL: %s\n", url)
	fmt.Fprintf(w, "Expires: %s (5 minutes)\n", expires.UTC().Format(time.RFC3339))
	if qr := pairingQRText(url); qr != "" {
		fmt.Fprint(w, qr)
	}
}
