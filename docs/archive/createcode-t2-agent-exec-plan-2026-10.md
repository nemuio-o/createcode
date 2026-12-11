# CreateCode — T2「エージェント実行管理」実装計画

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
対象ブランチ: `review/createcode-current`（基点 commit `72faf4a`）

## 0. 背景（引き継ぎ）

- 2026-10-10〜11 の ChatGPT チャット「仕様書整合性修正」で、本 repo の **UI以外の全機能を25ターン以内で実装・検証する計画（T1〜T25）** を策定。運用は「DeepSeek が実装・コミット → レビュー担当が GitHub 実コードを監査」。
- **T1（残存リスク解消）は完了済み**: 不明 usage のフェイルクローズ、共有 token budget、worktree パス境界、キャンセル伝播、モデル表記の明確化、CI(`-race`)、SIGINT 実機相当テスト（`72faf4a` まで）。
- 現状: `go build ./... && go vet ./... && go test ./...` 全緑（18 パッケージ）。台帳 `docs/archive/createcode-trace-136.csv` = implemented 23 / partial 33 / blocked-by-ui-scope 18 / planned 62。
- 以降は opencode（本ワークスペース）でこのロードマップを引き継ぐ。**本書は T2 の実装計画**であり、承認後に実装する。

## 1. 目的（T2: エージェント実行管理）

エージェントを「実行・操作・観測できる単位」にし、台帳の次を実装して **implemented** 化する:

| ID | 機能 | 現状 |
|----|------|------|
| 1 | エージェント一覧 | partial（session で代理） |
| 2 | エージェント新規作成 | planned |
| 3 | エージェント別モデル設定 | partial |
| 5 | 実行中の指示追加 | planned |
| 6 | 中断・キャンセル | partial（SIGINT のみ） |
| 8 | 作業キュー | planned |
| 9 | 同時実行数の制御 | partial（`parallel --max` のみ） |
| 10 | 実行状態の詳細表示 | partial |

## 2. Non-goals（T2 ではやらない）

- UI / TUI / desktop（F3 / F8、UI 工程）
- **停止→再開（pause/resume）の状態機械**（T22 で扱う。T2 は中断のみ）
- GitHub 連携 / PR（T13）、外部 API / WS の拡張（T16）
- ContextOS 本体（別フェーズ。前提の残存リスクは T1 で解消済み）
- 自動マージ・自動 PR（安全側の方針を維持）

## 3. 現状の実測（読み取り調査。根拠 file:line）

- **エージェント**: 実体・定義テーブル・CLI なし。`sessions` 一覧（`cmd/createcode/main.go:366`）が代理。`--model`（main.go:239）と `session.model`（`internal/session/store.go:79`）はあるがエージェント単位ではない。
- **追送**: 経路なし。`Agent.loop`（`internal/agent/agent.go:125`）は user メッセージ1件を起点に API 応答と tool 結果のみを積む。`chat` は1行ごとに同期 `Run`（main.go:843）。
- **キャンセル**: `signal.NotifyContext(os.Interrupt)`（run main.go:292 / chat :787 / parallel :1607 / serve `serve.go:85`）→ ctx 伝播のみ。runID 指定の stop・再開は無い。
- **同時実行**: `parallel.Options.MaxConcurrency`（`internal/parallel/parallel.go:315`、既定2）。`serve` はリクエスト毎 goroutine で上限なし（serve.go:111）。
- **作業キュー**: 無し（`parallel` はメモリ内 DAG）。
- **実行状態**: `internal/run` の `run`/`process_lease`/`tool_intent`（run.go:37）に status 記録。ライブ状態表示なし。`parallel` は `internal/run` 未使用。

## 4. 設計

### 4.1 エージェント定義（ID1/2/3）
- 新テーブル `agents(id, name UNIQUE, model, cwd, mode, system, created_at, updated_at)` を `internal/session/store.go` の前進マイグレーションに追加（既存データ不破壊・冪等）。
- Store API: `CreateAgent / ListAgents / GetAgent / UpdateAgent / DeleteAgent`。
- CLI: `agents`（一覧）, `agents add --name --model [--cwd] [--mode] [--system]`, `agents rm <name>`。
- `run` / `chat` に `--agent <name>` を追加。name の model/cwd/mode/system を既定として適用し、明示フラグが優先。

### 4.2 実行中の指示追加（ID5）
- `internal/agent/agent.go` に追送キューを追加: `Inject(text string)`（mutex 保護の `inbox []Message`）。
- `loop` は**各反復の冒頭（API 呼び出し前）**に inbox を drain して `history` に append。空なら従来どおり。
- 注入メッセージも通常会話として永続化（`AppendMessages`）。
- 経路: `serve` に `POST /inject {session, text}`（session→稼働中 Agent をレジストリで解決）。CLI は同期実行のため当面 serve 経由（`chat` への stdin 注入は追送 API を再利用して後続で検討）。

### 4.3 中断・キャンセル（ID6）
- `internal/run` に**ライブ run レジストリ**を追加: `runID → cancelFunc`、`sessionID → runID`。
- CLI: `createcode stop <runID>` / `stop --session <S>`。serve: `POST /cancel {runID|session}`。
- ctx cancel で `loop` / `parallel` が安全停止（既存の伝播機構を再利用）。意図的キャンセルは台帳 status を **`cancelled`** として `interrupted_unknown` と区別（`run`/`agents` 表示に反映）。

### 4.4 同時実行数の制御（ID9）
- `serve` にプロセス共有セマフォ（`--max`、config `serve.max_concurrency`、既定2）。上限超過はキュー待ち（上限時間で 503）。`parallel --max` は従来どおり。

### 4.5 作業キュー（ID8）
- `internal/run`（既存 DB 共有）に `job(id, session_id, prompt, mode, status(queued/running/done/failed/cancelled), error, created_at, started_at, finished_at)` を追加。
- `serve /prompt` はジョブ登録 → ワーカが順に実行。再起動後 `queued` を復元して消化（`reconcile` と整合）。
- CLI: `queue`（一覧）, `queue run`（滞留を消化）。

### 4.6 実行状態の詳細表示（ID10）
- `createcode status [--session S|--run ID]`: run 台帳 ＋ job ＋ ライブレジストリを突き合わせ、待機/実行中/追送待ち/完了/失敗/キャンセル を表示。serve `GET /status`。

## 5. 変更対象ファイル（予定）

- `internal/session/store.go` — agents / job テーブル・API
- `internal/agent/agent.go` — Inject/inbox、cancelled 伝播
- `internal/run/run.go` — Registry（cancel）、job テーブル、cancelled status
- `cmd/createcode/main.go` — `agents` / `stop` / `status` / `queue` コマンド、`--agent`
- `cmd/createcode/serve.go` — `/inject` `/cancel` `/status`、セマフォ、ジョブワーカ
- `docs/archive/createcode-trace-136.csv` — 対象IDの status 更新（実測で証明できたもののみ）
- `docs/archive/createcode-plan-2026-10.md` — 追記
- 各 `*_test.go`

## 6. 手順（Turn T2、原則1集約コミット）

1. スキーマ（agents / job）＋ Store API ＋ 冪等マイグレーションテスト
2. `Agent.Inject` / inbox ＋ ユニットテスト
3. `run.Registry`（cancel）＋ `cancelled` status
4. CLI `agents` / `stop` / `status` / `queue`、`--agent`
5. serve `/inject` `/cancel` `/status`、セマフォ、ジョブワーカ
6. 台帳・docs 更新

## 7. Check（コマンドで証明）

- `gofmt -l .`（差分なし）、`go build ./...`、`go vet ./...`、`go test ./...`、可能なら `go test -race ./...`
- 実機（fake provider または実キー時のみ）:
  - `agents add/list/rm`、`run --agent` が name の model/cwd/mode を反映
  - serve で `/prompt` 実行中に `/inject` → 追加指示が次リクエストに反映
  - `/cancel` で対象 run が停止し `status=cancelled`
  - 同時実行上限超過がキューされる（同時実行数が `--max` を超えない）
  - 再起動後 `queued` ジョブが `queue run` で消化
- 台帳 `createcode-trace-136.csv` の対象IDを、実測で確認できたもののみ `implemented` へ更新

## 8. リスク / 判断待ち（承認時に確定したい）

- **A. エージェントを新エンティティ化するか**（新 `agents` テーブル＋CLI を提案。session 代理のままは不可として提案するが要確認）。
- **B. T2 の範囲が広い**。1コミットでまとめるか、`T2a`（4.1〜4.3: 定義・追送・キャンセル）と `T2b`（4.4〜4.6: 同時実行・キュー・状態表示）に分割するか。
- **C. serve 過負荷時の挙動**（キュー待ち＋タイムアウト 503 を提案）。
- **D. `-race`** は Windows で gcc 不在時は Linux CI に委ねる（既存方針を踏襲）。
