# CreateCode PROJECT-MAP.md（2026-12-09 更新）

モジュール境界・主要な入口・データ/信頼契約のオンデマンド索引。
ファイル数や行数のような陳腐化しやすい数値は置かず、コードから直接導出できない「境界と入口」だけを書く。
全体の引き継ぎは [`docs/createcode-handoff-2026-12.md`](docs/createcode-handoff-2026-12.md)、`v0.10.0` 工程は [`docs/createcode-v0.10.0-roadmap.md`](docs/createcode-v0.10.0-roadmap.md)。

## 1. Go モジュールと成果物の境界

| モジュール / パス | 役割 | 重要な制約 |
|---|---|---|
| `cmd/createcode/` | CLI 本体（`main.go` はディスパッチに加えて `run`/`sessions`/`projects` 等の既存サブコマンド実装を多数抱える。`chat.go`/`start.go`/`update.go`/`mcp.go` 等は独立ファイル） | 新しいサブコマンドは必ず独立ファイルで追加する |
| `cmd/createcode-server/` | HTTP API 専用の薄い `main` | `internal/server.Serve` を呼ぶ（`createcode serve` と完全共通） |
| `cmd/release/`・`cmd/openapi-gen/`・`cmd/ci/`・`cmd/gate-evidence/` | リリース成果物・OpenAPI 3.1 生成・ローカル CI ジョブ実行・リリースゲート証跡記録 | `docs/openapi.json` は自動同期テストで保護 |
| `internal/` | エージェント・実行・ツール・承認・Git/worktree・MCP・スキル・サーバー・CLI UI のコア | ルート Go モジュール `github.com/nemuio-o/createcode`（Go 1.27） |
| `desktop/` | Wails v3 デスクトップ外殻＋HTTP ブリッジ（`bridge.go`）＋下書き保護 | **別 Go モジュール**（`createcode/desktop`）。ルートの `go test ./...` に含まれない |
| `desktop/frontend/` | React 19 + Vite 7 + TypeScript 5.9 UI（Desktop / Web / Mobile 共通 UI 資産） | API を直接叩かず `bridge.go`（`/desktop-api/*`）または統合 Web サーバー経由 |
| `desktop/frontend/e2e/`（`playwright.config.ts`）・`scripts/ui-e2e/` | Playwright E2E（`desktop/frontend/e2e`: 8 基準窓 × 5 場面 + axe、`scripts/ui-e2e`: 個別フローの .mjs スクリプト） | テスト用サーバーは一時ディレクトリ隔離（実 `~/.createcode` に触らない） |
| `.claude/` | Claude Code 共有設定（`settings.json`）・パス限定ルール（`rules/`）・スキル（`skills/`） | `CLAUDE.md` → `@AGENTS.md` 経由で常時ロード |

## 2. 主要なコードの入口（Entrypoints）

- **HTTP API 全体**: `internal/server.Serve(args)`（ルート台帳は `internal/apiroutes/routes.go`）
- **CLI の HTTP クライアント**: `internal/client.FromEnv()`（`CREATECODE_SERVER_URL` / `CREATECODE_TOKEN`）
- **対話 TUI**: `internal/cliui`（`cmd/createcode/chat.go` から利用）
- **設定解決順**: `internal/config.ResolveFor(dir)`（`env > project > user > default`）
- **更新機構**: `internal/update.Check` / `internal/update.Install`
- **スケジュール実行**: `internal/schedule.Store`（クレーム・リース・ハートビート・stale 回収）
- **拒否理由の統一契約**: `internal/denial`（原因・境界理由・次の行動）
- **デスクトップ外殻**: `desktop/main.go`（`//go:embed all:frontend/dist`、`-browser-dev` は `127.0.0.1:9147` 限定）、`desktop/bridge.go`
- **画面サイズ・枠レイアウト**: `desktop/frontend/src/features/app/windowShape.ts`・`frameLayout.css`・`src/tokens.css`

## 3. 信頼・認証・互換レイヤのデータ契約

- **ループバック認証**: ローカルサーバー起動時に `~/.createcode/serve-token`（mode `0600`）を自動生成・再利用。非ループバック接続は明示的 Bearer トークン（または Phase 3 以降の Tailscale `WhoIs` 認証）を必須とする。
- **資格情報と下書き**: プロバイダ鍵は `~/.createcode/secrets.json`（`createcode auth set` 経由のみ）。下書き保護は現在 Windows DPAPI のみ（他 OS は fail-closed）。`v0.10.0` Phase 2 で「32 バイトマスター鍵（KEK）のみ OS ストア保存＋ローカル AES-GCM」へ統一予定。
- **外部定義の互換読み込み**: `.mcp.json`（Claude project）、`.claude/{plugins,commands,hooks}`、`.opencode/*`、`.createcode/mcp.json`。
- **Trust ストア**: `os.UserConfigDir()/createcode/trust/<sha256(canonicalRoot)[:16]>/` に `mcp-trust.json` / `plugin-trust.json` を配置。ユーザーが CreateCode に追加したプラグイン（プラグインホーム直下）の許可だけは全プロジェクト共通で、`trust/user/plugin-trust.json` に置く。allowlist は**定義の digest に束縛**され、変更時は `PUT /api/v1/mcp` が `409`（`problem+json`）を返す。非 native source の `enabled` 変更は現在 `400`（`trusted` のみ変更可）。

## 4. `v0.10.0` 3 OS 展開で新設・置換する境界

| 領域 | 現状 | `v0.10.0` ターゲット境界 |
|---|---|---|
| **資格情報ストア** | Windows DPAPI 固定 | `SecretStore` 抽象化（KEK 32B のみ OS ストア：macOS `keybase/go-keychain` / Windows DPAPI / Linux Secret Service＋暗号化フォールバック） |
| **内蔵端末 PTY** | Windows 中心 | `aymanbagabas/go-pty` による Unix PTY + Windows ConPTY 統一 |
| **Web / モバイル配信** | `desktop -browser-dev`（127.0.0.1 限定） | `internal/server` の `createcode serve --web` 統合配信（デスクトップブラウザは `v0.10.0` 対象）。`tailscale.com/tsnet`（`ListenTLS` + `WhoIs` + QR ペアリング）は `v0.10.0` では実験的・未対応・リリース検証なし |
| **iOS / Android ネイティブ** | `v0.10.0` 対象外 | `v0.10.0` では実験的（未対応・リリース検証なし）。`v0.11.0+` で `mobile/` に Capacitor v9 薄膜シェルを追加予定（`desktop/frontend/dist` を内包し UI 二重管理を禁止） |
