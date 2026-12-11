package main

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

// planActor identifies the CLI user in plan records without inventing a name
// when the environment does not provide one.
func planActor() string {
	for _, key := range []string{"CREATECODE_ACTOR", "USERNAME", "USER"} {
		if value := strings.TrimSpace(os.Getenv(key)); value != "" {
			return value
		}
	}
	return "cli"
}

func planCmd(args []string) error {
	if len(args) == 0 {
		return fmt.Errorf("usage: createcode plan <sessionID> [--json] | plan approve|revise|reject <sessionID> [--comment TEXT] [--json]")
	}
	sub := strings.ToLower(strings.TrimSpace(args[0]))
	decision := ""
	switch sub {
	case "approve", "revise", "reject":
		decision = sub
		args = args[1:]
	}
	sessionID := ""
	comment := ""
	jsonOut := false
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--json":
			jsonOut = true
		case a == "--comment":
			if i+1 >= len(args) {
				return fmt.Errorf("--comment requires a value")
			}
			i++
			comment = args[i]
		case strings.HasPrefix(a, "--comment="):
			comment = strings.TrimPrefix(a, "--comment=")
		case strings.HasPrefix(a, "-"):
			return fmt.Errorf("usage: createcode plan <sessionID> [--json] | plan approve|revise|reject <sessionID> [--comment TEXT] [--json]")
		default:
			if sessionID != "" {
				return fmt.Errorf("usage: createcode plan <sessionID> [--json] | plan approve|revise|reject <sessionID> [--comment TEXT] [--json]")
			}
			sessionID = a
		}
	}
	if sessionID == "" {
		return fmt.Errorf("usage: createcode plan <sessionID> [--json] | plan approve|revise|reject <sessionID> [--comment TEXT] [--json]")
	}
	st, err := store()
	if err != nil {
		return err
	}
	defer st.Close()
	ctx := context.Background()
	if _, err := st.GetSession(ctx, sessionID); err != nil {
		return fmt.Errorf("no such session: %s", sessionID)
	}
	var plan *session.Plan
	if decision == "" {
		plan, err = st.GetPlan(ctx, sessionID)
	} else {
		plan, err = st.DecidePlan(ctx, sessionID, decision, comment, planActor())
	}
	if err != nil {
		return err
	}
	if plan == nil {
		return session.ErrPlanNotFound
	}
	if jsonOut {
		b, err := json.MarshalIndent(plan, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(b))
		return nil
	}
	printPlan(plan)
	return nil
}

func printPlan(p *session.Plan) {
	fmt.Printf("plan %s v%d  %s\n", p.SessionID, p.Version, p.Status)
	if p.Summary != "" {
		fmt.Printf("summary: %s\n", p.Summary)
	}
	if len(p.Steps) > 0 {
		fmt.Println("steps:")
		for i, step := range p.Steps {
			fmt.Printf("  %d. %s\n", i+1, step)
		}
	}
	if len(p.Files) > 0 {
		fmt.Println("files:")
		for _, file := range p.Files {
			fmt.Printf("  - %s\n", file)
		}
	}
	if len(p.Verification) > 0 {
		fmt.Println("verification:")
		for _, check := range p.Verification {
			fmt.Printf("  - %s\n", check)
		}
	}
	if p.Comment != "" {
		fmt.Printf("comment: %s\n", p.Comment)
	}
	if len(p.History) > 0 {
		fmt.Println("decisions:")
		for _, e := range p.History {
			line := fmt.Sprintf("  %s  %s v%d  %s", time.UnixMilli(e.At).Format("2006-01-02 15:04:05"), e.Decision, e.Version, e.Status)
			if e.Actor != "" {
				line += "  by=" + e.Actor
			}
			if e.Comment != "" {
				line += "  comment=" + e.Comment
			}
			fmt.Println(line)
		}
	}
}
