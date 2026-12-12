# CreateCode

CreateCode is an open-source coding agent that works in your local folders.
You give it a task; it reads and edits files, runs commands, and asks you
before anything risky. Use it from a terminal (CLI) or the desktop app on
Windows, macOS, and Linux. Phone access through the web UI is available but
experimental in `v0.10.0` (see below).

> **Status:** pre-1.0. `v0.10.0` is the first public release. Minor releases
> may contain breaking changes; see the [versioning policy](CHANGELOG.md#versioning-and-breaking-changes-in-0x).

日本語の概要は [末尾](#日本語の概要) にあります。

## Features

- **One agent, three surfaces.** The CLI, the desktop app, and the web / PWA
  UI all talk to the same local HTTP API (`internal/server`), so sessions,
  approvals, and history are shared.
- **Approvals you can live with.** Commands run in a sandbox by default where
  the OS supports it; risky actions are classified in two levels and wait for
  your decision. Destructive actions need a second confirmation.
- **Workspace Trust.** A folder you have not trusted opens in Restricted Mode
  and its pre-approval rules stay disabled until you trust it.
- **Control while it runs.** Queue instructions during a run, stop with `Esc`,
  rewind code, conversation, or both, set wall-clock timeouts, retry from a
  failed step, and see cost and token totals.
- **Many providers.** OpenAI-compatible APIs, the Anthropic Messages API, and
  Google Gemini, with key rotation and fallback models.
- **Extensible.** MCP servers (OAuth 2.1 + PKCE), skills, hooks, custom
  commands, agent definitions, and plugins with explicit trust.
- **Web UI in a desktop browser.** `createcode serve --web` serves the UI from
  the same binary. Phone access (QR pairing, optional Tailscale `tsnet`, PWA,
  Web Push approvals) is experimental in `v0.10.0`: not supported and not
  release-tested.

### Design principles

1. **Local first.** Your code, sessions, and keys stay on your machine
   (`~/.createcode`). There is no CreateCode cloud service.
2. **Fail closed.** Missing auth, unknown trust, or an unverifiable state stops
   the action and says why, instead of guessing.
3. **The user decides.** The agent proposes; approvals, trust, and installs
   are explicit and auditable.
4. **Evidence over claims.** Builds, tests, and release artifacts are
   verifiable (checksums and attestations), and the UI reports unknown values
   as unknown, never as zero.

## Install

Download the files for your platform from
[GitHub Releases](https://github.com/nemuio-o/createcode/releases). A release
contains:

- the CLI and server (`createcode`, `createcode-server`) for Windows, macOS,
  and Linux, archived as `createcode_0.10.0_<os>_<arch>.tar.gz` (Windows:
  `createcode_0.10.0_windows_amd64.zip`);
- the desktop app:
  - Windows: `CreateCode_0.10.0_windows_amd64_setup.exe` (installer) and
    `CreateCode_0.10.0_windows_amd64.zip` (portable);
  - macOS: `CreateCode_0.10.0_darwin_arm64.zip` and
    `CreateCode_0.10.0_darwin_amd64.zip` (each contains `CreateCode.app`);
  - Linux: `CreateCode_0.10.0_linux_amd64.deb` (Debian, Ubuntu),
    `CreateCode_0.10.0_linux_amd64.rpm` (Fedora, openSUSE), and
    `CreateCode_0.10.0_linux_x86_64.AppImage`;
- Linux packages `createcode_0.10.0_linux_amd64.deb` and
  `createcode_0.10.0_linux_amd64.rpm`;
- `checksums.txt` (CLI archives and Linux packages) and
  `desktop-checksums.txt` (desktop app) with the SHA-256 of every file.

Release binaries are **not code-signed** in `0.x`. Verify every download
before you run it, then follow the first-launch steps for your OS.

### Package managers

Once the package indexes are published:

```sh
brew install --cask nemuio-o/tap/createcode
scoop bucket add nemuio-o https://github.com/nemuio-o/scoop-bucket; scoop install createcode
winget install nemuio-o.CreateCode
```

### Verify a download

**1. Check the SHA-256 checksum.** Download the matching manifest
(`checksums.txt` for the CLI and Linux packages, `desktop-checksums.txt` for
the desktop app) into the same folder as the file, then:

```sh
# Linux: CLI archive or Linux package
sha256sum --ignore-missing -c checksums.txt

# Linux: desktop app
sha256sum --ignore-missing -c desktop-checksums.txt

# macOS
shasum -a 256 --ignore-missing -c checksums.txt
```

```powershell
# Windows (PowerShell): compare with the line for this file in checksums.txt
(Get-FileHash .\createcode_0.10.0_windows_amd64.zip -Algorithm SHA256).Hash.ToLower()
Select-String createcode_0.10.0_windows_amd64.zip .\checksums.txt

# Desktop installer (desktop-checksums.txt)
(Get-FileHash .\CreateCode_0.10.0_windows_amd64_setup.exe -Algorithm SHA256).Hash.ToLower()
Select-String CreateCode_0.10.0_windows_amd64_setup.exe .\desktop-checksums.txt
```

**2. Verify the build provenance** with the [GitHub CLI](https://cli.github.com/).
This proves the file was built by this repository's release workflow from a
specific commit:

```sh
gh attestation verify createcode_0.10.0_linux_amd64.tar.gz --repo nemuio-o/createcode
gh attestation verify CreateCode_0.10.0_linux_x86_64.AppImage --repo nemuio-o/createcode
```

Do not run a file that fails either check. Please report it through
[SECURITY.md](SECURITY.md).

### First launch on macOS (Gatekeeper)

Because the app is not notarized, macOS blocks the first launch.

1. Open the app (or run `createcode`) once; macOS reports that it cannot
   verify the developer. Choose **Done**.
2. Open **System Settings > Privacy & Security**, scroll to **Security**, and
   click **Open Anyway** next to the CreateCode message. Confirm with your
   password.
3. Open the app again and choose **Open**.

For the command-line binaries you verified above, you can instead remove the
quarantine attribute:

```sh
xattr -d com.apple.quarantine ./createcode ./createcode-server
```

### First launch on Windows (SmartScreen)

1. Before extracting a zip you verified, you may unblock it so the extracted
   files do not carry the download mark:

   ```powershell
   Unblock-File .\createcode_0.10.0_windows_amd64.zip
   ```

2. If Microsoft Defender SmartScreen shows **Windows protected your PC**,
   click **More info**, check that the file name is the one you verified, then
   click **Run anyway**.

The desktop app needs the Microsoft Edge WebView2 Runtime (preinstalled on
Windows 11).

### Linux

The desktop app uses your system's GTK3 and WebKitGTK 4.1. Prefer the package
for your distribution: the package manager installs WebKitGTK for you, and the
app starts as `createcode-desktop` or from the application menu.

```sh
# Debian, Ubuntu 22.04 or later
sudo apt install ./CreateCode_0.10.0_linux_amd64.deb

# Fedora, openSUSE
sudo dnf install ./CreateCode_0.10.0_linux_amd64.rpm
```

The AppImage bundles no libraries, so install WebKitGTK 4.1 first
(`libwebkit2gtk-4.1-0` on Debian and Ubuntu, `webkit2gtk4.1` on Fedora). It
also needs FUSE 2 (`libfuse2`, or `libfuse2t64` on Ubuntu 24.04) to run
directly; without it, run it with `--appimage-extract-and-run`.

```sh
chmod +x CreateCode_0.10.0_linux_x86_64.AppImage
./CreateCode_0.10.0_linux_x86_64.AppImage
```

The release build is made on Ubuntu 22.04 against GTK3 and WebKitGTK 4.1; a
source build without `-tags gtk3` uses GTK4 and WebKitGTK 6.0. Credentials use the Secret
Service (GNOME Keyring, KWallet) when available and an encrypted file
otherwise.

### Updating

```sh
createcode update --check   # check only
createcode update           # download, verify SHA-256, replace the binaries
```

### Build from source

Requirements: Go 1.27+, Node.js 24 and npm (for the UI), and on Linux
`libgtk-4-dev libwebkitgtk-6.0-dev`.

```sh
go build -o createcode ./cmd/createcode   # CLI and server

cd desktop/frontend && npm ci && npm run build && cd ..
go build -o createcode-desktop .          # desktop app
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for tests and checks.

## Quick start

```sh
# Configure a provider once (the key is not echoed and not written to shell history)
createcode provider setup

# Start: choose the CLI or the desktop app (the local server starts automatically)
createcode

# Or go straight to a CLI conversation in the current folder
createcode chat

# One-shot run, with machine-readable output
createcode run --json "Fix the failing tests in this repository"
```

Run `createcode help` for every command. The default provider endpoint and
model can be changed with `createcode config set base_url <url>` and
`createcode config set model <id>`, or `CREATECODE_BASE_URL` /
`CREATECODE_MODEL`.

### Use the web UI in a browser

`v0.10.0` supports the web UI in a desktop browser. Phone access (the same
pages opened on a phone, with QR pairing, `tsnet`, the installable PWA, and Web
Push) is experimental: it is not supported or release-tested until `v0.11.0+`.

```sh
createcode serve --web                 # serves the UI and the API on loopback
createcode pair                        # prints a one-time pairing link / QR code
createcode serve --web --tailscale     # optional: reach it over your tailnet
```

A server that listens on anything other than loopback requires
`CREATECODE_SERVE_TOKEN`. Pairing tokens are single-use and expire after five
minutes.

## Documentation

| Document | What it covers |
| --- | --- |
| [docs/README.md](docs/README.md) | Index of the design and specification documents |
| [docs/createcode-v0.10.0-roadmap.md](docs/createcode-v0.10.0-roadmap.md) | Roadmap to `v0.10.0` |
| [docs/openapi.json](docs/openapi.json) | HTTP API (OpenAPI 3.1) |
| [PRODUCT.md](PRODUCT.md) / [DESIGN.md](DESIGN.md) | Product scope and visual design rules |
| [PROJECT-MAP.md](PROJECT-MAP.md) | Module boundaries and trust contracts |
| [KNOWN-ISSUES.md](KNOWN-ISSUES.md) | Known defects and release blockers |
| [CHANGELOG.md](CHANGELOG.md) | Release notes and the `0.x` breaking-change policy |

Most design documents are written in Japanese; code, comments, and UI source
strings are in English.

## Contributing and security

- Contributions are welcome under the Developer Certificate of Origin; read
  [CONTRIBUTING.md](CONTRIBUTING.md).
- Report vulnerabilities privately as described in [SECURITY.md](SECURITY.md).
  We respond within 14 days.

## License

CreateCode is free software, licensed under the
[GNU Affero General Public License v3.0 only](LICENSE) (`AGPL-3.0-only`).

If you modify CreateCode and let other people use it over a network (for
example through `createcode serve --web`), section 13 of the license requires
you to offer those users the corresponding source code of your version.

## 日本語の概要

CreateCode は、ローカルのフォルダーで動くオープンソースのコーディングエージェントです。CLI と Windows / macOS / Linux のデスクトップアプリから同じローカル API を使い、危険な操作は承認を待ちます。`v0.10.0` はこの 3 デスクトップ OS を対象とし、スマートフォン（PWA・`tsnet`）は実験的位置づけで、正式対応は `v0.11.0` 以降です。

- インストール: [Releases](https://github.com/nemuio-o/createcode/releases) から取得し、上記の手順で SHA-256 と `gh attestation verify` を確認してから実行してください。`0.x` のバイナリはコード署名していないため、macOS は「プライバシーとセキュリティ」の「このまま開く」、Windows は SmartScreen の「詳細情報」→「実行」で初回起動します。
- 初期設定: `createcode provider setup` でプロバイダーと API キーを登録し、`createcode` で起動します。
- 貢献: [CONTRIBUTING.md](CONTRIBUTING.md)、脆弱性の報告: [SECURITY.md](SECURITY.md)（14 日以内に初期応答）。
- ライセンス: GNU AGPL-3.0-only。
