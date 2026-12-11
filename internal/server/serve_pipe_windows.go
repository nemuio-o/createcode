//go:build windows

package server

import (
	"fmt"
	"net"
	"os/user"
	"strings"

	winio "github.com/Microsoft/go-winio"
)

func validateCreateCodePipePath(path string) error {
	if len(path) < len(`\\.\pipe\createcode-`)+8 || len(path) > 240 || !strings.HasPrefix(strings.ToLower(path), `\\.\pipe\createcode-`) || strings.ContainsAny(path, "\r\n/") {
		return fmt.Errorf("--pipe must use a CreateCode named pipe path")
	}
	return nil
}

func listenCreateCodePipe(path string) (net.Listener, error) {
	identity, err := user.Current()
	if err != nil || identity.Uid == "" || !strings.HasPrefix(identity.Uid, "S-") {
		return nil, fmt.Errorf("cannot determine the current Windows user SID for the local pipe")
	}
	// The pipe grants access only to SYSTEM and the SID that owns this server
	// process. A loopback HTTP listener would also be reachable by other local
	// processes and browser origins.
	sddl := fmt.Sprintf("D:P(A;;GA;;;SY)(A;;GA;;;%s)", identity.Uid)
	return winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: sddl})
}
