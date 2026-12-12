# CreateCode Web & Remote Access (Phase 3)

> **Scope notice (2026-12-11):** `v0.10.0` supports the web UI in a desktop
> browser (Windows / macOS / Linux) only. Phone access — pairing, Tailscale
> `tsnet`, the installable PWA, and Web Push — is experimental in `v0.10.0`:
> not supported, not release-tested, and outside the `v0.10.0` acceptance gates.
> Official mobile support is planned for `v0.11.0+`. The specification below
> still describes the code that ships.

This document is the trust-boundary specification for `createcode serve --web`
and the embedded Tailscale (`tsnet`) listener. Code must follow it exactly; any
deviation needs a design review.

## 1. Surfaces

| Listener | Transport | Who can reach it | How a browser authenticates |
| --- | --- | --- | --- |
| Loopback (`--addr 127.0.0.1:8090`, default) | HTTP | Processes on this machine | Token login (`PUT /desktop-api/connection`) or one-time pairing link → session cookie |
| Tailnet (`--tailscale`) | HTTPS (`tsnet.ListenTLS`, Let's Encrypt cert for `<host>.<tailnet>.ts.net`) | Devices in the operator's tailnet | `WhoIs` (passwordless) → session cookie; pairing link also requires `WhoIs` |
| Windows named pipe (`--pipe`) | Local IPC | Current Windows user | Not a web surface; `--web` is refused with `--pipe` |

`--web` (and `--tailscale`, which implies it) on a non-loopback `--addr` is
refused at startup: plain HTTP over a LAN would expose tokens and cookies.
Remote browsers use only the separate tailnet HTTPS listener.

`/desktop-api/*` and `/_createcode/*` are the desktop bridge protocol and the
pairing page, routed by the web layer before the API mux. They mirror
`desktop/bridge.go`, are not public API, and are deliberately not registered in
`apiroutes` or `docs/openapi.json`.

Bearer-token API clients (`Authorization: Bearer …`) keep working on every
listener exactly as before; on the tailnet listener they must also pass `WhoIs`.

## 2. Static delivery (`--web`)

- Source: `--web-root <dir>` or `CREATECODE_WEB_ROOT`; otherwise the first
  existing of `<executable dir>/web` and `./desktop/frontend/dist`. The
  directory must contain `index.html`, else startup fails with a clear error.
- Served through `os.Root` (no `..`, no absolute paths, no symlink escape, no
  dot-files, no backslashes, no NUL). `/api/…`, `/desktop-api/…`, `/mcp`,
  `/health`, `/share/…`, `/ui` are never handled by the static layer.
- SPA fallback: `GET`/`HEAD` for an extensionless path that is not a file
  returns `index.html`; a missing path with an extension returns 404.
- Headers on every static response:
  - `Content-Security-Policy: default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; media-src 'self' blob:; connect-src 'self'; font-src 'self' data:; object-src 'none'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'`
  - `X-Content-Type-Options: nosniff`, `Referrer-Policy: no-referrer`,
    `X-Frame-Options: DENY`, `Cross-Origin-Opener-Policy: same-origin`,
    `Permissions-Policy: camera=(), geolocation=(), microphone=(self)`
  - `Strict-Transport-Security: max-age=31536000` only on TLS.
  - `index.html`: `Cache-Control: no-store`; `/assets/*`: `public, max-age=31536000, immutable`.
- Host allowlist (DNS-rebinding defence) for **every** request on a web-enabled
  listener: loopback listener accepts `127.0.0.1:<port>`, `localhost:<port>`,
  `[::1]:<port>`; tailnet listener accepts only its certificate domains
  (exact match, optional `:443`). Anything else → 421 Misdirected Request.

## 3. Browser sessions

- Store: in memory, keyed by `sha256(sessionID)`. Session ID = 32 random bytes,
  base64url. Server restart logs every browser out.
- Record: `authInfo` (subject, scopes, operator flag), CSRF token (32 random
  bytes, base64url), `via` (`token`, `pair`, `tailscale`), bound tailnet login
  (if minted on the tailnet listener), listener kind, created, last seen.
- Lifetime: idle 12 h, absolute 7 days, at most 64 live sessions (evict the
  least recently used). A new ID is minted on every login (no fixation).
- Identity granted:
  - Operator token login, pairing link, or `WhoIs`-allowed tailnet user →
    the operator identity (`subject "admin"`, `read write approve admin`,
    `operator=true`). Pairing links are issued only by the operator, and the
    `WhoIs` allowlist names only the operator's own login.
  - A stored API token login → that token's subject and scopes.
- Cookie: name `__Host-createcode_session` with `Secure` on TLS, otherwise
  `createcode_session`; always `Path=/`, `HttpOnly`, `SameSite=Strict`, no
  `Domain`, no `Max-Age` (browser-session cookie; server enforces expiry).
- A session minted on one listener is rejected on another listener. A session
  minted on the tailnet listener is rejected when the current `WhoIs` login
  differs from the bound login.
- The old `createcode_ui` cookie that carried the raw token is removed:
  `POST /api/v1/ui/login` now mints a session cookie instead.

## 4. CSRF (double verification)

For any cookie-authenticated request whose method is not `GET`/`HEAD`/`OPTIONS`:

1. **Origin**: an `Origin` header must be present and its `scheme://host[:port]`
   must equal the request's own origin exactly. `Sec-Fetch-Site`, when present,
   must be `same-origin`.
2. **Token**: header `X-CreateCode-CSRF` must equal the session's CSRF token
   (constant-time compare). The token is delivered only in the JSON body of
   `GET/PUT /desktop-api/connection` (never in a readable cookie: cookies are
   shared across loopback ports, response bodies are not).

Login endpoints that have no session yet (`PUT /desktop-api/connection`,
`POST /desktop-api/pair`, `POST /api/v1/ui/login`) require rule 1 only, plus the
existing per-IP failed-login throttle. Bearer-token requests skip CSRF (the
credential is not ambient). Mutations through `/desktop-api/*` additionally
require `Content-Type: application/json` (already enforced by the desktop
bridge contract), which forces a CORS preflight cross-origin.

## 5. `/desktop-api/*` in web mode

The SPA only speaks the desktop bridge protocol. In web mode `internal/server`
implements it in-process, never proxying over the network:

- `GET /desktop-api/connection` → `{connected, configured, baseURL, web: true,
  localPipe:false, localPipeAvailable:false, recoveryScope, csrfToken?, via?}`.
  `baseURL` is the request origin. On the tailnet listener a `WhoIs`-allowed
  request without a session mints one here (passwordless).
- `PUT /desktop-api/connection` `{baseURL, token, useLocalPipe}` → token login;
  `baseURL` is ignored (must be empty or equal the request origin);
  `useLocalPipe` → 501.
- `POST /desktop-api/request` → same envelope and limits as the desktop bridge;
  dispatched to the API handler with the session's `authInfo` injected through
  an unexported context key (clients cannot forge it). Only the bridge header
  allowlist is forwarded; `Origin`/`Cookie`/`Authorization` are not.
  Approval paths keep the `expectedOrigin` check against `baseURL`.
- `GET /desktop-api/events` → in-process stream of `/api/v1/events`
  (`Last-Event-ID` forwarded).
- `GET/PUT /desktop-api/diagnostics` → local buffer is browser-side only:
  `{enabled:false, entries:[]}`.
- Drafts / new-sections / live-injections / backup → 501 (fail closed: no
  secure recovery store in a browser).
- `POST /desktop-api/pair` `{token}` → consume pairing token, mint session.
- `POST /desktop-api/logout` → delete session, expire cookie.

## 6. Pairing links

- `?pair=<token>`: 32 random bytes, base64url; stored as `sha256`; TTL 5 min;
  single use (consumed atomically on the first valid attempt); at most 8
  outstanding (oldest dropped).
- Issued by: startup of `serve --web` (printed once as a terminal QR + URL when
  stdout is a terminal), `createcode pair` (calls the API with the local token),
  and `POST /api/v1/web/pairings` (operator only).
- `GET /?pair=…` serves a static interstitial (`/_createcode/pair.html` +
  `pair.js`) that removes the token from the address bar
  (`history.replaceState`) and POSTs it. GET never consumes the token, so link
  previews and prefetchers cannot burn it.
- The token is never logged, never written to the diagnostics buffer, never
  sent in `Referer` (`Referrer-Policy: no-referrer`). It is printed only to the
  operator's terminal with `fmt` (not the `log` package).
- On the tailnet listener the pairing link only works when `WhoIs` also passes.

## 7. Tailscale (`tsnet`)

- Flags: `--tailscale`, `--tailscale-hostname` (default `createcode`),
  `--tailscale-allow login1,login2`, `--tailscale-dir` (default
  `<user config dir>/CreateCode/tsnet`). Auth key from `TS_AUTHKEY` only
  (never logged); otherwise the interactive login URL is printed by tsnet.
- Listener: `ListenTLS("tcp", ":443")`. Certificate domains come from
  `LocalClient.Status().CertDomains`.
- `WhoIs(remoteAddr)` on **every** tailnet request (identity is never read from
  headers). Allowed only if all hold:
  - `WhoIs` succeeded and returned a node and a user profile;
  - the node has **no tags** (tagged nodes have no human owner);
  - the node is **not shared in** from another tailnet;
  - the user's `LoginName` is in the allowlist. Default allowlist = the login
    of the user who owns this tsnet node. If this node is tagged and no
    `--tailscale-allow` is given, startup fails.
  Denied → 403 (no detail about the reason beyond "tailnet identity not allowed").
- Tailnet requests then authenticate with a bearer token or a session bound to
  the same login, or get a session minted by `GET /desktop-api/connection`.

## 8. Certificate Transparency notice

Tailscale HTTPS certificates are published in public Certificate Transparency
logs. The machine name and tailnet name in `<host>.<tailnet>.ts.net` become
public. Do not use a hostname that contains a person's name, a client, a
project, or anything secret. This notice is printed by `serve --tailscale` at
startup, shown on the pairing page, and repeated here.

## 9. Uploads (`POST /api/v1/uploads`)

- Body: raw bytes; `?sessionID=` required; file name in `X-Filename`
  (percent-encoded UTF-8).
- Limit: 25 MiB per file (`MaxBytesReader`; `Content-Length` checked first).
- Name: base name only; reject empty, `.`/`..`, `/ \ :` NUL and control chars,
  leading/trailing space or dot, Windows reserved device names (`CON`, `PRN`,
  `AUX`, `NUL`, `COM1-9`, `LPT1-9`, any extension, any case), more than 128 bytes.
- Destination: `<session workspace>/.createcode/uploads/<unixms>-<8 hex>-<name>`
  written through `os.Root` with `O_EXCL`, mode 0600; the uploads directory gets
  a `.gitignore` containing `*`. The workspace must pass the same authorization
  as other workspace writes.
- Response 201: `{path, bytes, mediaType, image}`; `path` is workspace-relative
  with `/`, directly usable in `POST /api/v1/prompt` `images` (if `image`) or as
  an attachment path.
- Requires the admin scope (same as `/api/v1/attachments`).
- Browsers call `/api/v1/uploads` directly with the session cookie and the
  `X-CreateCode-CSRF` header; the `/desktop-api/request` envelope carries only
  JSON string bodies and does not forward `X-Filename`. In web mode the composer
  uploads picked images this way and sends the returned `path` in `images`
  (`features/app/pwa.ts` `uploadToSession`).

## 10. PWA shell (Phase 3 Part 2)

- `manifest.webmanifest` (`display: standalone`, `scope`/`start_url` `/`, 192/512
  and maskable icons) and `/sw.js` are plain files in the web root, so they are
  same-origin and allowed by `script-src 'self'` / `default-src 'self'`
  (`worker-src` and `manifest-src` fall back to it). No inline script is added.
- `/sw.js` and `/manifest.webmanifest` are served `Cache-Control: no-cache`
  (Service Worker updates are never pinned by the HTTP cache); `/sw.js` also
  carries `Service-Worker-Allowed: /`. All other static headers are unchanged.
- The Service Worker scope is `/`. It has **no `fetch` handler and no cache**:
  API responses, session cookies and workspace data never enter Cache Storage,
  and the API prefixes stay network-only by construction. It handles only
  `push` (for browsers without Declarative Web Push) and `notificationclick`.
- `notificationclick` opens only same-origin URLs (anything else falls back to
  `/`). An open window receives `{type: "createcode:navigate", url}` by
  `postMessage`; the app accepts only same-origin `?session=&approval=` links
  and strips them from the address bar after reading.
- `index.html`: `viewport-fit=cover`, `interactive-widget=resizes-content`,
  theme colours, `apple-touch-icon`. The shell pads itself with
  `env(safe-area-inset-*)`; `features/app/viewport.ts` publishes the virtual
  keyboard height (`visualViewport`) as `--cc-keyboard-inset` so the message box
  and decision box stay above the iOS keyboard.
- The desktop shell (Wails) never registers the Service Worker: registration
  happens only when `GET /desktop-api/connection` reports `web: true`.

## 11. Web Push (Declarative Web Push, RFC 8030/8291/8292)

- **Who can subscribe**: every `/api/v1/push/*` route requires the `admin`
  scope (the operator's browser session holds it; Bearer tokens without admin
  get 403). Cookie-authenticated unsafe methods pass the CSRF double check of
  section 4 like every other route.
- **Routes**: `GET /api/v1/push/vapid-public-key`, `GET/POST
  /api/v1/push/subscriptions`, `DELETE /api/v1/push/subscriptions/{id}`,
  `POST /api/v1/push/test`. Listing returns `{id, host, label, createdAt,
  lastSuccessAt, failures}` only, never the endpoint path or keys.
- **Endpoint allowlist (SSRF guard)**: `https` only, default port, no userinfo,
  no IP literal, at most 2048 bytes, and the host must be a known push service
  (`fcm.googleapis.com`, `android.googleapis.com`,
  `updates.push.services.mozilla.com`, `push.services.mozilla.com`,
  `web.push.apple.com`, `*.push.apple.com`, `*.notify.windows.com`,
  `*.push.microsoft.com`). It is checked when subscribing and again before every
  send; redirects are not followed. `p256dh` must be a valid uncompressed P-256
  point and `auth` 16 bytes. At most 32 subscriptions.
- **VAPID key**: an ECDSA P-256 key generated on first use and kept in the
  encrypted secret store (`secrets.json` v3, KEK in the OS credential store). It
  is never logged or returned; only the public key is served. If the secret
  store is unavailable, push routes fail closed with 503.
- **Encryption**: RFC 8291 `aes128gcm` (ephemeral ECDH P-256, HKDF-SHA256,
  one 4096-byte record). JWT `ES256`, `aud` = push service origin, `exp` 12 h.
- **Payload** (Declarative Web Push, iOS/iPadOS 18.4+):
  `{"web_push": 8030, "notification": {"title", "body", "navigate", "tag",
  "lang", "dir", "silent", "app_badge"?}}`. Headers `Urgency: high`, `TTL` =
  seconds until the approval expires (60 s to 24 h), `Topic` derived from the
  approval id (a newer push for the same approval replaces the older one).
- **What leaves the machine**: title "Approval needed" and "<tool> is waiting
  for your decision". Tool arguments, commands, paths, session titles and
  project names are never included. `navigate` is the subscribing page's own
  origin plus `/?session=<id>&approval=<id>`.
- Sending is asynchronous (at most 4 at once, 10 s timeout) and never blocks a
  run. `404`/`410` from the push service deletes the subscription; five
  consecutive failures delete it too. Logs name only the push service host and
  status.

## 12. Reconnect and approval idempotency

- `GET /api/v1/events` writes `retry: 3000` after `: connected`, and resumes
  from the larger of the `Last-Event-ID` header and `?since=`. The web app keeps
  the last event id it saw; when the page becomes visible after more than 15 s
  (or the stream is not open), it replaces the EventSource with `?since=<id>`
  and, in parallel, reloads the run state including
  `GET /api/v1/approvals?status=pending`.
- `GET /api/v1/approvals?status=` accepts `pending` (default), `approved`,
  `denied`, `expired`, `all`; anything else is 400.
- `POST /api/v1/approvals/{id}/{action}` is idempotent: repeating `allow` or
  `deny` on an approval already decided the same way returns 200 with the stored
  approval and `X-CreateCode-Idempotent-Replay: true` without repeating any side
  effect. `allow-session` and `allow-always` also save a rule, and the record does
  not say which allow was applied, so on a decided approval they are 409 (their
  retries are answered by the `Idempotency-Key` cache). A different decision, or a
  decision on an expired approval, is 409. The app also sends a fixed
  `Idempotency-Key: approval-<id>-<action>` and retries once if the server was
  unreachable.
- Destructive approvals (`reason_code: risk_destructive`) need a second,
  explicit confirmation in the decision box (DESIGN.md 8-1).

## 13. Real-device acceptance (not covered by unit tests)

Real tailnet login, Let's Encrypt issuance, iPhone/Android pairing by QR, and
cookie behaviour in Safari/Chrome PWAs are accepted on real devices. Unit tests
use an in-memory `tailnet` fake and never touch the network.

These phone/tailnet real-device checks are not part of the `v0.10.0` acceptance
gates; they move to `v0.11.0+`. For `v0.10.0`, only the web UI in a desktop
browser is in scope.
