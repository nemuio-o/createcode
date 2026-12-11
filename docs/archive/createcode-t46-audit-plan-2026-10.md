# CreateCode — T46「独立した完了監査」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID18（独立した完了監査, F6, P1, planned）

## 0. 背景

完了判定は現在 `--done <cmd>` の終了コード（`cmd/createcode/run_control.go` の `doneEvaluator`）のみで、
作業したエージェント自身の出力によらない機械的な条件に限られる。台帳 ID18 は「作業主体とは独立した
監査」で完了を判定する機能（planned）。

## 1. 目的

作業エージェントとは別の役割・モデルで「目標と完了条件が実際に満たされたか」を判定する
`agent.Auditor` を追加する。判定は応答から機械可読な verdict として抽出し、verdict が無い場合は
**成功とみなさない**（fail-closed。安全側）。

## 2. Non-goals

- `cmd/createcode/main.go` への配線（integrator 所有。`runTurns` の `done` に監査を合成するのは別途）。
- 実プロバイダでの監査精度評価（外部リソース必須）。
- 差分・テスト結果の自動収集（呼び出し側が `work` 文字列で渡す）。

## 3. 設計（`internal/agent/audit.go`）

- `type Verdict struct { Done bool; Reason string }`。
- `var ErrAuditInconclusive`（verdict を抽出できない）。
- `type Auditor struct { client Completer; model string }`、
  `NewAuditor(client Completer, model string) *Auditor`。
- `(*Auditor).Audit(ctx, goal, condition, work string) (Verdict, error)`:
  - fail-closed: `ctx` 済み / client 無し / goal と condition が両方空 / `resp==nil` / `Choices` 空 /
    verdict 抽出不可 はいずれもエラー（成功扱いしない）。client エラー・cancel はそのまま伝播。
  - 監査プロンプトは「作業者の主張を信用せず証拠から判断」「`VERDICT: DONE` か `VERDICT: NOT_DONE` を
    先頭行に出す」を指示。
- `parseVerdict(s string) (Verdict, bool)`: `VERDICT:` 以降の最初のトークンを解析。
  `NOT DONE`/`NOT_DONE` を `DONE` より先に判定（部分一致で `DONE` と誤認しない）。トークン直後が英字なら
  不一致。残りを `Reason` として採用。verdict 不在は false。
- 会計（tokens）は監査では使わない（呼び出し側の任意）。

## 4. 変更対象ファイル

- `internal/agent/audit.go`（新規）
- `internal/agent/audit_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestParseVerdict`（DONE/NOT_DONE/NOT DONE/小文字/理由/不在/境界）/ `TestAuditDone` /
  `TestAuditNotDone` / `TestAuditInconclusive` / `TestAuditClientErrorPropagates` /
  `TestAuditPreCancelledDoesNotCallChat` / `TestAuditRejectsEmptySubject` / `TestAuditNilClient`。
