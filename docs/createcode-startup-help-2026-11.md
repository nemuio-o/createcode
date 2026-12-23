# CreateCode 起動ヘルプ仕様（2026-11-19）

対象: `C:/src/createcode`（ブランチ `fix/createcode-recovery-safety`）。
この文書は「起動 → 接続 → 会話」の実操作フローと、`createcode help` が表示する起動仕様を定める。

## 前提

- Go 1.27 / Node.js 22.12 以上 / Windows WebView2 Runtime（GUI）
- プロバイダーキー: 初回に `createcode provider setup` または `createcode auth set` で保存する（以降は入力不要）。`CREATECODE_API_KEY` を渡した場合も保存される。
- サーバー認証トークン: ループバックでは自動生成して `~/.createcode/serve-token` に保存する（入力不要）。CLI と GUI はこのファイルを自動で読む。
- GUI はサーバーへ HTTP 接続する。サーバーは別プロセスで起動する。

## 起動ヘルプ（`createcode help`）

`createcode help` / `--help` / `-h` は、通常のコマンド一覧より先に次の Startup セクションを表示する。

```text
Startup:
  createcode                               start: choose CLI or GUI (server auto-start)
  createcode start [--cli|--gui]           same choice without the prompt
  createcode chat                          CLI conversation in the current folder (in-process)
  createcode chat --server URL             CLI conversation through a running server
  createcode serve --addr 127.0.0.1:8090   start the local HTTP API (local token auto-generated)
  createcode-desktop.exe                   open the desktop GUI (local token auto-detected)
  scripts/Start-CreateCode.ps1             packaged launcher (CLI or GUI)
  start-createcode.ps1 [-Browser]          development launcher (server + GUI for this tree)
```

## 0. 最短起動

```powershell
createcode
```

表示される選択肢を `↑/↓` で選び、`Enter` で起動する（CLI / GUI）。ロゴ、バージョン、モデル、cwd も同じ画面に表示される。

- プロバイダーキー: 保存済みのキーを使用（初回だけ `createcode provider setup`）
- ローカルトークン: 保存済み、または自動生成して `~/.createcode/serve-token` に保存
- サーバー: 未起動なら `createcode` が自動で起動する
- 入力がパイプの場合は CLI を選ぶ

入力を省く場合:

```powershell
createcode start --cli
createcode start --gui
```

## 1. サーバー起動

```powershell
go run ./cmd/createcode serve --addr 127.0.0.1:8090
```

初回起動時にトークンを生成し、`~/.createcode/serve-token`（0600）へ保存する。2 回目以降は同じファイルを再利用する。CLI と GUI はこのファイルを自動で読むため、トークンの受け渡しは不要。

外部公開する場合など、明示的にトークンを固定したいときだけ環境変数を使う:

```powershell
$env:CREATECODE_SERVE_TOKEN = "<local-token>"
```

確認:

```powershell
$h = @{ Authorization = "Bearer $(Get-Content "$env:USERPROFILE\.createcode\serve-token" -Raw)" }
Invoke-RestMethod http://127.0.0.1:8090/health -Headers $h        # {"status":"ok"}
Invoke-RestMethod http://127.0.0.1:8090/api/v1/version -Headers $h # version 0.0.3 / api 1
```

`--addr` の既定値は `127.0.0.1:8090`。ループバック以外（`0.0.0.0` など）へバインドする場合は、自動生成を使わず `CREATECODE_SERVE_TOKEN` の指定を必須にする（fail-closed）。
Windows の名前付きパイプを使う場合は `--pipe \\.\pipe\<name>` を指定し、Bearer トークンとは併用しない。

## 2. CLI 会話

### インプロセス（サーバー不要）

```powershell
createcode chat
```

### サーバー経由

```powershell
createcode chat --server http://127.0.0.1:8090
```

`CREATECODE_TOKEN` は不要（ループバックなら `~/.createcode/serve-token` を自動で読む）。

1 回だけ送る場合:

```powershell
createcode run --mode ask "Reply with exactly: CLI-OK"
createcode run --server http://127.0.0.1:8090 --mode ask "Reply with exactly: CLI-OK"
```

`chat` は `:q` で終了、`:session` でセッション ID を表示する。作業フォルダは起動時のカレントディレクトリ。

### 対話 CLI の操作（Command Code 風）

```text
[build] › _
```

- `/help` … コマンド一覧
- `/model [name|id]` … モデル切替。引数なしで検索付きピッカー、`Alt+P` でも開く
- `/mode [build|plan|ask|architect]` … モード切替。`Shift+Tab` で循環
- `/sessions [id]` … セッション再開。`Ctrl+S` でピッカー
- `/new` `/clear` `/rename <title>` `/status` `/compact` `/export [file]` `/exit`
- `Enter` 送信、`Ctrl+J` 改行、`↑/↓` 履歴、`Tab` 補完、`Esc` クリア、`Ctrl+C` 2回で終了
- 承認は `[y] allow once  [a] always  [n] deny`。`a` は `.createcode/permissions` に保存する

非 TTY（パイプ・CI）では従来の行入力へ自動フォールバックする。

## 3. GUI 会話

### ブラウザ検証モード（開発時の確認用）

```powershell
$env:CREATECODE_URL = "http://127.0.0.1:8090"
go run -C desktop . -browser-dev
# http://127.0.0.1:9147/ を開く
```

### ネイティブウィンドウ

```powershell
$env:CREATECODE_URL = "http://127.0.0.1:8090"
.\createcode-desktop.exe
```

`CREATECODE_TOKEN` は不要（ループバックなら `~/.createcode/serve-token` を自動で読む）。

会話開始の操作:

1. 左サイドバーの `Create new section`（または Home の `New section`）を押す。
2. `New task` 入力欄にプロンプトを入力する。
3. 必要なら Model / Effort / Project scope を選ぶ。
4. `Start task` を押す。
5. 会話タブにユーザー発言とアシスタント応答が表示される。

## 4. 実操作の確認結果（2026-11-19）

同じ統合ツリー・同じサーバー（`127.0.0.1:8090`）で確認した。

| 経路 | 操作 | 結果 |
| --- | --- | --- |
| CLI（インプロセス） | `createcode run --mode ask "Reply with exactly: CLI-OK"` | `CLI-OK`、rc=0、session `ses_947d6cd91d5cf909` |
| CLI（サーバー経由） | `createcode chat --server http://127.0.0.1:8090` に `Reply with exactly: CHAT-OK` を入力 | `CHAT-OK`、rc=0、session `ses_dfe923c38841a40c` |
| GUI（ブラウザ検証） | New section → `Reply with exactly: GUI-OK` → Start task | アシスタント応答 `GUI-OK`、connection 警告なし |
| CLI（トークン未入力） | `createcode chat --server http://127.0.0.1:8090` に `AUTO-TOKEN-OK` を入力 | `AUTO-TOKEN-OK`、rc=0、session `ses_e4487c7b30db4389` |
| GUI（トークン未入力） | New section → `GUI-AUTO-OK` → Start task | アシスタント応答 `GUI-AUTO-OK`、connection 警告なし |
| 保存キーのみ | `createcode run --mode ask "Reply with exactly: SAVED-KEY-OK"` | `SAVED-KEY-OK`、rc=0、session `ses_2def19702088d16d` |
| 一発起動（CLI） | `createcode start --cli` に `START-CLI-OK` を入力 | サーバー自動起動、`START-CLI-OK`、session `ses_894078750a1678c2` |
| 一発起動（既定） | `createcode start` に `START-DEFAULT-OK` を入力 | `START-DEFAULT-OK`、session `ses_67aee8bea8d05014` |
| 一発起動（GUI） | `createcode start --gui` | GUI プロセス起動（PID 27872）、CLI は即座に戻る |

トークン未入力の CLI/GUI は、サーバーが自動生成した `~/.createcode/serve-token` を読んで接続した。保存キーのみの推論は、`createcode auth set --replace` で保存したキーだけで成功した。

GUI の承認操作は `expectedOrigin` をリクエストに付与して送る。サーバー接続が変わった後に古い画面から承認しようとすると 409 で拒否される（承認の取り違え防止）。

## 5. 更新

```powershell
createcode update --check   # 確認のみ
createcode update           # ダウンロード、SHA-256 検証、置換
```

- 既定では GitHub Releases の最新版を確認する（`nemuio-o/createcode`）。リリースがまだない場合は `CREATECODE_UPDATE_URL` でマニフェストを指定する。
- ZIP の SHA-256 を検証し、`createcode.exe` と `createcode-server.exe` を同じフォルダーへ置き換える。実行中の EXE は `.old-*` に退避し、次回起動時に削除する。
- 更新後は CreateCode を再起動する。
- 対話 CLI は `/update`（確認）と `/update install`（インストール）。GUI は Settings > Updates で確認できる。
- 詳細: [createcode-update-2026-11.md](createcode-update-2026-11.md)

## 6. 環境変数

| 変数 | 用途 |
| --- | --- |
| `CREATECODE_API_KEY` | プロバイダーキー。指定すると `~/.createcode/secrets.json` へ保存され、以降は不要 |
| `CREATECODE_UPDATE_URL` | 更新マニフェストの URL（未設定なら GitHub Releases。HTTPS 必須、ループバックのみ HTTP 可） |
| `CREATECODE_UPDATE_REPO` | GitHub の `OWNER/REPO` を差し替える（既定 `nemuio-o/createcode`） |
| `CREATECODE_SERVE_TOKEN` | サーバーの Bearer トークンを明示固定する（通常は不要。`CREATECODE_TOKEN` でも可） |
| `CREATECODE_TOKEN` | CLI / GUI がサーバーへ送るトークンを明示指定する（通常は `serve-token` を自動使用） |
| `CREATECODE_SERVE_TOKEN_FILE` | 自動トークンの保存先を変更する（既定 `~/.createcode/serve-token`） |
| `CREATECODE_SERVER_URL` | CLI の既定接続先（`--server` と同等） |
| `CREATECODE_URL` | GUI の既定接続先 |
| `CREATECODE_DB` | SQLite の保存先を差し替える |
| `CREATECODE_RETRIES` | プロバイダー障害の再試行回数（未設定なら接続の切断・時間切れ・408/409/429/5xx だけ最大 3 回、`0` で再試行なし） |
| `CREATECODE_ANSWER_START_TIMEOUT` | AI の応答が始まるまで待つ時間（既定 `180s`、`0` で無制限） |

## 7. トラブルシュート

- **`401` でつながらない**: `~/.createcode/serve-token` とサーバーが使っているトークンが一致しているか確認する。環境変数で固定した場合は、その値が優先される。
- **プロバイダー 401**: 保存済みキーが無効。`CREATECODE_API_KEY` に有効なキーを入れて起動する（自動で保存される）か、`createcode provider setup` を実行する。
- **GUI が `The server connection changed...`**: 古い接続で承認しようとしている。画面を再読み込みするか再接続する。UI は `expectedOrigin` を自動で送る。
- **GUI に `Some API functions unavailable`**: サーバーが古い、または未起動。`/health` と `/api/v1/version` を確認し、同じツリーのバイナリで起動し直す。
- **ポート競合**: `--addr 127.0.0.1:<port>` と `CREATECODE_URL` / `CREATECODE_SERVER_URL` を同じ値に揃える。
