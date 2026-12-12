---
name: cc-release-v010
description: "Manual release checklist for CreateCode v0.10.0 (3-OS desktop OSS release: AGPL-3.0, unsigned + SHA-256 + GitHub Attestations; Android/iOS experimental, v0.11.0+). Invoke explicitly with /cc-release-v010."
disable-model-invocation: true
---

# CreateCode `v0.10.0` OSS Release Checklist

Use this checklist before cutting the `v0.10.0` SemVer tag (3-OS desktop release: Windows, macOS, Linux — desktop app, CLI, and the web UI in a desktop browser).

## 1. Locked Release Decisions (Do Not Re-Open Without User Approval)
- **License**: `AGPL-3.0` (`LICENSE` at repo root + `THIRD_PARTY_NOTICES.md` for bundled Go/npm dependencies).
- **Platforms (`v0.10.0`)**: Windows, macOS, and Linux only (desktop app, CLI, and the web UI in a desktop browser). Android and iPhone (iOS) are out of scope. The mobile code (Tailscale `tsnet` + PWA: iOS 18.4+ Declarative Web Push, `Last-Event-ID` SSE, `visualViewport`, `safe-area-inset`) stays in the tree as experimental: not supported, not release-tested, no real-device acceptance. Official mobile support and the Capacitor v9 native shell are deferred to `v0.11.0+`.
- **Signing**: Ship unsigned binaries + `checksums.txt` (SHA-256) + GitHub Attestations (`actions/attest@v4`). macOS notarization and Windows Authenticode signing are deferred to `v0.11.0+`.

## 2. Repository Hygiene & OSS Sanitization
- Confirm no personal paths, private logs, or real operator handles appear in tracked docs or fixtures (use fictional names such as `AcmeLedger` / `Gradebook` and `C:\src\...` paths). Re-run: `git grep -nIiE -f .claude/private-terms.txt -- . ":!docs/createcode-session-log-2026-10.md"`. `.claude/private-terms.txt` is untracked (gitignored): one extended regex per line for the maintainer's username, local folders and private project names, kept only on the maintainer's machine so the public tree never names them. The only accepted hit is `.claude/settings.json` (`claudeMdExcludes` for the maintainer's parent workspace, no username).
- Verify `docs/createcode-session-log-2026-10.md`, `.env`, and `teapot.config.json` are excluded from release artifacts and git history.
- **Manual blocker (maintainer only, agents must not do this):** `docs/createcode-session-log-2026-10.md` is untracked today but still exists in git history (commits `5b25e9b`, `486dec6`). Before the repository becomes public, the maintainer must either publish from a fresh history or rewrite history to drop it (`git filter-repo --invert-paths --path docs/createcode-session-log-2026-10.md`), then move the local file out of the working tree by hand. Also review historical commit author names/e-mails and the untracked local `work/` and `desktop/work/` screenshot folders, which were removed from tracking in Phase 4 Part 1 but remain in history.
- Run `node scripts/check-licenses.mjs`; resolve every GPL warning (GPL-2.0-only is incompatible with `AGPL-3.0-only`) and review `unknown` modules (most are tool dependencies missing from the local module cache; run `go mod download all` first).
- Confirm `PRODUCT.md`, `DESIGN.md`, `PROJECT-MAP.md`, `KNOWN-ISSUES.md`, and `docs/createcode-v0.10.0-roadmap.md` reflect the actual shipped state.

## 3. Automated Quality Gates
1. Backend: `go vet ./...` and `go test -race ./...` pass with 0 failures.
2. Frontend: `npm run typecheck`, `npm run lint`, `npm run test`, and `npm run build` inside `desktop/frontend` pass cleanly.
3. Visual QA: Run `cc-design-verify` on desktop (light/dark) to confirm zero clipping, overflow, or contrast regressions. The mobile PWA viewports (`390x844`, `360x800`) are optional and not a `v0.10.0` release gate (mobile is experimental, `v0.11.0+`).
4. Security: Run built-in `/security-review` and `/code-review` on the release diff.

## 4. Packaging & Release CI (GoReleaser OSS + Native Runners)
- **Linux**: desktop `.deb` / `.rpm` (`createcode-desktop`, depends on the system WebKitGTK 4.1) and a thin AppImage (no bundled libraries), plus the CLI `.deb` / `.rpm` / tarball. The `release-desktop.yml` smoke job must show rendered content for both the AppImage and the installed `.deb`.
- **Windows**: NSIS installer / portable zip + server CLI zip.
- **macOS**: Universal `.app` / `.dmg` + server CLI tarball (document Gatekeeper first-run instructions in release notes since binaries are unsigned in `v0.10.0`).
- **Verification**: Confirm `checksums.txt` (SHA-256) and GitHub Attestations (`actions/attest@v4`) are attached to the GitHub Release for every artifact.

## 5. Post-Tag Smoke Check
- Install/extract release artifact on a clean directory (never live `~/.createcode`), verify first-run onboarding, Workspace Trust prompt, and a local session run on Windows (real machine) and macOS / Linux (automated launch-and-screenshot smoke job). The PWA `tsnet` reconnect check is optional and not a `v0.10.0` release gate (mobile is experimental, `v0.11.0+`).
