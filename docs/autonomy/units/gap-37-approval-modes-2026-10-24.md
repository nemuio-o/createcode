# GAP-37: 承認モード（classify / bypass）

日付: 2026-10-24
ブランチ: unit/autoauth（base 1debdf8）
UI: 変更なし（`desktop/**` と UI ドキュメントは未編集）

## 目的

承認プロンプトを危険度に応じて自動化する。既存の `internal/approval`（Policy / deny リスト / Approver）を土台にし、判定を純粋関数として切り出して表駆動テストで固定する。既定は従来どおり `ask`。

## 変更ファイル

- `internal/approval/modes.go`（新規）
  - `Mode`（`ask` / `classify` / `bypass`）と `ParseMode`（未知値・空は `ask`）
  - `ModeFromEnv(yolo)` は `CREATECODE_APPROVAL_MODE` を読み、`--yolo` があれば `bypass`。暗黙に bypass へ落ちる経路はない
  - `ClassifyCommand(cmd, denyCMDs)` は既存の `hasShellControl` / `commandSegments` と同じ制御文字集合と `MatchCommand` を再利用する純粋関数
  - `ModeApprover` / `WithMode` は Policy を包み、deny → mode 判定 → Policy への委譲の順で決める。`Decide` も Policy へ委譲するので agent 側の deny 短絡は維持される
  - `AuditLog` は JSONL を `~/.createcode/audit/approvals.log`（`CREATECODE_APPROVAL_LOG` で上書き可）へ追記する。記録失敗は承認結果を変えない
- `internal/approval/modes_test.go`（新規）
  - `ClassifyCommand` 42 ケース（許可・制御文字・deny・完全一致外）
  - `ask` が既定、`--yolo` と env の優先、classify の委譲、bypass の deny 優先、監査ログの内容
- `cmd/createcode/main.go`
  - `run` / `chat` に `--yolo` を追加し、承認経路を `WithMode(LoadPolicy(...), ModeFromEnv(yolo), DefaultAuditLog())` に変更
  - `nonInteractiveApprover`（sub-agent / 非対話経路）も同じモードで包む（`--yolo` なし。env 明示時のみ bypass）
  - ヘルプに `--yolo` と `CREATECODE_APPROVAL_MODE` / `CREATECODE_APPROVAL_LOG` を追記
- `cmd/createcode/serve.go`
  - run 実行時の承認経路（`AsyncApprover` + Policy）を同じモードで包む

## コマンドと結果

```
gofmt -l internal/approval/modes.go internal/approval/modes_test.go cmd/createcode/main.go cmd/createcode/serve.go
（空）

go vet ./...
（0、エラーなし）

go build ./...
（成功）

go test ./internal/approval -count=1
ok  github.com/nemuio-o/createcode/internal/approval  0.950s

go test ./internal/agent ./internal/core -count=1
ok  github.com/nemuio-o/createcode/internal/agent  5.476s
ok  github.com/nemuio-o/createcode/internal/core   4.161s

go test ./cmd/createcode -count=1 -timeout=900s
1回目: TestParallelIndependentBuildsPreserveQualityAndReduceElapsedTime が
       elapsed=2.391s vs sequential=2.223s で失敗（時間計測の flake）
該当テスト単独: ok  9.343s
2回目（パッケージ全体）: ok  github.com/nemuio-o/createcode/cmd/createcode  396.253s
```

CRLF/BOM: 変更 4 ファイルをバイト検査し、BOM なし・CRLF なしを確認（LF のみ）。

## 危険側の判断（bypass でも deny が勝つ根拠）

- `ModeApprover.Approve` はモード分岐より前に `Policy.DeniedCall(tool, args)` を評価し、真なら常に `false` を返す。bypass の分岐に入るのは deny を通過した呼び出しだけ。
- `DeniedCall` はツール名 deny / パス deny glob / `deny_cmd`（全セグメント照合）をまとめて見る既存実装で、`read` など承認不要ツールにも適用される。
- `ModeApprover.Decide` も Policy に委譲するため、agent の `execTool` は bypass でも `DecisionDeny` を先に短絡する。二重に deny が優先される。
- テスト `TestModeApproverBypassDenyWins` が deny コマンド・deny ツールの両方で bypass が拒否することを固定している。
- bypass の有効化経路は `--yolo` か `CREATECODE_APPROVAL_MODE=bypass` の明示のみ。`ParseMode` は未知値を `ask` に落とす。

## 未実装

- 設定ファイル（`.createcode/permissions` や config）のキーによるモード指定は未対応。現状は env と `--yolo` のみ。
- classify の許可リストは完全一致のみで、`git show HEAD` や `ls -la` のような引数付き・フラグ付きは自動承認しない（安全側）。必要になったら明示的に追加する。
- 監査ログのローテーション・`createcode audit` からの閲覧は未対応（JSONL を直接読む）。
- bypass 時は `ask=` パターンよりもモードが優先される（仕様どおり「すべて承認」）。deny のみが例外。

## 次の一手

- classify の許可リストを「読み取り専用サブコマンド + 許可フラグ」の構造にし、引数付きの安全な形（`git show <ref>` 等）を型で表現する。
- `createcode audit` に承認監査ログの集計を追加する。
- 監査ログのサイズ上限・ローテーションを決める。
