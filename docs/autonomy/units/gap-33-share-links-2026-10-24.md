# GAP-33: 共有リンク

作業日: 2026-10-25
ブランチ: `unit/share`
ベース: `1debdf8`

## 目的

セッション（会話と差分サマリ）を読み取り専用の共有リンクとして配布できるようにする。
スナップショットはローカルに保存し、トークンを知る相手だけが公開 URL から参照できる。
UI は変更しない。

## 変更ファイル

- `internal/share/share.go` (新規): スナップショットの作成・取得・一覧・失効、TTL、トークン生成
- `internal/share/mask.go` (新規): 秘密情報のマスク
- `internal/share/render.go` (新規): Markdown レンダリング
- `internal/share/share_test.go` (新規): 作成/取得、期限切れ、失効、マスク、不正トークン、一覧、TTL
- `cmd/createcode/serve_share.go` (新規): `/share/{token}`、`/api/v1/shares` 系ハンドラ
- `cmd/createcode/serve_share_test.go` (新規): HTTP の作成→取得（md/json）、410、404、スコープ、一覧
- `cmd/createcode/share.go` (新規): `share create|list|revoke`
- `cmd/createcode/serve.go` (変更): 共有ストア、ルート登録、公開パスの認可除外
- `cmd/createcode/main.go` (変更): `share` サブコマンドと usage
- `docs/autonomy/units/gap-33-share-links-2026-10-24.md` (新規): 本ファイル

## コマンドと結果

```
gofmt -l <変更した Go ファイル>
```
結果: 出力なし。

```
go vet ./...
```
結果: 出力なし（exit 0）。

```
go test ./internal/share -count=1
```
結果: `ok github.com/nemuio-o/createcode/internal/share`

```
go test ./cmd/createcode -count=1 -timeout=900s
```
結果: `ok github.com/nemuio-o/createcode/cmd/createcode`（約 298 秒）

```
go test ./internal/... -count=1 -timeout=900s
```
結果: 全パッケージ `ok`（`internal/share` を含む）

```
go test ./cmd/createcode -run "TestServeShare" -count=1 -timeout=300s
```
結果: `ok github.com/nemuio-o/createcode/cmd/createcode`

## セキュリティ判断

### トークン

- `crypto/rand` で 32 バイト（256 bit）を生成し、base32（padding なし、52 文字）で表現する。
- 推測不能な capability token とし、ファイル名に使う前に形式（52 文字の base32）を検証する。
- 公開パスは `/share/<1 セグメント>` のみを認可免除にする。`/share/../...` のような複数セグメントや
  バックスラッシュを含むパスは公開扱いにしない。
- スナップショットは `~/.createcode/shares/<token>.json`（`CREATECODE_SHARES_DIR` で上書き可）。
  ディレクトリ 0700、ファイル 0600、一時ファイル + rename で書き込む。

### 期限

- 既定 7 日、最大 30 日。`--ttl` / HTTP の `ttl` は `7d`・`168h` のような形式を受け付ける。
- 期限切れの取得はファイルを削除して `ErrExpired` を返し、HTTP では 410。
- 一覧取得時にも期限切れを削除する（定期スイープは未実装）。
- 失効は即時削除。削除後の取得は 404。

### マスク

- 既存の `session.Redact`（既知の API キー形状、Bearer、`key=value`）を適用する。
- 追加で、キー名が `*_KEY` / `*-KEY` / `KEY`、または `TOKEN`・`PASSWORD`・`PASSWD`・`SECRET`・
  `Authorization` を含む代入・ヘッダを値ごと `[REDACTED]` にする。
- スナップショットには role・text・tool 名のみを保存し、tool の引数やセッションの CWD は保存しない。
- 会話本文・タイトルにマスクを適用してから保存する。

### 認可

- `/share/{token}` はトークン自体を capability とする公開読み取り（Bearer 不要）。
- `/api/v1/shares` は既存スコープに従う（GET=read、POST/DELETE=write）。
- スナップショット作成前に一時セッションの所有権を既存の `apiSubjectOwnsTemporarySession` で確認する。

## 未実装

- HTML の共有ページ（仕様どおり Markdown と JSON の 2 形式のみ）。
- 差分の追加/削除行数（現状は変更ファイルとステータスのみ）。
- 期限切れファイルの定期スイープ（Get/List 時の掃除のみ）。
- 共有の所有者メタデータと主体別一覧（一覧は read スコープで全共有を返す。既存のセッション一覧と
  同じ可視性の方針）。
- UI への共有ボタン（本単位では UI 編集禁止）。

## 次の一手

- UI 側から `POST /api/v1/shares` を呼ぶ導線を別単位で追加する。
- 共有一覧に作成主体を持たせ、非 admin は自分の共有だけを返す。
- 期限切れ掃除を serve のバックグラウンド処理に追加する。
- 差分サマリに追加/削除行数を含める。
