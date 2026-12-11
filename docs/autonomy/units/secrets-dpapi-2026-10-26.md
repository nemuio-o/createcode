# RV-09: 秘密ストアの DPAPI 保護（Windows）

日付: 2026-10-26
ブランチ: unit/dpapi（base origin/master）
UI: 変更なし（`desktop/**` は未編集）

## 目的

監査Cの指摘（ネイティブ provider の鍵が平文 JSON + ACL のみ）に対し、Windows では
ユーザー単位の DPAPI（`CryptProtectData` / `CryptUnprotectData`）で秘密ストアを暗号化する。
新しい依存は追加せず、既存の `golang.org/x/sys/windows` を使う。

## 保存形式

`~/.createcode/secrets.json`（`CREATECODE_SECRETS` で上書き可）は v2 形式で保存する。

```json
{
  "v": 2,
  "entries": {
    "api_key": { "dpapi": "<base64 ciphertext>" }
  }
}
```

- Windows: DPAPI（ユーザー単位、`CRYPTPROTECT_UI_FORBIDDEN`）で暗号化したバイト列を base64 で保持。
- 他OS: `dpapiProtect` / `dpapiUnprotect` は no-op（バイト列をそのまま返す）。形式は v2 のままで、
  base64 化のみ行う。暗号化は Windows 限定である。
- 既存の 0600 と Windows ACL 制限（`icacls`）は従来どおり継続する。

## 移行手順

1. 旧形式（`{"name":"value"}` の平文 JSON）は読み込み時にそのまま受理する。
2. 次に書き込みが発生した時点で v2 へ自動移行する。
3. 移行前に既存ファイルを `secrets.json.bak` としてコピーし、ACL を制限する。
4. `.bak` は平文のままなので、内容を確認した後に削除する運用とする。

## 復号失敗時の挙動

- 復号できない項目（別ユーザー・別マシン・破損）は、その項目だけ「利用不可」とする。
- `LoadSecrets` / `GetSecret` は利用不可の項目を値なしとして扱い、他の項目は正常に返す。
- `ListSecrets` は `Unreadable` を立てて名前を返し、値は返さない。
- `auth list` は `name = unreadable` と表示する（値を出さない）。
- 利用不可の項目の暗号文は、次回書き込み時もそのまま保持する（勝手に消さない）。
- 監査ログ（`~/.createcode/audit/secrets.log`、`CREATECODE_SECRETS_LOG` で上書き可）に
  `unreadable` を 1 行記録する。値・平文は記録しない。
- 暗号化成功時は `encrypt`、移行時は `migrate`、暗号化失敗時は `encrypt_failed` を
  それぞれ 1 行記録する（いずれも値を含めない）。

## 変更ファイル

- `internal/config/secrets.go`
  - v2 エンベロープの読み書き、旧形式の受理と移行、`.bak` 作成、項目単位の復号失敗処理
  - `ListSecrets` / `SecretEntry` を追加
  - 利用不可の暗号文を書き込み時に保持
- `internal/config/dpapi_windows.go`（新規、`//go:build windows`）
  - `windows.CryptProtectData` / `windows.CryptUnprotectData` のラッパー
  - `windows.LocalFree` で戻りバッファを解放
- `internal/config/dpapi_other.go`（新規、`//go:build !windows`）
  - no-op 実装
- `internal/config/secrets_audit.go`（新規）
  - 値を持たない JSONL 監査ログ（encrypt / migrate / unreadable / encrypt_failed）
- `cmd/createcode/auth.go`
  - `auth list` を `ListSecrets` に切り替え、`unreadable` を表示
- `cmd/createcode/main.go`
  - ヘルプに `CREATECODE_SECRETS` / `CREATECODE_SECRETS_LOG` を追記
- テスト
  - `internal/config/secrets_test.go`: 暗号化保存、旧形式移行 + `.bak`、復号失敗時の部分継続、
    利用不可項目の保持、監査ログに値が出ないこと
  - `internal/config/dpapi_windows_test.go`: DPAPI の暗号化→復号往復、破損暗号文の拒否
  - `internal/config/dpapi_other_test.go`: 他OSの no-op 往復
  - `cmd/createcode/auth_test.go`: `auth list` のマスクと `unreadable` 表示

## 検証

```
gofmt -l <変更ファイル>
（空）

go vet ./...
（0、エラーなし）

go test ./internal/config -count=1
ok  github.com/nemuio-o/createcode/internal/config

go test ./cmd/createcode -run 'Auth|Config|Support' -count=1
ok  github.com/nemuio-o/createcode/cmd/createcode

go test ./cmd/createcode -count=1 -timeout=1800s
ok  github.com/nemuio-o/createcode/cmd/createcode  476.884s
```

## 残る制約

- 非 Windows では暗号化されない（no-op、base64 のみ）。DPAPI は Windows 専用。
- DPAPI の復号は同一ユーザー・同一マシン（同一資格情報）に依存する。別ユーザー/別マシンでは
  `unreadable` になるのが正しい動作。
- 移行時の `.bak` は移行前の平文を含む。確認後に削除する必要がある。
- 破損したエントリ（DPAPI 値を含まないもの）は読み込み時に利用不可とし、次回書き込みでは
  保持できない場合がある（暗号文が存在する場合は保持する）。
