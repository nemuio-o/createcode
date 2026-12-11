# CreateCode 引き継ぎ書（2026-11-19）

他の AI / エンジニアがこのリポジトリを引き継いで作業するための資料。
「現在の事実」「起動手順」「設計の要点」「環境の罠」「次の作業」を、実際に確認した内容だけで書く。

- 対象ツリー: `C:\src\createcode`
- ブランチ: `fix/createcode-recovery-safety`
- 最終確認コミット: `c58d722`
- 確認日: 2026-11-19（Windows 11 / Go 1.27 / Node 24.17.0）

関連資料:

| ファイル | 内容 |
| --- | --- |
| `AGENTS.md` | 作業エージェント向けの最短ルール |
| `docs/createcode-startup-help-2026-11.md` | 起動→接続→会話の仕様と実測結果 |
| `docs/createcode-update-2026-11.md` | 更新機構とリリース公開 |
| `desktop/README.md` | デスクトップのビルド・接続・browser-dev |
| `PROJECT-MAP.md` / `KNOWN-ISSUES.md` | 構成と既知問題（**2026-10 時点。古い記述あり。本書が優先**） |

---

## 1. CreateCode とは

ローカルで動く AI コーディングエージェント。CLI、HTTP API、デスクトップ GUI の 3 つの入口を持ち、
ツール実行の承認、セッション永続化、チェックポイント、MCP、スキル、フック、複数プロバイダに対応する。

規模（2026-11-19 実測）:

| 項目 | 値 |
| --- | --- |
| Go モジュール | `github.com/nemuio-o/createcode`（Go 1.27） |
| Go ファイル | 759 / 約 154,000 行 |
| `internal/` パッケージ | 75 |
| CLI サブコマンド | 75 |
| HTTP ルート | 約 191（`internal/apiroutes/routes.go`） |
| 対応モデル定義 | 約 60 |
| Go テストファイル | 406 |
| フロントエンド | React 19.3 + TypeScript / 166 ファイル / 66 テストファイル |
| `docs/` | 302 ファイル（計画・監査・実測記録） |

### 3 つの成果物

| バイナリ | ソース | 役割 |
| --- | --- | --- |
| `createcode.exe` | `cmd/createcode` | CLI（75 サブコマンド）＋ `serve` で HTTP API |
| `createcode-server.exe` | `cmd/createcode-server` | HTTP API のみ。デスクトップ同梱用 |
| `createcode-desktop.exe` | `desktop/`（別モジュール） | Wails v3 + React の GUI。サーバーの HTTP クライアント。自分ではサーバーを起動しない |

`createcode serve` と `createcode-server` は同じ `internal/server.Serve` を呼ぶため、実装がずれない。

---

## 2. 起動方法（利用者向け）

通常の利用ではキーもトークンも入力しない。初回だけプロバイダーキーを保存すれば、以降は何も聞かれない。

```powershell
createcode                 # ↑/↓ で CLI / GUI を選び Enter。サーバーは自動起動
createcode start --cli     # 選択を省く
createcode start --gui
```

- プロバイダーキー: `~/.createcode/secrets.json` に保存済みのものを使う。初回のみ
  `createcode provider setup` または `createcode auth set --replace <key>`
- サーバートークン: ループバックなら `~/.createcode/serve-token`（0600）を自動生成・再利用。
  CLI と GUI はこのファイルを自動で読む
- サーバー: `createcode` が未起動なら自動で起動する（`~/.createcode/local-server.log` に出力）

開発ツリーで個別に動かす場合:

```powershell
# サーバー
go run ./cmd/createcode serve --addr 127.0.0.1:8090

# CLI（インプロセス。サーバー不要）
go run ./cmd/createcode chat

# GUI（ネイティブ）
go run -C desktop .            # 要: 先にフロントエンドを build

# GUI（ブラウザ検証。http://127.0.0.1:9147）
$env:CREATECODE_URL = "http://127.0.0.1:8090"
go run -C desktop . -browser-dev
```

配布版の `scripts/Start-CreateCode.ps1` は名前付きパイプ接続を使うため、トークン入力が不要。

---

## 3. アーキテクチャ

### 依存の向き

```text
cmd/createcode ─┐
cmd/createcode-server ─┼─> internal/server.Serve ─> internal/{session,run,agent,tool,...}
                        │
desktop/ (Wails) ──HTTP──> internal/server           （サーバーは起動しない）
                        │
cmd/createcode chat --server ──HTTP──> internal/client ──> internal/server
```

### 重要なパッケージ

| パッケージ | 役割 |
| --- | --- |
| `internal/server` | HTTP API 全体（169 ファイル、`serve_*.go` に機能別分割） |
| `internal/client` | CLI が `--server` 時に使う HTTP クライアント |
| `internal/cliui` | 対話 TUI（raw mode、ピッカー、スピナー、バナー、補完） |
| `internal/agent` / `agentrun` | 推論ループ、承認、リトライ、タイムアウト |
| `internal/session` | SQLite 永続化（セッション・メッセージ・利用量） |
| `internal/tool` | ツール実装（fs / bash / search / MCP …） |
| `internal/config` | 設定解決（env > project > user > default）と資格情報 |
| `internal/update` | 更新確認・GitHub 解決・検証付きインストール |
| `internal/schedule` | スケジュール実行（クレーム、リース、ハートビート） |
| `internal/apiroutes` | ルート台帳（認可スコープ付き） |
| `desktop/bridge.go` | フロント ↔ サーバーの HTTP ブリッジ（既定 9147） |

### 認証と資格情報（触るときの前提）

- プロバイダーキー: `~/.createcode/secrets.json`（DPAPI/ACL 保護）。環境変数より優先されるのは
  `CREATECODE_API_KEY` を明示したときだけ
- サーバートークン: ループバック起動時に `localauth.LoadOrCreate()` が
  `~/.createcode/serve-token` を生成。**非ループバックでは明示トークンが必須**
- 承認リクエストには `expectedOrigin` を付ける。接続が変わった古い画面からの承認は 409 で拒否

### 設定ファイル

- ユーザー: `~/.createcode/config`（`CREATECODE_USER_CONFIG` で変更可）
- プロジェクト: `<workspace>/.createcode/config`（`CREATECODE_PROFILE` で profile 適用）
- 主なキー: `model`, `base_url`, `budget.tokens`, `budget.steps`, `serve.max_concurrency`,
  `dev.command`, `dev.port`, `serve.auth`
- 既定: `base_url=https://api.commandcode.ai/provider/v1`,
  `model=deepseek/deepseek-v4.1-flash`

---

## 4. 検証のやり方

### 通常のゲート

```powershell
# リポジトリルート
gofmt -l .
go build ./...
go vet ./...
go test -count=1 ./...
go test -race -count=1 ./...

# desktop（別モジュール）
cd desktop; go build ./...; go vet ./...; go test ./...

# desktop/frontend
cd desktop/frontend
npm test; npm run check; npm run build
```

CI（`.github/workflows/ci.yml`）は `test`（ubuntu: gofmt/build/vet/test/race）、
`desktop-go`（windows）、`frontend`、`safety-regression` の 4 ジョブ。
`push` トリガは一部ブランチのみなので、それ以外は
`gh workflow run ci.yml --ref <branch>`（**その ref のコミット内容**で実行される）。

### 2026-11-19 時点の実測結果

| 対象 | 結果 |
| --- | --- |
| `go build ./...` / `go vet ./...` | PASS |
| `go test ./cmd/createcode`（全体、約 77 秒） | PASS |
| `go test ./internal/update ./internal/schedule ./cmd/release` | PASS |
| `go test ./internal/server -run Update` | PASS |
| `desktop` の build / vet / test | PASS |
| `npm run build`（`tsc --noEmit` 込み） | PASS |
| `npm test` | **460 / 461 PASS**（`VoiceInput` のみ失敗。後述） |

### 環境の罠（ここでハマった）

1. **`NODE_ENV=production` が残っているとフロントエンドテストが壊滅する**
   - `npm ci` が devDependencies を入れず `tsx` が無くなる
   - React が `act` を出さず `act is not a function` が多発（実測 229 件の偽失敗）
   - 対処: `Remove-Item Env:NODE_ENV; npm ci; npm test`
2. **唯一の実失敗は `VoiceInput`**
   `URL.createObjectURL` に jsdom の Blob が渡り `ERR_INVALID_ARG_TYPE`。
   Node + Blob の環境差で、アプリコードの問題ではない
3. **`gofmt -l` の CRLF 偽陽性**
   整形済みでも検出されるファイルがある。改行コードを書き換えて「修正」しない
4. **`go test ./...` 全体は時間がかかる**
   `cmd/createcode` だけで約 77 秒。まず対象パッケージを個別に回す

---

## 5. 最近の変更（このセッションで入れたもの）

| コミット | 内容 |
| --- | --- |
| `c58d722` | 停止したスケジュール実行の回収（stale claim + heartbeat）、`CREATECODE_RETRIES` の上限適用、モデルテストの環境分離 |
| `bc5b52a` | `createcode update`（GitHub/URL 解決 → SHA-256 検証 → 置換）、`/api/v1/update?refresh=1`、GUI の Settings > Updates、リリースに server を同梱 |
| `6b2d5f3` | Home の React 重複 key 警告を修正 |
| `7b68aa5` | プロンプトに現在モデルを表示、ピッカーとタブ補完の調整 |
| `0727392` / `f7573c5` | CREATECODE ワードマーク、ブロックアート起動画面 |
| `1a8768f` / `46ccd7c` | 一発起動 `createcode`、トークン入力を廃止してキーを永続化 |

### 更新機構の要点

```powershell
createcode update --check    # 確認
createcode update            # インストール
createcode update --json     # 機械可読
```

- 取得元: `--url` > `CREATECODE_UPDATE_URL` > GitHub Releases（既定 `nemuio-o/createcode`）
- ZIP 全体の SHA-256 を検証。チェックサムが無いリリースは**インストールを拒否**
- HTTPS 必須（ループバックのみ HTTP 可）。展開するのは `createcode*` の実行ファイルだけ
- 実行中の EXE は `*.old-<timestamp>` へ退避してから置換。次回起動時に削除
- GUI は Settings > Updates で確認のみ（インストールはターミナル）
- 初回リリースはまだ未公開。公開するまで素の `createcode update` は
  「no published GitHub release」を返す

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1 -Version v0.0.4 -Publish
```

---

## 6. 触るときの注意

### 壊してはいけないもの

- ベアラートークン認証を緩めない（クライアントを通すために弱体化しない）
- ループバック以外でトークン省略を許さない
- キーを表示・ログ出力・コミットしない。CLI からの書き込みは `createcode auth set` のみ
- browser-dev は通常の DPAPI ストアと DB に触らない（下書きは fail-closed で 501）
- UI 文言は英語＋`t(en, ja)` 経由。絵文字は使わない
- `docs/createcode-session-log-2026-10.md`、`.vite/`、`teapot.config.json` は触らない
- worktree・ブランチを削除しない（`C:\src\` 配下に意図的に残している）

### コードを足すときの場所

- 新しい CLI サブコマンド: `cmd/createcode/<name>.go` を作り、`main.go` の switch に 1 行足す。
  `main.go` は既に 182 KB あるので、そこへ実装を書き足さない
- 新しい API: `internal/server/serve_<feature>.go` にハンドラ、`internal/apiroutes/routes.go` に
  ルートとスコープを登録
- 新しい GUI 設定画面: `desktop/frontend/src/features/settings/<Name>.tsx` を作り、
  `App.tsx` の `categories` / `categoryLabels` / `categoryDescriptions` / `categoryIcons` /
  `categoryGroups` に追加
- 更新に関わる変更: `internal/update` と `cmd/release` をセットで直す

### 完了の定義

「実装完了」と「製品受け入れ」を分ける。受け入れには実機の証拠
（Windows WebView、DPAPI、SSE 断、実プロバイダ）が必要で、ビルドが緑でも代替にならない。
UI 変更は型チェックだけで完了にしない。

---

## 7. 既知の問題と未完了

### 現在も残っているもの

| 項目 | 状態 |
| --- | --- |
| GitHub Release 未公開 | `createcode update` は公開まで「no published release」。コード側の準備は完了 |
| `VoiceInput` テスト 1 件 | Node/jsdom の Blob 差。環境依存で未修正 |
| Wails packaged app の日常利用検証 | 実機での主要経路・DPAPI 再起動復旧が未完了 |
| 136 機能 / 156 Home 案の受け入れ | adapter 実装と画面受け入れは別集計。画面側は未完了 |
| トークン単位ストリーミング | CLI 側は未実装（応答は一括） |
| `/rewind` `/tree` `/fork` | 対話 CLI には未実装（`createcode rewind` 等のコマンドはある） |

### 古くなっている資料

`PROJECT-MAP.md` と `KNOWN-ISSUES.md` は 2026-10-23 時点。以下は既に事実と違う:

- `ui/` パッケージは削除済み（存在しない）
- サーバーは `cmd/createcode/serve.go` ではなく `internal/server`（169 ファイル）
- `internal/` は 38 ではなく 75 パッケージ
- `KNOWN-ISSUES.md` の「`go test ./...` が 200 秒で落ちる」は現在再現しない
  （`cmd/createcode` は 77 秒で完走）
- `scripts/ui-e2e/` は現存するが、`scripts/` 直下の一覧には出てこない（`scripts/ui-e2e/` 配下）

読み替えて使うこと。矛盾したら本書とコードを優先する。

---

## 8. 次にやるとよいこと

優先順（根拠付き）:

1. **初回リリースの公開**
   `scripts/build-release.ps1 -Version v0.0.4 -Publish` でタグ・ZIP・`.sha256`・
   `*_update.json` を公開し、`createcode update` を通しで確認する。
   `-publish` はクリーンなチェックアウト・HEAD を指すタグ・push 済みタグを要求する
2. **Wails packaged app の実機確認**
   起動 → 接続 → 会話 → 承認 → Shell → 終了 → 再起動後の DPAPI 復旧。
   browser-dev では代替できない
3. **`VoiceInput` テストの環境非依存化**
   jsdom の Blob を Node の Blob に合わせるか、`URL.createObjectURL` を差し替える
4. **`npm test` を CI と同じ環境で回す手順の固定**
   `NODE_ENV` を明示的に落とすステップを `package.json` か手順書に入れる
5. **`PROJECT-MAP.md` / `KNOWN-ISSUES.md` の更新**
   本書の「古くなっている資料」を反映する

---

## 9. 困ったときの調べ方

```powershell
createcode doctor                 # 設定・DB・プロバイダ到達性
createcode version                # ビルド版
createcode update --check         # 更新確認
createcode status                 # 実行中/待機中の Run
createcode logs --tail 50         # 監査イベント
createcode support-bundle         # 秘密情報を除いた診断バンドル
```

- サーバーが応答しない: `~/.createcode/local-server.log`、`/health`、`/api/v1/version`
- 401: `~/.createcode/serve-token` とサーバーが使うトークンの一致を確認
- プロバイダ 401: 保存キーが無効。`createcode auth set --replace <key>` で入れ替える
- GUI が「Some API functions unavailable」: サーバーが古い/未起動。同じツリーのバイナリで再起動
- ポート競合: `--addr 127.0.0.1:<port>` と `CREATECODE_URL` を揃える

### 後片付け

検証でサーバー・GUI・Playwright を起動したら、必ず止める。

```powershell
Get-Process createcode,createcode-server,createcode-desktop -ErrorAction SilentlyContinue | Stop-Process -Force
Get-NetTCPConnection -State Listen -LocalPort 8090,9147 -ErrorAction SilentlyContinue
Get-CimInstance Win32_Process -Filter "name='chrome.exe'" | Where-Object { $_.CommandLine -match 'ms-playwright' }
```

---

## 10. リポジトリの現状

- ブランチ `fix/createcode-recovery-safety` が作業基点（`origin` にも同名ブランチあり）
- 既定ブランチは `main`。`master` も存在する
- `C:\src\` 配下に 9 個の worktree がある（`for CreateCode` 以外は統合済みまたは
  意図的に保持）。削除しない
- 未追跡: `.vite/`、`AGENTS.md`（追跡済みに変更済みの場合あり）、`teapot.config.json`
- `~/.local/bin/` の `createcode.exe` / `createcode-server.exe` /
  `createcode-desktop.exe` は 2026-11-19 のビルドに更新済み
