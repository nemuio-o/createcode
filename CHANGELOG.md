# Changelog

All notable changes to CreateCode are recorded here. The format follows
[Keep a Changelog 1.1.0](https://keepachangelog.com/en/1.1.0/), and versions
follow [Semantic Versioning 2.0.0](https://semver.org/spec/v2.0.0.html) with
the `0.x` policy below. Dates are UTC.

## Versioning and breaking changes in `0.x`

CreateCode is pre-1.0. Until `1.0.0`:

- **A minor release (`0.10.0` to `0.11.0`) may contain breaking changes.**
  This includes CLI flags and output, HTTP API routes and payloads under
  `/api/v1`, configuration keys, environment variables, and on-disk formats in
  `~/.createcode`.
- **A patch release (`0.10.0` to `0.10.1`) never contains intentional breaking
  changes.** It carries bug fixes, security fixes, and backwards-compatible
  additions only.
- Every breaking change is listed under a **Breaking** heading in the release
  that introduces it, with the migration step. Where an automatic migration is
  possible (for example credential store or database schema upgrades), the
  release performs it on first start and keeps a backup.
- Security fixes are released for the latest minor line only (see
  [SECURITY.md](SECURITY.md)).
- `docs/openapi.json` is the contract for the HTTP API; a change to it that
  removes or renames a field is a breaking change.

## Unreleased

## [0.12.0] - 2026-12-23

### Breaking

- Moving a thread to the trash, emptying the trash, and `POST /api/v1/purge`
  answer 409 with code `run_active` while one of the threads has a pending or
  running run. Before, they did not look for a run. `DELETE
  /api/v1/sessions/{id}` already answered 409 for a running thread; it now has
  the same code. Add `stopRunning=true` (in the body of the two purge routes:
  `"stopRunning": true`) to stop the run first. The app asks and then does that.
- `createcode delete`, `createcode trash empty`, and `createcode purge` refuse
  while one of the threads has a pending or running run. Stop it first.

### Added

- The work panel has an Overview of the open thread: goal, checklist, context and
  usage, changes and the next scheduled run, with child runs, branch, CI, usage
  today, disk space and a note to add. Choose and reorder the items with Edit,
  and keep it as a tab or above the tabs with files or a diff below.
- A temporary thread can be moved into a project together with its files, with a
  list of the files and conflicts first. On the command line: `createcode promote
  <sessionID> --to <projectPath> [--dry-run] [--overwrite <relative path>]
  [--json]`. In the API: `POST /api/v1/sessions/{id}/promote`. The temporary
  folder is kept when a file changes or a run starts while the files are copied.
- Threads and projects have the same menu everywhere: right-click, or the menu
  key, in the sidebar, on tabs, on Home and in search. Threads and projects can
  be renamed there.
- Settings can delete a thread for good and empty the trash. Projects can be
  removed from the list without deleting their files.
- A text size setting for the whole app.
- Plans that wait for you count as waiting everywhere, like approvals and
  questions: in the sidebar, on tabs, on Home and in the notifications
  (`GET /api/v1/plans`).
- `GET /api/v1/sessions/{id}/context` also returns `historyTokens`, `model`,
  `windowTokens` and `windowKnown`, and `GET /api/v1/version` returns whether the
  token has the `admin` scope.

### Changed

- Colors are brighter in the whole app. Bars, dots and marks have their own vivid
  green, amber and red; text keeps darker ones that read well.
- Threads and tabs show their state as a plain circle: a ring for done, a filled
  one for failed and a half-filled amber one for an unknown outcome, in place of
  the check and exclamation marks.
- The states have the same names on every screen, and an unknown outcome is no
  longer counted as a failure on Home.
- Home widgets have a new look. Each one leads with its answer in large type, and
  its shape follows what it says: a count beside its name, bars, meters or marks.
  Waiting for you shows what the oldest request wants to do and opens that
  thread; a schedule opens the schedules of its thread. New Homes start with 8
  widgets; a Home you arranged stays as it is.
- Setting up web search without Docker installs SearXNG of 2026-12-22 (3d7dbb6a3), which
  removes the engine that could run commands. A copy that is already set up is
  replaced after you delete it in Settings and set it up again.
- Deleting a thread for good also removes its runs, checkpoints, schedules, search
  entries and temporary folder. `createcode housekeep` removes what earlier
  versions left behind. The tokens the thread used stay in the daily totals; those
  of a temporary thread are shown only to its owner and to administrators.
- A plan decision can name the version that was read (`version`). When a newer
  plan has arrived, it is shown instead of being decided unseen.

### Fixed

- Runs that start at the same moment on a new or just updated database no longer
  fail with "duplicate column name".
- A slow model no longer ends a run: a streamed answer has 180 seconds to start
  (`CREATECODE_ANSWER_START_TIMEOUT`, `0` for no limit) and no limit to finish.
  Before, the whole answer had to arrive within 120 seconds. A connection that is
  gone is still noticed, commands keep their own time limit, and Stop works at any
  time.
- A lost or timed-out connection or a server error from a provider is retried up to
  three times, after 5, 5, and 30 seconds. Each retry is written to stderr by the
  command line and kept as a `model-retry` event. `CREATECODE_RETRIES=0` turns this
  off.
- A run that ends because a provider did not answer in time is shown as failed, with the reason,
  instead of "Stopped", which is only for runs you stop.
- Requests to Command Code carry one session id per conversation. From 2026-12-23 00:00 UTC Command
  Code refuses requests without it.
- A key that a provider takes in the URL (Gemini) no longer appears in the error
  text of a failed request.
- A scheduled run can be stopped, and is stopped when its thread is deleted.
- Deleting threads no longer takes many seconds when a lot of text is stored for
  the search.
- Changes lists the files inside a new folder, not only the folder's name. Diffs
  no longer contain Git's own warnings, in the app and in `createcode diff`.
- Reading the Git state in the background no longer takes Git's index lock, so it
  cannot get in the way of a commit you make at the same moment.
- Threads in the trash no longer appear in search results.
- The schedule, agent team and file trigger windows dim the whole app instead of
  the middle only, keep the focus inside and close with Escape. Schedules say how
  often they repeat in your language. They stay open when you select text and let
  go of the mouse outside, "Schedules" shows the reason when a task was not
  scheduled, and file triggers cannot be changed while the saved rules could not
  be read. Before, adding a rule then replaced all of them.
- Escape on a question only answers that question; it no longer closes what lies
  behind it. Escape with a small window open, such as the confirmation of a fork,
  closes that window and no longer stops the run.
- Closing a New thread that had text and a project folder no longer blocks sending
  from every New thread after the next start. One saved draft that cannot be read
  now locks only its own thread, and a closed New thread that only had a folder does
  not come back.
- Error messages that were in English only are translated.
- The Windows app and the macOS app have the CreateCode icon instead of a blank
  one, and the menus on macOS and Linux say "thread" like the rest of the app.

## [0.11.0] - 2026-12-17

### Added

- Settings > MCP and plugins is rebuilt as one list: what belongs to the
  project, what is added, and what can be found, with a filter for connections,
  plugins, and skills. Each entry has its own page with its tools or contents,
  and known services have their logo and example requests. Known services are
  added with one confirmation and go straight to sign-in; any other MCP server
  can be added by URL or command, checked, and removed. Plugins can be installed
  from Claude Code marketplaces on GitHub and stay off until you turn them on.
  A plugin you added is turned on once for every folder; changed files end that
  approval. Turning off a connection you added now stops it in every folder too.
  What a project defines is still allowed per folder, now for the folder you
  have open. The search there can also look outside, when asked: MCP servers in
  the official MCP registry and on GitHub, and public GitHub repositories with
  plugins or skills. For an MCP server on GitHub, the settings its README or
  server.json gives are filled in for you to check. What a repository holds is
  listed before anything is added, and a single skill can be added without the
  rest; it stays off until you turn it on.
  Skills with a quoted name or a description over several lines now load.
- Home reads Git, GitHub and the other widgets again by itself when a run ends,
  when you return to the window, and every five minutes while it is in view, so
  its menu no longer needs "Refresh Home". "Add widget" is part of "Edit Home".
- Web search can use Brave Search, Tavily, Exa, or Serper with a key saved in
  Settings, besides SearXNG. Other services can be added by URL: compatible
  with one of those, or any JSON search API.
- Web search can be turned on with one confirmation: CreateCode downloads
  SearXNG, runs it on a loopback port, tests it, and saves its address. It runs
  in Docker or Podman when one is running; otherwise CreateCode installs pinned,
  checksum-verified copies of uv, Python, and SearXNG in its own folder and runs
  it only while the server runs (`GET`, `POST`, `DELETE /api/v1/search/setup`).
- The work panel opens files and sites in tabs: type a file path or an address
  in a new tab. Sites that refuse to be embedded open in the browser.
- Threads can be moved to the trash from the sidebar, with Undo.
- OpenRouter, xAI, Mistral AI, Groq, Cerebras, and Moonshot AI can be connected
  with a key. They only ever receive their own key. So can NVIDIA, Hugging Face,
  Together AI, Fireworks AI, DeepInfra, Z.AI, Alibaba Cloud, MiniMax, OpenCode,
  Vercel AI Gateway, Cohere, SiliconFlow, Ollama Cloud, Novita AI, Baseten,
  Nebius, and SambaNova.
- Any other OpenAI- or Anthropic-compatible service can be added by name and
  address, as many as needed, each with its own key or none: Ollama, LM Studio,
  llama.cpp, or vLLM on your own machine work without a key
  (`POST /api/v1/providers`, `PUT` and `DELETE /api/v1/providers/{provider}`,
  `createcode provider add`).
- A thread can use a model of any connected provider, not only the default one.
  Such a model is written `<provider>::<model>` in the API and the CLI.
- Context size and image support are taken from what a provider reports about
  its models; requests adapt when an endpoint rejects `reasoning_effort` or
  `stream_options`, or needs `reasoning_content` sent back.

### Fixed

- A SearXNG address saved in Settings is now used by the websearch tool. Before,
  it was ignored unless `CREATECODE_SEARCH_PROVIDER=searxng` was also set.
- `anthropic/...` and `google/gemini...` models work through gateways such as
  OpenRouter; the request format now follows the provider, not the model's name.
- "Connected" is no longer shown for providers that list models to anyone.
- A thread whose provider was removed says so when you send, and keeps your text.
  A run that cannot start ends as failed instead of waiting forever.
- The search field in Settings no longer splits apart on narrow windows.

### Changed

- The work panel starts with no tabs instead of Files, Shell, Git, and Diff. A
  saved layout that was still exactly that default starts empty as well.
- Home: wider gaps where the window has room, the menu and Done sit on the
  board's top-right corner, and Add shows the widgets themselves at full size.
- Lists, check boxes, and radio buttons have one look across the app.
- The "While you were away" summary closes by itself, on a click, or when you
  move to another tab, and is not shown when nothing happened.
- Settings > Models lists each AI provider with its own key and state. A key can
  be saved, checked, replaced, or removed per provider, and saving one no longer
  changes the default model; only the first key does. New routes:
  `PUT` and `DELETE /api/v1/providers/{provider}/key`,
  `POST /api/v1/providers/{provider}/check`.
- License changed from proprietary to the **GNU Affero General Public License
  v3.0 only** (`AGPL-3.0-only`). The CLI help, the desktop Settings > Updates
  page, and `desktop/frontend/package.json` state the license and the source
  repository.
- `scripts/check-licenses.mjs` now audits dependencies against AGPL-3.0-only
  distribution: AGPL-3.0 dependencies are accepted, GPL-family dependencies are
  flagged for a version check (GPL-2.0-only is incompatible).
- Legacy plans, audit logs, and mockups moved to `docs/archive/`; current
  specifications, the roadmap, and the handoff stay in `docs/`.
- The local database (`~/.createcode/createcode.db`) now uses SQLite WAL mode,
  so `createcode.db-wal` and `createcode.db-shm` appear next to it while the
  server runs. To copy the database, use `createcode backup` (a consistent
  single-file copy) instead of copying `createcode.db` alone.

### Fixed

- Every 30 seconds the server opened a second handle on its database to run
  due schedules, which locked the database and made API requests fail for a
  moment (`503 idempotency state unavailable`, `500 events unavailable`). The
  schedule check now uses the server's own connection, and busy timeout and
  foreign-key enforcement apply to every database connection.
- After a brief server error the desktop and web UI stayed stale until
  reload: an event stream answered with an HTTP error was never reopened. The
  UI now reopens it with backoff and resumes from the last event, and retries
  loading a conversation and the new-task status check a few times on a 5xx
  or a missing answer (never on a 4xx).

### Added

- English-first `README.md` with installation, download verification
  (SHA-256 and `gh attestation verify`), and first-launch steps for unsigned
  binaries on macOS and Windows.
- `CONTRIBUTING.md` (development setup, isolated testing, Developer
  Certificate of Origin sign-off), `SECURITY.md` (private vulnerability
  reporting, 14-day initial response), and this versioning policy.

### Security

- Personal paths and private project names removed from tracked code, tests,
  fixtures, and documents.
- UI end-to-end scripts refuse to start CreateCode unless its home and
  app-data directories are inside the system temp directory.

## [0.10.0] - 2026-12-12

First public open-source release, for Windows, macOS, and Linux (the desktop
app, the CLI, and the web UI in a desktop browser). Android and iPhone (iOS)
are not supported in `v0.10.0`; the installable PWA and phone pairing remain
experimental until `v0.11.0+`. Binaries are not code-signed; every artifact
ships with a SHA-256 checksum and a GitHub Artifact Attestation.

### Breaking

- License is now `AGPL-3.0-only`. If you run a modified CreateCode server for
  other people over a network, AGPL section 13 requires you to offer them the
  corresponding source.
- The browser UI no longer stores the raw server token in the `createcode_ui`
  cookie. Browsers sign in again once and receive a random, `HttpOnly`,
  `SameSite=Strict` session cookie; cookie-authenticated changes need the
  `X-CreateCode-CSRF` header.
- The credential store moves to format v3: a 32-byte key-encryption key in the
  OS store (Windows Credential Manager / DPAPI, macOS Keychain, Linux Secret
  Service, or an encrypted file fallback) and AES-GCM for the values. v2 stores
  are migrated on first use.

### Added

- **Workspace Trust**: untrusted folders open in Restricted Mode and ignore
  `.createcode/permissions` pre-approvals until you trust them; trust can be
  inherited from a parent folder.
- **Execution control**: queue instructions while a run is working, stop with
  `Esc`, rewind code, conversation, or both, per-run wall-clock timeouts,
  retry from a failed step, and cost / token totals in the API and UI.
- **Sandboxed command execution** by default on Windows, with two-level risk
  classification for approvals.
- **MCP and plugins**: OAuth 2.1 with PKCE `S256`, resource indicators
  (RFC 8707) and dynamic client registration (RFC 7591); full-command consent
  before a local MCP server starts; plugin trust with cross-process locking.
- **Native desktop on three operating systems**: Windows 11 title bar and
  Mica, macOS menu bar and traffic-light layout, a Linux GTK3 window with the
  app menu and an automatic GPU policy for the Nvidia proprietary driver; one
  PTY layer (ConPTY / Unix PTY) for the terminal pane.
- **Linux desktop packages**: `createcode-desktop` `.deb` and `.rpm` that
  depend on the system WebKitGTK 4.1, and a thin AppImage that bundles no
  libraries and uses the system WebKitGTK 4.1.
- **CLI**: token-by-token streaming, `/rewind`, `/tree`, `/fork`, `/retry`,
  `/timeout`, and a shared picker for agent questions.
- **Web (desktop browser) and experimental mobile**: `createcode serve --web`
  serves the UI from the same binary for a desktop browser. Phone access is
  experimental in `v0.10.0`: QR / link pairing with single-use tokens, optional
  Tailscale `tsnet` listener with an identity allow-list, installable PWA, and
  Declarative Web Push for approvals; SSE resume with `Last-Event-ID`;
  idempotent approval replies; thumb-zone approval layout with two-step
  confirmation for destructive actions.
- `createcode update` verifies the release archive SHA-256 before replacing
  the CLI and server binaries.
- `createcode serve --help` prints usage, and `createcode serve` rejects
  unknown flags instead of ignoring them.

### Known limitations

See [KNOWN-ISSUES.md](KNOWN-ISSUES.md). Release acceptance on clean machines
for the three desktop platforms (Windows, macOS, Linux) is tracked in
`docs/createcode-v0.10.0-roadmap.md`. Android and iPhone are out of scope for
`v0.10.0`.

## History before 0.10.0

Development builds before the open-source release were not published as
versioned releases. Highlights:

### 2026-11

- `createcode update` with GitHub Releases (or `CREATECODE_UPDATE_URL`),
  archive SHA-256 verification, and `/update` in the interactive CLI; Settings
  > Updates checks from the GUI.
- Scheduled prompts left `running` after a hard restart are recovered as
  `interrupted_unknown` without replay; stale claims are reclaimed.
- Multimodal provider messages (text, image URL, base64 parts) for
  OpenAI-compatible, Anthropic, and Gemini clients.
- Credential store at `~/.createcode/secrets.json` with `createcode auth`.
- PreToolUse, PostToolUse, and PreCompact hooks with JSON stdin payloads;
  token-budget history compaction.

### 2026-10

- Native Anthropic Messages API and Google Gemini clients, with provider
  selection by model name and tool-call mapping.
- API key rotation on 429, 402, and 403 (`CREATECODE_API_KEYS`).
- User-defined tools from `tools.json`, generic HTTP tools, and per-agent
  search providers (Exa, Tavily, Brave, SearXNG, Serper).
- Web fetch tool with text extraction, size / time limits, and SSRF guards.
- `update_plan`, manual session compaction, and MCP OAuth 2.1 with PKCE and
  dynamic client registration.
- Explicit external directories for absolute paths (`--add-dir`,
  `CREATECODE_ALLOW_DIRS`), `createcode run --json`, and goal resume.
- Session auto-titles, pinned sessions, queued follow-up runs, recovery
  tooling, the desktop Home dashboard, and composer file attachments.
