# GAP-42 知識検索（ローカル索引 + プラガブルなバックエンド）

- ブランチ: `unit/knowledge`（base `6618b21` = `origin/master`）
- 対象: `internal/knowledge`（新規）、`internal/tool`（ツールと登録）、テスト、本記録
- 非対象: `desktop/**`、`docs/createcode-ui-acceptance-2026-10.md`（未変更）

## 目的

プロジェクト内のドキュメント・メモ・コードを対象に、外部サービスなしで動くローカル検索（RAG の検索部分）を提供する。索引はユーザーホームに保存し、変更のないファイルは再走査しない。検索バックエンドは `Searcher` インターフェースで差し替え可能にし、将来 Cloudflare AI Search 等の外部実装を追加できるようにする。UI / HTTP API は対象外。

## 変更ファイル

- `internal/knowledge/knowledge.go`（新規）: `Result`、`Searcher`、`Index` / `FileRecord` / `Chunk`、`ProjectHash`、`IndexDir`、`LoadIndex` / `Save`（アトミック）。
- `internal/knowledge/indexer.go`（新規）: `Indexer`、`UpdateStats`、走査・差分更新・削除検出・見出しチャンク分割・除外判定・バイナリ判定。
- `internal/knowledge/tokenize.go`（新規）: 小文字化した単語トークンと、日本語（漢字・ひらがな・カタカナ・長音符）の文字バイグラム。
- `internal/knowledge/search.go`（新規）: `LocalSearcher`（BM25）、スニペット生成、順位付け。
- `internal/knowledge/knowledge_test.go`（新規）: 索引作成、差分更新、削除検出、強制再構築、BM25 順位、日本語クエリ、limit、バイナリ・大サイズ・除外ディレクトリ、壊れた索引の再構築、長セクションのオーバーラップ、索引ディレクトリの安定性、mtime スキップ、索引ディレクトリ自身の除外。
- `internal/tool/knowledge_search.go`（新規）: `knowledge_search` ツール（`query` / `path` / `limit` / `reindex`）。
- `internal/tool/knowledge_search_test.go`（新規）: ツール経由の検索、差分更新・reindex、limit、サブディレクトリ、入力検証、レジストリ登録。
- `internal/tool/defaults.go`: `knowledge_search` を既定レジストリと read-only レジストリの両方に登録。
- `docs/autonomy/units/gap-42-knowledge-2026-10-24.md`（新規）: 本記録。

## 実装

- 対象拡張子は `.md` / `.txt` / `.go` / `.ts` / `.tsx` / `.json` / `.yaml`。`.git` / `node_modules` / `work` は走査しない。NUL を含むファイル、UTF-8 として不正なファイル、2 MiB 超のファイルは除外する。索引ディレクトリ自身がプロジェクト配下にある場合も走査対象から外す。
- チャンクは Markdown の ATX 見出し（`#`〜`######`）単位。見出し前の本文は見出し空のチャンクにする。1 セクションが 1200 文字を超える場合は行単位で 1200 文字以内に分割し、直前チャンクの末尾 200 文字相当の行を次チャンクの先頭に重ねる。1 行だけで 1200 文字を超える場合はルーン単位で分割する。`startLine` は見出し行（見出しが無ければ最初の本文行）、分割後は各窓の先頭行。
- 索引は `~/.createcode/knowledge/<projectHash>/index.json`。`projectHash` は正規化したプロジェクト絶対パス（symlink 解決、Windows は小文字化）の SHA-256 先頭 16 hex。保存は同一ディレクトリの一時ファイル + rename でアトミックに行う。
- 差分更新は各ファイルの `size` と `mtime`（UnixNano）を保存し、両方一致するファイルはチャンクを再利用する。消えたファイルのチャンクは落とし、`Removed` に数える。壊れた索引・バージョン不一致の索引は空として全再構築する。`reindex` は強制的に全ファイルを読み直す。
- 検索は BM25（`k1=1.2`, `b=0.75`）。文書頻度・平均長はクエリ時に索引のチャンクから計算する。見出しの語は本文の 2 倍の重みで数える。クエリは空白区切りに加え、日本語は文字バイグラムも作る（`知識検索` → `知識` / `識検` / `検索`）。長音符 `ー` は日本語ランに含め、`カレー` が `カレ` / `レー` になるようにした。
- 返り値は `{path, startLine, heading, snippet, score}`。`snippet` は空白を畳んだうえで最初に一致した語の前後（最大 240 ルーン）を切り出す。既定 `limit` は 10、ツール側の上限は 50。
- `knowledge_search` は `query` 必須。`path` 省略時はワークスペースルート（cwd）。`Workspace.Resolve` を通すため、ルート外へのパスは拒否される。`reindex` で強制再構築。結果はテキスト（`path:line — heading (score)` + snippet）で返し、`metadata` に構造化結果と索引統計（files / indexed / skipped / removed）を入れる。
- 外部依存の追加なし。既定はローカルのみで、ネットワークアクセスは行わない。

## 実行したコマンドと結果

作業ツリー（Windows amd64, Go 1.27）で実行。

| コマンド | exit | 要点 |
|---|---|---|
| `gofmt -l internal/knowledge internal/tool/knowledge_search.go internal/tool/knowledge_search_test.go internal/tool/defaults.go` | 0 | 出力なし |
| `go build ./...` | 0 | ビルド成功 |
| `go vet ./...` | 0 | 指摘なし |
| `go test ./internal/knowledge -count=1` | 0 | ok 1.282s |
| `go test ./internal/knowledge -count=3` | 0 | ok 1.223s（反復で安定） |
| `go test ./internal/tool -count=1` | 0 | ok 16.009s |
| `go test ./internal/tool -run TestKnowledgeSearch -count=1` | 0 | ok 1.804s |
| `go test ./cmd/createcode -run "TestToolsEndpoint\|TestRunModeToolSelection" -count=1 -timeout=300s` | 0 | ok 7.441s（既定 / read-only レジストリ変更の確認） |
| `git diff --check` | 0 | 空白エラーなし（autocrlf の LF→CRLF 警告のみ） |

- `cmd/createcode` は変更していないため、指示の `go test ./cmd/createcode -count=1 -timeout=900s` は未実行。レジストリ変更の影響確認として上記 2 テストのみ実行した。
- 新規ファイルは LF・BOM なし。

## 検索品質の実測

このリポジトリ（`desktop/**` を含むが `node_modules` 等は除外）を対象に、`NewIndexerAt` で一時索引を作って計測した。本記録を索引から外した状態で、878 ファイル / 6,940 チャンク、構築は数秒。

| クエリ | 上位 3 件（path:line heading / score） |
|---|---|
| `knowledge index` | `internal/knowledge/knowledge.go:117` (16.295) / `internal/tool/knowledge_search.go:27` (16.142) / `internal/knowledge/search.go:1` (15.780) |
| `atomic write index` | `docs/archive/createcode-m5-fs-plan-2026-10.md:9`「1. 変更（`cmd/createcode/serve.go`）」(9.458) / `internal/knowledge/knowledge.go:146` (9.453) / `desktop/frontend/src/features/workspace/newSectionRecovery.test.ts:179` (8.874) |
| `BM25 ranking` | `internal/knowledge/search.go:1` (7.605) / `internal/knowledge/knowledge_test.go:128` (6.904)（一致する文書は 2 件のみ） |
| `スニペット` | `docs/archive/createcode-app-ux-plan-2026-10.md:92`「Step3 の結果」(19.146) / `docs/autonomy/parity-loop-2026-10-24.md:66`「イテレーション 4」(14.715) / `docs/archive/createcode-ui-prompt-playbook-2026-10.md:38` (13.712) |
| `knowledge_search reindex` | `internal/tool/knowledge_search.go:27` (26.549) / `internal/tool/knowledge_search.go:1` (24.745) / `internal/tool/knowledge_search_test.go:66` (18.615) |
| `authentication token` | `internal/tool/knowledge_search_test.go:36` (12.064) / `internal/mcp/oauth.go:51` (11.960) / `internal/tool/knowledge_search_test.go:1` (11.141) |

- 実装ファイルを含む索引では、クエリに一致する実装・テストが上位に来ることを確認した。`authentication token` はテストに加えて MCP の OAuth 実装も拾えている。
- 日本語はバイグラムのため、`スニペット` のような語でも複合語の一部一致で文書を拾える。一方、`ーバ` / `バー` のような短いバイグラムは一般語（サーバー等）にも当たりやすく、長い日本語クエリでは再現率寄りの挙動になる。
- 計測ハーネスは `.gitignore` 対象の `work/measure` に置き（`work` は索引対象外）、計測後に削除した。本記録自身も一時的に索引から外して計測した。

## 未実装・既知の問題

- 検索のたびに全チャンクを再トークン化して DF・平均長を計算する。索引に転置索引や語統計を保存していないため、大規模プロジェクトではクエリが線形に遅くなる。
- ファイル単位の差分のみ。1 ファイル内の変更は全チャンクを作り直す。
- 見出しは Markdown の ATX 見出しのみ。Go のコメント見出しや reStructuredText 等は見出しとして扱わない。
- symlink は通常ファイルとして扱わない（`WalkDir` の `Type().IsRegular()` で除外）。ディレクトリ symlink も辿らない。
- `.gitignore` は参照しない。`vendor` / `dist` / `build` 等は除外対象に含めていない。
- 索引の保持期間・件数上限・GC は無い。プロジェクトごとのディレクトリは増え続ける。
- `reindex` は全ファイルを読み直すが、索引ファイル全体を書き直す。差分書き込みはしない。
- 外部バックエンド（Cloudflare AI Search 等）はインターフェースのみで実装は無い。
- HTTP API / UI への導線は無い（本単位は UI 禁止）。
- スニペットは語の前後を機械的に切り出すだけで、文境界や Markdown 構造を考慮しない。
- 索引中に保存した `mtime` はビルド開始時のスナップショット。ビルド中に更新されたファイルは次回更新で拾う。

## 次の一手

- 索引に語→チャンクの転置索引と DF・文書長を保存し、クエリ時の全走査をなくす。
- ファイル内の変更でもセクション単位で差分を取り、チャンク再生成を局所化する。
- `vendor` / `dist` / `build` / `.createcode` 等の除外設定を `Searcher` とは別の索引設定として持たせる。
- 日本語の検索品質を上げるため、バイグラムに加えて形態素分割（外部依存なしの辞書は別途検討）やフレーズ一致のブーストを試す。
- `Searcher` を満たす Cloudflare AI Search 等の実装を追加し、設定でローカルと切り替える。
- 索引の GC（プロジェクト消滅時・一定期間未使用時）を追加する。
- UI 対応は別単位で、`knowledge_search` を HTTP API に載せる。
