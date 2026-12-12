# T40 専門（組み込み）エージェント（ID24）実装計画

作成日: 2026-10-12
対象: CreateCode リポジトリ `C:\src\createcode`（branch `review/createcode-current`）

## 目的
ID24「専門エージェント」（P1, F6, 現状 planned）を implemented にする。よく使う役割（レビュー担当・テスト担当・ドキュメント担当）を**組み込みプリセット**として同梱し、定義ファイルや DB 登録なしで `createcode run --agent reviewer ...` のように使えるようにする。既存のファイル／DB エージェントが同名ならそちらを優先（プリセットは既定）。ローカルで完全に検証可能。

## 変更対象ファイル
- `internal/agentdef/agentdef.go` — 組み込みプリセット `builtins` と `Builtin(name)` / `BuiltinNames()` を追加（ファイル読込機構は不変）。
- `internal/agentdef/agentdef_test.go` — `TestBuiltin`（既知/未知・ソート・モード/システム）。
- `cmd/createcode/main.go` — `loadAgent` の解決順を **project file → user file → DB → builtin** に拡張。`listAgentsCmd` が未使用のプリセットを `(builtin)` として併記。usage/ヘルプ追記。
- `internal/session/store.go` — `ErrAgentNotFound` センチネルを追加し `GetAgent`/`UpdateAgent`/`DeleteAgent` で `%w` ラップ（`loadAgent` が `errors.Is` で DB 未検出を判定できるように）。
- `internal/session/store_test.go` — `TestAgentNotFoundSentinel`。
- `cmd/createcode/agentdef_test.go` — `loadAgent` のプリセット解決、`agents list` の `(builtin)` 併記（DB 同名で重複しない）を検証。
- `docs/archive/createcode-t40-builtinagents-plan-2026-10.md`（本ファイル）。

## 仕様
- プリセット（`internal/agentdef`）:
  - `reviewer`（mode=plan）— 正確性・セキュリティ・保守性を file:line 根拠で指摘。ファイルは変更しない。
  - `tester`（mode=build）— 挙動を再現するテストを追加・改善し、実行したコマンドと結果を報告。
  - `docs`（mode=build）— 現状の挙動に合わせてドキュメント・コメントを既存スタイルで更新。
  - 各 `Def` は `Name`/`Mode`/`System` を持ち、`Model`/`CWD` は空（既定設定に委ねる）。
- `Builtin(name) (Def, bool)`、`BuiltinNames() []string`（ソート済み）。
- `loadAgent(root, name)` の解決順: project file → user file → DB → builtin。DB 未検出（`errors.Is(err, session.ErrAgentNotFound)`）のときのみプリセットへフォールバック。IO エラー等はそのまま返す。
- `agents list [--cwd DIR]`: DB → ファイル → **未使用のプリセット** の順に表示。プリセットは `NAME  (builtin)  mode=..`。DB/ファイルに同名があればプリセットは出さない（重複回避）。

## 手順
1. `agentdef` にプリセットを追加。
2. `loadAgent` / `listAgentsCmd` を拡張。
3. テスト（プリセット定義、loadAgent フォールバック、list の builtin 併記・重複回避）。
4. Check: `gofmt -l .` 空 / `go build ./...` / `go vet ./...` / `go test -timeout 120s -count=1 ./...` 全緑。
5. CLI スモーク: 一時プロジェクトで `agents list` に `reviewer (builtin)` が出る（DB 空）。
6. 独立レビュー → 台帳 ID24 planned→implemented / plan 追記 → コミット → push → CI 確認。

## Check 方法
- `go test -timeout 120s -count=1 ./...` 全緑。
- `agentdef.TestBuiltin` がプリセット定義を検証。
- `cmd.TestLoadAgentBuiltin` / `TestAgentsListIncludesBuiltin` が解決順と一覧を実データで検証。

## Non-goals
- プリセットの自動生成・多言語化・大量同梱（3 種に限定）。
- プリセットの DB 保存・`agents add` 連携。
- ファイル／DB エージェントの解決順変更（プリセットは最下位）。
- エージェントチーム（ID32）・オーケストレーション。
