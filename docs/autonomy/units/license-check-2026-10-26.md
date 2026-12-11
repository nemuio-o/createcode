# 依存ライセンス検査と認証状態の可視化（2026-10-26）

## 1. 依存ライセンス検査
- `scripts/check-licenses.mjs`（Node 24、外部依存なし）:
  - `go list -m -json all` → 各モジュールの `LICENSE*` / `COPYING*` を読み、先頭数行で分類
  - **AGPL/GPL が1件でもあれば exit 1**（proprietary と非両立）
  - MPL は警告（ファイル単位のコピーレフト）、unknown は人の確認を要求
  - `--json` で機械可読
  - 誤検知対策: `*-3RD-PARTY*` / `*NOTICE*` は判定から除外。unknown は「既知ライセンスが1つも無い場合」のみ
  - メインモジュール（自リポジトリ）は集計から除外
- 実測結果（2026-10-26、master 時点）: **25モジュール**
  - MIT=3 / BSD=20 / Apache-2.0=1 / MPL-2.0=1 / AGPL=0 / GPL=0 / unknown=0
  - 警告: `github.com/hashicorp/golang-lru/v2`（MPL-2.0、未改変なら公開義務なし）
  - 結果: **OK（AGPL/GPL なし）**

## 2. 認証状態の可視化
- `cmd/createcode/serve.go`: 最外ミドルウェア `authState` を追加し、全レスポンスに
  `x-createcode-auth: token|none` を付与（`none` は「認証なしで起動中」の明示）
- CORS の公開ヘッダには追加しない（ブラウザから読ませない）
- テスト: `TestAuthStateHeaderReportsTokenState`（token あり/なし）、既存の Origin ガードは非回帰

## 変更ファイル
- `scripts/check-licenses.mjs`（新規）
- `cmd/createcode/serve.go`（ミドルウェア追加）
- `cmd/createcode/serve_auth_state_test.go`（新規）

## 検証
- `go build ./...` 0 / `go vet ./...` 0
- `node scripts/check-licenses.mjs` → exit 0（上記サマリ）
- `go test ./cmd/createcode -run 'AuthStateHeader|OriginGuard'`: ok 10.8s
- `cmd/createcode` 全スイートは統合ゲートで実行

## 残る制約
- 未知ライセンスの自動判定は先頭30行ベース（法的判断ではない）
- ヘッダは「認証の有無」のみ。スコープや有効期限は示さない
