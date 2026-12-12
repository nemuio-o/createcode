# tool output sanitize (opencode #58354 相当)

- 作業ブランチ: `unit/sanitize`
- 対象: `createcode`（Go 1.27, Windows x64）
- 目的: NUL・不正 UTF-8・制御文字・ANSI エスケープを含むツール出力が、
  SQLite / JSON / 端末へそのまま流れるのを防ぐ。

## 変換規則

新規 `internal/textutil` の `SanitizeToolOutput(s string) (clean string, replaced int)`。

- 不正 UTF-8: `strings.ToValidUTF8` と同じく、不正バイト列の連続を 1 個の
  U+FFFD に置換。`replaced` は不正だった入力バイト数を数える。
- NUL (`\x00`): 除去。
- その他の C0 制御文字 (`\x01-\x08`, `\x0b`, `\x0c`, `\x0e-\x1f`) と DEL
  (`\x7f`): `?` に置換。
- タブ・LF・CR は保持。
- ANSI エスケープ: CSI (`ESC [ ... final`)、OSC (`ESC ] ... BEL/ST`)、
  2 バイトエスケープを除去。
- 長さ上限: `MaxToolOutputBytes = 1 MiB`。超過時は UTF-8 の rune 境界で切り、
  `[truncated at 1048576 bytes]` を明示。
- 変換が 1 バイトでも起きたら末尾に
  `[sanitized: N invalid bytes removed]` を 1 行追加。
- `replaced` は削除・置換した入力バイト数（ANSI は除去バイト数、制御文字は
  1 文字 1 バイト）。診断行自身は数えない。

## 適用点

- `internal/agent/agent.go`: `runTool` の結果を `provider.Message` に入れる直前に
  サニタイズする。ツール実装・フック・監査用の生データには適用しない。
- `cmd/createcode/serve.go`: SSE の `writeSSE` で送信直前に JSON の文字列値を
  再帰的にサニタイズする。永続イベントログ（`AppendEvent`）は生データのまま
  保持し、wire 上のコピーだけを清掃する。ライブ配信と DB リプレイの双方に効く。

## テスト

- `internal/textutil/sanitize_test.go`
  - NUL 混入、不正 UTF-8（連続バイトは 1 個の U+FFFD）、ANSI、制御文字、
    正常な日本語/絵文字の非破壊、1 MiB 超の切り詰め、空文字。
- `internal/agent/agent_test.go`
  - ツール結果が `[sanitized: ...]` 付きでメッセージへ入り、生の制御バイトが
    残らないこと。ツール実装側の出力が変更されないこと。
- `cmd/createcode/serve_events_test.go`
  - SSE ペイロードの NUL/ANSI が除去され、JSON として有効なままであること。

## 検証結果

- `gofmt -l <変更ファイル>`: 空
- `go vet ./...`: exit 0
- `go test ./internal/textutil ./internal/agent -count=1`: ok
- `go test ./cmd/createcode -count=1 -timeout=1800s`: ok (481.967s)
- `go test ./internal/... -count=1 -timeout=1800s`: 2 件の既知 flaky 以外 ok
  - `internal/diagnostics`: TempDir の RemoveAll が使用中ファイルで失敗。
    単体再実行で ok。
  - `internal/run`: `TestConcurrentAdoptOnlyOneWorker` が adopt 成功 0 回。
    単体再実行および `./internal/run ./internal/diagnostics` 再実行で ok。
- `git diff --check`: 空。新規ファイルに BOM / CR なし。

## 残る制約

- サニタイズは保存・表示境界だけに適用する。監査ログ、イベント DB、
  ツール実装内部の生出力は意図的に変更しない。
- ANSI 除去は代表的な CSI/OSC/2 バイトシーケンスを対象とする。完全な
  端末エミュレータのパーサではない。
- 1 MiB 超は切り詰めるため、長大出力の末尾は欠落する（明示マーカー付き）。
- provider が返すアシスタント本文やユーザー入力は本単位の対象外。
