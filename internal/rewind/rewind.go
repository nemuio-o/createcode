// Package rewind truncates a session at a message and restores the file
// checkpoints recorded before that message.
package rewind

import (
	"context"
	"fmt"

	"github.com/nemuio-o/createcode/internal/checkpoint"
	"github.com/nemuio-o/createcode/internal/session"
)

// Rewind modes. Mode selects which part of the session state is rewound.
const (
	ModeBoth         = "both"
	ModeConversation = "conversation"
	ModeCode         = "code"
)

// Options selects the session, target message and workspace for a rewind.
type Options struct {
	SessionID  string
	MessageSeq int
	Root       string
	NoFiles    bool
	Mode       string
	DryRun     bool
}

// Result describes what a rewind did (or, for a dry run, would do).
type Result struct {
	SessionID        string              `json:"session_id"`
	MessageSeq       int                 `json:"message_seq"`
	RemovedMessages  int                 `json:"removed_messages"`
	ConversationOnly bool                `json:"conversation_only"`
	FilesSkipped     bool                `json:"files_skipped"`
	FilesRestored    int                 `json:"files_restored"`
	FilesDeleted     int                 `json:"files_deleted"`
	ChangedFiles     []checkpoint.Change `json:"changed_files,omitempty"`
	Mode             string              `json:"mode"`
	CodeOnly         bool                `json:"code_only"`
	DryRun           bool                `json:"dry_run"`
}

// Run rewinds a session at the target message. Mode "both" (the default)
// restores files and truncates the conversation; "conversation" truncates only
// the conversation; "code" restores files and leaves the conversation and the
// checkpoints untouched. NoFiles is a shorthand for conversation mode. With
// DryRun it only reports the difference.
func Run(ctx context.Context, st *session.Store, cp *checkpoint.Store, opts Options) (Result, error) {
	if opts.SessionID == "" {
		return Result{}, fmt.Errorf("session id is required")
	}
	mode := opts.Mode
	if opts.NoFiles {
		mode = ModeConversation
	}
	if mode == "" {
		mode = ModeBoth
	}
	switch mode {
	case ModeBoth, ModeConversation, ModeCode:
	default:
		return Result{}, fmt.Errorf("invalid rewind mode %q", mode)
	}
	plan, err := st.PlanRewind(ctx, opts.SessionID, opts.MessageSeq)
	if err != nil {
		return Result{}, err
	}
	res := Result{
		SessionID:       opts.SessionID,
		MessageSeq:      plan.MessageSeq,
		RemovedMessages: plan.RemovedMessages,
		Mode:            mode,
		CodeOnly:        mode == ModeCode,
		DryRun:          opts.DryRun,
	}
	if mode == ModeConversation {
		res.ConversationOnly = true
		res.FilesSkipped = true
	} else {
		if opts.Root == "" {
			return Result{}, fmt.Errorf("workspace root is required")
		}
		entries, err := cp.Snapshot(ctx, opts.SessionID, plan.MessageAt)
		if err != nil {
			return Result{}, err
		}
		if len(entries) == 0 {
			if mode != ModeCode {
				res.ConversationOnly = true
			}
		} else {
			changes, err := checkpoint.Diff(opts.Root, entries)
			if err != nil {
				return Result{}, err
			}
			res.ChangedFiles = changes
			actions := make(map[string]string, len(changes))
			for _, c := range changes {
				actions[c.Path] = c.Action
				if c.Action == "deleted" {
					res.FilesDeleted++
				} else {
					res.FilesRestored++
				}
			}
			var apply []checkpoint.Entry
			for _, e := range entries {
				if actions[e.Path] != "" {
					apply = append(apply, e)
				}
			}
			if !opts.DryRun {
				restored, deleted, err := checkpoint.Revert(opts.Root, apply)
				if err != nil {
					return Result{}, err
				}
				res.FilesRestored, res.FilesDeleted = restored, deleted
			}
		}
	}
	if opts.DryRun {
		return res, nil
	}
	if mode == ModeCode {
		res.RemovedMessages = 0
		return res, nil
	}
	removed, err := st.ApplyRewind(ctx, plan)
	if err != nil {
		return Result{}, err
	}
	res.RemovedMessages = removed
	if _, err := cp.DeleteAfter(ctx, opts.SessionID, plan.MessageAt); err != nil {
		return Result{}, err
	}
	return res, nil
}
