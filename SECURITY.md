# Security Policy

CreateCode runs a coding agent with access to your files, your shell, and your
model provider keys, and it can serve a web UI to other devices. We treat
security reports as the highest-priority work in this project.

## Reporting a vulnerability

**Do not open a public issue, discussion, or pull request for a vulnerability.**

Report it privately through GitHub Private Vulnerability Reporting:

1. Go to <https://github.com/nemuio-o/createcode/security/advisories/new>
   (repository **Security** tab, then **Report a vulnerability**).
2. Describe the issue, the affected version (`createcode version --json`), your
   operating system, and the steps to reproduce it.
3. Include the impact you expect (for example: token disclosure, approval
   bypass, path escape out of the workspace, remote code execution).

Please do not include real API keys, tokens, or private source code in a report.
Redact them; we will ask for anything else we need inside the private advisory.

## What to expect

| Step | Target |
| --- | --- |
| Initial response (acknowledgement and first assessment) | **Within 14 days** of the report |
| Status updates while we work on a fix | At least every 14 days |
| Fix and coordinated disclosure | Within 90 days of the report, sooner for actively exploited issues |

We will agree on the disclosure date with you, credit you in the advisory and
in `CHANGELOG.md` unless you ask to stay anonymous, and request a CVE through
GitHub when the issue qualifies. If we decide a report is not a vulnerability,
we will explain why inside the private advisory before closing it.

## Supported versions

CreateCode is pre-1.0. Only the latest released minor line receives security
fixes; upgrade with `createcode update`.

| Version | Supported |
| --- | --- |
| `0.10.x` (latest release) | Yes |
| Older `0.x` releases and unreleased branches | No |

## Scope

In scope:

- The `createcode` CLI and the `createcode-server` HTTP API (`internal/server`),
  including authentication (`CREATECODE_SERVE_TOKEN`, loopback serve tokens,
  browser sessions and CSRF), approvals, sandboxing, and Workspace Trust.
- The desktop app (Wails) on Windows, macOS, and Linux, and the web UI served
  by `createcode serve --web` in a desktop browser. The mobile PWA, `tsnet`
  pairing, and Web Push remain in scope as experimental features in `v0.10.0`
  (not supported and not release-tested until `v0.11.0+`, but security reports
  are still welcome).
- The credential store (`~/.createcode/secrets.json` and the OS keychain,
  DPAPI, or Secret Service key it relies on).
- MCP and plugin handling (OAuth, trust prompts, command consent).
- Release artifacts: checksums, GitHub Attestations, and `createcode update`
  verification.

Out of scope:

- Vulnerabilities in model providers, MCP servers, or plugins you install
  yourself, unless CreateCode fails to enforce its own boundary around them.
- Actions you approved explicitly, or commands you ran with `--yolo` /
  `CREATECODE_APPROVAL_MODE=bypass`, which disable approvals by design.
- Attacks that need an attacker who already controls your user account or your
  machine.
- Missing hardening without a demonstrated impact (for example, header
  recommendations from automated scanners).

## Release integrity

Release binaries are not code-signed in `0.x`. Each release publishes SHA-256
checksums and GitHub Artifact Attestations; see
[README.md](README.md#verify-a-download) for the verification steps. A binary
that fails either check must not be run; report it as described above.
