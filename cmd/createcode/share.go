package main

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/share"
)

func shareCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode share create <sessionID> [--ttl 7d] | list | revoke <token>")
	}
	switch args[0] {
	case "create":
		return shareCreateCmd(args[1:])
	case "list":
		return shareListCmd(args[1:])
	case "revoke":
		return shareRevokeCmd(args[1:])
	default:
		return fmt.Errorf("usage: createcode share create <sessionID> [--ttl 7d] | list | revoke <token>")
	}
}

func shareCreateCmd(args []string) error {
	sessionID := ""
	ttlRaw := ""
	jsonOut := false
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--ttl":
			if i+1 >= len(args) {
				return fmt.Errorf("--ttl requires a value")
			}
			i++
			ttlRaw = args[i]
		case strings.HasPrefix(args[i], "--ttl="):
			ttlRaw = strings.TrimPrefix(args[i], "--ttl=")
		case args[i] == "--json":
			jsonOut = true
		case strings.HasPrefix(args[i], "-"):
			return fmt.Errorf("unknown flag %s", args[i])
		case sessionID == "":
			sessionID = args[i]
		default:
			return fmt.Errorf("usage: createcode share create <sessionID> [--ttl 7d]")
		}
	}
	if strings.TrimSpace(sessionID) == "" {
		return fmt.Errorf("usage: createcode share create <sessionID> [--ttl 7d]")
	}
	ttl, err := share.ParseTTL(ttlRaw)
	if err != nil {
		return err
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	shares, err := share.Open()
	if err != nil {
		return err
	}
	snap, err := shares.Create(context.Background(), st, sessionID, ttl)
	if err != nil {
		return err
	}
	if jsonOut {
		out, err := json.MarshalIndent(map[string]any{
			"token":      snap.Token,
			"session_id": snap.SessionID,
			"expires_at": snap.ExpiresAt,
			"path":       shares.Dir(),
		}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}
	fmt.Printf("%s (session %s, expires %s)\n", snap.Token, snap.SessionID, time.UnixMilli(snap.ExpiresAt).UTC().Format(time.RFC3339))
	return nil
}

func shareListCmd(args []string) error {
	jsonOut := false
	for _, arg := range args {
		switch arg {
		case "--json":
			jsonOut = true
		default:
			return fmt.Errorf("usage: createcode share list [--json]")
		}
	}
	shares, err := share.Open()
	if err != nil {
		return err
	}
	items, err := shares.List(context.Background())
	if err != nil {
		return err
	}
	if jsonOut {
		out, err := json.MarshalIndent(map[string]any{"items": items}, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(out))
		return nil
	}
	if len(items) == 0 {
		fmt.Println("no shares")
		return nil
	}
	for _, item := range items {
		fmt.Printf("%s  session=%s  expires=%s  %s\n", item.Token, item.SessionID,
			time.UnixMilli(item.ExpiresAt).UTC().Format(time.RFC3339), item.Title)
	}
	return nil
}

func shareRevokeCmd(args []string) error {
	if len(args) != 1 || strings.HasPrefix(args[0], "-") {
		return fmt.Errorf("usage: createcode share revoke <token>")
	}
	shares, err := share.Open()
	if err != nil {
		return err
	}
	if err := shares.Revoke(args[0]); err != nil {
		return err
	}
	fmt.Println("revoked", args[0])
	return nil
}
