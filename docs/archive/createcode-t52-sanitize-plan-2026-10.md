# CreateCode — T52「データ送信・プライバシー管理」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID107（データ送信・プライバシー管理, F0, 高, MVP blocking, partial）

## 0. 背景

`docs/archive/createcode-plan-2026-10.md` §3 Privacy は「既定テレメトリ無し。`export --sanitize` 相当で秘匿
除去」を要求するが、`internal/session.Export` にはサニタイズが無く、エクスポートには API キー・
パスワード・トークンや作業ディレクトリがそのまま含まれる（ID107 partial）。

## 1. 目的

`internal/session` に秘匿除去を追加する。セッションのエクスポート（共有・提出用）から、既知形式の
資格情報と `key=value` の秘匿値を伏せ、作業ディレクトリを消す。`export --sanitize` を integrator が
配線できるようにする。

## 2. Non-goals

- `cmd/createcode/main.go` の `export --sanitize` フラグ配線（integrator 所有）。
- 完全な秘匿検出（ベストエフォート。未知形式・画像・バイナリは対象外）。
- 送信先プロバイダへのデータ制御（本項目はエクスポートの秘匿除去まで）。

## 3. 設計（`internal/session/sanitize.go`）

- `Redact(text string) string`: 既知の資格情報形式（`sk-` / `AKIA` / `AIza` / `ghp_`等 / `github_pat_` /
  `xox?`）と、`password|secret|token|api_key|access_key|client_secret` の `key = value`（値が 6 文字以上。
  短い非秘匿値は温存）、`Bearer` トークンを `[REDACTED]` に置換。引用符は保持。
- `SanitizeExport(exp *Export) *Export`: コピーを返す。`Session.Title` と各メッセージの `Content`・
  ツール呼び出し `Arguments` を `Redact` し、`Session.CWD` を空にする。**元は変更しない**。
- `nil` は `nil` を返す。

## 4. 変更対象ファイル

- `internal/session/sanitize.go`（新規）
- `internal/session/sanitize_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestRedactKnownTokens` / `TestRedactAssignments` / `TestRedactLeavesNonSecrets` /
  `TestRedactBearer` / `TestSanitizeExport` / `TestSanitizeExportNil`。
- 回帰: 既存 `session` テスト緑。
