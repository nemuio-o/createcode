# UI完成に必要なAPI拡張計画

2026-10-16（2026-10-17実装状況を追記）。状態: N1–N5ユーザー承認済み・実装済み。受け入れ表でブラウザ検証を継続中。承認済みデスクトップ計画の「不足APIは別計画」に対応する。

## 現在ある機能と不足

デスクトップ基盤は既存HTTP/SSEへ接続できる。既存のファイルGET/PUT、ETag、通知既読、コメント追加/削除、Git stage/commitは再利用する。ファイル編集そのもののために新APIは不要。

不足しているのは、ツリー列挙、同時更新の安全な保存、差分コメントの状態/追跡/AI応答、設定の保存、永続Shell、Git履歴/リモート操作/切替保護。新UIでこれらをダミー実装しない。

## 変更対象と段階

既存ファイル編集を優先し、共有する `cmd/createcode/serve.go` と `internal/session/store.go` は直列に編集する。独立したドメイン実装とUIを並列に進め、統合後に全体を検証する。削除なし。コミット/プッシュ/外部公開なし。

| 段階 | 対象ファイル | 変更と契約 | 主な受け入れ条件 |
|---|---|---|---|
| N1 設定とHome | `cmd/createcode/serve.go`、`internal/config/config.go`、`internal/session/messages.go`、`internal/session/store.go`、対応する既存テスト、`desktop/frontend/src/App.tsx`、`api.ts`、`state.ts` | 非秘密UI設定のGET/PUT（ETag）、通知保持日数・Home表示順・復元設定。既読通知のみ既定30日で整理する処理。ニュースは利用者指定フィードのみを設定し、未設定なら明示 | 未読は自動削除しない。タスク履歴/実行ログを削除しない。設定に認証情報を書けない |
| N2 ファイル | `cmd/createcode/serve.go`、ファイルAPI既存テスト、`desktop/frontend/src/App.tsx`、`api.ts`、`styles.css` | ワークスペース内ツリーのページ単位GET追加。既存PUTのETagを利用し、UI側の基点/手元/最新の3者比較で非競合変更だけマージ。行番号・ハイライト・未保存表示・自動/手動保存 | symlinkを含めworkspace外へ出ない。412で未保存を失わない。自動マージ不能は競合箇所のみ確認し、強制保存しない |
| N3 差分コメント | `internal/session/comments.go`、`internal/session/store.go`、`cmd/createcode/serve.go`、対応既存テスト、`desktop/frontend/src/App.tsx`、`api.ts`、`styles.css` | コメントに旧/新行位置・対象コード・基点revision・解決状態・応答runID/応答状態を保持。追加は冪等。解決/再対応付け/応答のみ再試行の経路を追加。既存run送信を使い中央会話へ位置付き内容を保存 | 送信再試行でコメント/AI応答runを二重作成しない。保存成功後の応答失敗は独立表示。位置が不確実なら再確認し、コード変更だけで解決しない |
| N4 Git | `internal/gitops/gitops.go`、`cmd/createcode/serve.go`、対応既存テスト、`desktop/frontend/src/App.tsx`、`api.ts`、`styles.css` | 既存stage/commitを接続。履歴/コミット差分/過去ファイルGET、fetch/pull/push、ブランチ一覧/切替、復元の構造化経路を追加。作業前後の状態を再取得し、影響確認用の状態revisionを要求 | shell文字列連結なし。過去閲覧は作業ツリーを変えない。変更喪失・高リスク操作は影響確認。無断stash/破棄/force禁止。実行中タスクの対象が変わる切替は止める |
| N5 Shell | 新規 `internal/terminal/terminal.go` とOS別実装/テスト、`cmd/createcode/serve.go`、`internal/session/store.go`、`desktop/frontend/src/App.tsx`、`api.ts`、`styles.css` | サーバー所有の端末セッション作成/入力/サイズ/状態/明示終了と出力イベント。Windows ConPTY等のOS機能を使用。端末IDをproject/sessionへ紐付け、画面復帰時に再接続 | 画面の開閉で端末を終了しない。明示停止だけが終了操作。権限・入力長・出力バッファ上限を設ける。サーバー再起動時は失われた実行を復旧済みと偽表示しない |

N1の通知保存処理の実ファイルは `internal/session/messages.go` 内の既存実装に合わせる。大きくなったUIは機能別ファイルへ分けるが、共通化は重複がある部分に限定する。ファイル分割先と差分一覧は各段階の着手前に提示する。

## 守る境界

- 認証・認可、Idempotency-Key、If-Match、problem+jsonは既存の仕組みに合わせる。旧API互換層は追加しない。
- SQLはパラメーター化する。Git/端末は構造化引数を使用し、フロントが任意の管理権限を持つようにはしない。
- SQLiteの変更は前進マイグレーション。既存データでの適用と再実行を一時DBで検証する。ユーザーDBで検証しない。
- 自動マージ対象は同一ファイル内の非競合編集。複数worktree/branchの無断統合を許可するものではない。
- Git操作の実機検証は専用の一時リポジトリ/ローカルbare remoteを使用し、実プロジェクトをcommit/push/resetしない。

## 完了のCheck

各段階でGoの整形・build/vet/test、フロントの型チェック/本番ビルドを実行。競合、二重送信、途中失敗、サーバー切断・再起動をテストする。ブラウザとWindows WebViewで実フローを確認し、53行の受け入れ表へ個別に結果を記録する。

実データが必要な検証は専用DB/ローカル模擬プロバイダーで行い、実AIの課金や本番Gitリモートへの送信を検証の副作用として発生させない。

## 承認対象

上記N1–N5のAPI・永続化・バックエンド変更と対応UI。承認後、ファイル編集/保存など既存APIでできるUIとN1/N2から進め、共有ファイルを直列統合する。
