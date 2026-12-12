# retention / config のレビュー指摘修正（2026-10-25）

出典: `review2-2026-10-25.md`（retention = 重大、config = 中）。

## 1. retention 重大指摘の修正
- **R-1** `CREATECODE_APPROVAL_LOG` から `filepath.Dir` を監査ルートにしていたため、同一ディレクトリの無関係な
  `*.log` / `*.log.N` まで年齢削除・ローテート対象になり得た
  → `Roots.AuditBase` を追加。監査ログの**ベース名**（既定 `approvals.log`、上書き時はその basename）に一致する
  ファイルとその数値ローテーションのみを対象にする。`AuditBase` が空なら何も削除しない（fail-closed）。
- **R-2** 稼働中の current ログも年齢削除の対象だった
  → current（`name == AuditBase`）は年齢削除しない。サイズ超過時のローテーション（`.1`）のみ許可。

## 2. config 中指摘の修正（O-1 の残存経路 3）
- プロジェクト設定の `env.CREATECODE_TRUSTED_HOSTS` / `env.CREATECODE_ALLOW_ENV` が子プロセスへ渡り、
  信頼先・許可 env を差し替えられ得た
  → `ResolveEnvFor` で `CREATECODE_*` を子プロセス環境から除外（`childEnvBlocked`）。他ツールの env は従来どおり。

## 変更ファイル
- `internal/retention/retention.go`（`AuditBase`, 既定名）, `internal/retention/audit.go`（名前一致・current 保護）
- `internal/retention/retention_test.go`（回帰3件 + 既存2件を新仕様に更新）
- `internal/config/config.go`（`childEnvBlocked`）, `internal/config/config_test.go`（回帰1件）

## 検証
- `go build ./...` 0 / `go vet ./...` 0
- `go test ./internal/config ./internal/retention -count=1`: ok
- `go test ./cmd/createcode -run 'Housekeep|Config|Support' -count=1`: ok
- 回帰テスト: 無関係ログを消さない / current を消さない / AuditBase の決定 / CREATECODE_* の子環境遮断

## 残る制約
- ループバックは無条件で信頼（ローカルゲートウェイ用途）。プロジェクト設定から loopback を指定した場合の
  ローカルサービス経由の持ち出しは未対策。
- `init` が許可済み env の値をグローバルストアへ保存する挙動は維持（許可リストで制限）。
- O-1 の残存経路 (1) `CREATECODE_SERVE_TOKEN` 等も許可リスト形状を通る点は未対応。
