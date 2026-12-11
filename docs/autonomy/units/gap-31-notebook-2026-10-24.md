# GAP-31: Notebook 編集

日付: 2026-10-24
ブランチ: `unit/notebook`（base `1debdf8`）

## 目的

Jupyter Notebook（`.ipynb`, nbformat 4）のセルを読み書きするバックエンドを追加する。UI / `desktop/**` は対象外。

## 変更ファイル

- `internal/notebook/notebook.go`（新規）
  - nbformat 4 のパース/保存。トップレベル・セルの未知フィールドを `json.RawMessage` で保持。
  - `source` は文字列/文字列配列の両方を受け付け、保存時は文字列配列へ正規化。
  - `Open` / `Save`（mtime + size による同時変更検出、tmp → rename のアトミック保存）。
  - `List` / `GetCell`（index または id）。
  - `ExecuteCell` は `ErrExecuteUnsupported` を返す。
- `internal/notebook/edit.go`（新規）
  - `InsertCell` / `UpdateCell` / `DeleteCell` / `MoveCell` / `ClearOutputs`。
  - 挿入 index は `0..len`、境界外・不明 id・不正 cell_type を拒否。
- `internal/notebook/notebook_test.go`（新規）
- `internal/tool/notebook.go`（新規）
  - `notebook` ツール。`action` = `list|get|insert|update|delete|move|clear_outputs`、`path`、`options`。
  - ワークスペース解決・deny glob・`checkWrite`・`recordBefore`・read/write トラッキングを既存流儀に合わせて適用。
- `internal/tool/notebook_test.go`（新規）
- `internal/tool/defaults.go`（`NotebookTool` を登録）
- `docs/autonomy/units/gap-31-notebook-2026-10-24.md`（本ファイル）

## コマンドと結果

- `gofmt -w <変更した Go ファイル>`: 成功
- `gofmt -l <変更した Go ファイル>`: 出力なし
- `go vet ./...`: 終了コード 0
- `go test ./internal/notebook ./internal/tool -count=1`:
  - `internal/notebook`: ok（1.131s）
  - `internal/tool`: ok（11.906s）
- `cmd/createcode` は未変更のため追加テストは未実行。

## 未実装（実行の扱い）

`ExecuteCell` は未対応。リポジトリ内の `internal/run` はクラッシュ復旧用の run ledger であり Jupyter カーネル実行基盤ではないため再利用できない。シェルを推測で組み立てることはせず、`ErrExecuteUnsupported`（明示エラー）を返す。`notebook` ツールの `action` にも実行は含めていない。

## 次の一手

- Jupyter カーネル（または既存のコード実行基盤）を接続する場合は、出力を nbformat の `outputs` に書き戻す `ExecuteCell` を別単位で追加する。
- 既存ノートブックの `id` 欠落（nbformat 4.0–4.4）への補完ポリシーを必要なら決める。現状は欠落を保持する。
