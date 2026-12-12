# teapot パリティ: バグ修正と機能移植 計画 (2026-10)

## 目的
`akku1139/teapot` の issue（closed 含む 158 件）と createcode を突き合わせた結果に基づき、
(1) createcode に残る同種の欠陥を修正し、(2) teapot にあって createcode にない機能を移植する。

## 非目標
テーママーケット / Discord / マスコット / LSP / `.editorconfig` / 自己更新は今回の対象外。
OS サンドボックスは承認ポリシーの設計変更を伴うため別計画とする。

## Phase 1: セキュリティ・認可（今回）
| # | 内容 | 対象 |
|---|---|---|
| 1 | `POST /api/v1/purge` に admin + Idempotency-Key を要求（全セッション恒久削除の権限欠落） | `cmd/createcode/serve_monitor.go` |
| 2 | `POST /api/v1/sessions/import-all` に admin + Idempotency-Key、詳細エラーを秘匿 | `cmd/createcode/serve_lifecycle.go` |
| 3 | Cookie 認証時は Origin の host:port 完全一致を要求（loopback のポート不問を廃止。Bearer 認証は従来どおり） | `cmd/createcode/serve.go` |
| 4 | `checkpoint.Revert` に root 内包検証を追加（`..` による任意書き込みの sink 側防御） | `internal/checkpoint/checkpoint.go` |

## Phase 2: 実行整合性（今回の一部 + 次回）
- (済 051de4d) `/prompt` の `ClaimJobByID` 結果を検査し、drain と二重実行しない
- (済 051de4d) メッセージ編集の検証（`tool` ロール拒否・空文字拒否・404 マッピング）
- (済 051de4d) セッション単位の実行ロック（sync/async/queue で `execute` 全体を保持）と 409 応答
- (済 f9bec41) stop の実効化: `StopRequested` のポーリング、`pending` の取消、sync/async/queue run の live 登録
- (済 f9bec41) job の lease 化（claim で lease 取得、`FinishJob` で解放、`FailStaleRunningJobs` は失効 lease のみ対象）
- (済 f9bec41) セッション削除時の live run ガード（409）。purge は経過時刻ベースのため対象外、checkpoints の同一トランザクション削除は未対応

## Phase 3: 機能移植
- 3A pending メッセージキュー（取消含む）と「過去メッセージ編集 → 分岐再送」
- 3B サブエージェント UI（実行ツリー・件数・展開・idle 通知）
- 3C 添付 UI（既存 `/api/v1/attachments/render` を利用）
- 3D reasoning 折り畳み表示・bash 実行時間の返却
- 3E 仮想スクロール、ターミナル jump-to-present、セッションのフォルダ/ピン留め/タイトル自動生成

### Phase 3 実装状況（2026-10-23 時点）
- 3A: 実装済み（`54313db` キュー、`9fe0a0e` キュー E2E）。過去メッセージ編集は最新 user プロンプトの再送（分岐相当）に留める。履歴 truncate API が無く、履歴そのものの書き換えは対象外。
- 3B: リリース対象外。サーバーにサブエージェントの実行状態を公開する HTTP エンドポイントが無く、UI だけ作ると常に空のツリーになる。移植には実行モデルの変更が必要なため別計画とする。
- 3C: 実装済み（`5df6ac9`）。実ブラウザで添付の正常系と脱出拒否エラーを確認。
- 3D: 表示側は無効化（実装不能）。プロバイダは `Chat`/`ChatWithOptions` の非ストリーミング経路のみを使用し、`ChatStream` は本番未使用（`internal/provider/stream.go`）。`ChatDelta` に reasoning フィールドが無く、`tool` イベントの emit 経路も無いため、reasoning 折り畳みと bash 実行時間の返却は信号が存在しない。`ActivityStream` の `tool` 表示は現状のまま（イベントが来れば表示される）。
- 3E: 実装済み（`610d84b`）。ピン留め（`PATCH /sessions/{id}` + `If-Match`）・仮想スクロール（`content-visibility: auto`）・タイトル自動生成（初回プロンプトの先頭行 60 文字、タイトルが空のときのみ。`execute` 経由の全プロンプト経路に適用）。フォルダ分類とターミナル jump-to-present は未実装（別 UI 面のため今回のスコープ外）。

### ループログ（リリースまでループ）
- 2026-10-23: 3E の実装を codex CLI に委譲。初回 diff で `PATCH` に `If-Match` が無く 428 になったため、GET で ETag を取得して付与する形に修正。`tsc`/`build` は EXIT=0。
- 2026-10-23: Playwright（headless Firefox）でピン操作を実機確認。`Pinned` グループの出現と `Unpin` ラベルへの変化を確認。MCP の Firefox が断続的に起動失敗するため、リロード永続の確認は Chromium 側で代替する。
- 2026-10-23: タイトル自動生成はユニットテスト（`deriveTitleFromPrompt` / `autoTitleSession`）に加え、実サーバーへの `/api/v1/prompt` POST で title が設定されることを確認（モデル呼び出しはダミーで 502、タイトル設定は成功）。
- 2026-10-23: 再起動スクリプトのゾンビポート対策。ポート解放待ちに失敗したら起動せず `exit 4`、起動後は「起動時刻以降の新規リスナ + `/config` 200」の一致でのみ成功とする。盲目的リトライは削除。実再起動はユーザー確認後に行う。


### Phase 3 実装状況（2026-10-23）
- 3A: 実装済み（`54313db` キュー、`9fe0a0e` キュー E2E）。過去メッセージ編集は最新 user プロンプトの再送（分岐相当）に留める。履歴 truncate API が無いため履歴自体の書き換えは対象外。
- 3B: リリース対象外。サーバーにサブエージェントの実行状態を公開する HTTP エンドポイントが無く、UI のみ移植すると常に空になる。実行モデルの変更が必要なため別計画。
- 3C: 実装済み（`5df6ac9`）。実ブラウザで添付の正常系と脱出拒否エラーを確認。
- 3D: 表示側は無効化（実装不能）。プロバイダは非ストリーミングの `Chat`/`ChatWithOptions` のみを使用し `ChatStream` は本番未使用。`ChatDelta` に reasoning が無く `tool` イベントの emit 経路も無いため、reasoning 折り畳みと bash 実行時間の返却は信号が存在しない。`ActivityStream` の `tool` 表示は現状のまま。
- 3E: 実装済み（`610d84b` ピン・仮想スクロール、以降のコミットでタイトル自動生成）。ピンは `PATCH /sessions/{id}` + `If-Match`。仮想スクロールは `content-visibility: auto`。タイトルは初回プロンプト先頭行 60 文字を、タイトルが空のときのみ設定（`execute` を通る全プロンプト経路）。フォルダ分類とターミナル jump-to-present は別 UI 面のため今回のスコープ外。

### ループログ（リリースまでループ）
- 2026-10-23: 3E を codex CLI に委譲。初回 diff は `PATCH` に `If-Match` が無く 428 になったため、GET で ETag を取得して付与する形に修正。`tsc`/`build` は EXIT=0。
- 2026-10-23: Playwright（headless Firefox）でピン操作を実機確認。`Pinned` グループの出現と `Unpin` ラベルへの変化を確認。MCP の Firefox が断続的に起動失敗するため、リロード永続の確認は Chromium で代替する。
- 2026-10-23: タイトル自動生成はユニットテスト（`deriveTitleFromPrompt` / `autoTitleSession`）に加え、実サーバーへの `/api/v1/prompt` POST で title が設定されることを確認（モデル呼び出しはダミーで 502、タイトル設定は成功）。
- 2026-10-23: 再起動スクリプトのゾンビポート対策。ポート解放待ちに失敗したら起動せず `exit 4`、起動後は「起動時刻以降の新規リスナ + `/config` 200」の一致でのみ成功とする。盲目的リトライは削除。実再起動はユーザー確認後。

## Phase 3 実装状況 (2026-10-23)
- 3A: 済 (54313db, 9fe0a0e)。履歴 truncate API が無いため、過去メッセージ編集は最新 user プロンプトの再送（分岐相当）に留める。
- 3B: 無効化。実行ツリーを返す HTTP エンドポイントがサーバーに無く、UI だけでは表示するデータが存在しない。サーバー側の実行ツリー導入と同時に実装する。
- 3C: 済 (5df6ac9)。
- 3D: 無効化。provider は非ストリーミング `Chat`/`ChatWithOptions` のみで（`ChatStream` は未使用）、`ChatDelta` に reasoning フィールドが無く `tool` イベントの emit 経路も無い。表示する信号が存在しない。
- 3E: 済 (610d84b)。ピン留め + 仮想スクロール + タイトル自動生成（初回プロンプト先頭行 60 文字、タイトル未設定時のみ。`execute` 経由の全プロンプト経路に適用）。フォルダ分類とターミナル jump-to-present は対象外。

### ループログ
- 完了基準: 実装 + 型チェック + ビルド + 実アプリ検証。不能項目は根拠付きで無効化。
- 3E は codex CLI に委譲。初回 diff は PATCH に `If-Match` を送らず 428 → GET で ETag を取得する修正を適用。tsc/build EXIT=0、ブラウザで Pin → Pinned グループ表示を確認。
- タイトル自動生成はユニットテストに加え、実サーバーで空タイトルのセッションにプロンプトを送り、モデル呼び出しが 502 でもタイトルが設定されることを実測。
- 再起動スクリプトは stale socket が `/config` 200 を返す問題に対し、ポート解放待ち失敗で `exit 4`、起動後は「起動時刻以降の新規リスナ + `/config` 200」のみ成功とする同一性検証へ変更。盲目的リトライを削除。実再起動は未実施。

## Check
- `go build ./...`
- `go test ./internal/checkpoint ./internal/session ./cmd/createcode`
- 各修正に回帰テストを追加（Origin の非 Bearer 別ポート拒否、purge/import の 403、Revert の脱出拒否、edit の 400/404）
- UI 変更時は実ブラウザ（playwright の headless Firefox）で確認

## リスク
- Origin 厳格化は Vite dev（別ポート・Cookie 認証）を壊し得る。Bearer 利用と本番同一オリジンは影響なし。dev は Bearer 前提とする。
- 実行ロックは長時間プロンプトで 2 本目を 409 にする仕様変更。UI 側の表示を合わせる。
