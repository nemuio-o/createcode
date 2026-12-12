@AGENTS.md

## Claude Code workspace conventions

- **Path-scoped rules** load automatically from `.claude/rules/` when you read or edit matching files (`go-server.md`, `desktop-frontend.md`, `desktop-wails.md`). Do not duplicate their contents here.
- **Deterministic guardrails** live in `.claude/settings.json` (`permissions.deny` protects operator logs, secrets, worktrees, and destructive deletions). Treat any denial as a hard boundary.
- **Project skills** live in `.claude/skills/`: design (`cc-spacing`, `cc-components`, `cc-color`, `cc-design-verify`), Go backend (`cc-go-backend`, auto-scoped to `cmd/**` & `internal/**`, also reusable via `cmdc --no-skills --skill .claude/skills/cc-go-backend`), and manual release checklist (`/cc-release-v010`). Load `cc-design-verify` before claiming any `desktop/frontend` visual change is complete.
- **Built-in workflows**: Prefer `/code-review` and `/security-review` before PR merge. Use `/goal "<verifiable command condition>, or stop after 20 turns"` only for objective test/lint/build gates (never subjective visual design). Keep `/effort ultracode off` for routine tasks.
- **Communication**: Respond to the user in Japanese with concise, evidence-based reports (measured numbers before/after, what was verified, and what was not verified). Keep code, comments, and UI source strings in English (`t(en, ja)`).
- **Current priority**: Complete Phase 0 (F2 screenshot review & PR merge, F3 doc alignment) in `docs/createcode-v0.10.0-roadmap.md`, then proceed sequentially through Phase 1–4 toward the 3-OS desktop (Windows/macOS/Linux) `v0.10.0` OSS release (AGPL-3.0, unsigned + SHA-256 + Attestations). Android/iOS are out of scope for `v0.10.0`: the mobile PWA and `tsnet` stay in the tree as experimental (not supported, not release-tested); official mobile support (PWA hardening and the Capacitor v9 native shell) and code signing are deferred to `v0.11.0+`.
