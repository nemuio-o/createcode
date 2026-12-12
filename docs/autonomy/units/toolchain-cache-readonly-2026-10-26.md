# ツールチェーンキャッシュの読み取り許可（2026-10-26）

## 背景
`external_directory` を導入した結果、エージェントが `go env GOMODCACHE`（依存ソース）を読めなくなり、
DPAPI 実装ジョブが「読めない→何もできず終了」した。依存ソースの参照は正当な作業なので、
**読み取りのみ**既定で許可する。

## 実装
- `internal/policy`:
  - `External.AddReadOnly(...)`: 読み取り専用エントリ（書き込み許可リストとは別管理）
  - `External.ReadOnlyAllowed(abs)`: 読み取り判定
  - `DefaultReadOnlyRoots()`: `go env GOMODCACHE GOCACHE GOROOT` から実在ディレクトリを一度だけ解決
- `internal/tool`:
  - `Workspace` 構築時に上記を read-only として登録
  - `AllowedReadPath` / `ResolveRead` を追加。**書き込み系は従来の `Resolve`/`AllowedPath` のまま**（キャッシュへ書けない）
  - `read` / `glob` / `grep` / 外部 glob の読み取り判定を `AllowedReadPath` に変更
- 書き込みは従来どおり拒否（`Resolve` が read-only を無視するため）

## テスト
- `internal/policy`: read-only エントリは読める・書き込み許可リストには入らない・無関係パスは不可
- `internal/tool`: 実在する GOMODCACHE 内の .go を `ResolveRead` で解決でき、`Resolve` では拒否
- `go test ./internal/tool ./internal/policy`: ok（25.9s / 3.5s）、`go vet ./...` 0

## 残る制約
- 読み取り専用は GOMODCACHE/GOCACHE/GOROOT のみ（他の外部ツールのキャッシュは `--add-dir` が必要）
- `bash` の引数チェックは従来どおり厳格（キャッシュパスを引数に含むコマンドは拒否され得る）
