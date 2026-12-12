# GAP-35 GitHub メンション / PR 起点のワークフロー

- ブランチ: `unit/ghflow`（base `f230501` = `unit/bgjobs`）
- 対象: `internal/githubflow`（新規）、`cmd/createcode`（`github handle` の追加）、テスト、本記録
- 非対象: `desktop/**`、UI ドキュメント（未変更）

## 目的

PR のコメントで `@createcode` / `@cc` にメンションされたら、その PR の head を切り出した worktree でエージェントを実行し、要約を PR コメントとして返す。GitHub Actions 等から `createcode github handle <event.json>` を呼ぶ想定で、UI は持たない。同じコメントの再配信で二重実行しない。

## 変更ファイル

- `internal/githubflow/githubflow.go`（新規）: `ParseMention`、`ParseEvent`、`Event` / `Deps` / `Result` / `Handle`、`FileStore`。
- `internal/githubflow/githubflow_test.go`（新規）: メンション抽出、イベント検証、権限、冪等、コメント投稿、worktree 失敗、台帳の排他。
- `cmd/createcode/githubflow.go`（新規）: `githubCmd`（`github handle`）、`githubWorktree`、`githubAgent`。
- `cmd/createcode/githubflow_test.go`（新規）: CLI の引数・不正イベント、`refs/pull/<n>/head` のローカル解決と fetch。
- `cmd/createcode/main.go`: `github` サブコマンドの分岐と usage 1 行（6 行追加のみ）。
- `docs/autonomy/units/gap-35-github-flow-2026-10-24.md`（新規）: 本記録。

## 実装

### メンション抽出（`ParseMention`）

- 行頭（先頭の空白を許す）の `@createcode` / `@cc` だけをメンションとして扱う。文中の `@cc` やメールアドレスは拾わない。
- メンション行の残り（`@cc: fix it` の `fix it`）と、それ以降の行をプロンプトにする。メンションより前の行は使わない。
- フェンス（``` / ~~~）の中は無視する。開始と同じ記号・同じ長さ以上のフェンスだけが閉じるので、4 連バッククォートの中の 3 連や、`~~~` と ``` の混在で抜けない。
- `>` で始まる引用行は無視する（引用されたメンションは実行しない）。
- メンションが複数あれば、それぞれの残りと間の行を 1 つのプロンプトにまとめる。
- `trigger` は追加のメンション語（`@` の有無どちらでも可）。空なら組み込みの 2 語だけ。`trigger` が不正でも組み込みの解釈は止めない。
- メンションだけで本文が無い場合は `ok=false`（no-op）。

### イベント解析（`ParseEvent`）

- `issue_comment` と `pull_request_review_comment` を受け付ける。`kind` が明示されていればそれを使い、無ければ `issue` / `pull_request` の形から推定する。
- `action`、`repository.full_name`、`comment.id`、`comment.body`、`comment.user.login`、`comment.author_association`、PR 番号は必須。欠けたらフィールド名を含む明示エラーにする。
- `issue_comment` は `issue.pull_request` が実体であることを要求する（`null` も拒否）。PR 番号は `issue.number`。head ブランチは payload に無いので後で `gh pr view` から取る。
- `pull_request_review_comment` は `pull_request.head.ref` を要求し、payload のブランチを使う（`gh pr view` を省く）。
- リポジトリ名は `owner/name` の厳格な文字種に限定し、`..`・空白・制御文字・先頭 `-` を拒否する。`gh` の引数やパスに流れない。
- `Handle` を直接呼ぶ場合も同じ `Event.validate` を通すので、番号 0 や空リポジトリで `gh pr comment 0` に進まない。

### 実行フロー（`Handle`）

1. `action` が `created` 以外、権限外、メンション無しは、理由をログして `Result.Reason` を返し、エラーにしない。
2. 権限は `OWNER` / `MEMBER` / `COLLABORATOR` のみ（大文字小文字は無視）。それ以外は `unauthorized`。
3. ブランチが payload に無ければ `gh pr view --json headRefName` で取得する（副作用なし）。
4. コメント ID を台帳に原子的にクレームする。負けたら `duplicate`。
5. worktree 名は `gh-<PR番号>-<コメントID>`（数字とハイフンのみ。既存 `worktree` の名前検証を通る）。CLI 側は `refs/pull/<n>/head` を解決し、無ければ `git fetch origin +refs/pull/<n>/head:refs/pull/<n>/head` してから detached worktree を作る。これで fork PR でも、同名の古いローカルブランチがあっても、PR の head コミットで実行する。
6. エージェントを worktree で実行し、要約を PR コメントとして投稿する。本文は一時ファイルに書いて `gh pr comment --body-file` で渡す（Windows のコマンドライン長 32K 制限を避ける）。要約が空なら `(agent returned no summary)`。上限 60,000 文字で切り詰める。

### 冪等

- `FileStore`（`<repo>/.createcode/githubflow/processed.json`）がコメント ID を保持する。`Seen`→`Mark` の 2 段ではなく、`Claim(id) (won bool, err error)` の 1 操作にした。
- クレームは同一プロセスの mutex に加えて `<ledger>.lock` を `O_CREATE|O_EXCL` で作るファイルロックで直列化する。CLI は 1 イベント 1 プロセスなので、プロセス間で排他できる。待ち時間は 10 秒、2 分以上古いロック（クラッシュ）は回収する。
- 台帳は ID 昇順・最大 10,000 件（コメント ID は増加するので新しい方を残す）。一時ファイル + rename で書き、壊れた JSON は黙って上書きせずエラーにする。
- クレームは worktree 作成より前に行う。したがって、クレーム後の失敗（ブランチ未取得、エージェント失敗、投稿失敗）は自動再試行しない（at-most-once）。二重実行を避ける要件を優先した。エージェント失敗時も ID は残る。

### CLI

```
createcode github handle <event.json> [--repo-root DIR] [--yes] [--json] [--timeout DUR]
```

- イベント JSON をファイルから読む。gh の `X-GitHub-Event` ヘッダは不要（形から推定）。
- `--repo-root` 省略時は cwd。git リポジトリ内なら `git rev-parse --show-toplevel` でルートに揃える（台帳と worktree の置き場を呼び出し元 cwd に依存させない）。空値や `--` で始まる値は明示エラー。
- `--yes` はツール承認を自動化する（既定は `approval.Deny` + `.createcode/permissions` のポリシー）。`--timeout` は既定 30 分。
- エージェントは build モード。既存の `run` と同じく `core.BuildRegistry`（MCP、設定済み追加ツール、サブエージェント）、hooks、予算、リトライ、compact を使う。セッション DB には保存しない。
- 出力は `--json` で `Result`、通常は理由または要約。失敗は `error:` で終了コード 1。

## 独立レビューで修正した点

初回実装を別コンテキストでレビューし、次を修正した。

- **冪等がプロセス間で壊れる（blocker 相当）**: `Seen` と `Mark` が別ロック・別読み書きで、同時配信で両方が通過し得た。`Claim` + ファイルロック + 一時ファイル rename に変更し、8 並列のテストで勝者が 1 つだけになることを確認した。
- **PR head の取り違え・fork PR 非対応（major）**: ローカルブランチ優先だと同名の古いブランチで実行し、fork PR は失敗していた。`refs/pull/<n>/head` を優先し、無ければ fetch する方式に変更。ローカル ref と fetch の両方をテストした。
- **長い要約が Windows で投稿できない（major）**: `--body` の 60K 文字は `CreateProcess` の上限を超える。`--body-file` に変更した。
- **フェンス判定が浅い（minor）**: bool 反転では 4 連フェンス内の 3 連や `~~~`/``` 混在でメンションが漏れた。記号と長さを保持して閉じる条件を厳密にした。
- **直接 `Handle` 呼び出しの検証漏れ（minor）**: `Event.validate` を追加し、番号 0・不正リポジトリ・空作者を拒否。`issue.pull_request: null` も PR と誤認しないようにした。
- **不正 `trigger` で組み込みメンションまで無効（minor）**: 追加トリガの解析失敗は無視し、`@cc` / `@createcode` は常に解釈する。
- **エラー原因の欠落（minor）**: コメント投稿と fetch のエラーに `%w` で原因を含めた。
- **CLI の root 扱い（minor）**: 空値・フラグ値の拒否、絶対パス化、git ルートへの正規化。
- **テスト追加**: フェンスの長さ・記号、`Claim` のプロセス間排他、`Handle` の不正イベント、worktree 失敗後もクレームが残ること、`--body-file`、`refs/pull` の解決（ローカル・fetch・失敗）。

## 実行したコマンドと結果

作業ツリー（Windows amd64, Go 1.27）で実行。

| コマンド | exit | 要点 |
|---|---|---|
| `gofmt -l internal/githubflow cmd/createcode/githubflow.go cmd/createcode/githubflow_test.go cmd/createcode/main.go` | 0 | 出力なし（main.go は作業ツリーを LF にした。Git 管理的には 6 行追加のみ） |
| `go build ./...` | 0 | ビルド成功 |
| `go vet ./...` | 0 | 指摘なし |
| `go test ./internal/githubflow -count=1` | 0 | ok 約 0.9s |
| `go test -race ./internal/githubflow -count=1` | 0 | ok 約 1.9s |
| `go test ./cmd/createcode -run 'TestGithubHandle\|TestGithubWorktree' -count=1` | 0 | ok 7.967s |
| `go test ./cmd/createcode -count=1 -timeout=900s` | 0 | ok 389.502s |
| `git diff --check` | 0 | 空白エラーなし（autocrlf の LF→CRLF 警告のみ） |
| `createcode github handle <unauthorized.json> --json`（go run） | 0 | `reason: unauthorized`、`gh` を呼ばず終了 |
| `createcode github handle <no-mention.json> --json`（go run） | 0 | `reason: no-mention` |
| `createcode github handle <missing-comment.json>`（go run） | 1 | `error: missing field comment` |

- 新規ファイルは LF・BOM なし・CR なしをバイト検査で確認した。
- テストは実ネットワークを使わない。`gh` は `github.Runner` のフェイク、worktree の fetch テストはローカルの bare リポジトリを使う。
- 実 PR / 実 `gh` 認証での投稿は実行していない（この worktree では行わない）。

## 未実装・既知の問題

- **失敗は再試行しない**（at-most-once）。クレーム後のブランチ取得失敗・エージェント失敗・投稿失敗は、同じコメント ID では `duplicate` になる。再実行するには台帳の該当 ID を手で消す。失敗を PR に通知するコメントも出さない。
- worktree（`<repo>/.createcode/worktrees/gh-<PR>-<ID>`）は実行後に残る。調査には便利だが、ディスクは増え続ける。削除・世代管理は未実装。
- fork PR は `refs/pull/<n>/head` を `origin` から fetch できることが前提。`origin` 以外のリモート名、認証の無い環境では失敗する。
- ローカル clone がイベントの `repository.full_name` と一致するかは検証しない。別リポジトリの checkout でイベントを受けると、そのコードで実行して payload のリポジトリへ投稿する。
- エージェントのプロンプトに PR のタイトル・本文・diff は注入しない（メンション本文のみ）。必要ならレビュー用の既存 `pr review` / `pr fix` プロンプトを組み合わせる別単位にする。
- セッション DB・run 台帳には記録しない。`createcode logs` / `sessions` からは追えない。
- `--timeout` の既定は 30 分固定。エージェントのターン中に延長はできない。
- 台帳は 10,000 件で古い ID を捨てる。それ以前のコメントが再配信されると再実行し得る（実用上は十分大きい）。
- イベント種別は 2 つだけ。`pull_request`（opened 等）や `issue_comment` on plain issue は対象外。
- UI / HTTP API への導線は無い（本単位は UI 禁止）。

## 次の一手

- 失敗時に PR へ短い失敗コメントを返し、`Claim` の状態を `claimed` / `done` / `failed` に分けて、`failed` だけ再試行できるようにする。
- 成功後に worktree を削除する（または PR ごとに再利用する）オプションを追加する。
- `gh repo view --json nameWithOwner` で checkout とイベントのリポジトリ一致を検証する。
- GitHub Actions 用のワークフロー例（`issue_comment` / `pull_request_review_comment` で本コマンドを呼ぶ）を別単位で用意する。
