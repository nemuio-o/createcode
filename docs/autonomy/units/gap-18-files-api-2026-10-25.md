# GAP-18: ファイルツリー + インライン編集 API（競合検出つき）

日付: 2026-10-25 / ブランチ: unit/filetree / base: 6618b21

## 目的

GAP-18 の非 UI 部分を完成させる。UI が使うファイル API として、深さ・件数上限つきの
ディレクトリツリー取得と、楽観ロック（ETag）によるインライン編集を追加する。
`desktop/**` と UI ドキュメントは変更しない。

## 変更ファイル

- `cmd/createcode/serve_files.go`（新規）
  - `GET /api/v1/files/tree?path=<rel>&depth=<1..5>`。file / dir のみを返し、
    `.git`、`node_modules`、`.createcode` を除外。深さは 1..5 にクランプ（既定 1）、
    件数は 2000 で打ち切り `truncated=true`。各項目は
    `{name, path, type, size, mtime}`。mtime は UTC の RFC3339Nano。
  - `GET /api/v1/files/content?path=<rel>`。内容・ETag・SHA-256・サイズを JSON で返す。
  - `PUT /api/v1/files/content?path=<rel>`。`{content, base_etag}` を受け取り、
    一致時のみアトミックに書き込む。成功時は新しい ETag をヘッダと body の両方で返す。
  - 2 MiB 超は 413、NUL を含む内容は 400、パス逸脱・絶対パスは 400。
  - 書き込みは既存の `writeWorkspaceFile`（同一ディレクトリ tmp → rename）を使用。
    エージェント用の自動整形フック（`internal/tool` の `autoFormat`）は呼ばない。
- `cmd/createcode/serve_files_test.go`（新規）
  - tree の深さ、件数上限、除外、メタデータ、逸脱拒否。
  - base_etag 不一致 / If-Match 不一致の 409、If-Match 優先、ETag 更新。
  - 2 MiB 超（413）、ちょうど 2 MiB（成功）、NUL（400）、パス逸脱。
  - 2 クライアント同時編集で片方だけ 200、もう片方 409。
  - 書き込み失敗時に元ファイルとディレクトリが残り、tmp が残らないこと。
- `cmd/createcode/serve.go`: `/api/v1/files`（既存 `/api/v1/fs` の生読み書きエイリアス）、
  `/api/v1/files/content`、`/api/v1/files/tree` を登録。
- `internal/apiroutes/routes.go`: 上記 3 パスをルート表へ追加。
- `cmd/openapi-gen/main.go`: `FileTreeEntry`、`FileTreeResponse`、`FileContentResponse`、
  `FileInlineEditRequest`、`FileInlineEditResponse` と各 operation、413 の共通応答を追加。
- `docs/openapi.json`: `go run ./cmd/openapi-gen` で再生成。
- 本ドキュメント（新規）。

既存の `GET /api/v1/fs` は以前から `ETag` ヘッダを返しているため、応答形式は変更していない。
`GET /api/v1/files` も同じ生読み取り（ETag ヘッダつき）になる。

## 409 の仕様

- 入力は body の `base_etag` または `If-Match`。両方ある場合は `If-Match` を優先する。
- どちらも無い場合は 428。
- 現在のファイルと一致しない場合は 409。body は既存の problem+json 形式に次の 2 フィールドを
  追加する。
  - `current_etag`: 現在内容の ETag（`"` つき SHA-256）
  - `current_content_hash`: 現在内容の SHA-256（16 進、クォートなし）
- ファイルが存在しない場合も、`*` 以外のバリデータでは 409 とし、両フィールドを空文字で返す。
- 比較は quoted ETag と raw SHA-256 のどちらも受け付ける。
- ファイル単位の `fileMu` と読み直しにより、同一 ETag を持つ 2 クライアントの同時 PUT は
  後勝ちにならず、片方が 409 になる。

## コマンドと結果

- `gofmt -l cmd/createcode/serve.go cmd/createcode/serve_files.go cmd/createcode/serve_files_test.go cmd/openapi-gen/main.go internal/apiroutes/routes.go`: 出力なし
- `go run ./cmd/openapi-gen`: `wrote docs/openapi.json (154 paths, 192 operations)`
- `go test ./cmd/createcode -run 'TestFiles|TestWriteWorkspaceFileFailureKeepsOriginal|TestOpenAPISync|TestRouteTableMatchesRegistration' -count=1 -timeout=900s`: ok 4.604s
- `go vet ./...`: 出力なし（exit 0）
- `go build ./...`: 出力なし（exit 0）
- `go test ./cmd/createcode -count=1 -timeout=900s`: ok 193.835s
- `git diff --check`: 空白エラーなし（LF→CRLF の警告のみ）
- 変更ファイル（`serve_files.go`、`serve_files_test.go`、`routes.go`、`openapi-gen/main.go`、
  `docs/openapi.json`）をバイト検査し、BOM なし / CRLF なしを確認。

## 未実装 / 制約

- UI（`desktop/**`、frontend、UI 受け入れドキュメント）は制約どおり未変更。API のみ。
- `/api/v1/files` の生 GET/PUT は既存 `/api/v1/fs` ハンドラのエイリアスで、インライン編集の
  409 仕様は `/api/v1/files/content` のみ。
- tree のページングは無く、2000 件で `truncated=true` を返して打ち切る。
- tree の `mtime` は RFC3339Nano 文字列。既存 API の Unix 秒フィールドとは形式が異なる。
- バイナリ判定は NUL のみ。NUL を含まない不正 UTF-8 は JSON 化時に置換され得る。
- 自動整形フックは呼ばないため、インライン編集では gofmt / prettier 等は適用されない。

## 次の一手

- UI 側のツリー読み込みを `/api/v1/files/tree` の `depth` / `truncated` に対応させる。
- 大量ディレクトリ向けにカーソルまたはディレクトリ単位のページングを検討する。
- 不正 UTF-8 の扱い（400 にするか base64 を使うか）を UI と合わせて決める。
