# CreateCode — 実装計画

作成: 2026-10-11 / リポジトリ: `C:\src\createcode`
module: `github.com/nemuio-o/createcode` / スタック: Go 1.27（pure-Go）

## 1. 目的 / Non-goals
- **目的**: opencode の既知の弱点（データ保全・crash recovery・export/import 等）を引き継がない、**軽量・高効率**な AI コーディングエージェントを自作する。**クリーンルーム**（参考: opencode の構造、DeepSeek Harness のプラグイン設計、他エージェントの UI）。CLI ファースト。最終的に台帳 **136項目を全カバー**する。
- **Non-goals（MVP-A では作らない）**: desktop(Tauri)/Web UI、プラグイン機構の完全実装、マルチエージェント、MCP、i18n、クラウド同期。※これらはロードマップ F3–F8 の対象であり「恒久的な非目標」ではない。

## 2. 決定記録（ADR）
- **D1 言語 = Go 1.27**（Option: Go/Rust/Zig。Criteria: 軽量・低メモリ・単一バイナリ・開発速度。Return: 性能要件が出たら Rust を再検討）。
- **D2 自作（クリーンルーム）**（Option: フォーク継続 / 自作。理由: opencode のバグ・複雑さを継承しない。opencode/DSH は MIT）。
- **D3 最小核で開始、プラグイン化は F6**（YAGNI。拡張点が3つ以上出たら再検討）。
- **D4 ストレージ = SQLite(pure-Go `modernc.org/sqlite`)**（書き込みは単一プロセス前提）。
- **D5 既存 oc-remote/serve とは独立**（別 DB・別プロセス＝書込競合回避）。
- **D6 旧フォーク削除はユーザー承認済み**（不可逆。v5/136 資料は外部に残存）。
- **D7 クリーンルーム読み替え**: 台帳の「上流再利用優先」を「**自前実装**」に読み替え、104既存機能も再実装。規模大ゆえフェーズ分割。
- **D8 サーフェス（2026-10-16更新）**: Desktop / CLI / Mobile UI。通常の開発画面はWails v3デスクトップ。CLIは可能な限り同一サービス層を使い、CLIによる遠隔操作も提供する。全画面TUIは実装しない。Mobile UIは後日、現段階は共通APIと状態管理を整える。未公開の旧API向け互換層は作らない。

## 3. 横断的関心
- **Security(MUST)**: 鍵は env のみ。シェル/書込は承認制(ask/allow)。書込は workspace 内限定・`..`/絶対パス拒否。ツール引数は構造化。
- **Privacy(MUST)**: 既定テレメトリ無し。`export --sanitize` 相当で秘匿除去。
- **Observability(SHOULD)**: 構造化ログ、ツール副作用の監査台帳(run/tool_intent)。
- **Licensing(MUST)**: 本体 MIT。opencode/DSH は MIT。**コードはコピーせず参考のみ**。`THIRD_PARTY_NOTICES.md` を用意。
- **Data(MUST)**: 削除はユーザー主導（不可逆）、保持=無期限既定、マイグレーションは前進のみ＋冪等。

## 4. アーキテクチャ / 依存
```
cmd/createcode/main.go   CLI（run/chat/serve/schedule/...）。`serve` は server へ委譲
cmd/createcode-server    HTTP API 専用バイナリ（サーバー単体で起動・配布可能）
internal/server         HTTP API（`server.Serve`）。旧 cmd/createcode/serve*.go
internal/buildinfo      version、internal/core(session/config/model/agentrun/activity/supportbundle) は両者が共有
internal/config         設定（env + .createcode/config）
internal/provider       OpenAI互換クライアント(stdlib, stream/tool calls)
internal/agent          対話ループ（tools/approval/ledger/hooks）
internal/tool           read/write/edit/glob/grep/bash/verify/skill/task/mcp
internal/session        database/sql + modernc.org/sqlite（sessions/messages）
internal/run            crash-recovery 台帳（run/process_lease/tool_intent）
internal/checkpoint     書込前スナップショット + revert
internal/skill          SKILL.md 探索
internal/hooks          .createcode/hooks.json
internal/mcp            MCP stdio クライアント
internal/schedule       予約プロンプト
```
- 依存は最小（`modernc.org/sqlite` のみを pin、他は stdlib）。
- デスクトップUIは本リポジトリの独立モジュール `desktop/` に実装。既存サーバーとはHTTP/SSEのみで接続する。実装計画は `docs/archive/createcode-app-impl-plan-2026-10.md`。デザインと実装は2026-10-16のユーザー指示によりCodexが担当する。
- エディター内のAI更新とユーザー編集は基点を使って安全に自動マージし、競合箇所のみ確認する。これは別worktree/branchの自動統合とは別の責務であり、後段の並列実装記録の「自動マージしない」をエディター保存方針へ適用しない。

## 5. データモデル（SQLite, クリーンルーム）
`session` / `message` ＋ `run` / `process_lease` / `tool_intent` ＋ `checkpoints` / `schedules`。
（`part`/`todo` は未実装。必要になったら追加する。）

## 6. プロバイダ（OpenAI互換）
`POST {baseURL}/chat/completions`（tool calls 対応。streaming は未実装＝UI 工程で追加）。最初 = CommandCode GOAT（Claude Sonnet 5.5）。同型で opencode Go / DeepSeek。

## 7. ツール / ループ
- ツール: read/write/edit/glob/grep/bash/verify/skill/task/mcp ＋ 承認(ask/allow)。
- ループ: prompt→tool calls→実行→フィードバック→最終。中断対応。

## 8. テスト / Check
- `go build ./...` / `go vet ./...` / `go test ./...`（fake provider・SQLite は temp）。壊れたら落ちる。実応答 E2E は env キー時のみ。

## 9. リスク
- DB 書込競合 → 独立 DB/プロセス(D5)。 クリーンルーム汚染 → コピー禁止レビュー。 過剰設計 → プラグイン化後回し(D3)。 鍵漏洩 → env のみ＋`.gitignore`。 不可逆削除 → 承認済み(D6)。

## 10. フェーズ（136を全カバー。詳細は `createcode-trace-136.csv`）
- **F0 基盤**: 設定/秘密/境界/プロバイダ/ツール/セッション/監査台帳
- **F1 対話・モード**: 起動停止再開/追送/キャンセル/Ask/Plan/Act/Architect/目標/完了/予算
- **F2 編集・検証**: snapshots/checkpoint/revert/diff/検証runner/書込競合/検索置換
- **F3 TUI**: file tree/editor/syntax/diff/terminal/通知/keybind/window復元/a11y
- **F4 Git/プロジェクト**: local Git ops/worktree/自動commit/project管理/整理/ファイル管理
- **F5 設定・オンボ・データ**: 設定/onboarding/更新/復旧/保持/export/backup/search/storage画面/diagnostics
- **F6 エージェント拡張**: サブエージェント/並列/DAG/second opinion/スキル/MCP/plugin/hooks/テンプレ
- **F7 自動化・通知・連携**: scheduler/event/REST/WS/GitHub/PR/通知履歴
- **F8 UI拡張・desktop**: 105（独立設計レビュー後）＋112安全境界

### MVP の段階
- **MVP-A** = F0 + F1 の最小（本リポジトリの初期スライス。実装着手済み: M1）
- **MVP-B** = MVP-blocking の 115/117/121/122/124/125/107/113/120 を含む

## 11. マイルストーン（各 DoD 付き）
- **M1 provider+対話** — DoD: `createcode run "..."` が OpenAI互換で応答。unit 緑。✅ 実装済み（実機 `CREATECODE OK`）
- **M2 ツール+承認** — read/write/edit/bash を LLM が呼べる。承認(ask/allow)。パス逸脱拒否テスト。
- **M3 セッション永続化** — SQLite 保存・`resume`。移行冪等テスト。
- **M4 crash recovery** — run/lease/intent 記録、失効→`interrupted_unknown`、自動再実行なしテスト。
- **M5 export/import/backup + data lifecycle read-only**
- **M6 TUI**（他サービス実物調査後に設計）
- **M7 v5 拡張**（136を小単位に再分割）

## 12. 変更履歴
- 2026-10-11 初版（M1 実装・E2E 緑）。
- 2026-10-11 M2–M5 実装・コミット（状態は下記）。
- 2026-10-31 旧 SSR UI（`ui/` と `/ui` ログイン画面）を削除。HTTP API を
  `internal/server`（`server.Serve`）へ移し `cmd/createcode-server` を追加
  （`createcode serve` は同一実装へ委譲、挙動不変）。詳細は
  `createcode-component-split-2026-10.md`。

## 13. 進捗（ループエンジニアリング）
- **M1 provider+対話** ✅（commit 30d5b4d、実機 E2E）
- **M2 ツール+承認** ✅（commit c255b09、write ツール実機 E2E）
- **M3 SQLite セッション+resume** ✅（commit 9a6dcb7、resume 実機 E2E）
- **M4 crash-recovery 台帳** ✅（commit 8861284、reconcile/orphans）
- **M5 export/import/backup/storage** ✅（実機 E2E）
- 未着手: F3 TUI、F8 desktop（いずれも UI）。

コマンド: `run` `chat` `sessions` `export` `import` `backup` `storage` `usage` `verify` `changes` `revert` `diff` `init` `config` `serve` `schedule` `scheduled` `unschedule` `run-due` `doctor` `gh` `fork` `rename` `plugins` `search` `reconcile` `orphans` `version` `help`。
Check: `go build ./... && go vet ./... && go test ./...`。

## 14. 進捗（非UI）
- F0: tools/承認/永続化/crash-recovery/export・import・backup・storage/usage・budget/fallback/compaction/プロジェクトルール(AGENTS.md)
- F1: `--mode build|plan|ask`、`chat`（REPL）
- F2: 書込競合検出、`verify`、`checkpoint`/`changes`/`revert`、`diff`
- F5: `init`、`config`（+`.createcode/config`）、`doctor`、`fork`、`rename`
- F6: `task`（サブエージェント）、`skill`、`hooks`、`mcp`、`plugin`（`.createcode/plugins.json`）
- F7: `serve`（HTTP API）、`schedule`系、`gh`、`search`（横断）
- 台帳 `createcode-trace-136.csv`: implemented 23 / partial 33 / blocked-by-ui-scope 18 / planned 62（2026-10-11 実測。ID42 Git自動コミットは現行コードに commit 処理がないため planned へ訂正）。
- 残（非UI・大物）: multi-agent/parallel(22-32), worktree(42/43), GitHub全機能(73-77), 通知/タスクセンター(87-89,129), per-file rules(63), references(72), session archive/trash(115/116), 長期メモリ(61), 独立完了監査(18)。F3 TUI / F8 desktop(105) は UI。

## 15. 最終ステータス（非UI）
- F0/F1/F2/F5/F6/F7 は上記。UI（F3 TUI / F8 desktop）は `docs/createcode-ui-contract.md` に契約を用意し、画面は UI 工程（Claude Sonnet 5.5）で実装。
- Check: `go build ./... && go vet ./... && go test ./...`（全13パッケージ緑）。

## 16. Part B③ マルチエージェント／並列（ID22–32, 42/43）

### 設計
- `internal/taskgraph`: 依存DAGの検証（重複ID・未知依存・自己依存・**循環**を拒否）と位相順序。
- `internal/parallel`: タスクDAGを**同時実行上限つき**で実行。`Run(ctx, tasks, runFn, Options)`。
  - 状態: `done` / `failed` / `blocked`（依存未成功）/ `cancelled`。
  - **共有 `Budget`**（mutex, `CanStart`/`Add`）で並列子の合計が親上限を超えたら新規開始を止める。〔**当時の記録。現行 API ではない**（現行は `Reserve`/`ReserveWait`/`Settle`）。現行仕様は末尾「現行仕様（集約）」を参照〕
  - **キャンセル**: ctx で全子を停止し、未実行は `cancelled`。
  - **失敗隔離**: 依存が失敗/ブロックなら後続は `blocked` にして実行しない。成功済み結果は保持。
  - 子ごとに output / tokens / duration / error を分離保持。
- `internal/worktree`: `Assign(repoRoot, name, baseRef)`（`cc/<name>` ブランチ、基準ref指定、**main の未コミット差分はコピーしない**）、`ChangedFiles`（worktreeの変更/未追跡一覧）。`Remove` は dirty を force なしで拒否。
- CLI `parallel --tasks <file.json> [--max N] [--yes] [--cwd DIR]`:
  - タスクJSON: `{id, prompt, deps?, mode?(plan|build), base?}`。
  - `mode=build` は **`--yes` 必須**かつ git リポジトリ必須。build タスクは**タスク毎に worktree を自動割当**し隔離。plan は読み取り専用で共有workspace。
  - 既定同時実行 `--max 2`（上限・不正値はクランプ）。`CREATECODE_BUDGET` を共有予算に使用。
  - 完了後、build 各worktreeの変更ファイルを突き合わせ、**同一ファイルを複数タスクが変更したら競合として表示**。**自動マージはしない**（worktree/branchを保持してレビュー可能）。

### 使い方例
```
createcode parallel --tasks tasks.json --max 2
createcode parallel --tasks tasks.json --yes --max 2 --cwd <repo>   # build は worktree 隔離
```

### テスト（`internal/taskgraph`, `internal/parallel`, `internal/worktree`）
- 並列上限を超えない（同時実行数トラッキング）／依存順序／失敗依存で後続 `blocked`／**循環拒否**／
  **共有予算**で超過タスクが blocked／**キャンセル**で全 `cancelled`。
- worktree: `Assign`（base ref）・`ChangedFiles`・dirty 削除拒否・非リポジトリ失敗。
- 実機: plan 並列（t1,t2 独立 + t3 dep）全 done／build 並列で各 worktree に隔離生成し **main tree は不変**／
  同一ファイル変更で **競合検出**。

### 未実装・設計判断待ち（partial の根拠）
- 親↔子 run の**永続状態機械の完全統合**（現状は parallel 実行時に run/lease を親runでラップしない。`schedule` は claim 済）。
- **自動マージ/PR作成**は行わない（安全側）。統合は worktree/branch の保持＋競合提示まで。
- 子agentの**権限の親上限への厳密な写像**（現状 build=DefaultRegistry, plan=ReadOnlyRegistry の2段）。
- サブエージェントの tool call 可否は全モデル未検証（代表モデルのみ）。

### 依存関係の意味（重要）
- タスクの `deps` は **実行順序のみ**を保証する（先行タスクが成功して初めて後続を開始）。**先行タスクの出力は後続へ渡さない**。
- 後続が前の結果を必要とする場合は、後続のプロンプトに必要な情報を明示的に含めること。ワークスペース/Worktreeの無断共有・自動マージは行わない。

### レビュー指摘 A–H の修正（安全・並列の正確性）
- **A worktree削除境界**: `Remove` も名前検証（`.`/`..`/区切り/絶対/先頭ドット拒否）＋管理ディレクトリ `.createcode/worktrees` 配下であることを `filepath.Rel` で検証＋git が worktree として認識すること（`worktree list`）を検証。`--force` は dirty の強制削除のみに限定し、パス検証を迂回できない。
- **B 事前検証**: `parallelCmd` は**Worktree作成前に** `validateSpecs` で空/重複ID・空prompt・未知mode（plan/build以外）・未知/自己/循環依存を検証。`--max`/`--reserve`/`--tasks`/`--cwd` の値欠落・不正値、未知フラグを**エラー**に。Worktree作成途中失敗時は**今回作成した空のworktreeのみ**を安全に後始末（既存/ユーザー所有は削除しない）。無効な `base` ref はエラーにして main workspace へフォールバックしない。
- **C 共有予算**: `Budget.TryStart()` で開始時に**原子的に予約**（`used + inflight*est >= limit` で拒否）、`Finish()` で実測 usage を精算。`--reserve`（または `ReserveTokens`）で per-task 予約量を指定。0/未設定は無制限（既存仕様維持）、負値は 0 にクランプ。予算超過は `blocked`（依存失敗の `blocked` とエラー理由で区別）。〔**当時の記録。現行 API ではない**（現行は `Reserve`/`ReserveWait`/`Settle(known)`）。現行仕様は末尾「現行仕様（集約）」を参照〕
- **D キャンセル同期**: キャンセル時、未開始は `cancelled`、実行中は ctx 伝播で停止。`Run` は `sync.WaitGroup` で**全開始タスクの完了を待ってから戻る**。結果は main ループのみが書込み（二重登録なし）、`doneCh` は十分なバッファで goroutine をブロックさせない。
- **E 終了コード**: `parallel` は結果を全て表示したうえで、`done` 以外が1つでもあれば**非ゼロ終了**（自動化で機械判定可能）。
- **F 競合検出**: `ChangedFiles(wt, base)` が **base からのコミット済み差分 + 未コミット/未追跡**を検出（rename は新パス採用）。検出失敗（git エラー）は「競合なし」と誤認させず、warning として報告。
- **G 依存の意味**: 上記「依存関係の意味」に明記。

### 追加テスト（A–F）
- `worktree`: 不正名・パストラバーサル・絶対パスを拒否し**管理外を変更しない**／force でも名前検証を迂回不可／`ResolveRef` 無効ref エラー／コミット済み変更の検出。
- `parallel`: `MaxConcurrency>1`＋予約で**予算上限を超えない**（超過タスクは blocked）／**キャンセル後も実行中タスクの完了まで戻る**／失敗依存 blocked／循環拒否。
- `cmd/createcode`(`parallel_test.go`): `validateSpecs`（空/重複ID・空prompt・未知mode・未知/循環依存）と `sanitizeID`。
- 実機: 未知mode/build未`--yes`/未知フラグ/循環 → **Worktree作成前にエラー**（worktree 0件）／タスク失敗で**非ゼロ終了**。

### 追加修正（95869f5 の残存問題 A–D）

#### A 共有 token budget の意味と実装の一致
- `CREATECODE_BUDGET` の意味: **単発コマンド（`run`/`chat`/`serve`/`schedule`）では 1 run の予算**、**`parallel` では 1 回の実行全体で共有する予算**（全タスクの prompt+completion の合計）。`parallel` は子 agent に個別の `SetBudget` を与えず、共有プールを `agent.TokenBudget`（`Reserve`/`Settle`）経由で **API リクエストごとに予約・精算**する。これにより並行する子 agent が個別に全額を使うことはない。
- 会計単位は **1 API リクエスト**。`Run` はタスク開始時に 1 リクエスト分を予約（`Reserve`）してから起動し、agent は各リクエスト直前に `Reserve`、応答（またはエラー）受信後に実測トークンで `Settle` する。starting 予約はハンドルが最初のリクエストで再利用し、未使用ならタスク終了時に解放する（リークしない）。
- **保証範囲（正直な定義）**: 「`used + inflight*reserve >= limit` になったら新規リクエストを許可しない」。リクエストの実コストは応答まで不明なため、**確定値は limit を超過しうる**。超過量は「上限に到達した時点で in-flight だったリクエストのトークン」に限られ、予約 R>0 なら同時許可数は `ceil(limit/R)` で有界。R=0 は確定値のみで判定するため、超過は「同時実行数 × 1応答のトークン」で有界な **ソフト目標**（厳密上限ではない）。
- 0/未設定は無制限（従来どおり）。負の予約は 0 にクランプ。usage 不明（provider が 0 を返す）は `Settle(0)` として予約を解放し、確定値は過小計上になる旨を明記。
- **早すぎる blocked の回避**: 予算で開始できないタスクは一時的に pending のまま保持し、実行中タスクの完了で予算が空けば起動する。実行中が 0 になって初めて `blocked`（reason=budget）にする。
- **理由の機械判定**: `Result.BlockReason` に `dependency` / `budget` を格納（人間向け `Err` と併存）。

#### B Worktree のパス境界を実体パス基準に
- `managedRoot` は `filepath.Abs` ＋ `filepath.EvalSymlinks` で `<repo>/.createcode/worktrees` の**実体パス**を解決し、実体が repo 外なら**作成・削除を拒否**（`.createcode`/`worktrees` が外部を指すシンボリックリンク/ジャンクションを検出）。作成時のみ親を `MkdirAll`。
- `Remove` は名前 → 実体パス境界 → **git 登録済み**（`worktree list`）を確認してから削除。`force` は dirty の強制削除のみに効き、境界・所有確認は迂回不可。
- 非 force で `git status` が失敗した場合は**削除を中止**（状態不明のまま安全と判断しない）。
- `parallelCmd` は `--cwd` を `filepath.Abs` で正規化し、作成・登録確認・競合検出・削除・cleanup を同一パスで扱う。cleanup 失敗は無視せず、残った worktree の name/path を警告表示する。

#### C worktree 名衝突を副作用前に検証
- `sanitizeID` の許可文字は ASCII 英数字・`-`・`_`、その他の rune は `-`（衝突しうる）。`worktreeNames` が build タスク全 ID を名前へ変換し、**重複を worktree 作成前に拒否**（例: `a/b` と `a-b`）。
- 既存の `par-<name>` は `worktree.Exists` で**作成前**に検出して拒否。setup 失敗時は**今回作成した worktree のみ**を削除し既存は触らない。

#### D 終了通知と競合検出
- `OnDone` は**開始したタスクごとに一度だけ**呼ぶ（キャンセルでも drain 経路で呼ぶ。未開始タスクには呼ばない）。
- 競合検出の**失敗は成功とみなさず非ゼロ終了**（CI が検出失敗を成功と誤認しない）。競合の**検出**（同一ファイル変更）自体は情報表示で、全タスク成功なら終了 0。
- `ChangedFiles` は `git status --porcelain -z -uall` と `git diff --name-only -z` の**NUL 区切り**で解析し、空白・特殊文字を含む名前や rename/delete/untracked を誤分割しない（rename は新旧両パスを採用）。

#### 追加テスト（第2ラウンド）
- `parallel`: 実 usage が予約を超えるケース／`ReserveTokens=0`＋`MaxConcurrency>1` のソフト超過が `limit + MaxConcurrency×1応答` 以内／共有プールで同時許可数が `ceil(limit/R)` に制限される／予算不足後に先行完了で後続が起動し過早 blocked しない／エラー時の予約リーク無し／0・未設定の無制限維持／キャンセル時に OnDone が開始タスクへ一度だけ。
- `worktree`: `.createcode` が実体外を指す場合に作成拒否（symlink 不可環境は junction で代替、不可なら SKIP）／`insideDir` 境界／`git status` 不明時に Remove が中止／`Exists`／空白入りパス／特殊名・rename・delete・untracked の検出。
- `cmd/createcode`: `worktreeNames` の衝突（`a/b`×`a-b`、`a b`×`a.b`、plan 非衝突、正常変換）。
- 実機: 共有予算で 3 タスク中 2 done / 1 blocked reason=budget・終了 1／名前衝突と既存 worktree を**作成前に拒否**（worktree 0件）／相対 `--cwd .` で全 done・終了 0。

### 追加修正（c706b0c の残存問題 A–C）

#### A 拒否より先に外部へ書き込まない
- `managedRoot` は `.createcode` → `worktrees` を**1要素ずつ検証**する。既存要素は `os.Lstat` で判定し、symlink は `EvalSymlinks` で repo 内かつディレクトリであることを確認、それ以外の非ディレクトリ（Windows junction は `os.Lstat` が「ディレクトリでも通常ファイルでもない」irregular として返す）は**拒否**する。検証済みの親の下でのみ `MkdirAll` するため、外部を指すリンク先に `worktrees` を作らない。リンク先が存在しない（dangling）場合も拒否する。
- `Assign` は最終パスを `os.Lstat` で確認し、既存（symlink/junction 含む）なら「already exists」で拒否（`git worktree add` がリンクを辿らない）。
- `Remove` は最終パスが**通常ディレクトリ**であることを要求（`!info.IsDir()` を拒否）。Windows junction は `EvalSymlinks` が解決しないことがあるため `IsDir` 判定で確実に拒否し、別 worktree へリダイレクトされたパスを削除しない。`force` は dirty 強制のみで境界・所有確認を迂回できない。
- 検証のために既存の `.createcode` / worktree を削除・移動しない。

#### B 一時的な予約不足で agent を失敗させない
- `parallel.Budget` に `ReserveWait(ctx)` を追加。**確定超過**（`used >= limit`）は `ErrBudgetExceeded`、**in-flight 予約で一時的に取れない**場合は状態変更チャネルを `select` で待機し、`ctx` の cancel/deadline で解除して再試行する。非ブロッキングの `Reserve()` はスケジューラの起動判定に残す。
- 会計は従来どおりリクエスト開始前 `ReserveWait`／応答後 `Settle`。リークなし: 確定超過で予約前に失敗した場合は枠を取らず、応答エラー/usage 不明/キャンセルでも `Settle`、未消費の起動予約は `Run` が解放する。
- `agent.TokenBudget` は `ReserveWait(ctx) error` / `Settle`。agent はエラーをそのまま伝播し（即時失敗しない）、`parallel.ErrBudgetExceeded` を `errors.Is` で判定して `Result.Status=failed` かつ `Result.BlockReason=budget` を付与（起動できず blocked の budget と一貫して機械判定可能）。
- `ReserveTokens=0`/未設定は無制限／ソフト（待機しない）、負は 0 クランプ、`CREATECODE_BUDGET` は parallel で**実行全体の共有予算**。並列 task ごとの独立 budget は与えない。

#### C コミット済み rename の旧パス
- `ChangedFiles` のコミット差分を `git diff --name-only -z --no-renames baseRef` に変更し、rename を delete(旧) + add(新) として**両パス**収集する。未コミット解析（`git status --porcelain -z -uall`）は維持。

#### 追加テスト（第3ラウンド）
- `worktree`: `.createcode` が外部 symlink/junction → 作成拒否かつ**外部に worktrees を作らない**／`.createcode` 実体で `worktrees` が外部リンク → 拒否・外部無変更／worktree パスを別 worktree への symlink/junction に置換 → `Remove(force)` 拒否・別 worktree 無傷／コミット済み rename が旧+新パスを返す／rename vs 編集が競合。
- `parallel`: `ReserveWait` が `Settle` まで待機／確定超過は `ErrBudgetExceeded`／cancel で解除／reserve=0 は待機しない／タスクが複数リクエストを共有予算で精算（リークなし）／確定超過タスクは failed+reason=budget。
- `agent`: 各リクエストで `ReserveWait`/`Settle`／共有予算エラーを伝播し Chat を呼ばない。
- 実機: `.createcode` を外部 junction にした build 実行 → **拒否・外部に worktrees 作らず**（worktrees=False, 子 0）／共有予算 1400/700 で 3 タスク全て done・終了 0（待機して成功）／700/700 で 2 done 1 blocked reason=budget・終了 1。

### 追加修正（c7fe97a の残存問題：キャンセル後の API 呼び出し・ツール実行の防止）

#### parallel
- `Budget.ReserveWait(ctx)` は**予約可否を調べる前に** `ctx.Err()` を確認し、キャンセル済みなら**予約を増やさず** `ctx.Err()` を返す（無制限 `limit<=0` および nil budget でも同様）。待機から復帰した後も context と budget の状態を再確認する。契約コメントを実装に合わせた。
- `handle.ReserveWait(ctx)` は保持済み枠を再利用する前にも `ctx.Err()` を確認し、キャンセル時に追加予約しない。未精算の枠は `Run` の完了処理（`held>0` なら `Settle`）で確実に解放する。
- `Run` は budget 未設定時に **nil の `BudgetHandle`** を runFn へ渡す（nil 具象値のラップを回避）。無制限/0/負の予算仕様は不変。

#### agent
- `Agent.Run` は開始時に `ctx.Err()` を確認し、キャンセル済みなら compaction・API・ツールを行わず終了する。
- `compact` は先頭で context を確認。予算不足は best-effort で skip するが、**キャンセルは `ctx.Err()` を返して `Run` に伝播**する（成功扱いで抑制しない）。`Run` は `compact` のエラーを無視せず伝播する。
- `Agent.loop` は**各反復の冒頭**・**API 応答を受け取った直後**・**各ツール開始の直前**に context を確認する。応答後のキャンセルでは fallback model へ移行せず、バッチ内の残りのツールも開始しない。
- 既存仕様維持: 開始済み処理は context を伝播して停止を試み、`parallel.Run` は全開始タスクの完了を待つ。成功した API の usage は計上し、未使用予約はリークさせない。

#### 追加テスト（第4ラウンド）
- `parallel`: キャンセル済み ctx では予約しない（予約可能・無制限・nil）／handle が保持枠ありでもキャンセルで成功扱いせず追加予約しない／待機中キャンセルで予約が漏れない／キャンセル実行はタスクを開始せず（runFn 不呼び出し）、同一プールで再実行が可能。
- `agent`: 事前キャンセルで `Chat` を呼ばない／API エラーとキャンセル同時で fallback を呼ばない（呼び出し回数 1）／応答後キャンセルでツールを実行しない／複数ツールの途中キャンセルで残りを実行しない（実行回数 1）／`compact` のキャンセルを伝播し `Chat` を呼ばない／`Run` で compact キャンセルが握りつぶされない。
- 実機: parallel plan 3 タスクの回帰スモークが全 done・終了 0（キャンセル自体の実機 SIGINT 検証は未実施）。

### 追加修正（dc164d8 の残存問題：キャンセル後のタスク起動と usage 計上）

#### A キャンセル後に runFn を開始しない
- `Run` のタスク起動ループで**各タスクの予約・起動前に** `ctx.Err()` を確認し、途中キャンセルで残りの起動を打ち切る。内側ループの後に context が済んでいれば外側ループへ戻し、未開始タスクを `blocked` ではなく `cancelled` にする。
- `launch` の goroutine は **`runFn` 呼び出し直前**にも context を確認し、キャンセル済みなら `runFn` を呼ばず `cancelled` を返し、未使用の事前予約を**トークン 0**で一度だけ解放する（通常の API usage を誤計上しない）。
- `OnStart` を呼んだタスクは `OnDone` を**ちょうど一度だけ**呼ぶ（未起動タスクには呼ばない）。無制限 budget でもキャンセル済み context ではタスクを起動しない。開始済みタスクの完了待ち・未開始の `cancelled` 化は維持。

#### B キャンセル後も実消費 usage を失わない
- 成功応答の実 usage を**キャンセル判定より前に**ローカル `usedIn/usedOut` へ記録し、共有 budget には成功時は実 usage、エラー・`resp==nil` 時は `Settle(0)` を渡す。これで共有 budget とローカル usage が一致する（二重計上なし）。
- `loop` は応答後に context を確認し、キャンセル済みなら fallback・ツール・通常処理へ進まず `ctx.Err()` を返す。`compact` は成功応答の usage を記録した後に context を確認し、キャンセル時は `ctx.Err()` を返して `a.history` を変更しない。`resp == nil` も nil dereference・誤計上なく扱う。

#### 追加テスト（第5ラウンド）
- `parallel`: `TestOnStartCancelDoesNotStartRunFn`（`OnStart` で即 `cancel()` → `runFn` 不呼び出し・追加タスクを起動しない・`OnDone` は開始した 1 タスクに一度だけ・事前予約が漏れず同一プールで再実行可能。`ReserveTokens` を上限同値にして漏れを検出）。
- `agent`: `TestRunCancelAfterSuccessRecordsUsage`（成功応答直後キャンセルで `Run` はキャンセルエラー・ツール不実行・usage が `parallel.Budget.Used()` と一致）／`TestCompactCancelAfterSuccessRecordsUsageKeepsHistory`（compaction 成功応答直後キャンセルで usage 記録・履歴不変・`Run` がキャンセルエラー）。
- 実機: parallel plan 3 タスクの回帰スモークが全 done・終了 0（SIGINT の実機検証は未実施）。

### 追加修正（b54a8c7 の残存問題：事前キャンセル時の per-run state）
- `Agent.Run` は **per-run state（`model`/`triedFallback`/`usedIn`/`usedOut`/`newMessages`）のリセットを先頭で**行い、**その後**に `ctx.Err()` を確認する。事前キャンセルでは API・compaction・ツールを一切行わず `ctx.Err()` を返すが、前回の usage / newMessages が新しい run の結果として残らない。`a.history` は会話履歴のため保持する。順序をコメントに反映。
- テスト `TestRunReuseResetsStateOnPreCancel`: 同一 Agent で 1 回目正常（usage 3/4, NewMessages 2）→ 2 回目をキャンセル済み ctx で実行 → `context.Canceled`・2 回目の `Chat` 不呼び出し・`Usage()=0/0`・`NewMessages()` 空・`History()` 不変。

### 最終監査（トレース表 vs 現行コード, 2026-10-11）
- 台帳 136 行の実測: **implemented 23 / partial 33 / blocked-by-ui-scope 18 / planned 62**（ID42 を planned へ訂正した後の値）。
- 直近対象の照合（コード＋テスト）:
  - ID23 サブエージェント生成 `internal/tool/task.go` + `task` コマンド: **implemented**（テストあり）。
  - ID25/26/27/28 並列調査/実装/親子/集約、ID30 衝突防止: `internal/parallel`（DAG・同時実行上限・共有 budget・結果集約・キャンセル）＋ worktree 競合検出: **partial**（自動マージ・PR なし。親↔子 run の永続状態機械統合は未実装）。
  - ID42 Git自動コミット: **コードに commit 実行なし**（worktree のブランチ分離＝ID43 はある）。よって CSV を **`partial` → `planned` に訂正**（機能欠如であり安全問題ではない）。
  - ID46 書き込み競合検出 `internal/tool/workspace.go` + `tool_test.go`: implemented（成功/失敗経路テストあり）。
  - ID78 検証ランナー `internal/tool/verify.go` + `verify` コマンド: implemented。
  - ID100 API利用料計測/ID101 予算上限: `usage` コマンド・`Agent.Usage()`・`SetBudget`・共有 budget: implemented。
  - ID106 プロバイダ接続・モデル診断: `models` コマンド + `model.FetchIDs`（`/models` 検出）/`doctor`: implemented。ただし **`verified-available` は `/models` での可用性のみ**を意味し、tool call 能力の検証ではない。
  - ID111 フォールバック `SetFallback` + テスト: implemented。
  - ID120 export/import/backup コマンド: implemented。
- モデルカタログ: 登録＝`internal/model/catalog.go`（静的カタログ）、検出＝`FetchIDs`（`/models`, `verified-available`/`configured-not-tested`/`unavailable`）、tool call 検証は**代表モデル（live テストで使用した 1 モデル）のみ**。未確認モデルを検証済み扱いしない（現状の表記は可用性のみで tool call 非保証）。
- UI 依存（18件 `blocked-by-ui-scope`）・環境依存で未実施のテスト（`-race` は gcc 不在、Windows symlink は junction 代替）・単純未実装（planned 62）を区別して扱う。
- 残存問題のうち、今回修正したのは ID42 の過大評価（planned へ訂正）。安全性・データ保全・正確性上の重大問題は他に検出せず。

### 現行仕様（集約, 2026-10-11 時点の実装に一致）
- **キャンセル**: `signal.NotifyContext(os.Interrupt)` で ctx を伝播。`parallel.Run` は未開始タスクを `cancelled`、開始済みは完了まで待つ。`launch` goroutine は `runFn` 直前に ctx を確認。`Agent.Run` は per-run state をリセットした後に ctx を確認し、事前キャンセルでは API/compaction/ツールを行わない。`loop` は各反復冒頭・API 応答後・各ツール開始直前に ctx を確認し、キャンセル時は fallback へ移行しない。
- **共有予算**: `internal/parallel` の `Budget`（`Reserve` / `ReserveWait(ctx)` / `Settle(tokens, known)` / `Unknown()` / `Used()`）。会計単位は 1 API リクエスト。`limit<=0` は無制限。予約は `used + inflight*reserve >= limit` で拒否。確定超過は `ErrBudgetExceeded`、予約で一時的に取れない場合は待機（ctx の cancel/deadline で解除）。応答まで実コストは不明なため**絶対上限は保証しない**（超過は in-flight 分、R>0 で `ceil(limit/R)` に有界、R=0 は同時実行数依存のソフト目標）。
- **不明 usage（フェイルクローズ）**: 応答から usage を得られない場合（API エラー・応答欠落）は `Settle(0, known=false)`。実測累計 `used` には加算せず `unknown` フラグを立てる。**有限予算**では以後の `Reserve`/`ReserveWait` を `ErrBudgetUnknown` で拒否（該当タスクは `failed`/`blocked` reason=`budget-unknown`）。**無制限**では拒否しない（`Unknown()`/`Agent.UsageUnknown()` で判別し、CLI が警告）。不明を 0 トークンの実測値として扱わない。
- **worktree**: `.createcode/worktrees` を実体パスへ解決し repo 外を拒否、最終パスが symlink/junction なら拒否、`Remove` は通常ディレクトリ＋git 登録＋status 確定を要求、`force` は dirty 強制のみ。競合検出は `ChangedFiles`（committed diff `--no-renames`＋`git status -z -uall`）で同一ファイルの複数タスク変更を検出、検出失敗は非ゼロ終了。
- **モデル状態**: 登録＝静的カタログ（`internal/model/catalog.go`）、`verified-available`＝`/models` 掲載（**可用性のみ**）、`configured-not-tested`＝未検出、`unavailable`＝掲載なし、`capability-limited`。tool call 検証は**代表モデルのみ**で、`verified-available` は tool call 保証を意味しない。

### 残存リスク解消（不明 usage・モデル表記・CI・SIGINT, 2026-10-11）
- **不明 usage のフェイルクローズ**: `Budget.Settle(tokens int, known bool)` に変更。`known=false`（APIエラー・応答欠落）は実測 `used` に加算せず `unknown` を立て、**有限予算では以後の `Reserve`/`ReserveWait` を `ErrBudgetUnknown` で拒否**（`parallel` は `BlockReason=budget-unknown`／終了非ゼロ・CLI警告）。**無制限**では拒否せず既存 fallback を維持（`Budget.Unknown()`・`Agent.UsageUnknown()` で判別し警告）。`Agent` は有限 `SetBudget` のとき不明 usage 後に fallback しない。実測累計に推測値を加算せず、不明を 0 トークンとして偽装しない。
- **モデル表記の明確化**: `verified-available` は `/models` 掲載＝**可用性のみ**と `catalog.go` コメント／`Entry.Note`／`models` 出力の basis・注記で明示。tool call 検証は代表モデルのみで、全モデル検証済みとは主張しない。
- **CI**: `.github/workflows/ci.yml`（ubuntu-latest, `go-version-file: go.mod`）で `gofmt -l .` 検査・`go build ./...`・`go vet ./...`・`go test -count=1 ./...`・`go test -race -count=1 ./...` を実行。対象ブランチ push・PR・手動で起動。
- **SIGINT 実機相当テスト**: `cmd/createcode/sigint_linux_test.go`（`//go:build linux`）。偽 OpenAI 互換サーバーと一時 repo で `parallel` を子プロセス起動し、リクエスト到達後に実 SIGINT を送り、プロセスが速やかに**非0終了**することを検証（実 API キー不要）。Windows ではビルド対象外（Linux CI で実測）。
- **子エージェント／worktree 安全境界（再確認・変更なし）**: `task` 子エージェントは `tool.ReadOnlyRegistry`、`parallel` の build は `--yes` 必須＋タスク毎 worktree（`internal/tool/task.go`, `cmd/createcode/main.go` の `subAgentRunner`/`parallelCmd`）。親子 run の永続状態機械統合は未実装のため `partial` を維持。

### 夜間ロードマップ進捗（ChatGPT 25ターン計画, 2026-10-11）
- **T1** 残存リスク（`72faf4a`）完了。**T2** エージェント実行管理（`31cdc7f`）。**T3** 実行制御: モード/目標/完了条件/自動継続（`44f8432`）— ID11 Ask/12 Plan/13 Act・Code/14 Architect/15 目標設定/16 自動継続/17 完了条件を **implemented**（テスト実測）。計画: `docs/archive/createcode-t3-modes-goal-plan-2026-10.md`。
- **T4** リトライと予算: ID19 自動リトライ/ID20 リトライ上限を **implemented**（`CREATECODE_RETRIES`, 既定0, `agent.SetRetries`）。ID21 推論・実行予算は**partial**（token overshootや親子集計が残る）。ID22タスクサイズ別実行は決定的分類を全prompt入口に適用済みだが、画面/実環境受け入れは**partial**。詳細: `docs/archive/createcode-t4-retry-budget-plan-2026-10.md` と `docs/archive/createcode-t45-tasksize-plan-2026-10.md`。
- **T3 独立レビュー**: 結論=可（P0/P1 なし、P2 のみ。詳細は T4 計画書 §6）。
- 次（T5以降）は `memory/overnight-createcode-2026-10-11.md` のロードマップ順。外部リソース必須は planned のまま飛ばす。
- **T5** 権限と承認: ツール単位の allow/deny を `.createcode/permissions`＋`CREATECODE_ALLOW`/`CREATECODE_DENY` で設定可能に（`internal/approval.Policy`、**deny は `--yes`/Auto より優先**）。ID94 操作権限設定・ID96 許可・拒否リストを **implemented**。ID95 コマンド承認/ID97 ワークスペース境界/ID98 秘密情報保護は **partial 維持**。計画: `docs/archive/createcode-t5-permissions-plan-2026-10.md`。
- **夜間レビュー結果**（`memory/review-notes-createcode.md`）: P0/P1 なし（可）。P2 のうち T4 非両立（有限 budget 併用時 retries 非発火）を T4 計画 §3 に明記、task 子エージェントへの retries 適用を T5 で解消。他 P2（serve resume mode、`--done` サンドボックス、turn 毎 budget、ledger turns 表示、agents add mode 検証、Inject 破棄、テスト強度）は既知として保留。
- **T5 独立レビュー**（d047240）: 結論=可（P0/P1 なし、P2 のみ）。P2 のうち「deny が `execTool` 先頭で `runTool` の台帳 `Intent`/`hooks.PreTool` より後」を **T6 で解消**（deny ツールは intent 行・hook を発生させない）。他 P2（permissions 読取エラー fail-open、PluginTool 名の大小、`Allowed` 未使用、`--done` への deny 非適用）は既知として保留。
- **T6** データ保全と監査: **ID99 操作ログ**を実装（`internal/run.ListIntents` ＋ `createcode audit [--limit N] [--session ID] [--json]`）。計画: `docs/archive/createcode-t6-audit-plan-2026-10.md`。
- **T6 後半**: **ID128 ファイル内検索・横断置換**を実装（`replace` ツール: literal/regex、glob 限定、workspace 限定、承認必須、外部変更は書込前に検出）。計画: `docs/archive/createcode-t6b-replace-plan-2026-10.md`。ID103/107/113/124/130 と ID98 は **partial 維持**。
- **T7** Git・プロジェクト管理: **ID118 セッション一覧の整理**を実装（`sessions.pinned` 列＋`SetPinned`＋`pin [--off]` CLI、`ListSessions` はピン優先 `ORDER BY pinned DESC, updated_at DESC`、`sessions` はピンを `*` 表示）。ID7/37/38/42/117 は **planned 維持**（Git自動コミット等は本ターン対象外）。計画: `docs/archive/createcode-t7-sessions-plan-2026-10.md`。
- **T7 後半**: **ID38 ファイル単位の承認**を実装（`approval.Policy` にパス glob の `deny_path` を追加、**tool deny → path deny → allow → base** の順で fail-safe。`.createcode/permissions` の `deny_path=` と env `CREATECODE_DENY_PATHS`。`path.Match`＋末尾 `/**`）。ID7/37/42/117 は **planned 維持**。計画: `docs/archive/createcode-t7b-deny-path-plan-2026-10.md`。
- **T6 残（削除・保持）**: **ID113 ローカルデータのエクスポート・削除・保持設定**を実装（`session.DeleteSession`/`PurgeSessionsBefore`、CLI `delete <sessionID>`・`purge --older-than DAYS --yes`）。ID103/107/124/130 は **partial 維持**。計画: `docs/archive/createcode-t6c-delete-retention-plan-2026-10.md`。
- **T7 残（複製）**: **ID7 エージェント複製**を実装（`agents dup <src> <dst>`）。ID37/42/117 は **planned 維持**。計画: `docs/archive/createcode-t7c-agent-dup-plan-2026-10.md`。
- **T8** ファイル操作: **ID33 ファイルツリー**を実装（read-only `tree` ツール: path/depth/max_entries、`.git` と deny glob を除外、workspace 境界）。`DefaultRegistry` と `ReadOnlyRegistry` の両方に登録。計画: `docs/archive/createcode-t8-tree-plan-2026-10.md`。
- **T7 追加修正**: `deny_path` を `DeniedCall` で全ツールに適用（review P1）、さらに **ワークスペース層**で path deny を強制し `replace` の書込バイパスを封じた（review P2、`approval.LoadDenyPaths`＋`Workspace.checkDenied`）。


### T2 エージェント実行管理（opencode 引き継ぎ, 2026-10-11）
- **引き継ぎ**: ChatGPT「仕様書整合性修正」の25ターン計画を opencode 側で継続。T1（残存リスク）完了（`72faf4a`）後、T2 を実装。計画書 `docs/archive/createcode-t2-agent-exec-plan-2026-10.md`。
- **実装**: `agents` テーブル＋CLI（一覧 / `add` / `rm`）＋ `run|chat --agent`、`Agent.Inject`/inbox による実行中追送（serve `POST /inject`）、`run.LiveRegistry` による runID/session 指定キャンセル（CLI `stop`、serve `POST /cancel`、`cancelled` を `interrupted_unknown` と区別）、serve の同時実行セマフォ（`--max` / config `serve.max_concurrency`、超過待ち上限で 503）、`job` テーブル＋ `queue` / `queue run`（起動時に queued 復元、running を interrupted で確定）、`status` / `GET /status`。
- **レビュー**: 独立レビューで P0 なし。P1（キャンセルした job が `failed` になり `cancelled` 未記録）を修正。併せて `/prompt` のエラー時ステータスコード後方互換、job の cwd 保持、起動時 running job の確定を修正。
- **Check**: `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全18パッケージ緑。`-race` は Windows gcc 不在で CI(Linux) 委譲。CLI 実機スモーク（`agents add/list/rm`、`status`、`queue`、`--agent` 未知名エラー、`stop` 挙動、`help` 反映）確認。
- **台帳更新**: implemented 23→28（ID1/2/3/5/9）。ID6/8 は planned→partial。ID10 は partial 維持。
- **既知の残（partial の根拠）**: CLI `stop` は同プロセス同期実行のため実質 serve `/cancel` 経由のみ有効。作業キューは job テーブル＋インライン実行で常駐ワーカーの独立キューは未実装。CLI `status` の live 表示は同プロセスのみ。実プロバイダ E2E（inject / cancel / queue 復元）は未実施。pause/resume は T22。

### T9 結果の集約（ID28, 2026-10-12）
- **実装**: `internal/parallel` に `Summary`（`total`/`counts`/`total_tokens`/`ids`）と `Aggregate(results)` を追加（`ids` は昇順で決定的）。`parallel` に `--json` を追加し、`buildParallelReport` が `tasks`（`id`/`status`/`block_reason`/`tokens`/`duration_ms`/`error`/`worktree`）＋`summary`＋`conflicts`＋`worktrees`＋`usage_incomplete` を集約して stdout に1回出力。非 JSON 時は従来出力を維持し、末尾に `summary: done=.. failed=.. blocked=.. cancelled=.. tokens=..` を追加。終了コード（非 done>0 / usage 不明で非ゼロ）は不変。計画書 `docs/archive/createcode-t9-aggregate-plan-2026-10.md`。
- **Check**: `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全18パッケージ緑。テスト: `parallel.TestAggregate`、`main.TestBuildParallelReport`。
- **台帳更新**: ID28 partial→implemented。ID25/26/27/30 は partial 維持。

### T11 プロジェクト別設定プロファイル（ID114, 2026-10-12）
- **実装**: `.createcode/config` に `profile = <name>`（既定プロファイル）と `profile.<name>.<key>`（`model`/`base_url`/`serve.max_concurrency`）を追加。解決順は 既定 < トップレベルキー < 選択中プロファイル < 環境変数。選択順は `--profile NAME` > `CREATECODE_PROFILE` > ファイル `profile` キー。`internal/config` に `Config.Profile` / `ResolveProfileFor` / `LoadProfileFor` を追加（`ResolveFor`/`LoadFor` は後方互換で不変）。`run`/`chat`/`config` に `--profile` を追加し、`config` は選択中プロファイルを表示（無しは `(default)`）。`init` テンプレートにプロファイル例を追記。先頭 UTF-8 BOM を許容するようパーサを堅牢化。計画書 `docs/archive/createcode-t11-profiles-plan-2026-10.md`。
- **レビュー**: 独立レビューで P0/P1 なし。P2（help テキスト未更新、`config --profile` の値欠落時に無言、base_url/同時実行数のテスト欠如）をすべて修正。
- **Check**: `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全18パッケージ緑。テスト: プロファイル上書き・優先順位（model/base_url/concurrency）・BOM 耐性。CLI スモーク（一時 dir）: 既定 / `--profile work` / `CREATECODE_PROFILE=personal` / env model 上書き / `config --profile` 値欠落エラーの5ケースを実機確認。
- **台帳更新**: ID114 planned→implemented。ID50/51/53/133 は planned 維持。

### T11 開発サーバー検出（ID53, 2026-10-12）
- **実装**: `internal/devserver` を新設。`Detect(dir) (Server, bool)` がローカルファイルのみから起動方法を推定（ネットワーク・プロセス起動なし）。Node は `package.json` の `dev`→`start`→`serve`→`develop` を優先し、ロックファイル（`pnpm-lock.yaml`/`yarn.lock`/`bun.lockb`/`bun.lock`）から manager を判定して `<manager> run <script>` を返す。Django は `manage.py` から `python manage.py runserver`（8000）。ポートは script 内の `--port N`/`--port=N`/`-p N`/`PORT=N` を優先し、無ければ `.env`/`env` の `PORT=`。範囲外・不明は 0（不明）。CLI `devserver [--cwd DIR] [--json]` を追加（人間向け／JSON、未検出 `{"detected":false}`、未検出でも exit 0）。package.json の先頭 UTF-8 BOM を許容。計画書 `docs/archive/createcode-t11-devserver-plan-2026-10.md`。
- **レビュー**: 独立レビューで P0/P1 なし。P2（`--cwd` 値欠落の黙殺、ポート範囲未検証、テスト被覆の穴）を修正。
- **Check**: `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全19パッケージ緑。テスト: script 優先順・manager 判定・ポート各形式（`--port N`/`--port=N`/`-p N`/`PORT=`/`.env`/`env`）・script ポート優先・Django・未検出・BOM・範囲外拒否。CLI スモーク（一時 dir）: pnpm+port 検出、`--json`、Django、未検出、`--cwd` 欠落エラー、範囲外ポートを実機確認。
- **台帳更新**: ID53 planned→implemented。ID50/51/133 は planned 維持。

### T12 セッションアーカイブ（ID115, 2026-10-12）
- **実装**: `sessions` テーブルに `archived INTEGER NOT NULL DEFAULT 0` を追加（追加型マイグレーション、`pinned` と同じ）。`session.Session.Archived`、`SetArchived`、`ListArchivedSessions` を追加し、`ListSessions` は `WHERE archived=0` で退避済みを除外（既存データは archived=0 のため挙動不変）。CLI `archive [--off] <sessionID>`・`unarchive <sessionID>`・`archived` を追加（`pin` と同じ流儀、対象無しは `no such session` でエラー）。`delete`（不可逆）・`purge` は不変（ID116 ごみ箱は別項目として温存）。計画書 `docs/archive/createcode-t12-archive-plan-2026-10.md`。
- **Check**: `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全19パッケージ緑。テスト: `internal/session` の `TestArchiveHidesAndRestores`・`TestArchiveMigrationOnLegacyDB`（archived 列の無い旧 DB を migrate して一覧・アーカイブが動くこと）。CLI スモーク（一時 dir、`import` で作成）: sessions に出る→archive→sessions から消える→archived に出る→unarchive→sessions に戻る、引数欠落はエラーを実機確認。
- **台帳更新**: ID115 planned→implemented。ID116（ごみ箱・取り消し）は planned 維持。

### T7d プロジェクト管理（ID117, 2026-10-12）
- **実装**: `projects` テーブル（`path` 主キー・`name`・`favorite`・`created_at`・`last_used`）を schema に追加（`CREATE TABLE IF NOT EXISTS` を毎 `Open` で実行するため既存 DB にも追加、非破壊）。`session.Project` と `UpsertProject`/`ListProjects`/`GetProject`/`SetProjectFavorite`/`DeleteProject` を追加。`CreateSession`/`InsertSession`（import）で `cwd` 非空なら `UpsertProject(cwd,"")` を呼び、`run`/`chat`/`import` したワークスペースを自動で履歴化。`ListProjects` はお気に入り優先→`last_used` 降順、`sessions.cwd=path` の件数を併記。CLI `projects`（一覧、`*` お気に入り）・`projects add <path> [--name N]`・`projects rm <path>`・`projects fav [--off] <path>` を追加。`DeleteProject` はセッションを消さない。計画書 `docs/archive/createcode-t7d-projects-plan-2026-10.md`。
- **Check**: `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...` 全19パッケージ緑。テスト: 自動蓄積（`cwd==""` は非登録・件数集計）・お気に入り並び・upsert の name 保持と favorite 保持・存在しない project の fav/rm エラー・削除後もセッションが残ること・旧 DB で `projects` が自動作成されること。CLI スモーク（一時 DB, `import` で `cwd` 付きセッション作成）: 一覧→ fav→先頭→ add→ rm→消える、引数欠落・未知 project はエラーを実機確認。
- **台帳更新**: ID117 planned→implemented。

### T20 アプリ設定・ユーザー設定管理（ID121, 2026-10-12）
- **実装**: ユーザー設定ファイル `~/.createcode/config`（`CREATECODE_USER_CONFIG` で上書き可）を新設し、`<dir>/.createcode/config`（プロジェクト設定）とマージして解決。優先順位（後勝ち）: 既定 < ユーザー設定 < プロジェクト設定 < `profile.<name>.<key>` < 環境変数。`config` API に `UserConfigPath`/`ProjectConfigPath`/`SetUserConfig`/`UnsetUserConfig`（キー文字種検証・改行拒否・コメント/他キー保持・重複行潰し・削除対象なし時は無書き込み）を追加。CLI: `config path`（user/project パス表示）、`config set KEY VALUE`（ユーザー設定へ書込）、`config unset KEY`、`config` は `user config:`/`project config:`（存在有無）を表示、未知サブコマンド・未知フラグは usage エラー。help に `CREATECODE_USER_CONFIG` と profile 説明を追記。計画書 `docs/archive/createcode-t20-settings-plan-2026-10.md`。
- **Check**: `gofmt -l .`（空）/ `go build ./...`(0) / `go vet ./...`(0) / `go test -count=1 ./...` 全19パッケージ緑。テスト: ユーザー設定が既定を置換・プロジェクト top-level がユーザー top-level を上書き・`profile.<name>.<key>` がプロジェクト top-level に優先・env 最優先・set の in-place 更新と他キー/コメント保持・unset の除去・不存在キー unset が無書き込み・キー文字種/改行バリデーション・BOM/CRLF 読込。既存 config テストを `CREATECODE_USER_CONFIG` でハーメティック化。CLI スモーク: set→反映・project 上書き・unset→既定へ戻る・path・重複キー潰し・バッドキー usage エラーを実機確認。
- **独立レビュー**: 可（P0/P1 なし）。P2 を修正: unset の無書き込み化 / 重複キー潰し / `config path extra` の厳格化 / help の profile 説明鮮度。
- **台帳更新**: ID121 planned→implemented。

### T21 プロジェクトごとの実行環境変数管理（ID133, 2026-10-12）
- **実装**: 設定キー `env.<NAME> = <value>`（ユーザー/プロジェクト設定・マージは既存 T20 を再利用、プロジェクト優先、`profile.<name>.env.<NAME>` で上書き可）。`config.ResolveEnvFor(dir,profile)`/`ResolveEnv(dir)` を追加し、`env.` 前置きを剥がして返す（空名・`=`/空白を含む不正名は除外）。`internal/tool` に `ProjectEnv(dir)` と `RunShellEnv(ctx,dir,command,extra)` を追加し、**プロセス環境が優先**（既存キーは上書きしない。Windows はキー大小を区別せず PATH ハイジャックを防止）。`BashTool.Run`/`VerifyTool.Run` が `ProjectEnv(t.WS.Root)` を注入、`RunShell` は互換のまま委譲。CLI `env [--cwd DIR] [--profile NAME] [--show-secrets]`（キーソート、secret 系キーは既定 `(set)` マスク）。T20 レビュー P2 併修: ユーザー設定書出 0600、`config set` 確認出力で secret キーを mask。
- **Check**: `gofmt -l .`（空）/ build 0 / vet 0 / `go test -count=1 ./...` 全19パッケージ緑。テスト: env 解決（user→project、project 優先、profile 上書き、**profile 専用キーも有効**、空名除外）、bash ツール注入（設定値注入・プロセス優先）、Windows 大小無視、`config set env.X` 経由の往復。CLI スモーク: `env` 表示・`--profile` 上書き・secret マスク・`--show-secrets`・空名除外・不正フラグ exit1。
- **独立レビュー**: 条件付き可（P0/P1 なし）。P2 を全修正: 空名 `env.` が Windows で全 bash/verify を起動不能にする問題 / Windows 大小無視での PATH 上書き / profile 専用 env の欠落。注入スコープ（bash/verify 限定、hooks/plugin 非対象）を Non-goals に明記。
- **レビュー P1 修正**: 09:18 レビューで「profile 別 env がエージェントのシェルに反映されない」P1 を指摘 → `Workspace.Profile` を追加し `ProjectEnv(ws)` が `ResolveEnvFor(ws.Root, ws.Profile)` を使うよう修正。run/chat/run-due/serve/並列サブエージェントで `ws.Profile = cfg.Profile`、CLI `verify` は既定プロファイルを解決して注入。`TestBashToolInjectsProfileEnv` + CLI スモーク（verify: 既定 base / CREATECODE_PROFILE=work→work）で検証。コミット `fix: T21 profile env wiring (ID133)`。
- **台帳更新**: ID133 planned→implemented。

### T22 推論・実行予算（ID21, 2026-10-12）
- **実装**: 既存のトークン予算（`CREATECODE_BUDGET` env + `Agent.SetBudget`、共有 TokenBudget）に加え、実行予算（tool step 上限）を設定可能化。`config.Config` に `BudgetTokens`/`BudgetSteps` を追加し、`ResolveProfileFor` が env(`CREATECODE_BUDGET`/`CREATECODE_STEPS`) → `profile.<name>.budget.tokens|steps` → top-level `budget.tokens|steps` の優先順で解決（0=既定）。`Agent.SetMaxSteps(n)`（n>0 のみ上書き）。適用箇所: run / chat / run-due / serve / 並列サブエージェント（steps のみ、トークンは共有プール維持）/ TaskTool 委譲サブエージェント。`parallelCmd` の共有プールは env のみ（設計どおり）。help に `budget.tokens`/`budget.steps`/`CREATECODE_STEPS` を追記。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全19パッケージ緑。`TestResolveBudget`（project/profile/env 優先・0/負値→既定）、`TestSetMaxStepsLimitsToolLoop`（2 step でエラー・calls=2・SetMaxSteps(0) は既定維持）。CLI スモーク: `config set budget.steps 5` 書込、help に新キー表示。
- **独立レビュー**: 条件付き可（P0 なし）。P1「TaskTool 委譲サブエージェントに SetMaxSteps 未適用」を `subAgentRunner` で修正。P2「env 値の untrim」を TrimSpace で解消（残 P2: parallel の共有トークン予算は env のみ＝設計どおり）。
- **台帳更新**: ID21 planned→implemented。

### T23 CI結果取得（ID79, 2026-10-12）
- **実装**: 新規 `internal/github`（Runner seam / Exec / Run 構造体 / `Runs` / `CurrentBranch`）を追加し、`createcode ci [--branch B] [--repo O/R] [--limit N] [--json] [--watch]` を実装。`gh run list --json` をラップし、既定ブランチ=現在の git ブランチ（検出失敗時は全ブランチ）、既定出力 `[conclusion|status] workflow title short-sha url`、`--json` は整形 JSON、`--watch` は最新 run が completed になるまで 15 秒間隔・最大 15 分ポーリング。gh 失敗/未知フラグ/不正 limit は exit 1。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全19パッケージ緑。`internal/github` テスト（引数組み立て・全 json フィールド要求・エラー伝播・不正 JSON・detached HEAD）。CLI スモーク（実リポジトリ）: `ci --limit 2` / `--json` / 不正フラグ exit1 / 存在しない repo で 404 エラー。
- **独立レビュー**: 条件付き可（P0 なし）。P1「`--watch` が既定ブランチ検出を無効化」→ `&& !watch` を外して常に検出、を修正。P2 も修正（初回取得に 60s タイムアウト、watchLatest に Runner を注入、help に `--repo` 追記、CurrentBranch の doc 整合、runFields 全フィールド要求テスト、plan doc 出力記述の整合）。
- **台帳更新**: ID79 planned→implemented。

### T24 Issueからタスク作成（ID74, 2026-10-12）
- **実装**: `internal/github` に `Issue`/`IssueAuthor`/`IssueLabel` 型、`IssueView`、`Issues`、`Issue.Prompt()`（エージェント向けタスク文へ整形）を追加。CLI `createcode issue list|view <n> [--repo O/R] [--state S] [--limit N] [--json] [--prompt]` を新設（`issue <n>` は view の短縮）。既定出力は list=1行1件、view=title/labels/url/本文、`--json` は整形 JSON、`--prompt` は view 専用。読み取り専用（GitHub への書き込みなし）。gh 失敗/未知サブコマンド/不正番号/不正 limit/`list --prompt` は exit 1。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全緑。`internal/github` テスト（view/list 引数組み立て・全 json フィールド要求・エラー伝播・Prompt 整形）。CLI スモーク（実 gh・公開 repo, read-only）: `issue list` / `view <n> --prompt` / 未知サブコマンド exit1 / 存在しない番号で gh エラー。
- **独立レビュー**: 可（P0/P1 なし、P2 のみ）。P2 の一部を修正（`IssueLabel`/`IssueAuthor` の名前付き型化でテストの脆さ解消、view の url/state/body と list の `--repo` 省略を負アサートで強化、`issueFields` 自己参照テストをリテラル期待値化、`list --prompt` を拒否）。
- **台帳更新**: ID74 planned→implemented。

### T25 Pull Request作成（ID75, 2026-10-12）
- **実装**: `internal/github` に `PR`/`PRDetail`（PR 埋め込み）/`CreatePROptions`、`PRList`、`PRView`、`CreatePR`、`extractURL` を追加。CLI `createcode pr list|view <n>|create [flags]` を新設。list は `--repo/--state/--limit/--json`、view は `--repo/--json`、create は `--title/--body/--base/--head/--repo/--draft/--fill`。list/view は読み取り専用、create は明示時のみ実行（URL を出力）。gh 失敗/未知サブコマンド/不正番号/不正 limit/create で title 欠落（--fill 無し）/create 専用フラグの list・view への誤用/`--state` の view への誤用は exit 1。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全緑。`internal/github` テスト（list/view 引数組み立て・json フィールド・埋め込み unmarshal・create の引数/URL 抽出/fill と明示 title の併用/エラー伝播）。CLI スモーク（実 gh, read-only）: `pr list`、`pr create` title 欠落 exit1、`pr list --fill` exit1、`pr view --state` exit1。
- **独立レビュー**: 条件付き可。P1「`--fill` 時に明示 `--title`/`--body` を握り潰す（gh は明示を優先）」→ fill 併用時も明示 title/body を渡すよう修正。P2（create 専用フラグの list/view での無言受理、`--state` の view 受理、json フィールドテストの `--state` によるマスク）→ 専用フラグを誤用時 exit 1、`--json` 値を直接検査するようテスト修正。extractURL は `/pull/` 行を優先。
- **台帳更新**: ID75 planned→implemented。

### T26 Pull Requestレビュー（ID76, 2026-10-12）
- **実装**: `internal/github` に `PRDiff`（`gh pr diff <n>`）、`ReviewPrompt`（PR 詳細＋diff からレビュータスク文を生成）を追加。CLI `createcode pr review <n> [--repo O/R] [--json] [--prompt]` を追加（既定=詳細＋diff、`--json`=`{pr,diff}`、`--prompt`=タスク文）。読み取り専用（レビュー投稿はしない）。`--state` を list 以外で拒否、`--prompt` を review 以外で拒否。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全緑。テスト（PRDiff 引数/エラー/`--repo` 省略、ReviewPrompt 整形/trim/空 diff、prCmd 検証経路）。CLI スモーク（実 gh, read-only）: `pr review <n>` / `--prompt` / `--json`。
- **独立レビュー**: 条件付き可（P0/P1 なし）。P2 を修正（`--state` を list 以外で拒否＝create/review も、no-args/review の usage 文言に review・`--prompt` を追記、空 diff 時の ReviewPrompt 文言を「described above」に、PRDiff の空 repo で `--repo` 省略をテスト追加）。
- **台帳更新**: ID76 planned→implemented。

### T27 レビュー指摘の自動修正（ID77, 2026-10-12）
- **実装**: `internal/github` に `ReviewComment` 型、`ReviewComments`（`gh api --paginate --slurp repos/<owner>/<name>/pulls/<n>/comments`、`--repo` 未指定時は `gh repo view --json nameWithOwner` で解決、`ownerRepo` で検証、slurp のページ配列を平坦化）、`FixPrompt`（PR 詳細＋各指摘 path:line・本文から修正タスク文を生成）を追加。CLI `createcode pr fix <n> [--repo O/R] [--json] [--prompt]` を追加（既定=詳細＋コメント一覧、`--json`=`{pr,comments}`、`--prompt`=修正タスク文）。読み取り専用。`--prompt` は review/fix のみ許可。GitHub 系 73–77 の最終項目。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全緑。テスト（repo 解決順・API パス・ページング平坦化・ownerRepo 拒否・nameWithOwner 空・エラー伝播、FixPrompt 整形/trim/0 件）。CLI スモーク（実 gh, read-only）: `pr fix <n>` / `--prompt` / `--json`（`--paginate --slurp` 経路）。
- **独立レビュー**: 条件付き可。P1「`gh api` が未ページングで 30 件超の指摘を取りこぼす」→ `--paginate --slurp`＋平坦化で修正。P2（`ownerRepo` の `..`/`.` 未拒否、テスト穴）→ 検証強化・テスト追加。
- **台帳更新**: ID77 planned→implemented。

### T28 ライブプレビュー（ID54, 2026-10-12）
- **実装**: `internal/devserver` に `Server.PreviewURL()`、`ShellCommand()`（Windows は `cmd /c`、POSIX は `sh -c`）、`WaitPort(port, timeout)`（127.0.0.1 への TCP 疎通待ち）、`Start(s, dir, logPath)`（バックグラウンド起動、出力をログファイルへ、デタッチ）を追加。CLI `createcode devserver` に `--serve`（検出した dev サーバー起動＋PID/ログ表示）、`--preview`（`http://localhost:<port>` を表示し疎通を待つ）、`--port N`、`--timeout SEC`（1〜3600）を追加。既存の検出表示（text/`--json`）は維持。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全緑。テスト（PreviewURL、ShellCommand の OS 分岐、WaitPort の疎通/タイムアウト、devserverCmd の検証経路）。実 E2E: 一時プロジェクトで `--serve --preview --port <N>` が node サーバを起動し 1.5 秒遅延バインドを待って URL を出力（HTTP 応答確認）。`--preview --port 8788`（oc-remote 待受）で疎通成功。
- **独立レビュー**: 条件付き可（P0/P1 なし、E2E 成功）。P2 を修正（`--port` で `detected` を偽装しない、`--serve` 単独は待機しない＝plan 整合、`--json` と `--serve/--preview` 併用はエラー、`--timeout` 上限制限、help に `--timeout` 追記、cmd 検証テスト追加）。
- **台帳更新**: ID54 planned→implemented。

### T29 実行環境セットアップ（ID50, 2026-10-12）
- **実装**: 新規 `internal/setup`（`Step{Name,Command}`、`Detect(dir)`＝package.json→`<manager> install`（lockfile 判定、`devserver.Manager` を公開して再利用）/go.mod→`go mod download`/requirements.txt→`pip install -r requirements.txt`/Cargo.toml→`cargo fetch`）。CLI `createcode setup [--cwd DIR] [--json] [--run] [--yes]` を追加（既定=ドライラン表示、`--json`=手順配列、`--run --yes`=`internal/tool.RunShellEnv`（プロジェクト env 注入）で実行）。`--run` は `--yes` 必須。未知フラグ/値欠落/空 `--cwd=`/`--json`×`--run` は exit 1。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全緑。テスト（manager 判定・複数/順序・未検出、setupCmd 検証経路、`--run` の `--yes` ゲート）。CLI スモーク: ドライラン/`--json`（`[]`）/`--run` 単独 exit1。
- **独立レビュー**: 条件付き可（P0/P1 なし）。P2 を修正（プロジェクト env 未注入→`config.ResolveEnvFor` 注入、`--json`×`--run` を排他エラー化、空検出時 `--json` を `null`→`[]`、空 `--cwd=` を拒否、無意味テスト削除＋cmd 検証テスト追加）。
- **台帳更新**: ID50 planned→implemented。

### T30 隔離実行環境（ID52, 2026-10-12）
- **実装**: `internal/tool` に `RunShellWithEnv`（明示 env で実行）＋ `isSecretKey`/`SanitizeEnv`/`SanitizedEnv` を追加（`RunShellEnv` は共有 `runShell` に整理、挙動不変）。`internal/worktree` に `AssignDetached`（分岐を作らないデタッチ worktree）を追加。CLI `createcode isolate [--cwd DIR] [--name NAME] [--keep] -- <command>` を追加＝管理下のデタッチ worktree で、機密名の環境変数を除いた環境でコマンドを実行（既定 name `isolate`、`--keep` 以外は実行後に削除）。docker 未導入のための簡易隔離（worktree＋env サニタイズ）。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全緑。テスト（isSecretKey の過剰除去防止・SanitizeEnv・RunShellWithEnv、isolateCmd 検証経路）。実 E2E: 一時 git リポジトリで既定 name を連続 2 回実行し両方成功、`git branch`/`worktree list` に残骸なし、子で `MY_SECRET` が未設定（`%MY_SECRET%` がリテラル表示）。
- **独立レビュー**: 不可（P0）。P0「既定名の 2 回目が必ず失敗（`Remove` がブランチ `cc/<name>` を残し `Assign` が再作成）」→ `AssignDetached` でデタッチ worktree 化し解消。P1「`AUTH` トークンが `SSH_AUTH_SOCK`/`GIT_AUTHOR_*` を誤除去」→ `AUTH` を除外し `TOKEN` をセグメント一致に。P2（`Path` の doc 取り違え、空 `--cwd=`/`--name=` 未検証）も修正。
- **台帳更新**: ID52 planned→implemented。

### T31 カスタム実行環境（ID51, 2026-10-12）
- **実装**: `internal/config` に `Config.DevCommand` / `Config.DevPort` を追加し、`ResolveProfileFor` で解決（`CREATECODE_DEV_COMMAND` / `CREATECODE_DEV_PORT` > `profile.<name>.dev.command|port` > `dev.command|port`、port は 1..65535 以外を 0 に）。`portInt` を追加。`createcode devserver` が検出結果に設定値を適用（`dev.command` で `Command` 上書き＋`Source="config:dev.command"`＋`ok=true`、`dev.port` は検出ポートを上書き）。`--port`（CLI）は従来どおり最優先。`init` テンプレ・help に `dev.*` を追記。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 21 パッケージ緑。テスト（`config.TestResolveDevEnvironment`/`TestResolveDevPortWhitespaceEnv`、`cmd.TestDevserverCmdUsesConfigOverride`/`TestDevserverCmdConfigPortOverridesDetected`、検証経路の user config 隔離）。CLI スモーク: 一時プロジェクトの `.createcode/config`（`dev.command`/`dev.port`）で `devserver --cwd <dir>` が `command: pnpm dev --host` / `port: 4321` / `source: config:dev.command` を表示。
- **独立レビュー**: 条件付き可（P1 1 件）。P1「`dev.port` が検出ポートを上書きできない（`srv.Port==0` 条件のため Django 既定 8000 等で無効）」→ `dev.port` 無条件適用＋CLI `--port` を最後に適用して解消。P2「`dev.command` 上書き時に検出由来の `Manager`/`Script` が残る」→ クリア。P2「config テストの env 隔離不足」→ `CREATECODE_PROFILE`/`DEV_*` をクリア。P2「`captureStdout` が `t.Fatalf` で stdout 未復元」→ defer で復元。
- **台帳更新**: ID51 planned→implemented。

### T32 全セッション横断検索のフィルタ（ID119, 2026-10-12）
- **実装**: `internal/session` に `SearchOptions{SessionID,Role,Since,Limit}` と `SearchFiltered(ctx,query,opts)` を追加（動的 WHERE をプレースホルダで構築）。既存 `Search` は後方互換ラッパ。`createcode search` に `--session ID` / `--role ROLE` / `--since DUR|DATE`（`7d`/`24h`/`90m`/`30s` または `YYYY-MM-DD`/RFC3339）/ `--limit N`（>=1） / `--json` を追加。引数解析を純関数 `parseSearchArgs(args, now)`＋`parseSince` に切り出し。help/usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 20 パッケージ緑。テスト（`session.TestSearchFiltered`（session/role/limit/since）、`cmd.TestParseSearchArgs`（flag 解析・境界・空値エラー）、`cmd.TestSearchCmdFiltered`（一時 DB での end-to-end: session/role/limit/json/since））。
- **独立レビュー**: 可（P0/P1 なし）。P2「`--session=`/`--role=` の空値が無言で無効化」→ 空値をエラー化（`--since=`/`--limit=` と整合）。P2「`--since` の e2e と境界テスト欠如」→ `--since=`/`90m`/`d`/`-1d` と e2e（過去→3件・未来→0件）を追加。P2「`--since 0d` は now」は許容（記録のみ）。
- **台帳更新**: ID119 partial→implemented。

### T33 再利用タスクテンプレート（ID93, 2026-10-12）
- **実装**: 新規 `internal/tasktpl`（`UserDir`＝`CREATECODE_TEMPLATES` または `~/.createcode/templates`、`ProjectDir`＝`<root>/.createcode/templates`、`List`/`Load`＝project 優先・欠落 dir は無視、`Render`＝`{{k}}` 単純置換・未知はそのまま、名前検証 `^[A-Za-z0-9][A-Za-z0-9._-]*$`）。`createcode template list|show <name>|path [--cwd DIR]` と `createcode run --template NAME [--var k=v]...`（本文を展開し位置引数プロンプトへ空行連結、`--var` 単独は usage エラー）を追加。dispatch・usage/run flags 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 22 パッケージ緑。テスト（`tasktpl.TestList/Load/Render`（優先順・不正名・境界）、`cmd.TestTemplateCmd`/`TestTemplateCmdListEmpty`/`TestParseVars`/`TestTemplatePrompt`/`TestRunCmdTemplateErrors`）。CLI スモーク: 一時プロジェクトのテンプレートで `list`（`greet`）/`show`/`path`、`run --var a=1` が `--var requires --template` で exit 1。
- **独立レビュー**: 可（P0/P1 なし）。P2「`nameRe` が計画の `[A-Za-z0-9._-]+` より厳しい」→ 計画書を実装（先頭英数字）に合わせて更新。P2「`{{}}`/`{{ }}`/値に波括弧/`{{{x}}}` の境界テスト欠如」→ テスト追加。P2「`no templates`（空一覧）経路が未テスト」→ `TestTemplateCmdListEmpty` 追加。
- **台帳更新**: ID93 planned→implemented。

### T34 Git自動コミット（ID42, 2026-10-12）
- **実装**: 新規 `internal/gitops`（`IsRepo`、`Commit(ctx,dir,msg)`＝`git add -A .`→`git commit -m`、変更なしは `Committed=false`、`rev-parse --short HEAD`）。`createcode commit -m MESSAGE [--cwd DIR] [--json]` と決定的メッセージ生成 `commitMessage(goal,prompt)`（先頭行・本文 72 rune 上限）。`run --auto-commit` を追加＝run **成功後**にのみ `gitops.Commit`（失敗は stderr 警告のみで終了コード不変）。dispatch・usage/help 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 23 パッケージ緑。テスト（`gitops.TestIsRepo/Commit/NothingToCommit/EmptyMessage/NotARepo/ConfinesToDir`、`cmd.TestCommitMessage/CommitCmd/CommitCmdEqualsForms/CommitCmdErrors/RunAutoCommitFlagRecognized`）。CLI スモーク: 一時リポジトリで `commit -m "smoke: add a"` → `committed <hash>: smoke: add a`、再実行で `nothing to commit`、`git log` に反映。
- **独立レビュー**: 条件付き可（P1 1 件）。P1「`git add -A` が `--cwd` 外（リポジトリ全体）を巻き込む」→ `git add -A .` に変更（`--cwd` 配下に限定）＋ `TestCommitConfinesToDir` 追加。P2「`-m "   "`・`--message=`/`--cwd=` 形式のテスト欠如」→ 追加。P2「72 rune 上限が接頭辞込みか曖昧」→ plan 明記（本文上限）。P2（`worktree` の git ランナー重複）は据え置き。
- **台帳更新**: ID42 planned→implemented。

### T35 ワークフロー保存（ID86, 2026-10-12）
- **実装**: 新規 `internal/workflow`（`Workflow{Name,Steps}`、`Dir`/`Save`/`Load`/`List`/`Remove`、名前検証 `^[A-Za-z0-9][A-Za-z0-9._-]*$`、`.createcode/workflows/<name>.json`）。`createcode workflow list|show <name>|save <name> <step>...|rm <name>|run <name> [--cwd DIR] [--dry-run] [--yes]` を追加。`run` は `tool.RunShellEnv` で逐次実行し最初の失敗で停止、`--dry-run` 以外は `--yes` 必須。`--` 以降は step として扱う。dispatch・usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 24 パッケージ緑。テスト（`workflow.TestSaveLoadList/SaveValidation/LoadMissing/Remove/ListSorted/SaveOverwrites/LoadCorrupt`、`cmd.TestWorkflowCmdSaveListShowRm/RunDryRun/RunRequiresYes/RunExecutes/RunStopsOnFailure/SaveDashSeparator/RunEmptySteps/Errors`）。CLI スモーク: 一時プロジェクトで save→list→show→`run --dry-run`→`run`（--yes 無し→exit1）→`run --yes`（実実行で `a`/`b` 出力）。
- **独立レビュー**: 条件付き可（P0/P1 なし）。P2「`--` セパレータ未対応で step が `-` 始まりだと脱落」→ `--` 対応＋`TestWorkflowCmdSaveDashSeparator`。P2「手編集の空 steps が `run --yes` で無言成功」→ `run` に空 step ガード＋`TestWorkflowCmdRunEmptySteps`。P2「破損 JSON・上書きのテスト欠如」→ `TestLoadCorrupt`/`TestSaveOverwrites`、失敗時に step2 未実行の検証を追加。P2（env 規約の 3 系統化・予約デバイス名）は記録のみ。
- **台帳更新**: ID86 planned→implemented。

### T36 診断・サポートバンドル出力（ID109, 2026-10-12）
- **実装**: 新規 `cmd/createcode/support.go`。`createcode support-bundle [--cwd DIR] [--out DIR] [--json]` が `<out>/createcode-support-<ts>/` に `README/version/config/database/environment.txt` を出力（同一秒衝突時は連番付与）。config は base_url（資格情報/クエリを redact）・model・profile・budget・dev.command（set/none のみ）・api_key（set/not set）・config パス・env キー名（値は出さない）。database は DB パス・sessions/messages/runs。environment は cwd/OS/go/ブランチ。dispatch・usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 24 パッケージ緑。テスト（`cmd.TestCollectSupport`＝api キー/env 値/base_url 認証情報/dev.command の非混入＋キー名出力、`TestSupportBundleCmd`＝生成物と `--json`、`TestSupportBundleCmdErrors`）。CLI スモーク: `CREATECODE_BASE_URL=https://user:pass123@gateway.local/v1?token=query456` で `base_url: https://redacted@gateway.local/v1?redacted`、`pass123/query456/supersecret123` は非混入。
- **独立レビュー**: 条件付き可（P1 1 件）。P1「`base_url` を生出力＝URL 埋め込み資格情報が漏れうる」→ `sanitizeURL`（userinfo/query を redact）＋ `dev.command` も set/none 化。P2「同一秒で出力 dir 衝突」→ 連番付与。P2「env 値省略のテストが実データでない」→ `.createcode/config` に `env.MY_TOKEN`・`dev.command` を入れ非混入を検証。P2（既存 DB への migrate 副作用・detached HEAD 表示・`collectSupport` の error 戻りが常に nil）は記録（軽微）。
- **台帳更新**: ID109 planned→implemented。

### T37 実行・タスク・ログの横断表示（ID108, 2026-10-12）
- **実装**: 新規 `cmd/createcode/logs.go`。`createcode logs [--limit N] [--session ID] [--json]` が run（`run.ListRunsBySession`）・tool intent（`run.ListIntents`）・job（`run.ListJobs`）を `{time,kind,session_id,detail}` に正規化し時刻降順で `limit` 件表示（run: status/turns/goal、intent: tool/outcome、job: status/prompt）。`internal/run` に `ListRunsBySession`（セッション絞り込みを SQL で行う）を追加。dispatch・usage 更新。データは変更しない。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 24 パッケージ緑。テスト（`run.TestListRunsBySession`、`cmd.TestLogsCmd/Empty/SessionFilterDoesNotDrop/Errors`）。CLI スモーク: 空 DB で `logs`→`no activity`（exit 0）、`--json`→`[]`。
- **独立レビュー**: 条件付き可（P1 1 件）。P1「`--session` 時に `ListRuns(limit)` をメモリ絞り込みするため、他セッションの新しい run が limit を占めると対象 run が欠落」→ `run.ListRunsBySession`（SQL 絞り込み）を追加し `TestLogsCmdSessionFilterDoesNotDrop` で回帰検証。P2「読み取り専用の記述が migrate と字面上矛盾」→ plan を「データ非変更」に修正。P2「`--limit=`/値欠落/空 JSON のテスト欠如」→ 追加。P2（`ListJobs` が limit 非対応で全件ロード）は記録。
- **台帳更新**: ID108 partial→implemented。

### T38 セカンドオピニオン（ID31, 2026-10-12）
- **実装**: 新規 `internal/opinion`（`Ask(ctx, client, models, prompt, system) []Result`＝各モデルへ system(任意)+user を逐次送信、モデル単位の失敗は `Error` に記録し継続）。`createcode opinion --model M1 --model M2 ... [--system S] [--cwd DIR] [--profile NAME] [--json] "<prompt>"` を追加（`--model` 2 個以上必須、モデル名は `resolveModelID`）。dispatch・usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 25 パッケージ緑。テスト（`opinion.TestAsk`＝httptest で成功/500/複数モデル・system、`cmd.TestOpinionCmd`＝`CREATECODE_BASE_URL` を httptest に向けた e2e と `--json`、`TestOpinionCmdErrors`＝1 モデル/prompt 無し/未知フラグ/空 `--model`/API キー無し）。CLI スモーク: usage エラー 2 種を実機確認。
- **独立レビュー**: 可（P0/P1 なし）。P2「help に `[--system/--cwd/--profile/--json]` 欠落」→ 追記。P2「`--model=` 空を許容」→ 空値エラー化＋テスト。P2「API キー無し経路が未テスト」→ 追加。P2（`len(Choices)>0` の防御分岐・prompt が `-` 始まり不可）は記録。
- **台帳更新**: ID31 planned→implemented。

### T39 カスタムエージェント定義（ファイルベース, ID65, 2026-10-12）
- **実装**: 新規 `internal/agentdef`（`Def`/`ErrNotFound`/`Dir`/`UserDir`/`List`/`Load`/`Parse`）。`.createcode/agents/<name>.md`（ユーザーは `~/.createcode/agents/`）を project 優先で読み、先頭 `---` front-matter（`model`/`mode`/`cwd`/`system`、BOM 許容、閉じ `---` 無しは全文本文）＋本文を `session.AgentDef` に変換。`loadAgent(root,name)` をファイル優先→DB に変更（`run --agent`/`chat --agent` の 2 箇所）。`agents list [--cwd DIR]` がファイル由来を `(file)` 付きで併記。dispatch/usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 25 パッケージ緑。テスト（`agentdef.TestParseFrontMatter/BodyOnly/HeaderOnly/CRLF/BOM/UnterminatedFrontMatter/List/Load/ListAndLoadUserDir`、`cmd.TestLoadAgentFilePrecedence/AgentsListIncludesFile`）。CLI スモーク: 一時プロジェクトの `.createcode/agents/rev.md` を `agents list`（`rev  (file)  model=my-model  mode=plan`）。
- **独立レビュー**: 条件付き可（P1 1 件）。P1「先頭 UTF-8 BOM 付きファイルで front-matter が解析されず全文が本文になる」→ `Parse` で BOM を strip＋`TestParseBOM`。P2「未閉じ front-matter の仕様・テスト欠如」→ 全文本文として明記＋`TestParseUnterminatedFrontMatter`。P2「user dir の union/優先が未検証」→ `TestListAndLoadUserDir`。P2「cmd テストが HOME 未隔離で non-hermetic」→ `isolateHome` 追加。P2（DB とファイル同名時の二重表示）は記録。
- **台帳更新**: ID65 planned→implemented。

### T40 専門（組み込み）エージェント（ID24, 2026-10-12）
- **実装**: `internal/agentdef` に組み込みプリセット `reviewer`(plan)/`tester`(build)/`docs`(build) を追加（`Builtin`/`BuiltinNames`）。`loadAgent` の解決順を project file → user file → DB → builtin に拡張。`agents list [--cwd DIR]` が未使用プリセットを `(builtin)` 表示（DB/ファイル同名は除外）。`internal/session` に `ErrAgentNotFound` センチネルを追加し `GetAgent`/`UpdateAgent`/`DeleteAgent` を `%w` ラップ。usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 26 パッケージ緑。テスト（`agentdef.TestBuiltin`、`session.TestAgentNotFoundSentinel`、`cmd.TestLoadAgentBuiltin/TestAgentsListIncludesBuiltin`＝DB 同名で重複しない）。CLI スモーク: 一時 DB/プロジェクトで `agents list` → `docs/reviewer/tester (builtin)`。
- **独立レビュー**: 条件付き可（P1 1 件）。P1「DB 未検出を `strings.Contains(err,"not found")` で判定＝脆い」→ `session.ErrAgentNotFound` を追加し `errors.Is` に変更＋`TestAgentNotFoundSentinel`。P2「`no agents` 分岐が到達不能（プリセット常時 3 件）」は記録。P2「DB 実エラー時に builtin へ誤フォールバックしない回帰テスト」→ センチネル化で判定を堅牢化（実エラーは `errors.Is` 不成立でそのまま返る）。
- **台帳更新**: ID24 planned→implemented。

### T41 初回起動・セットアップ（onboarding, ID122, 2026-10-12）
- **実装**: `createcode onboard [--cwd DIR] [--json]` を追加。`initCmd` の足場生成を `ensureScaffold(cwd)` に抽出（`verify`/`config` を**上書きせず**生成、テンプレ定数化、`init` 出力は不変）。onboard は非対話で足場作成＋API キー有無（`config.ResolveFor`）／プロジェクト種別（`projectKind`）／dev サーバー検出（`devserver.Detect`）＋次ステップを提示。dispatch/usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 26 パッケージ緑。テスト（`ensureScaffold` 冪等・既存 config 非上書き、`onboardCmd` text/`--json`・dev 検出・`projectKind`、キー無し、エラー）。CLI スモーク: `onboard`（api key: set / project: node / dev server 検出）、`init` 2 回目の出力（exists/initialized）不変、`--json` 形状。
- **独立レビュー**: 条件付き可（P1 1 件）。P1「API キー未設定時に `config set api_key` を案内するが、API キーは env のみ（config ファイル非対応・secret は保存しない方針）」→ 案内を `export CREATECODE_API_KEY=...` のみに修正。P2「`--json` で created が `null`」→ 空配列化＋テスト。P2「dev 検出/種別のテスト欠如」→ 追加。P2「`--cwd --json` の次トークン消費」は記録。
- **台帳更新**: ID122 planned→implemented。

### T42 外部資料読み込み（ID72, 2026-10-12）
- **実装**: 新規 `internal/attach`（`File`/`Load(root,paths)`/`Render(prompt,files)`）。`createcode run --include FILE`（繰り返し可、`--include=` 可）でプロンプト末尾にフェンス付きで同梱。`Load` は root を絶対化し字句 `Rel` 判定＋`EvalSymlinks` で symlink/junction 逸脱も拒否（`tool/workspace.go` と同方針）。欠落・ディレクトリ・空パスはエラー。プロンプト空チェック後・config ロード前に適用。usage/run flags 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 27 パッケージ緑。テスト（`attach.TestLoad/LoadErrors/LoadSymlinkEscape/Render`、`cmd.TestRunIncludeErrors`）。CLI スモーク: `--include nope.txt`→欠落、`--include ../out.txt`→逸脱、`--include`（値欠落）→usage エラー（いずれも exit 1、provider 前に失敗）。
- **独立レビュー**: 条件付き可（P1 1 件）。P1「封じ込めが字句判定のみで symlink/junction 逸脱を検出しない」→ `EvalSymlinks` による realRoot 判定を追加＋`TestLoadSymlinkEscape`（symlink 不可環境は skip）、実在する root 外ファイルでの逸脱テストを追加。P2（内容中の ``` でフェンスが崩れうる、`--include " x "` の空白差、agent CWD と root のズレ）は記録。
- **台帳更新**: ID72 planned→implemented。

### T43 プロジェクト自動メモリ（ID61, 2026-10-12）
- **実装**: 新規 `internal/memory`（`Path`/`Load`/`Append`）で `.createcode/memory.md` を管理。`createcode memory [show | add <text> | path] [--cwd DIR]` を追加。`projectRules` が `.createcode/memory.md` を連結し、`run`/`chat` のシステムプロンプトへ自動同梱。dispatch/usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 28 パッケージ緑。テスト（`memory.TestLoadMissing/Append/AppendEmpty/AppendCRLF/AppendAddsHeader/Path`、`cmd.TestMemoryCmd/TestProjectRulesIncludesMemory`）。CLI スモーク: `memory add`×2→`memory show`（`# Memory`＋bullets）、`--cwd=` 空→usage エラー。
- **独立レビュー**: 条件付き可（P0/P1 なし）。P2「既存が非空でヘッダ無しのファイルに `add` してもヘッダが付かない」→ `# Memory` が無ければ付与＋`TestAppendAddsHeader`。P2「`add --foo` が未知フラグを素通り」→ 未知フラグをエラー化＋テスト。P2「CRLF の `\r` 残存」→ `strings.Fields` で空白畳み＋`TestAppendCRLF`。
- **台帳更新**: ID61 planned→implemented。

### T44 セッションのゴミ箱・復元（ID116, 2026-10-12）
- **実装**: `internal/session` に `trashed_sessions` テーブル（追加のみ）・`ErrSessionNotFound`・`SetTrashed`/`Untrash`/`ListTrashedSessions`/`PurgeTrashed` を追加し、`ListSessions` からゴミ箱を除外。`delete <id> [--trash]`（`--trash` でゴミ箱へ。既定は従来のハード削除で後方互換）と `trash [list]`/`trash restore <id>`/`trash empty [--yes]` を追加。dispatch/usage 更新。
- **Check**: `gofmt -l .` 空 / build 0 / vet 0 / `go test -timeout 120s -count=1 ./...` 全 28 パッケージ緑。テスト（`session.TestTrashAndRestore`＝移動・除外・復元・完全削除・存在しない id・ハード削除での孤児掃除、`cmd.TestTrashCmd`＝一連の流れと `--yes` ゲート）。CLI スモーク: `trash`（空）/`trash empty`（--yes 無しでエラー）/`delete --trash bogus`/`trash restore bogus` いずれも期待どおり。
- **独立レビュー**: 条件付き可（P0/P1 なし）。P2「ハード削除（`delete`／`purge --older-than`）後に `trashed_sessions` の孤児行が残り、`trash restore` が実体の無い復元を報告しうる」→ `DeleteSession` で該当行を削除、`PurgeSessionsBefore` で孤児を掃除＋回帰テスト追加。P2（`delete` 空 id の扱い差・CASCADE の明示アサート）は記録。
- **台帳更新**: ID116 planned→implemented。

### T45 コンポーネント分離: server / desktop / CLI（2026-10-31）
- **実装**: `cmd/createcode/serve*.go` の 71 ファイルを `internal/server`（package `server`）へ移動し `server.Serve(args)` を公開。新 `cmd/createcode-server`（同じ `--addr/--max/--watch`、`--version` は `buildinfo.Version`）。`createcode serve` は同じ関数へ委譲するので 2 バイナリは乖離しない。スケジューラ本体は `internal/server/serve_schedule.go` の `RunDueSchedules`、queue 実行は `serve_queue.go` の `RunQueuedJobs` として公開し、CLI 側は委譲のみ。両者が使うヘルパを `internal/{buildinfo,session,core,config,model,agentrun,activity,supportbundle}` へ抽出。旧 SSR UI（`ui/`、`/ui`、`/api/v1/ui/login`）を削除（`/api/v1/ui/settings`・`/api/v1/ui/news` は desktop が使うため維持）。
- **段階B**: 新 `internal/client`（`Health`/`Version`/`CreateSession`/`Prompt`、RFC 9457 problem+json、Bearer、POST への `Idempotency-Key` 自動付与）を追加。`createcode run`/`chat` は `--server URL` または `CREATECODE_SERVER_URL` で HTTP 経由（DB もプロバイダも開かない）。`--local` と未指定時は従来のインプロセス。API で表現できないフラグ（`--goal`/`--done`/`--max-turns`/`--system`/`--auto-commit`/`--profile`/`--yes`）はサーバー経路で明示エラーにし、黙って捨てない。
- **Check**: `gofmt -l .` 空 / `go build ./...` 0 / `go vet ./...` 0 / `go test -count=1 ./internal/client ./internal/server ./cmd/...` 緑（client 1.7s・server 82.6s・cmd 30.5s）。追加テスト: `internal/client/client_test.go`（Bearer/Accept、Idempotency-Key、problem+json の詳細、health の 401 許容、到達不能、id 欠落）、`cmd/createcode/run_server_test.go`（HTTP 経由で DB 未作成、非対応フラグ拒否、到達不能エラー、chat の 1 ターン）。
- **実機スモーク**（`.agent/smoke.ps1`、両バイナリをビルドして実起動）: `createcode-server --version`=0.0.3 / `/health`=200 / `/api/v1/version`={0.0.3, api 1} / 未認証 `/api/v1/sessions`=401（認証は緩めていない）/ `run --server --goal x`=「--server does not support --goal yet」で rc1 / 到達不能サーバー=「not reachable」で rc1 / `--local` はサーバー非接触。さらに `run --server ... --mode ask` は**サーバー経由でプロバイダまで到達**し、鍵未設定のため `502 provider returned 401` で返った（CLI→サーバーの HTTP 経路は疎通、残るはサーバー側の鍵）。
- **コミット / CI**（2026-11-01）: 差分を `2303790` として `fix/createcode-recovery-safety` にコミット・push し、`gh workflow run ci.yml --ref fix/createcode-recovery-safety` で CI を起動（run `41258161751`、4 job すべて起動を確認）。2026-10-29 以降の赤は 3〜5 秒で落ちており、原因はコードではなく GitHub 側のジョブ停止（"The job was not started because recent account payments have failed or your spending limit needs to be increased"）。
- **CI 緑**（2026-11-01, run `41258489366`, commit `1519bd2`）: `test` 5m2s（gofmt / 両バイナリ build / vet / `go test ./...` / `go test -race ./...` すべて通過）/ `CI-B Desktop Go (Windows)` 1m49s / `CI-C Frontend` 1m19s / `CI-D Safety Regression` 54s。1 回目（`41258161751`）の赤は `internal/server` の ConPTY 前提テスト 1 件のみで、`1519bd2` で修正。
- **未了**: 既定を「常に HTTP」にする判断（autostart/discovery と `modes_test.go` のサーバー化が前提）、chat のストリーミングと承認ラウンドトリップ（`/api/v1/events`・`/api/v1/runs/{id}/intents`）、CI 緑の確認（`-race` は gcc 不在のため Linux CI）。
