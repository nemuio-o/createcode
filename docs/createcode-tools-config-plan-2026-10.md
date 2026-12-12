# 外部ツール設定（1〜4）実装計画 2026-10

## 目的
初期状態は AI の API キーだけで動かし、検索や社内 API などの外部接続は**ユーザーが設定ファイルで自由に定義**できるようにする。

1. 設定ファイル駆動（user + project の `tools.json`、`${env:VAR}` 参照、既存 env より優先）
2. 汎用 HTTP ツール（宣言的定義。検索にも任意 API にも使える）
3. `createcode tools list` / `createcode search test` / `createcode config validate`
4. エージェント単位の検索選択（`tools.json` の `agents[name].search`。CLI の `--agent` / serve の agent 名で適用）

## 非目標（今回やらない）
- DPAPI/OS キーチェーンへの秘密保存（`auth set` は作らない。`${env:VAR}` のみ。ロードマップへ）
- デスクトップ UI での設定編集（ファイル編集のみ）
- DB スキーマ変更（`session.AgentDef` への列追加はしない）
- 任意コード実行（JS/WASM プラグイン）は行わない

## 設定ファイル
場所: `~/.createcode/tools.json`（user。`CREATECODE_USER_CONFIG` のディレクトリに追従）と `<project>/.createcode/tools.json`（project）。project が name 単位で上書き。

```json
{
  "version": 1,
  "search": { "provider": "brave" },
  "agents": { "reviewer": { "search": "searxng" } },
  "providers": {
    "brave": { "type": "brave", "apiKey": "${env:BRAVE_API_KEY}" },
    "searxng": { "type": "searxng", "url": "http://127.0.0.1:8080" },
    "corp": {
      "type": "http",
      "method": "GET",
      "url": "https://search.internal/api",
      "query": { "q": "{{query}}", "n": "{{limit}}" },
      "headers": { "Authorization": "Bearer ${env:CORP_TOKEN}" },
      "results": { "path": "hits", "title": "t", "url": "u", "snippet": "s" },
      "allowDomains": ["search.internal"]
    }
  },
  "tools": [
    {
      "name": "internal_lookup",
      "description": "Look up an internal record by id.",
      "parameters": { "type": "object", "properties": { "id": { "type": "string" } }, "required": ["id"] },
      "method": "POST",
      "url": "https://api.internal/lookup",
      "body": "{\"id\":\"{{id}}\"}",
      "headers": { "Authorization": "Bearer ${env:INTERNAL_TOKEN}" },
      "allowDomains": ["api.internal"],
      "requiresApproval": true
    }
  ]
}
```

- テンプレート変数は `{{query}}` / `{{limit}}`（検索）と、ツールのパラメータ名（`{{id}}` 等）。値は URL エンコード/JSON エスケープして埋める。
- 未知の `type`、必須項目不足、`allowDomains` 外の URL、`${env:}` 未設定は**設定エラー**として `config validate` が報告し、実行時はその provider/tool を登録しない（fail closed）。
- 既存の `CREATECODE_SEARCH_PROVIDER` 等の env は、`tools.json` に該当定義が無い場合の後方互換として維持。

## セキュリティ要件
- HTTP ツールは共通ガードを通す: http/https のみ、`allowDomains` の完全一致/サフィックス一致、解決 IP の非公開判定（webfetch と同じ基準）、リダイレクト各ホップ再検査、20 秒 timeout、応答 1MB 上限、秘密のログ混入禁止。
- `requiresApproval` が true なら承認必須。既定は true（検索プロバイダのみ false）。
- 応答本文はサイズ上限で切り詰め、モデルへは抽出結果のみ返す。

## 変更対象
- `internal/toolsconf/`（新規: 読み込み・マージ・検証・秘密解決）
- `internal/tool/httptool.go`（新規）、`internal/tool/webfetch.go`（ガードを共有パッケージへ抽出）
- `internal/search/search.go`（`FromToolsConfig` 追加、type=http は HTTP ツール経由）
- `internal/tool/defaults.go` / `internal/core/registry.go`（設定済みツールの登録）
- `cmd/createcode/main.go`（`tools list` / `search test` / `config validate`、`--search` 上書き）
- テスト: `internal/toolsconf/*_test.go`、`internal/tool/httptool_test.go`、CLI テスト

## Check
- `go test ./internal/toolsconf ./internal/search ./internal/tool ./cmd/createcode -count=1`
- `go vet ./...`、`gofmt -l`（変更ファイル）
- 手動: 一時 HOME に `tools.json` を置き、`tools list` に定義ツールが出る／`search test` が未設定時に明示エラー／`config validate` が不正定義を検出
- セキュリティ: allowDomains 外・loopback・巨大応答・秘密を含むエラーの 4 ケースをテストで確認
