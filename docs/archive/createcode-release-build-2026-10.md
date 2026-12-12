# CreateCode リリースビルド（2026-10）

この文書は旧 `scripts/build-release.ps1`（exe + zip + SHA-256 のみ）の説明を
置き換えたもの。現在のリリース生成は `cmd/release` を使う。手順の正本は
`docs/archive/createcode-release-process-2026-10-26.md`。

## 現在の使い方

```powershell
go run ./cmd/release -version v1.2.3 -out dist
go run ./cmd/release -version v1.2.3 -out dist -notes .\notes\v1.2.3.md -publish
```

`scripts/build-release.ps1` は上記コマンドを呼ぶ薄いラッパで、引数は
`-Version` / `-OutDir` / `-Publish` / `-Notes` のみ。旧版の `-SkipFrontend`
などとは互換性が無い。フロントエンドはこのコマンドではビルドしない。

生成物は `createcode_<version>_windows_amd64.exe`、同 zip、zip の `.sha256`、
`createcode_<version>_update.json`。バージョンは `v` で始まる必要がある。

## バージョン埋め込み

`cmd/release` は `cmd/createcode` を次の ldflags でビルドする。

```
-s -w -X main.buildVersion=<version> -X main.buildCommit=<git rev-parse --short HEAD> -X main.buildDate=<UTC RFC3339>
```

## 対象外

- Wails パッケージング（`desktop/` の exe 化）
- コード署名（D6 により署名なし。SHA-256 のみ）
- インストーラ作成、winget / scoop、企業向け配布
