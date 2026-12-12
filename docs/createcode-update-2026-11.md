# CreateCode 更新機構

最終更新: 2026-11-19

## 目的

`createcode update` だけで、確認・ダウンロード・検証・置換まで完了する。起動時にキーやトークンを入力させない方針と同じく、更新でも余計な入力を要求しない。

## 使い方

```powershell
createcode update --check    # 確認のみ
createcode update            # インストール
createcode update --json     # スクリプト向け
createcode update --dir DIR  # インストール先を指定
createcode update --force    # 同一/比較不能でもインストール
```

対話 CLI:

```text
/update          # 確認
/update install  # インストール
```

GUI: Settings > Updates > Check for updates。インストールはターミナルで `createcode update` を実行する（実行中の GUI/サーバーを置き換えないため）。

## 取得元

優先順位:

1. `--url URL`
2. `CREATECODE_UPDATE_URL`
3. `--repo OWNER/REPO`（既定: `nemuio-o/createcode`）の GitHub Releases 最新版

GitHub の最新リリースでは、次のいずれかを使う:

- `*_update.json` マニフェスト（推奨）
- `<zip>.sha256` チェックサム + `<zip>`

チェックサムがないリリースはインストールを拒否する。

マニフェスト:

```json
{
  "version": "v1.2.3",
  "url": "https://github.com/nemuio-o/createcode/releases/download/v1.2.3/createcode_v1.2.3_windows_amd64.zip",
  "notes": "release notes",
  "publishedAt": "2026-11-19T00:00:00Z",
  "sha256": "…64 hex…"
}
```

UTF-8 BOM 付きの JSON も受け付ける。

## セキュリティ

- HTTPS 必須。HTTP は `localhost` / `127.0.0.0/8` / `::1` のループバックのみ許可。
- ZIP 全体の SHA-256 を検証してから展開する。
- 展開するのは `createcode*` の実行ファイルだけ。ZIP 内のパスは使わず、ベース名で固定のインストール先へ配置する。
- サイズ上限: マニフェスト 1 MiB、ZIP 512 MiB、実行ファイル 256 MiB。
- GitHub API は `User-Agent` と `Accept: application/vnd.github+json` を送る。

## 置換手順

1. ZIP を一時ファイルへダウンロードし、SHA-256 を照合。
2. `createcode.exe` / `createcode-server.exe` / `createcode-desktop.exe` を一時ファイルへ展開。
3. 既存ファイルを `*.old-<timestamp>` にリネーム。
4. 新しいファイルを元の名前へリネーム。
5. 実行中でないバックアップは削除。実行中のバックアップは次回起動時に `update.CleanupOldBinaries` が削除。

Windows は実行中の EXE を直接上書きできないが、リネームはできるためこの手順で自己更新できる。更新後は再起動が必要。

## リリース

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1 -Version v1.2.3
powershell -NoProfile -ExecutionPolicy Bypass -File scripts/build-release.ps1 -Version v1.2.3 -Publish
```

`cmd/release` が生成・アップロードするもの:

- `createcode_v1.2.3_windows_amd64.zip`（`createcode.exe` + `createcode-server.exe` + docs）
- `createcode_v1.2.3_windows_amd64.zip.sha256`
- `createcode_v1.2.3_update.json`

`-X github.com/nemuio-o/createcode/internal/buildinfo.Version=v1.2.3` も付与するため、CLI とサーバーのバージョンが一致する。

## テスト

```powershell
go test ./internal/update/... ./cmd/release/... 
go test ./cmd/createcode -run 'TestUpdate|TestVersion'
```

カバー:

- SHA-256 不一致の拒否
- チェックサム欠落の拒否
- HTTPS 以外（ループバック以外）の拒否
- 実行中 EXE の退避・置換
- desktop/server 同梱 ZIP の展開
- GitHub Releases のマニフェスト/チェックサム解決
- キャッシュと `--no-cache` 相当の再取得
- BOM 付きマニフェスト

## 既知の制約

- `createcode update` が置き換えるのは ZIP に含まれる実行ファイルだけ。デスクトップの配布 ZIP は別スクリプトで生成する。
- 更新後の自動再起動は行わない。
- GitHub API のレート制限時は `CREATECODE_UPDATE_URL` を使う。
