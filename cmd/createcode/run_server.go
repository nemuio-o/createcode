package main

import (
	"bufio"
	"context"
	"fmt"
	"os"
	"os/signal"
	"strings"

	"github.com/nemuio-o/createcode/internal/client"
)

// serverRunOptions is one prompt executed by a running server instead of by
// this process.
type serverRunOptions struct {
	serverURL string
	cwd       string
	sessionID string
	model     string
	mode      string
	prompt    string
}

// serverChatOptions is an interactive session whose turns run on the server.
type serverChatOptions struct {
	serverURL string
	cwd       string
	sessionID string
	model     string
	mode      string
	goal      string
}

// runOverServer sends the prompt to the server's HTTP API and prints the reply.
// The CLI is a pure client on this path: no database handle, no provider and no
// approval prompt in this process.
func runOverServer(o serverRunOptions) error {
	cl := client.FromEnvURL(o.serverURL)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := cl.Health(ctx); err != nil {
		return fmt.Errorf("server %s is not reachable: %w (start it with `createcode serve`)", cl.BaseURL(), err)
	}
	sessionID := o.sessionID
	if sessionID == "" {
		id, err := cl.CreateSession(ctx, truncateRunes(o.prompt, 60), o.cwd, o.model)
		if err != nil {
			return err
		}
		sessionID = id
	}
	sessID, reply, err := cl.Prompt(ctx, sessionID, o.cwd, o.prompt, o.mode, "")
	if err != nil {
		return err
	}
	fmt.Println(reply)
	fmt.Fprintf(os.Stderr, "session %s\n", sessID)
	return nil
}

// chatOverServer is `createcode chat` with the turns executed by the server.
// Only the line loop, `:q` and `:session` stay local; everything else
// (history, tools, approvals) belongs to the server.
func chatOverServer(o serverChatOptions) error {
	cl := client.FromEnvURL(o.serverURL)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := cl.Health(ctx); err != nil {
		return fmt.Errorf("server %s is not reachable: %w (start it with `createcode serve`)", cl.BaseURL(), err)
	}
	sessionID := o.sessionID
	if sessionID == "" {
		id, err := cl.CreateSession(ctx, "(chat)", o.cwd, o.model)
		if err != nil {
			return err
		}
		sessionID = id
	}
	fmt.Fprintln(os.Stderr, "createcode chat (server "+cl.BaseURL()+") — session", sessionID, "(:q to quit, :session for id)")
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	firstTurn := true
	for {
		fmt.Fprint(os.Stderr, "> ")
		if !sc.Scan() {
			fmt.Fprintln(os.Stderr)
			return nil
		}
		line := strings.TrimSpace(sc.Text())
		switch line {
		case "":
			continue
		case ":q", ":quit", ":exit":
			return nil
		case ":session":
			fmt.Fprintln(os.Stderr, sessionID)
			continue
		}
		prompt := line
		if firstTurn {
			prompt = objectivePrompt(o.goal, line)
			firstTurn = false
		}
		id, reply, err := cl.Prompt(ctx, sessionID, o.cwd, prompt, o.mode, "")
		if err != nil {
			fmt.Fprintln(os.Stderr, "error:", err)
			continue
		}
		if id != "" {
			sessionID = id
		}
		fmt.Println(reply)
	}
}
