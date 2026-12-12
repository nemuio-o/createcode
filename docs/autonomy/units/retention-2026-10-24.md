# Unit 保守: 保存物の掃除（bgjobs / shares / knowledge / audit / update cache）

- ブランチ: `unit/retention`（base `origin/master` = `6618b21`）
- 対象: `internal/retention`（新規）、CLI `housekeep`、serve `POST /api/v1/housekeeping`、テスト、本記録
- 非対象: `desktop/**`、UI ドキュメント

## 目的

各ユニットが残したローカル保存物の肥大を、データを壊さない範囲で手動掃除できるようにする。起動時の自動削除は行わず、CLI と明示的な API 呼び出しだけを入口にする。削除はゴミ箱ではなく直接削除であり、`--yes` または API の明示的な実行が必須。`dry-run` は対象とサイズだけを返し、ファイルを変更しない。

## 方針表

| 対象 | パス | 既定 | 選別 | 保護 |
|---|---|---|---|---|
| bgjobs | `~/.createcode/bgjobs/<id>/` | 7日 / 200件 | 終了済みのみ。古いもの、件数超過の古いもの | `meta.json` の `status` が `running` または不明なら触らない。status が無い場合は `exit.json` の終了 status のみ採用。終了時刻が無いものはスキップ |
| shares | `~/.createcode/shares/<token>.json` | 期限のみ | `expires_at` / `expiresAt` が現在以前 | 期限不明・不正 JSON・非 JSON はスキップ |
| knowledge | `~/.createcode/knowledge/<hash>/index.json` | 30日 | `updated_at` / `updatedAt` が cutoff 以前。件数上限も任意で適用 | 索引が無い・壊れている・時刻不明はスキップ |
| audit | `~/.createcode/audit/*.log` | 30日 / 10MB | age 超過は削除。現行ログがサイズ超過なら `.1` へローテーション | 非ログ・ディレクトリ・シンボリックリンクは対象外 |
| update cache | `~/.createcode/update-cache.json` | 24時間 TTL | `expiresAt` が過ぎたもの、または `fetchedAt` + TTL が過ぎたもの | 時刻不明・不正 JSON はスキップ |

- `Policy{MaxAgeDays, MaxItems, MaxBytes}` を対象ごとに渡す。`0` はその条件を無効にする。
- `Sweeper.SweepAll` は上記 5 対象を順に処理する。1 ファイルの削除失敗は `Report.Entries[].Error` と `Report.Failed` に残し、残りを続行する（部分成功）。
- `dry-run` は `Entry.Action` と `Report.Bytes` を返すが、`Removed`、`Deleted`、`Rotated` は増やさない。
- 実行中プロセスは kill しない。bgjobs は status と exit 記録だけで判定する。

## 変更ファイル

- `internal/retention/retention.go`（新規）: `Policy`、`Policies`、`Roots`、`Sweeper`、`Report`、`SweepAll`
- `internal/retention/bgjobs.go`（新規）: bgjobs の選別と実行中保護
- `internal/retention/shares.go`（新規）: 期限切れ共有の選別
- `internal/retention/knowledge.go`（新規）: 最終更新の古い索引の選別
- `internal/retention/audit.go`（新規）: 監査ログの age 削除とサイズローテーション
- `internal/retention/updatecache.go`（新規）: 更新キャッシュの TTL 判定
- `internal/retention/retention_test.go`（新規）: 選別、dry-run、部分失敗、不明エントリのテスト
- `cmd/createcode/housekeep.go`（新規）: `createcode housekeep [--dry-run] [--yes]`
- `cmd/createcode/housekeep_test.go`（新規）: `--yes` 必須、dry-run 非削除、実削除
- `cmd/createcode/serve_housekeeping.go`（新規）: `POST /api/v1/housekeeping`
- `cmd/createcode/serve_housekeeping_test.go`（新規）: write scope、dry-run、実削除、GET 405
- `cmd/createcode/main.go`: コマンド登録と usage
- `cmd/createcode/serve.go`: ルート登録とテスト用 root フィールド
- `internal/apiroutes/routes.go`: ルート表
- `docs/openapi.json`: API 仕様
- 本記録

## 実行したコマンドと結果

作業ツリー: Windows amd64、Go 1.27.0。

| コマンド | exit | 要点 |
|---|---|---|
| `gofmt -l internal/retention cmd/createcode/housekeep.go cmd/createcode/housekeep_test.go cmd/createcode/serve_housekeeping.go cmd/createcode/serve_housekeeping_test.go cmd/createcode/main.go cmd/createcode/serve.go internal/apiroutes/routes.go` | 0 | 出力なし |
| `go vet ./...` | 0 | 出力なし |
| `go test ./internal/retention ./cmd/createcode -count=1 -timeout=900s` | 0 | `internal/retention` 0.947s、`cmd/createcode` 394.674s |
| `go test ./cmd/createcode -run 'TestOpenAPISync\|TestRouteTableMatchesRegistration\|TestHousekeepingEndpoint' -count=1 -timeout=300s` | 0 | ルート表・OpenAPI・API テスト一致 |
| `git diff --check` | 0 | 空白エラーなし（autocrlf の LF→CRLF 警告のみ） |

新規ファイルは LF・BOM なし。テストはすべて `t.TempDir()` 配下で、実ホームの保存物は削除していない。`cmd/createcode` の CLI テストだけは `USERPROFILE` / `HOME` を一時ディレクトリへ向け、その配下の `~/.createcode` を対象にした。

## 危険側の判断（実行中を消さない根拠）

- bgjobs は `meta.json` の `status` を最優先する。実装済み bgjob の `meta.json` には status が無いため、その場合は `exit.json` の `status` だけを終了判定に使う。`exit.json` が無い、status が `running`、未知の status、JSON 破損、時刻不明のいずれも削除候補にしない。したがって、起動中・終了直後で `exit.json` 未作成・孤児のジョブは残る。
- 件数上限は「終了済み」だけを数える。実行中や不明のジョブが上限を消費して別の終了済みジョブを押し出すことはない。
- shares は期限が明示され、現在時刻が期限以上のものだけを削除する。期限が読めないファイルは残す。
- knowledge は `index.json` の最終更新時刻だけを根拠にする。索引が壊れている、時刻が無い、未知形式なら残す。
- audit は age 超過の削除を先に判定し、古いログをローテーションで `.1` に作り直してから直ちに消す、という無駄な破壊を避ける。サイズ超過のローテーションは現行ログだけを対象にし、既存 `.1` は置き換える。
- update cache は明示的な期限、または `fetchedAt` + 24 時間だけを根拠にする。読めない JSON は残す。
- すべての対象でシンボリックリンクを対象外にし、ルート直下の列挙結果だけを使う。他プロセスの kill は行わない。
- CLI は `--yes` が無い場合、一覧を出したうえでエラーにする。`--dry-run` は一覧だけを出して成功する。serve は起動時に自動実行しない。

## 未実装・既知の制約

- 方針を CLI/API から変更する導線は無い。既定値はコード固定（bgjobs 7日/200件、shares 期限のみ、knowledge 30日、audit 30日/10MB、update cache 24時間）。
- shares と audit の `MaxItems` は現在使っていない。件数上限は bgjobs と knowledge のみ。
- knowledge の「参照されない」は `index.json` の `updated_at` を最終使用の代理にしている。実プロジェクトの存在確認や使用中ロックの確認はしない。
- update cache の TTL は 24 時間固定で、`CREATECODE_UPDATE_TTL_HOURS` などの個別設定には追従しない。キャッシュ側に明示期限があればそちらを優先する。
- bgjobs は `exit.json` も `meta.status` も無い孤児を永久に残す。安全側の既知の制約。
- 監査ログのローテーションは 1 世代（`.1`）のみ。`.log.N` の古いものは age で削除するが、新しい `.log.N` は残る。
- 削除はゴミ箱を使わない直接削除で、復元できない。API は write scope だけで許可され、管理者専用ではない。
- 同時に別プロセスが書き込み中のファイルでも、選別後に状態が変わった場合は削除・ローテーションを試みる。失敗は部分成功レポートに残るが、ファイルロックの待機や再試行はしない。
- UI からの導線、定期実行、起動時実行、削除前のバックアップは未実装。
