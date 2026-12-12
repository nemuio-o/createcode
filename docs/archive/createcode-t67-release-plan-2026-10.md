# CreateCode — T67「アプリ更新・バージョン情報・リリースノート」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID123（アプリ更新・バージョン情報・リリースノート, F5, P1, planned）

## 0. 背景

`version` はバージョン文字列を表示するだけで、CHANGELOG（リリースノート）の解析や「更新があるか」の
バージョン比較、リリースノート表示の非 UI バックエンドが無い（ID123 planned）。

## 1. 目的

`internal/release` を新設し、CHANGELOG（`## <version> [- <date>]` 形式）の解析と、ドット区切り数値
バージョンの比較・更新判定を提供する。更新確認・リリースノート表示は integrator/UI が配線する。

## 2. Non-goals

- ネットワーク越しの最新版取得（外部リソース必須）。
- 自動更新（ダウンロード・置換）。
- `cmd/createcode/main.go` の `version`／更新コマンド配線（integrator 所有）。

## 3. 設計（`internal/release/release.go`・新パッケージ）

- `type Entry struct { Version, Date string; Notes []string }`（JSON タグ付き）。
- `ParseChangelog(r io.Reader) ([]Entry, error)`: `## ` 見出しでセクション分割。見出しは `[v]`・日付
  ` - <date>` を任意で許容。本文は非空行を note（先頭 `- ` を除去）。
- `CompareVersions(a, b) int`: `v` 接頭・`-rc`/`+build` 等の接尾を無視し、ドット区切り数値を比較。
  欠けたセグメントは 0。
- `Newer(current, candidate) bool`。
- 依存は標準ライブラリのみ。

## 4. 変更対象ファイル

- `internal/release/release.go`（新規・新パッケージ）
- `internal/release/release_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestParseChangelog` / `TestParseChangelogNoDate` / `TestCompareVersions` / `TestNewer`。
