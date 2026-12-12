# CreateCode — T65「ユーザー認証・ローカルAPI保護（設定解決）」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID103（ユーザー認証・ローカルAPI保護, F0, P0, MVP必須, partial）

## 0. 背景

`serve` のローカル HTTP API を保護するトークン／認証フラグを解決する口が `config` に無い。鍵は env のみ
という方針（T58 で設定ファイルへの保存を拒否）と整合させる必要がある（ID103 partial）。

## 1. 目的

`internal/config.Config` に serve 認証の設定解決を追加する。認証有効化フラグ（`serve.auth` / env）と、
env のみから読むベアラトークン（`CREATECODE_SERVE_TOKEN`）を解決し、定数時間比較の照合ヘルパを提供する。

## 2. Non-goals

- `cmd/createcode/serve.go` のミドルウェア配線・401 応答（integrator 所有）。
- トークン発行・UI（ローカル用途はユーザー設定のトークン）。
- 設定ファイルへのトークン保存（T58 で拒否済み。env のみ）。

## 3. 設計（`internal/config/config.go`）

- `Config.ServeAuth bool`（`serve.auth` プロファイルキー／env `CREATECODE_SERVE_AUTH`、真偽値は
  `1/true/yes/on`）。
- `Config.ServeToken string`（env `CREATECODE_SERVE_TOKEN` のみ。ファイル値は無視）。
- `(Config).AuthEnabled() bool` = `ServeAuth || ServeToken != ""`。
- `(Config).TokenMatches(got string) bool` = `crypto/subtle.ConstantTimeCompare`（トークン未設定なら false）。
- `truthy(s)` ヘルパ。

## 4. 変更対象ファイル

- `internal/config/config.go`
- `internal/config/serve_auth_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestServeTokenEnvOnly`（ファイル値無視・env 反映）/ `TestServeAuthEnabled`（既定無効・
  `serve.auth` と token で有効）/ `TestTokenMatches`（一致・不一致・空）。
- 回帰: 既存 `config` テスト緑。
