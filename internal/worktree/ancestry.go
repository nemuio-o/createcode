package worktree

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
)

const (
	ancestryDeadline       = 10 * time.Second
	ancestryPathOutputMax  = 512 << 10
	ancestryOverlapPathMax = 20
)

// AncestryNode is one registered worktree and the commit currently checked
// out there. Paths are returned only because the existing worktree API already
// exposes them to the explicitly selected repository.
type AncestryNode struct {
	ID       string `json:"id"`
	Path     string `json:"path"`
	Branch   string `json:"branch"`
	Head     string `json:"head"`
	Detached bool   `json:"detached"`
	Current  bool   `json:"current"`
}

// AncestryEdge compares another worktree only with the selected current
// worktree. OverlapPaths are committed path names after the common ancestor;
// they are not a prediction that Git will report a merge conflict.
type AncestryEdge struct {
	From             string   `json:"from"`
	To               string   `json:"to"`
	Relation         string   `json:"relation"`
	BaseCommit       string   `json:"base_commit,omitempty"`
	CurrentAhead     int      `json:"current_ahead"`
	OtherAhead       int      `json:"other_ahead"`
	OverlapPaths     []string `json:"overlap_paths"`
	OverlapTruncated bool     `json:"overlap_truncated"`
	PartialReason    string   `json:"partial_reason,omitempty"`
}

// AncestryGraph is a bounded, read-only comparison from the selected
// worktree to the other entries in the current repository snapshot.
type AncestryGraph struct {
	ObservedAt    string         `json:"observed_at"`
	Nodes         []AncestryNode `json:"nodes"`
	Edges         []AncestryEdge `json:"edges"`
	Truncated     bool           `json:"truncated"`
	Partial       bool           `json:"partial"`
	PartialReason string         `json:"partial_reason,omitempty"`
	Source        string         `json:"source"`
}

type boundedBuffer struct {
	buf       bytes.Buffer
	max       int
	truncated bool
}

func (b *boundedBuffer) Write(p []byte) (int, error) {
	remaining := b.max - b.buf.Len()
	if remaining > 0 {
		if len(p) > remaining {
			_, _ = b.buf.Write(p[:remaining])
			b.truncated = true
		} else {
			_, _ = b.buf.Write(p)
		}
	} else if len(p) > 0 {
		b.truncated = true
	}
	// Continue draining the subprocess pipe while retaining only the bounded prefix.
	return len(p), nil
}

type pathList struct {
	paths     []string
	truncated bool
}

// AnalyzeAncestry builds a graph anchored on currentRoot. It reads commit IDs,
// merge bases, ahead counts and tracked committed path names only. It never
// reads file contents, changes refs, or touches the worktree/index. A slow or
// malformed comparison returns a partial graph while preserving the base
// worktree listing.
func AnalyzeAncestry(ctx context.Context, repoRoot string, entries []Entry, currentRoot string, listingTruncated bool) (AncestryGraph, error) {
	graph := AncestryGraph{
		ObservedAt: time.Now().UTC().Format(time.RFC3339Nano),
		Nodes:      make([]AncestryNode, 0, len(entries)),
		Edges:      make([]AncestryEdge, 0, len(entries)),
		Truncated:  listingTruncated,
		Source:     "Git worktree HEADs and committed paths since merge-base; uncommitted changes are excluded and overlap is not a merge-conflict prediction",
	}
	if listingTruncated {
		graph.Partial = true
		graph.PartialReason = "Only the first 50 registered worktrees are included"
	}

	currentIndex := -1
	for i, entry := range entries {
		current := sameAncestryPath(entry.Path, currentRoot)
		node := AncestryNode{ID: fmt.Sprintf("worktree-%d", i+1), Path: entry.Path, Branch: entry.Branch, Head: strings.ToLower(entry.Head), Detached: entry.Detached, Current: current}
		graph.Nodes = append(graph.Nodes, node)
		if current {
			if currentIndex >= 0 {
				return AncestryGraph{}, fmt.Errorf("selected worktree identity is ambiguous")
			}
			currentIndex = i
		}
	}
	if currentIndex < 0 {
		return AncestryGraph{}, fmt.Errorf("selected worktree is missing from the repository worktree list")
	}
	current := graph.Nodes[currentIndex]
	if !validCommitID(current.Head) {
		graph.Partial = true
		appendGraphReason(&graph, "The selected worktree has no valid HEAD commit ID")
		return graph, nil
	}

	compareCtx, cancel := context.WithTimeout(ctx, ancestryDeadline)
	defer cancel()
	pathCache := make(map[string]pathList, len(entries))
	loadPaths := func(base, head string) (pathList, error) {
		key := base + "\x00" + head
		if found, ok := pathCache[key]; ok {
			return found, nil
		}
		result, err := gitNameOnly(compareCtx, repoRoot, base, head)
		if err == nil {
			pathCache[key] = result
		}
		return result, err
	}

	for i, other := range graph.Nodes {
		if i == currentIndex {
			continue
		}
		edge := AncestryEdge{From: current.ID, To: other.ID, OverlapPaths: []string{}}
		if !validCommitID(other.Head) {
			edge.Relation = "unknown"
			edge.PartialReason = "Worktree HEAD commit ID is unavailable"
			graph.Edges = append(graph.Edges, edge)
			graph.Partial = true
			appendGraphReason(&graph, edge.PartialReason)
			continue
		}
		if current.Head == other.Head {
			edge.Relation = "same_head"
			edge.BaseCommit = current.Head
			graph.Edges = append(graph.Edges, edge)
			continue
		}
		if compareCtx.Err() != nil {
			edge.Relation = "unknown"
			edge.PartialReason = "Ancestry comparison exceeded its 10 second time limit"
			graph.Edges = append(graph.Edges, edge)
			graph.Partial = true
			graph.Truncated = true
			appendGraphReason(&graph, edge.PartialReason)
			continue
		}

		countsOutput, err := git(compareCtx, repoRoot, "rev-list", "--left-right", "--count", current.Head+"..."+other.Head)
		if err != nil {
			edge.Relation = "unknown"
			edge.PartialReason = "Commit distance could not be read"
			graph.Edges = append(graph.Edges, edge)
			graph.Partial = true
			appendGraphReason(&graph, edge.PartialReason)
			continue
		}
		if edge.CurrentAhead, edge.OtherAhead, err = parseAheadCounts(countsOutput); err != nil {
			edge.Relation = "unknown"
			edge.PartialReason = "Commit distance output was malformed"
			graph.Edges = append(graph.Edges, edge)
			graph.Partial = true
			appendGraphReason(&graph, edge.PartialReason)
			continue
		}

		baseOutput, err := git(compareCtx, repoRoot, "merge-base", current.Head, other.Head)
		if err != nil {
			var exit *exec.ExitError
			if errors.As(err, &exit) && exit.ExitCode() == 1 {
				edge.Relation = "unrelated"
			} else {
				edge.Relation = "unknown"
				edge.PartialReason = "Common commit ancestry could not be read"
				graph.Partial = true
				appendGraphReason(&graph, edge.PartialReason)
			}
			graph.Edges = append(graph.Edges, edge)
			continue
		}
		base := strings.ToLower(strings.TrimSpace(baseOutput))
		if !validCommitID(base) {
			edge.Relation = "unknown"
			edge.PartialReason = "Common ancestor output was malformed"
			graph.Edges = append(graph.Edges, edge)
			graph.Partial = true
			appendGraphReason(&graph, edge.PartialReason)
			continue
		}
		edge.BaseCommit = base
		switch {
		case edge.CurrentAhead == 0 && edge.OtherAhead == 0:
			edge.Relation = "same_head"
		case edge.CurrentAhead == 0:
			edge.Relation = "current_ancestor"
		case edge.OtherAhead == 0:
			edge.Relation = "other_ancestor"
		default:
			edge.Relation = "diverged"
		}

		currentPaths, currentErr := loadPaths(base, current.Head)
		otherPaths, otherErr := loadPaths(base, other.Head)
		if currentErr != nil || otherErr != nil {
			edge.PartialReason = "Committed path overlap could not be fully read"
			if compareCtx.Err() != nil {
				edge.PartialReason = "Committed path comparison exceeded its 10 second time limit"
				graph.Truncated = true
			}
			graph.Partial = true
			appendGraphReason(&graph, edge.PartialReason)
		} else {
			currentSet := make(map[string]struct{}, len(currentPaths.paths))
			for _, path := range currentPaths.paths {
				currentSet[path] = struct{}{}
			}
			for _, path := range otherPaths.paths {
				if _, ok := currentSet[path]; ok {
					edge.OverlapPaths = append(edge.OverlapPaths, path)
				}
			}
			sort.Strings(edge.OverlapPaths)
			edge.OverlapTruncated = currentPaths.truncated || otherPaths.truncated || len(edge.OverlapPaths) > ancestryOverlapPathMax
			if len(edge.OverlapPaths) > ancestryOverlapPathMax {
				edge.OverlapPaths = edge.OverlapPaths[:ancestryOverlapPathMax]
			}
			if edge.OverlapTruncated {
				graph.Partial = true
				graph.Truncated = true
				appendGraphReason(&graph, "Some committed paths were omitted by the comparison limits")
			}
		}
		graph.Edges = append(graph.Edges, edge)
	}
	return graph, nil
}

func gitNameOnly(ctx context.Context, repoRoot, base, head string) (pathList, error) {
	cmd := exec.CommandContext(ctx, "git", "diff", "--name-only", "-z", "--no-renames", base, head, "--")
	cmd.Dir = repoRoot
	stdout := &boundedBuffer{max: ancestryPathOutputMax}
	cmd.Stdout = stdout
	cmd.Stderr = io.Discard
	if err := cmd.Run(); err != nil {
		return pathList{}, err
	}
	text := stdout.buf.String()
	parts := strings.Split(text, "\x00")
	if text != "" && !strings.HasSuffix(text, "\x00") {
		parts = parts[:len(parts)-1]
	}
	paths := make([]string, 0, len(parts))
	for _, path := range parts {
		if path != "" {
			paths = append(paths, filepath.ToSlash(path))
		}
	}
	sort.Strings(paths)
	return pathList{paths: paths, truncated: stdout.truncated}, nil
}

func parseAheadCounts(value string) (int, int, error) {
	fields := strings.Fields(value)
	if len(fields) != 2 {
		return 0, 0, fmt.Errorf("expected two commit counts")
	}
	left, err := strconv.Atoi(fields[0])
	if err != nil || left < 0 {
		return 0, 0, fmt.Errorf("invalid left commit count")
	}
	right, err := strconv.Atoi(fields[1])
	if err != nil || right < 0 {
		return 0, 0, fmt.Errorf("invalid right commit count")
	}
	return left, right, nil
}

func validCommitID(value string) bool {
	if len(value) != 40 && len(value) != 64 {
		return false
	}
	for _, r := range value {
		if !(r >= '0' && r <= '9' || r >= 'a' && r <= 'f' || r >= 'A' && r <= 'F') {
			return false
		}
	}
	return true
}

func sameAncestryPath(left, right string) bool {
	canonicalize := func(path string) string {
		absolute, err := filepath.Abs(filepath.Clean(path))
		if err != nil {
			return ""
		}
		if resolved, err := filepath.EvalSymlinks(absolute); err == nil {
			absolute = resolved
		}
		return filepath.Clean(absolute)
	}
	left, right = canonicalize(left), canonicalize(right)
	if left == "" || right == "" {
		return false
	}
	if runtime.GOOS == "windows" {
		return strings.EqualFold(left, right)
	}
	return left == right
}

func appendGraphReason(graph *AncestryGraph, reason string) {
	if reason == "" || strings.Contains(graph.PartialReason, reason) {
		return
	}
	if graph.PartialReason != "" {
		graph.PartialReason += "; "
	}
	graph.PartialReason += reason
}
