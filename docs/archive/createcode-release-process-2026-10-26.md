# CreateCode GitHub Releases 手順（2026-10-26）

配布は GitHub Releases のみとする（決定 D6）。成果物は Windows x64 の zip と
SHA-256、更新確認用の JSON マニフェスト。署名は行わない。winget / scoop /
MSI / 企業向け配布は対象外。

## 前提

- Go 1.27 以降（`go` が PATH にあること）
- 公開する場合のみ GitHub CLI（`gh`）と `gh auth login` 済みの環境
- リポジトリのルートで作業する
- `-publish` を付けない限りネットワークアクセスは不要

## 1. バージョンを決める

- 形式は `vX.Y.Z`（先頭の `v` は必須）。`v1.2.3-rc.1` のような
  プレリリース表記も使用できる。
- `v` が無い、空、空白を含む、パス区切りを含む値は拒否される。
- 同じタグを再利用しない。公開後に修正が必要なら、まずリリースを削除し、
  修正版を新しいバージョンとして作り直す。

## 2. 成果物を生成する

リポジトリのルートで実行する。

```powershell
go run ./cmd/release -version v1.2.3 -out dist
```

リリースノートをマニフェストへ入れる場合:

```powershell
go run ./cmd/release -version v1.2.3 -out dist -notes .\notes\v1.2.3.md
```

`scripts/build-release.ps1` はこのコマンドを呼ぶ薄いラッパで、引数は
`-Version` / `-OutDir` / `-Publish` / `-Notes` のみ。旧版の
`-SkipFrontend` などとは互換性が無い（フロントエンドはこのコマンドでは
ビルドしない）。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-release.ps1 -Version v1.2.3 -OutDir dist
```

`-out`（スクリプトでは `-OutDir`）が相対パスの場合、リポジトリルート基準で
解決する。`dist/` は `.gitignore` 済み。

Desktop ZIPは次のコマンドで別に生成する。CLIサーバーとWailsアプリを同梱し、
`Start-CreateCode.ps1` がローカルサーバーを起動してアプリ終了時に停止する。
WebView2 RuntimeはWindowsに必要。GitHub ReleaseにはCLI ZIPとDesktop ZIPを
同じバージョンタグのアセットとして添付する。

```powershell
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-desktop-release.ps1 -Version v1.2.3 -OutDir dist
```

公開するCLIのコミットはcleanであること、同じコミットを指すversion tagが
ローカルとoriginの両方に存在することを必須とする。先に検証済みコミットへ
tagを作成・pushしてから `-publish` を使う。存在しないtagをGitHub側で
既定ブランチから自動作成する運用は拒否する。

```powershell
git tag v1.2.3
git push origin v1.2.3
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-release.ps1 -Version v1.2.3 -OutDir dist -Publish
powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-desktop-release.ps1 -Version v1.2.3 -OutDir dist
gh release upload v1.2.3 dist\createcode-desktop-v1.2.3-windows-amd64.zip dist\createcode-desktop-v1.2.3-windows-amd64.zip.sha256
```

生成物:

| ファイル | 内容 |
| --- | --- |
| `createcode_<version>_windows_amd64.exe` | `GOOS=windows GOARCH=amd64 CGO_ENABLED=0` でビルドした実行ファイル |
| `createcode_<version>_windows_amd64.zip` | 上記 exe、`README.md`、`LICENSE`、`CHANGELOG.md`（存在する場合） |
| `createcode_<version>_windows_amd64.zip.sha256` | `<hex>  <zip名>` 形式 |
| `createcode_<version>_update.json` | 更新確認用マニフェスト（下記） |

マニフェストは `internal/update.Manifest` と同じ形:

```json
{
  "version": "v1.2.3",
  "url": "https://github.com/nemuio-o/createcode/releases/download/v1.2.3/createcode_v1.2.3_windows_amd64.zip",
  "notes": "リリースノート本文",
  "publishedAt": "2026-10-26T00:00:00Z",
  "sha256": "<zip の SHA-256（小文字 hex）>"
}
```

生成後、コマンドは zip を開き直して SHA-256 を再計算し、マニフェストの値と
一致することを確認する。zip 内の exe もビルド結果と突き合わせる。不一致なら
非ゼロで終了し、公開には進まない。

## 3. 内容を確認する

```powershell
Get-ChildItem dist
Get-Content dist\createcode_v1.2.3_update.json
Get-FileHash dist\createcode_v1.2.3_windows_amd64.zip -Algorithm SHA256
Get-Content dist\createcode_v1.2.3_windows_amd64.zip.sha256
```

zip の中身を確認する場合:

```powershell
Add-Type -AssemblyName System.IO.Compression.FileSystem
[System.IO.Compression.ZipFile]::OpenRead((Resolve-Path dist\createcode_v1.2.3_windows_amd64.zip)).Entries |
    Select-Object FullName, Length
```

`CreateCode` の exe は署名していない。初回起動時に SmartScreen の警告が
表示されることがある。zip の SHA-256 を配布ページに掲載し、利用者が
`Get-FileHash` または `certutil -hashfile <zip> SHA256` で照合できるようにする。

## 4. GitHub Release を作る

`-publish` を付けると `gh release create` を実行する。`gh` が無い場合は
生成前にエラーで停止する。

```powershell
go run ./cmd/release -version v1.2.3 -out dist -notes .\notes\v1.2.3.md -publish
```

実行されるコマンドの形:

```text
gh release create <tag> <zip> <zip.sha256> --title <tag> [--notes-file <notes> | --notes <text>]
```

`-publish` を付けない場合、ローカル生成のみで `gh` は呼ばない。生成後に
手動で公開する場合:

```powershell
gh release create v1.2.3 `
  dist\createcode_v1.2.3_windows_amd64.zip `
  dist\createcode_v1.2.3_windows_amd64.zip.sha256 `
  --title v1.2.3 `
  --notes-file .\notes\v1.2.3.md
```

## 5. update.json を配る

`createcode_<version>_update.json` を、利用者の `CREATECODE_UPDATE_URL` が
指す安定 URL に配置する。GitHub Release のアセットとして公開する場合:

```powershell
gh release upload v1.2.3 dist\createcode_v1.2.3_update.json
```

アセット URL をそのまま `CREATECODE_UPDATE_URL` に設定してもよいが、次の
リリースで URL が変わる。運用上は固定 URL（自前ホスト、または
`releases/latest/download/update.json` のような固定名）を推奨する。
`update.json` の `url` は zip のダウンロード URL、`sha256` はその zip の
SHA-256 と一致させる。

## 失敗時の戻し方

- ローカル生成のみの失敗: `dist/` の該当バージョンのファイルを削除し、
  修正後に同じコマンドを再実行する。
- 公開前の検証失敗: コマンドが非ゼロで終了する。公開は行われない。
  `dist/` を消して再生成する。
- 公開後に誤りが見つかった場合:
  1. `gh release delete <tag> --yes` でリリースを削除する（タグも消す）。
  2. 必要なら `git tag -d <tag>` と `git push origin :refs/tags/<tag>`。
  3. 修正版を新しいバージョンとして生成・公開する。
  4. 既に配布した `update.json` を新しい内容へ差し替える。
- タグを-force pushして同一バージョンを上書きしない。キャッシュや
  SHA-256 の不一致を招く。

## 対象外

- コード署名（OV / EV / Azure Trusted Signing）
- インストーラ（MSI / MSIX）、winget / scoop への登録
- 企業向けの集中設定・配布
- 自動ダウンロードと自動適用（更新確認と表示のみ）
