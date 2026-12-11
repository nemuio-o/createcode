# CreateCode — T68「コマンド承認のチェイン回避修正」実装計画

作成: 2026-10-13 / リポジトリ: `C:\src\createcode`
対象: ID95 の T61 実装に対するレビュー [P1]（コマンド単位承認のチェイン回避）

## 0. 背景

レビュー（b5a6e56 時点）で、T61 のコマンド許可の前方一致が**シェル制御演算子を含む連結コマンド**にも
一致し、`allow_cmd = go test *` が `go test ./...; rm -rf /` を自動承認してしまう [P1] が指摘された。

## 1. 目的

前方一致の **allow** パターンは、コマンドにシェル制御演算子（`; | & \` $ < > ( )`・改行）が含まれる
場合は一致させない（fail-closed）。**deny** パターンは従来どおり前方一致を維持し、連結コマンドも
引き続き拒否できるようにする。

## 2. Non-goals

- シェルの完全な構文解析（API 呼び出しは行われない。制御演算子の存在で拒否するだけ）。
- deny パターンの前方一致挙動の変更。
- exact 一致の挙動変更（長さが違えば元々一致しない）。

## 3. 設計（`internal/approval/policy.go`）

- `MatchAllowCommand(pattern, cmd)`: pattern が末尾 `*` のとき、`hasShellControl(cmd)` なら false。
  exact はそのまま。
- `hasShellControl(s)`: `;|&\`$<>()\r\n` のいずれかを含むか。
- `matchAnyAllowCommand` を `Approve` のコマンド許可で使用。`DeniedCall` のコマンド拒否は従来の
  `MatchCommand`（純粋な前方一致/exact）を使い、連結コマンドも拒否できる。

## 4. 変更対象ファイル

- `internal/approval/policy.go`
- `internal/approval/command_policy_test.go`
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestAllowCommandPrefixRejectsChaining`（`;`・`&&`・`|`・バッククォート・`$()`・`>` を
  含む連結は非承認）/ `TestDenyCommandPrefixStillCatchesChaining`（deny は連結も拒否）/
  `TestMatchAllowCommand`。
- 回帰: 既存 `approval` テスト緑。
