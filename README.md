# CreateCode

Local-first open-source AI coding workspace for your terminal, desktop, and browser.

[![Release](https://img.shields.io/github/v/release/nemuio-o/createcode?display_name=tag)](https://github.com/nemuio-o/createcode/releases)
[![CI](https://github.com/nemuio-o/createcode/actions/workflows/ci.yml/badge.svg)](https://github.com/nemuio-o/createcode/actions/workflows/ci.yml)
[![License: AGPL-3.0](https://img.shields.io/badge/license-AGPL--3.0--only-blue.svg)](LICENSE)

[Install](#install) · [Quick start](#quick-start) · [Providers](#supported-providers) · [Documentation](#documentation) · [日本語](#日本語の概要)

> [!NOTE]
> CreateCode is pre-1.0 (`v0.10.0` is the first public release). Minor releases (`0.x`) may introduce breaking changes; see the [versioning policy](CHANGELOG.md#versioning-and-breaking-changes-in-0x). Desktop support covers **Windows, macOS, and Linux**; mobile phone access over the web UI is experimental in `v0.10.0`.

---

## Overview

CreateCode is a coding agent that runs directly in your local project folders with no cloud backend. Give it a task and it reads and edits files, runs shell commands in a sandbox, tracks diffs and checkpoints, and pauses for your approval before anything risky.

Every interface connects to the same local HTTP API (`createcode-server`), so sessions, approvals, plans, and history stay in sync across surfaces:

| Surface | Entry point | Status in `v0.10.0` |
| --- | --- | --- |
| **CLI** | `createcode` / `createcode chat` / `createcode run` | Supported (Windows, macOS, Linux) |
| **Desktop App** | Native Wails GUI (`CreateCode`) | Supported (Windows, macOS, Linux) |
| **Web UI** | `createcode serve --web` (desktop browser) | Supported |
| **Mobile / PWA** | QR pairing, Tailscale `tsnet`, Web Push | Experimental (planned for `v0.11.0+`) |

## Key Capabilities

- **Sandboxed execution and explicit approvals** — Commands run inside an OS sandbox where supported (Windows AppContainer in `v0.10.0`). Actions are classified into boundary vs. high-risk tiers, and destructive operations require two-step confirmation.
- **Workspace Trust** — Untrusted folders open in Restricted Mode with project-local pre-approval rules, hooks, and custom environment overrides disabled until you explicitly grant trust.
- **Full runtime control** — Queue follow-up instructions mid-run, interrupt cleanly with `Esc`, rewind code, conversation, or both (`/rewind`), enforce wall-clock run timeouts, retry from a failed step, and track token and cost usage.
- **Provider-agnostic** — Connect to OpenAI-compatible endpoints, the Anthropic Messages API, or Google Gemini, with API key rotation and fallback models.
- **Extensible by design** — Supports Model Context Protocol (MCP) servers (including OAuth 2.1 + PKCE), skills, lifecycle hooks, custom commands, agent definitions, plugins with digest-verified trust, and ACP (`stdio` JSON-RPC).
- **Local-first and verifiable** — All state, sessions, and encrypted credentials live locally under `~/.createcode`. Release artifacts include SHA-256 checksums and GitHub build provenance attestations.

## Supported Providers

| Provider | Support | Notes |
| --- | --- | --- |
| **OpenAI-compatible** | Native | OpenAI, OpenRouter, DeepSeek, Ollama, LM Studio, or any custom `base_url` |
| **Anthropic** | Native | Anthropic Messages API with tool calling and multimodal input |
| **Google Gemini** | Native | Gemini API with tool calling and multimodal input |

Credentials are stored in your OS keyring (Windows Credential Manager, macOS Keychain, Linux Secret Service) via envelope encryption, falling back to an owner-only encrypted file when no keyring daemon is available.

## Install

Download prebuilt binaries and installers from [GitHub Releases](https://github.com/nemuio-o/createcode/releases).

### Desktop App

| Platform | File | Notes |
| --- | --- | --- |
| Windows (`amd64`) | `CreateCode_0.10.0_windows_amd64_setup.exe` / `_portable.zip` | Installer or portable archive (requires Edge WebView2) |
| macOS (`arm64` / `amd64`) | `CreateCode_0.10.0_darwin_<arch>.zip` | Contains `CreateCode.app` |
| Linux (`amd64` / `x86_64`) | `.deb` / `.rpm` / `.AppImage` | Packages install GTK3 / WebKitGTK 4.1 automatically |

### CLI & Server

| Platform | File | Contents |
| --- | --- | --- |
| Windows (`amd64`, `arm64`) | `createcode_0.10.0_windows_<arch>.zip` | `createcode`, `createcode-server`, `web/` |
| macOS (`amd64`, `arm64`) | `createcode_0.10.0_darwin_<arch>.tar.gz` | `createcode`, `createcode-server`, `web/` |
| Linux (`amd64`, `arm64`) | `.tar.gz`, `.deb`, `.rpm` | `createcode`, `createcode-server`, `web/` |

### Package Managers

Once the package indexes are published:

```sh
brew install --cask nemuio-o/tap/createcode
scoop bucket add nemuio-o https://github.com/nemuio-o/scoop-bucket && scoop install createcode
winget install nemuio-o.CreateCode
```

### Verify Downloads

Release binaries are **not code-signed** in `0.x`. Always verify checksums and build provenance before running a downloaded file.

```sh
# 1. Verify SHA-256 (Linux / macOS)
sha256sum --ignore-missing -c checksums.txt          # CLI and Linux packages
sha256sum --ignore-missing -c desktop-checksums.txt  # Desktop app
# macOS: shasum -a 256 --ignore-missing -c checksums.txt

# 2. Verify GitHub build provenance attestation
gh attestation verify createcode_0.10.0_linux_amd64.tar.gz --repo nemuio-o/createcode
gh attestation verify CreateCode_0.10.0_linux_x86_64.AppImage --repo nemuio-o/createcode
```

<details>
<summary>Windows PowerShell verification and OS first-launch instructions</summary>

**Windows PowerShell SHA-256 check:**

```powershell
(Get-FileHash .\createcode_0.10.0_windows_amd64.zip -Algorithm SHA256).Hash.ToLower()
Select-String createcode_0.10.0_windows_amd64.zip .\checksums.txt

(Get-FileHash .\CreateCode_0.10.0_windows_amd64_setup.exe -Algorithm SHA256).Hash.ToLower()
Select-String CreateCode_0.10.0_windows_amd64_setup.exe .\desktop-checksums.txt
```

**Windows (SmartScreen):**
Unblock the verified archive before extracting (`Unblock-File .\createcode_0.10.0_windows_amd64.zip`). If SmartScreen appears, choose **More info**, confirm the filename matches what you verified, and click **Run anyway**.

**macOS (Gatekeeper):**
Open the app once, click **Done**, then go to **System Settings > Privacy & Security > Security** and click **Open Anyway**. For verified CLI binaries, you can clear the quarantine attribute:

```sh
xattr -d com.apple.quarantine ./createcode ./createcode-server
```

**Linux (Desktop dependencies):**
Prefer the distribution package so WebKitGTK 4.1 is installed automatically:

```sh
# Debian / Ubuntu 22.04+
sudo apt install ./CreateCode-Desktop_0.10.0_linux_amd64.deb

# Fedora / openSUSE
sudo dnf install ./CreateCode-Desktop_0.10.0_linux_amd64.rpm
```

The thin AppImage requires `libwebkit2gtk-4.1-0` (Debian/Ubuntu) or `webkit2gtk4.1` (Fedora), plus FUSE 2 (`libfuse2` / `libfuse2t64`) or `--appimage-extract-and-run`.

</details>

### Updating

```sh
createcode update --check   # check for a newer release
createcode update           # download, verify SHA-256, and replace binaries
```

### Build from Source

Requires Go 1.27+, Node.js 24+, and on Linux `libgtk-4-dev libwebkitgtk-6.0-dev`.

```sh
# Build CLI and local server
go build -o createcode ./cmd/createcode

# Build Desktop GUI
cd desktop/frontend && npm ci && npm run build && cd ..
go build -o createcode-desktop .
```

## Quick Start

```sh
# 1. Configure your provider and API key (stored securely, not written to shell history)
createcode provider setup

# 2. Launch the interactive picker (CLI or Desktop; starts the local server automatically)
createcode

# 3. Or start an interactive terminal session directly in the current repository
createcode chat

# 4. Run a one-shot task with machine-readable JSON output
createcode run --json "Fix the failing tests in this repository"
```

### Common Commands

| Command | Description |
| --- | --- |
| `createcode` | Interactive launcher (CLI or desktop app) |
| `createcode chat` | Interactive terminal coding session (`/rewind`, `/fork`, `/tree`, `/retry`, `/timeout`) |
| `createcode run "<prompt>"` | Non-interactive run (`--json` for structured output) |
| `createcode serve --web` | Serve the web UI and HTTP API on loopback |
| `createcode pair` | Print a single-use, 5-minute pairing link / QR code for the web UI |
| `createcode trust status` | Inspect or manage Workspace Trust for the current directory |
| `createcode doctor` | Run local environment, keyring, and server diagnostics |
| `createcode update` | Check and install updates from GitHub Releases |

Run `createcode help` for the complete command reference.

### Web UI & Remote Access

```sh
createcode serve --web                 # loopback web UI + API
createcode pair                        # one-time pairing link / QR code
createcode serve --web --tailscale     # optional: serve over your Tailscale tailnet
```

Listening on a non-loopback address requires `CREATECODE_SERVE_TOKEN`. Mobile browser / PWA access and Web Push approvals are experimental in `v0.10.0`.

## Design Principles

1. **Local first** — Code, sessions, and keys remain on your machine (`~/.createcode`). There is no CreateCode cloud service.
2. **Fail closed** — Missing authentication, untrusted workspaces, or unverifiable state halt execution and explain why instead of guessing.
3. **User in control** — The agent proposes; approvals, workspace trust, and plugin installs are explicit and auditable.
4. **Evidence over claims** — Release artifacts are verifiable with checksums and attestations, and unknown metrics are reported as unknown rather than zero.

## Documentation

| Document | Scope |
| --- | --- |
| [docs/README.md](docs/README.md) | Index of architecture and specification documents |
| [PRODUCT.md](PRODUCT.md) / [DESIGN.md](DESIGN.md) | Product scope and UI design rules |
| [PROJECT-MAP.md](PROJECT-MAP.md) | Module boundaries and trust contracts |
| [docs/openapi.json](docs/openapi.json) | Local HTTP API specification (OpenAPI 3.1) |
| [docs/createcode-v0.10.0-roadmap.md](docs/createcode-v0.10.0-roadmap.md) | Release roadmap for `v0.10.0` |
| [KNOWN-ISSUES.md](KNOWN-ISSUES.md) | Known issues and current boundaries |
| [CHANGELOG.md](CHANGELOG.md) | Release notes and `0.x` breaking-change policy |

## Contributing & Security

- Contributions are welcome under the Developer Certificate of Origin (DCO). See [CONTRIBUTING.md](CONTRIBUTING.md).
- Planning, design decisions, and development: nemuio-o (using Claude, Gemini, and DeepSeek as development aids).
- Report security vulnerabilities privately via [SECURITY.md](SECURITY.md) (initial response within 14 days).

## License

CreateCode is free software licensed under the [GNU Affero General Public License v3.0 only](LICENSE) (`AGPL-3.0-only`).

If you modify CreateCode and provide access to it over a network (for example via `createcode serve --web`), Section 13 of the license requires offering users the corresponding source code of your modified version.

---

## 日本語の概要

CreateCode は、ローカルのプロジェクトフォルダーで直接動作するオープンソースの AI コーディングエージェントです。クラウドサービスを持たず、CLI・デスクトップアプリ（Windows / macOS / Linux）・ブラウザ Web UI がすべて同じローカル API サーバーを共有します。

- **主な機能**: OS サンドボックス実行、2段階リスク分類による承認フロー、Workspace Trust（未信頼フォルダーの制限モード）、実行中の指示キュー・`Esc` 中断・巻き戻し（`/rewind`）、複数プロバイダー対応（OpenAI 互換 / Anthropic / Gemini）、MCP（OAuth 2.1 + PKCE）・Skills・Hooks・プラグイン管理。
- **インストール**: [Releases](https://github.com/nemuio-o/createcode/releases) から各 OS 向けのバイナリ／インストーラーを取得し、`checksums.txt` / `desktop-checksums.txt` の SHA-256 と `gh attestation verify` で検証してから実行してください。`0.x` は未署名のため、macOS は「プライバシーとセキュリティ」の「このまま開く」、Windows は SmartScreen の「詳細情報」→「実行」で初回起動します。
- **クイックスタート**: `createcode provider setup` でプロバイダーと API キーを設定し、`createcode` または `createcode chat` で開始します。
- **対象範囲**: `v0.10.0` は Windows / macOS / Linux のデスクトップ利用が対象です。モバイル（PWA・`tsnet`・Web Push）は実験的位置づけで、正式対応は `v0.11.0` 以降です。
- **開発**: 企画・設計判断・開発: nemuio-o（開発補助に Claude、Gemini、DeepSeek を使用）。
- **ライセンス**: GNU AGPL-3.0-only（詳細は [LICENSE](LICENSE)）。脆弱性報告は [SECURITY.md](SECURITY.md)、貢献手順は [CONTRIBUTING.md](CONTRIBUTING.md) を参照してください。