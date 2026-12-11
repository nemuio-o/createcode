# plan モード: Markdown の計画書・メモ作成

- ブランチ: `unit/planmd`（base `origin/master`）
- 目的: plan モードでも設計の記録を残せるようにする。コード変更は build モードに限定したままにする。

## 許可・拒否規則

- plan モードのレジストリは読み取り専用ツール群に `plan_write` を加えたもの。`write` / `edit` / `bash` などは引き続き入らない。
- `plan_write` の引数は `path`（ワークスペース相対）、`content`、`mode`（`create` / `append` / `overwrite`、既定 `create`）。
- 拡張子は `.md` / `.markdown` のみ。それ以外は「plan モードは設計の記録のみ、実装は build モード」という理由付きで拒否する。
- パスは `Workspace.Resolve` と deny 判定を通す。`../` などワークスペース外へ出る相対パスと絶対パスは拒否する。シンボリックリンク経由の脱出も既存の判定で拒否される。
- 最終ファイルサイズは 256 KiB 以下。`append` 後のサイズで判定する。
- `create` は既存ファイルがあるとエラーにし、`append` または `overwrite` の明示を求める。`mode` が未知の値ならエラー。
- 出力には「plan モードのため `.md` / `.markdown` のみ許可、コード変更は build モード」という説明を 1 行含める。

## 監査・undo

- `TracksSideEffects() true` を実装し、run 台帳に intent / outcome を記録する。承認は求めない（plan モードの明示的な範囲内の操作のため）。
- 書込前に `Workspace.recordBefore` を呼ぶ。CLI / serve / chat が設定している checkpoint フックがここで発火するため、`/undo`、`revert`、`rewind` で書込前の状態に戻せる。新規作成は undo で削除、上書き・追記は undo で元の内容に戻る。
- `create` / `append` / `overwrite` のいずれも、既読ファイルが外部で変わっていた場合は既存の `checkWrite` が競合として拒否する。

## 変更ファイル

- `internal/tool/plan_write.go`（新規）: `PlanWriteTool`、拡張子・サイズ・モード・パスの検証、checkpoint 記録、台帳追跡。
- `internal/tool/plan_write_test.go`（新規）: `.md` 成功、`.markdown` 成功、`.go` 拒否、`../` と絶対パス拒否、256 KiB 超拒否、`create` 重複拒否、`append` / `overwrite`、undo（復元と削除）、レジストリ登録。
- `internal/tool/defaults.go`: `PlanRegistry` / `PlanRegistryWith` を追加。`ReadOnlyRegistry`（ask / architect 用）は変更しない。
- `internal/core/registry.go`: plan モードだけ `PlanRegistryWith` を使う。
- `internal/core/registry_test.go`: plan に `plan_write`、ask / build には入らないことを検証。
- `internal/agent/mode.go`: plan のシステムプロンプトに `plan_write` と Markdown 限定の理由を追記。
- `cmd/createcode/main.go`: 非 build モードのレジストリ選択を plan 対応にし、`tools list` と usage に `plan_write` を反映。
- `cmd/createcode/serve.go`: `GET /api/v1/tools` に `plan_write` を追加。
- `cmd/createcode/modes_test.go` / `tools_cli_test.go` / `serve_tools_test.go`: モード別ツール選択、CLI 一覧、API 一覧を検証。
- `README.md`: plan モードの説明を更新。
- 本記録。

## テスト

- plan モードで `.md` 作成成功、`.markdown` 作成成功。
- `.go` 拒否、`../` と絶対パス拒否、256 KiB 超拒否。
- `create` の重複拒否、`append` の追記、`overwrite` の置換、未知 mode の拒否。
- 既存ファイル上書き後に checkpoint の `Revert` で元内容へ戻る。新規作成後に `Revert` でファイルが消える。
- `ReadOnlyRegistry`（ask / architect）は `plan_write` を持たず、build の既存 `write` は非回帰。
- 実行モード選択（CLI）と `tools list` / `/api/v1/tools` の一覧反映。

## 実行したコマンドと結果

Windows amd64 / Go 1.27.0。

- `gofmt -l <変更した .go ファイル>`: 出力なし。
- `go vet ./...`: 出力なし（0）。
- `go test ./internal/tool ./internal/agent -count=1`: `ok internal/tool 22.231s`、`ok internal/agent 3.494s`。
- `go test ./internal/core -count=1`: `ok internal/core 2.984s`。
- `go test ./cmd/createcode -count=1 -timeout=1800s`: `ok cmd/createcode 357.538s`。

## 残る制約

- ask / architect モードと sub-agent は従来どおり書込ツールを持たない。Markdown 作成を許すのは plan モードだけ。
- build モードのレジストリは従来の `write` / `edit` のままで、`plan_write` は追加しない。
- `plan_write` は Markdown の内容を検証しない（raw の文字列を書く）。計画の質はモデルとレビューで担保する。
- `desktop/**` は変更していない。外部依存も追加していない。
