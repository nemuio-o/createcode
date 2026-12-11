# RM-P2: GitHub Releases 配布（2026-10-26）

## 単位

- Worktree: `C:\src\cc-nonui\release`
- Branch: `unit/release`
- Base / HEAD at start: `f181bc2` (`origin/master`)
- 目的: D6（GitHub Releases のみ、署名なし、SHA-256 必須）に沿った
  リリース生成コマンドと手順を追加する。

## 変更ファイル

- `cmd/release/main.go`（新規）: `-version` / `-out` / `-publish` / `-notes`。
  Windows x64 の exe、zip、`.sha256`、`update.json` を生成し、zip を開き直して
  SHA-256 と exe 内容を検証する。`-publish` 時のみ `gh release create`。
- `cmd/release/main_test.go`（新規）: 一時ディレクトリでの生成、zip 内容、
  マニフェストの SHA-256 一致、`-publish` 無しで gh を呼ばないこと、
  `-publish` 時に gh を呼ぶこと、gh 不在、バージョン不正、CHANGELOG 不在、
  notes 不在、検証失敗をテストする。ネットワークは使わない。
- `scripts/build-release.ps1`: `cmd/release` を呼ぶ薄いラッパへ置換。
  引数は `-Version` / `-OutDir` / `-Publish` / `-Notes` のみ。
- `docs/archive/createcode-release-process-2026-10-26.md`（新規）: 生成、確認、
  公開、update.json の配布、失敗時の戻し方、署名なしの注意。
- `docs/autonomy/decisions/D6-distribution-2026-10-26.md`（新規）: 決定、
  根拠、見送った選択肢、影響。
- `docs/archive/createcode-release-build-2026-10.md`: 旧スクリプト説明を現行手順への
  案内に置換。
- `docs/autonomy/units/release-github-2026-10-26.md`（本ファイル）。

`cmd/createcode` と `desktop/**` は変更していない。外部依存の追加は無い。

## 生成物（実測）

`go run ./cmd/release -version v0.0.0-unit -out <temp>\release-github-verify
-notes <temp>\release-github-notes.md` を実行した。出力先はリポジトリ外で、
コミットには含めない。

| ファイル | サイズ (bytes) | SHA-256 |
| --- | ---: | --- |
| `createcode_v0.0.0-unit_windows_amd64.exe` | 16,915,968 | （zip 内に格納） |
| `createcode_v0.0.0-unit_windows_amd64.zip` | 7,424,187 | `e13e1e8b454104b0fdb4c05ade22560f4343f1ac71cd1e3a46f8d2fe5bcbde69` |
| `createcode_v0.0.0-unit_windows_amd64.zip.sha256` | 107 | 上記 zip のハッシュを `<hex>  <file>` 形式で記録 |
| `createcode_v0.0.0-unit_update.json` | 382 | 上記 zip のハッシュを `sha256` に記録 |

zip の内容（順序どおり）:

| エントリ | サイズ (bytes) |
| --- | ---: |
| `createcode_v0.0.0-unit_windows_amd64.exe` | 16,915,968 |
| `README.md` | 5,980 |
| `LICENSE` | 785 |
| `CHANGELOG.md` | 2,587 |

`CHANGELOG.md` は存在するため含まれた。存在しない場合は zip に加えない
（テスト `TestRunGeneratesArtifactsWithoutChangelog` で確認）。

`createcode_v0.0.0-unit_windows_amd64.exe version --json` の出力:

```json
{"version":"v0.0.0-unit","commit":"f181bc2","date":"2026-10-25T02:52:04Z"}
```

## マニフェスト例（実測）

```json
{
  "version": "v0.0.0-unit",
  "url": "https://github.com/nemuio-o/createcode/releases/download/v0.0.0-unit/createcode_v0.0.0-unit_windows_amd64.zip",
  "notes": "RM-P2 verification build. Distribution: GitHub Releases only. Unsigned; verify the SHA-256.\n",
  "publishedAt": "2026-10-25T02:52:15Z",
  "sha256": "e13e1e8b454104b0fdb4c05ade22560f4343f1ac71cd1e3a46f8d2fe5bcbde69"
}
```

`.sha256` の内容:

```text
e13e1e8b454104b0fdb4c05ade22560f4343f1ac71cd1e3a46f8d2fe5bcbde69  createcode_v0.0.0-unit_windows_amd64.zip
```

## 検証

| コマンド | 結果 |
| --- | --- |
| `gofmt -l cmd/release/main.go cmd/release/main_test.go` | 出力なし（exit 0） |
| `go vet ./...` | 出力なし（exit 0） |
| `go test ./cmd/release -count=1 -timeout=1800s` | `ok github.com/nemuio-o/createcode/cmd/release 1.532s` |
| `go test ./internal/update -count=1 -timeout=1800s` | `ok github.com/nemuio-o/createcode/internal/update 2.205s` |
| `go run ./cmd/release -version v0.0.0-unit -out <temp> -notes <temp>\notes.md` | exit 0。上記生成物。マニフェストと zip のハッシュ一致をコマンド内で確認 |
| `powershell -NoProfile -ExecutionPolicy Bypass -File scripts\build-release.ps1 -Version v0.0.0-wrapper -OutDir <temp>\release-github-wrapper` | exit 0。ラッパ経由でも生成・検証が成功 |
| 変更ファイルの BOM / CRLF 検査 | すべて `bom=False crlf=False` |

`cmd/release` のテストはすべて pass（8 テスト、`TestRunRejectsInvalidVersion`
の 6 サブケースを含む）。`-publish` 無しの生成テストでは `LookPath` と
`RunCommand` が panic する関数を注入し、gh を呼ばないことを確認した。
`-publish` 時のテストは記録用の偽コマンドで引数を検証し、実際の
`gh release create` は実行していない。

## 残る制約

- 実際の GitHub Release は作成していない。`gh` の実認証・実アップロード・
  リリースページの表示は未検証。
- 署名はしない（D6）。SmartScreen の警告表示と回避手順は実機未確認。
- `update.json` を固定 URL へ配置する運用と、`CREATECODE_UPDATE_URL` 経由の
  更新確認は未検証。マニフェストの形は `internal/update.Manifest` と同一。
- 自動ダウンロード・自動適用・ロールバックは対象外。
- winget / scoop / MSI / MSIX / 企業配布は対象外。
- `cmd/createcode` は変更していないため、その全テストは本単位では実行して
  いない（`go vet ./...` と `go test ./internal/update` は実行済み）。
- zip の再現性（同一入力から同一バイト列）は保証しない。タイムスタンプや
  git commit に依存する。
- 公開済みタグの付け替えは禁止。誤公開時は削除して新しいバージョンを作る。
