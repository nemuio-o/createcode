# CreateCode — T57「会話要約の編集」実装計画

作成: 2026-10-12 / リポジトリ: `C:\src\createcode`
対象: 台帳 ID71（会話要約の編集, F5, P1, planned）

## 0. 背景

`internal/agent` の compaction は古い会話を要約メッセージ（`[summary of earlier conversation] ...`）に
置き換えて `session` に保存するが、保存後の要約を表示・編集する API が無い（`History` は seq を返さず、
本文を更新する口も無い）。ID71 planned。

## 1. 目的

`internal/session` に、セッションのメッセージを seq 付きで列挙し、指定メッセージの本文を更新する API を
追加する。要約メッセージを特定して編集できるようにする（表示・編集の画面配線は integrator）。

## 2. Non-goals

- `cmd/createcode/main.go` の要約編集コマンド配線（integrator 所有）。
- 要約の生成・再圧縮（`agent.compact` の責務）。
- メッセージの挿入・削除・並べ替え（本文更新のみ）。

## 3. 設計（`internal/session/messages.go`）

- `type StoredMessage struct { Seq int; Message provider.Message }`。
- `(*Store).Messages(ctx, sessionID) ([]StoredMessage, error)`: seq 昇順。`tool_calls` を復元。
- `var ErrMessageNotFound`。
- `(*Store).UpdateMessageContent(ctx, sessionID, seq int, content string) error`: 本文を更新。
  対象が無ければ `ErrMessageNotFound`（session 不在・seq 不在とも）。
- 要約の特定は呼び出し側（表示層）が role/content から行う。

## 4. 変更対象ファイル

- `internal/session/messages.go`（新規）
- `internal/session/messages_test.go`（新規）
- 本計画書

## 5. Check

- `gofmt -l .`（空）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`
- 追加テスト: `TestMessagesReturnsSeqOrder` / `TestUpdateMessageContent`（更新・他メッセージ不変・
  seq 不在・session 不在で `ErrMessageNotFound`）。
- 回帰: 既存 `session` テスト緑。
