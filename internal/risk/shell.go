package risk

import (
	"strings"
)

// assessShell classifies a bash call. A command runs inside the sandbox only
// when the OS sandbox is on, the caller did not ask to leave it, and no
// network word appears. Destructive and protected-path commands still run
// inside the sandbox once approved, because they do not need to leave it.
//
// Word matching is deliberately broad: a false positive costs one prompt,
// while a false negative is still contained by the OS sandbox (no network,
// writes limited to the workspace). The residual risk is a destructive
// command this list does not name, run inside the workspace; see
// KNOWN-ISSUES.md.
func (c Context) assessShell(command string, sandboxArg any) Assessment {
	command = strings.TrimSpace(command)
	if command == "" {
		return high(ReasonUnknownTool, "(empty command)")
	}
	if b, ok := sandboxArg.(bool); ok && !b {
		return high(ReasonUnsandboxed, "sandbox: false")
	}
	if !c.ShellSandboxed {
		return high(ReasonUnsandboxed, "OS sandbox unavailable")
	}
	words := shellWords(command)
	if w := networkWord(words); w != "" {
		return high(ReasonNetwork, w)
	}
	if w := destructiveWord(words); w != "" {
		res := high(ReasonDestructive, w)
		res.Sandboxed = true
		return res
	}
	if w := protectedWord(words); w != "" {
		res := high(ReasonProtectedPath, w)
		res.Sandboxed = true
		return res
	}
	return Assessment{Tier: TierBoundary, Sandboxed: true}
}

// SandboxedShell reports whether an approved bash call with these arguments
// runs inside the OS sandbox. Calls that need the network or asked to leave
// the sandbox run outside it (they were approved at the gate).
func SandboxedShell(c Context, command string, sandboxArg any) bool {
	return c.assessShell(command, sandboxArg).Sandboxed
}

// shellWords splits a command into lower-case words on whitespace, quotes and
// shell operators, and strips a trailing ".exe" / ".cmd" / ".ps1" from each.
func shellWords(command string) []string {
	fields := strings.FieldsFunc(strings.ToLower(command), func(r rune) bool {
		switch r {
		case ' ', '\t', '\n', '\r', ';', '|', '&', '(', ')', '`', '"', '\'', '<', '>', '{', '}', '$', '=', ',':
			return true
		}
		return false
	})
	out := make([]string, 0, len(fields))
	for _, f := range fields {
		f = strings.ReplaceAll(f, `\`, "/")
		if i := strings.LastIndex(f, "/"); i >= 0 && i < len(f)-1 && !strings.HasPrefix(f, ".") && !strings.HasPrefix(f, "-") {
			// A program given by path (C:/tools/curl.exe, /usr/bin/curl) is
			// judged by its base name; other path words keep their full form.
			base := f[i+1:]
			if isProgramName(base) {
				f = base
			}
		}
		for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
			f = strings.TrimSuffix(f, ext)
		}
		if f != "" {
			out = append(out, f)
		}
	}
	return out
}

func isProgramName(base string) bool {
	for _, ext := range []string{".exe", ".cmd", ".bat", ".ps1"} {
		base = strings.TrimSuffix(base, ext)
	}
	return networkPrograms[base] || destructivePrograms[base] || base == "git" || base == "npm" || base == "go"
}

// networkPrograms always reach the network.
var networkPrograms = map[string]bool{
	"curl": true, "wget": true, "invoke-webrequest": true, "iwr": true, "invoke-restmethod": true, "irm": true,
	"ssh": true, "scp": true, "sftp": true, "rsync": true, "ftp": true, "nc": true, "ncat": true, "netcat": true,
	"telnet": true, "start-bitstransfer": true, "bitsadmin": true, "certutil": true,
	"npx": true, "pnpx": true, "bunx": true, "gh": true, "kubectl": true, "helm": true, "aws": true, "gcloud": true,
	"az": true, "wrangler": true, "vercel": true, "netlify": true, "flyctl": true, "brew": true, "apt": true,
	"apt-get": true, "dnf": true, "yum": true, "pacman": true, "choco": true, "winget": true, "scoop": true,
	"gem": true, "nslookup": true, "ping": true, "dig": true,
}

// networkSubcommands maps a program to subcommands that reach the network.
var networkSubcommands = map[string]map[string]bool{
	"git":    set("push", "pull", "fetch", "clone", "ls-remote", "submodule", "remote", "send-email", "request-pull"),
	"npm":    set("install", "i", "ci", "add", "update", "upgrade", "publish", "exec", "x", "login", "audit", "outdated", "view", "info", "init", "create"),
	"pnpm":   set("install", "i", "add", "update", "up", "upgrade", "publish", "dlx", "exec", "audit", "outdated", "create"),
	"yarn":   set("install", "add", "upgrade", "up", "publish", "dlx", "create", "npm"),
	"bun":    set("install", "i", "add", "update", "publish", "x", "create"),
	"pip":    set("install", "download", "index"),
	"pip3":   set("install", "download", "index"),
	"uv":     set("pip", "add", "sync", "lock", "tool", "run", "python"),
	"poetry": set("install", "add", "update", "lock", "publish"),
	"go":     set("get", "install", "mod"),
	"cargo":  set("install", "add", "update", "fetch", "publish", "search", "login"),
	"docker": set("pull", "push", "login", "run", "build", "compose"),
	"podman": set("pull", "push", "login", "run", "build"),
	"dotnet": set("restore", "add", "tool", "nuget"),
}

// destructivePrograms delete or overwrite data.
var destructivePrograms = map[string]bool{
	"rm": true, "rmdir": true, "rd": true, "del": true, "erase": true, "remove-item": true, "ri": true,
	"unlink": true, "shred": true, "truncate": true, "dd": true, "mkfs": true, "diskpart": true,
	"clear-content": true, "clc": true, "robocopy": true, "move-item": true, "mi": true,
}

// gitAlwaysDestructive are Git subcommands that discard or rewrite work.
var gitAlwaysDestructive = set("reset", "clean", "restore", "rebase", "rm", "filter-branch", "filter-repo", "update-ref", "reflog", "gc", "prune", "worktree")

// gitDestructiveFlags turn otherwise safe Git subcommands destructive:
// "checkout -- file", "switch --discard-changes", "branch -D", "stash drop".
var gitDestructiveFlags = map[string]map[string]bool{
	"checkout": set("--", ".", "-f", "--force", "--ours", "--theirs", "-b", "-B"),
	"switch":   set("--discard-changes", "-f", "--force", "-C"),
	"branch":   set("-d", "-D", "--delete", "-f", "--force", "-m", "-M"),
	"tag":      set("-d", "--delete", "-f", "--force"),
	"stash":    set("drop", "clear", "pop"),
}

func gitDestructive(words []string, i int) string {
	sub, at := subcommandAt(words, i)
	if sub == "" {
		return ""
	}
	if gitAlwaysDestructive[sub] {
		return "git " + sub
	}
	flags, ok := gitDestructiveFlags[sub]
	if !ok {
		return ""
	}
	for _, w := range words[at+1:] {
		if flags[w] {
			return "git " + sub + " " + w
		}
	}
	return ""
}

func set(values ...string) map[string]bool {
	m := make(map[string]bool, len(values))
	for _, v := range values {
		m[v] = true
	}
	return m
}

func networkWord(words []string) string {
	for i, w := range words {
		if networkPrograms[w] {
			return w
		}
		if subs, ok := networkSubcommands[w]; ok {
			if sub := subcommand(words, i); subs[sub] {
				return w + " " + sub
			}
		}
		if strings.HasPrefix(w, "http:") || strings.HasPrefix(w, "https:") || strings.HasPrefix(w, "ftp:") || strings.HasPrefix(w, "ssh:") {
			return w
		}
	}
	return ""
}

func destructiveWord(words []string) string {
	for i, w := range words {
		if destructivePrograms[w] {
			return w
		}
		if w == "git" {
			if d := gitDestructive(words, i); d != "" {
				return d
			}
		}
	}
	return ""
}

// protectedWord finds a word naming a protected path (.git/hooks, .createcode,
// .claude, .mcp.json, .env, ...). A bare ".git" is not flagged because many
// read-only Git commands print it; writes into .git outside hooks and config
// stay inside the sandbox boundary.
func protectedWord(words []string) string {
	for _, w := range words {
		w = strings.TrimPrefix(w, "./")
		if w == "" {
			continue
		}
		if strings.HasPrefix(w, ".git/hooks") || strings.HasPrefix(w, ".git/config") || strings.Contains(w, "/.git/hooks") || strings.Contains(w, "core.hookspath") {
			return w
		}
		segments := strings.Split(w, "/")
		for i, s := range segments {
			if s == ".git" {
				continue
			}
			rel := strings.Join(segments[i:], "/")
			if protectedPath(rel) {
				return w
			}
		}
	}
	return ""
}

// subcommand returns the first word after words[i] that is not a flag.
func subcommand(words []string, i int) string {
	sub, _ := subcommandAt(words, i)
	return sub
}

// subcommandAt is subcommand plus its index. Words are lower-cased, so "-c"
// covers Git's -C (directory) and -c (config) options; their value is skipped.
// A -c value split on "=" ("core.x" "value") skips both halves.
func subcommandAt(words []string, i int) (string, int) {
	for j := i + 1; j < len(words); j++ {
		w := words[j]
		if w == "-c" || w == "--git-dir" || w == "--work-tree" || w == "--namespace" {
			j++
			if j+1 < len(words) && strings.Contains(words[j], ".") && !strings.HasPrefix(words[j+1], "-") && words[j] != "." {
				// "-c name=value" was split into two words; skip the value too
				// unless it is itself a known subcommand.
				if !knownSubcommand(words[i], words[j+1]) {
					j++
				}
			}
			continue
		}
		if strings.HasPrefix(w, "-") {
			continue
		}
		return w, j
	}
	return "", -1
}

func knownSubcommand(program, w string) bool {
	if subs, ok := networkSubcommands[program]; ok && subs[w] {
		return true
	}
	if program == "git" {
		if gitAlwaysDestructive[w] || gitDestructiveFlags[w] != nil {
			return true
		}
		switch w {
		case "status", "diff", "log", "show", "add", "commit", "merge", "cherry-pick", "revert", "init", "config", "blame", "grep":
			return true
		}
	}
	return false
}
