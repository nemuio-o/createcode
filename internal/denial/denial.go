package denial

import (
	"fmt"
	"strings"
)

type Reason string

const (
	Policy Reason = "policy"

	User Reason = "user"

	Sandbox Reason = "sandbox"

	Scope Reason = "scope"

	Unavailable Reason = "unavailable"

	Unconfigured Reason = "unconfigured"
)

func why(r Reason) string {
	switch r {
	case Policy:
		return "the workspace owner listed this tool as off-limits, because a wrong call can destroy data, move credentials, or act outside the task"
	case User:
		return "the person running this session declined it, because they have context the agent does not"
	case Sandbox:
		return "the active sandbox profile blocks it, because the profile trades some capability for containment"
	case Scope:
		return "it targets a path outside the workspace or an allowed directory, because edits outside the project are hard to review and easy to lose"
	case Unavailable:
		return "this mode or host cannot provide it, so pretending it worked would hide a real gap"
	case Unconfigured:
		return "it needs configuration that is not present, and guessing values would produce failures that look like code bugs"
	default:
		return "a safety check stopped it"
	}
}

func next(r Reason) string {
	switch r {
	case Policy:
		return "tell the user what you needed and why, and ask whether to change the policy; do not reach the same effect through another tool"
	case User:
		return "ask what they would prefer instead of retrying a variation of the same call"
	case Sandbox:
		return "explain which operation was blocked and ask the user whether to run it with a wider profile; do not hunt for an unrestricted route"
	case Scope:
		return "confirm the intended location with the user, or move the operation inside the workspace; if it is intentional, allow the directory with --add-dir or permissions.external_directory"
	case Unavailable:
		return "report the limitation and continue with what is available"
	case Unconfigured:
		return "ask for the missing setting, or state clearly which check could not run"
	default:
		return "explain the blocker to the user instead of retrying"
	}
}

func Text(tool string, r Reason) string {
	subject := "this call"
	if t := strings.TrimSpace(tool); t != "" {
		subject = fmt.Sprintf("tool %q", t)
	}
	return fmt.Sprintf("denied: %s was refused because %s. Next: %s.", subject, why(r), next(r))
}

func Detail(tool string, r Reason, detail string) string {
	text := Text(tool, r)
	if d := strings.TrimSpace(detail); d != "" {
		text += " Context: " + d
	}
	return text
}
