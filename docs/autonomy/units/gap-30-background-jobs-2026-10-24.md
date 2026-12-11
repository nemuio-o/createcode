# GAP-30 常駐バックグラウンドジョブ（background_jobs）

- ブランチ: `unit/bgjobs`（base `4488c3f` = `unit/waitch`）
- 対象: `internal/bgjob`（新規）、`internal/tool`（ツールと登録）、`internal/approval`（deny_cmd の読み出し）、テスト、本記録
- 非対象: `desktop/**`、UI ドキュメント（未変更）

## 目的

ビルド・テスト・サーバーのような長時間プロセスをエージェントからデタッチ起動し、後から状態・ログ末尾を取得し、プロセスツリーごと停止できるようにする。ツール呼び出しは起動で即座に戻り、プロセスはエージェントのターンやプロセスの終了に縛られない。同時実行数は既定 4 で、`CREATECODE_BGJOBS_MAX` で変更できる。

## 既存の非同期 run との違い

- `internal/run` の run は**エージェント実行の台帳**。セッション・メッセージ・リース・意図/結果・停止要求を持ち、再開や監査の対象で、実行にはエージェントのターンとトークンを使う。
- `background_jobs` は**素の OS プロセス**。エージェント実行もセッションも台帳も持たず、ターン・トークン予算を消費しない。状態はプロセスの生死とログファイル、`exit.json` だけで、再開はできない。どちらも「非同期に走る」が、管理対象が run かプロセスかが違う。

## 変更ファイル

- `internal/bgjob/bgjob.go`（新規）: `Manager`、`Job`、`StartOptions`、`Logs`、`Start` / `List` / `Get` / `Logs` / `Stop`、ジョブディレクトリ、`ErrNotFound` / `ErrLimit`。
- `internal/bgjob/process_windows.go`（新規）: デタッチ起動属性（`CREATE_NEW_PROCESS_GROUP | CREATE_NO_WINDOW`）と `taskkill /PID <pid> /T /F`。
- `internal/bgjob/pid_windows.go`（新規）: 生存確認とプロセス作成時刻（所有権トークン）。
- `internal/bgjob/pid_linux.go`（新規）: `/proc/<pid>/stat` の starttime を所有権トークンにする。
- `internal/bgjob/pid_other.go`（新規）: Windows/Linux 以外では所有権トークン無し（既知の制限）。
- `internal/bgjob/process_other.go`（新規）: `Setsid`、`kill(-pid, SIGKILL)`、`kill(pid, 0)` による生存確認。
- `internal/bgjob/bgjob_test.go`（新規）: start→get→logs→stop、失敗終了、上限（環境変数・別 manager 含む）、タイムアウト、未知/不正 ID、所有権不一致の停止拒否、入力検証、一覧順。ヘルパーはテストバイナリ自身を起動する。
- `internal/tool/background_jobs.go`（新規）: `BackgroundJobsTool`（`start` / `list` / `get` / `logs` / `stop`）。
- `internal/tool/background_jobs_test.go`（新規）: ツール経由の一連、deny_cmd 拒否（シェル経由・パス付き実行ファイル含む）、cwd 制限、上限、タイムアウト、未知 ID、レジストリ登録。
- `internal/tool/defaults.go`: `DefaultRegistry` に `background_jobs` を追加（read-only レジストリには追加しない）。
- `internal/approval/policy.go`: `LoadDenyCommands` と `CommandDenied` を追加（既存の `deny_cmd` 照合をツールから再利用するため）。
- `docs/autonomy/units/gap-30-background-jobs-2026-10-24.md`（新規）: 本記録。

## 実装

- 保存先は `~/.createcode/bgjobs/<id>/`。`meta.json`（command / args / cwd / pid / proc_start / started_at / timeout_sec）、`stdout.log`、`stderr.log`、終了時の `exit.json`（status / exit_code / finished_at）。ID は crypto/rand の 16 桁 hex。
- 起動は `exec.Cmd` を直接使う（シェルを挟まない）。Windows は新しいプロセスグループ + 非表示ウィンドウ、非 Windows は `Setsid` でデタッチする。`start` は `cmd.Start()` 後に待機 goroutine を立てて即座に返る。
- 停止は Windows で `taskkill /PID <pid> /T /F`、非 Windows でプロセスグループに `SIGKILL`。kill の直前に、起動時に記録したプロセス作成時刻（Windows: `GetProcessTimes`、Linux: `/proc/<pid>/stat` の starttime）と現在値を照合し、PID が再利用された別プロセスなら停止を拒否する。自分のジョブ以外は kill しない。
- `timeout_sec`（0 は無効、上限 86400）はタイマーでプロセスツリーを kill し、`timeout` として記録する。kill 前に所有権を確認し、既に終了していれば待機 goroutine の自然な終了状態を優先する。`exit_code` は timeout / killed では `null`。
- 状態は次の順で決める。`exit.json` があればその status / exit_code。無ければ、所有権を確認したうえで PID が生きているか、このプロセスがまだ待機 goroutine を完了していなければ `running`。どちらでもなければ `failed`（exit_code は `null`）。
- 同時実行上限は既定 4。`CREATECODE_BGJOBS_MAX` が正の整数ならそれを使う。超過時は `ErrLimit` を含む明示エラー（`N running, max M`）。起動中の自プロセス分に加え、共有ディレクトリに残った他プロセスの running ジョブ（`exit.json` 無し + 所有権を確認した PID 生存）も数える。
- ログ末尾はファイル末尾から最大 1 MiB を読み、既定 20 行・最大 1000 行を返す。`get` も末尾 20 行（`tail_lines` で変更可）を含む。ログが無い場合は `[]` を返す。
- `background_jobs` の引数は `action` / `command` / `args` / `cwd` / `timeout_sec` / `id` / `tail_lines`。返り値は JSON で、`start` / `get` / `stop` はジョブオブジェクト、`list` は `{jobs:[...]}`、`logs` は `{id,stdout:[...],stderr:[...]}`。
- 権限は 2 段。エージェント側の既存ポリシー（`deny` / `deny_cmd`）に加え、ツール自身が `<workspace>/.createcode/permissions` の `deny_cmd` と `CREATECODE_DENY_CMDS` を読み、次の候補を照合する: (a) command + args の実行行、(b) 実行ファイルのベース名（拡張子あり/なし）、(c) ベース名 + args の行、(d) `cmd` / `sh` / `bash` / `powershell` 等のシェルランチャーなら `/C` や `-c` の後ろのペイロード。`cwd` は `Workspace.Resolve` を通し、ワークスペースルートまたは許可済み追加ルートの外を拒否する。
- 子プロセスの環境変数は bash ツールと同じく、プロセス環境 + プロジェクト設定 `env.*`（既存のキーは上書きしない）。外部依存の追加なし。UI は未変更。

## 独立レビューで修正した点

初回実装を別コンテキストでレビューし、次を修正した。

- **PID 再利用で無関係なプロセスを kill し得る問題（blocker）**: `meta.json` にプロセス作成時刻を記録し、`stop` / タイムアウトの kill 直前に照合するようにした。別 manager・別プロセスから停止する場合も、照合できないときは拒否する。
- **deny_cmd の回避（major）**: `cmd /C ...` / `sh -c ...`、パス付き実行ファイル（`C:\tools\rm.exe`）で拒否をすり抜けられた。シェルランチャーのペイロードと実行ファイルのベース名も照合対象にした。
- **上限が別プロセスのジョブを数えない（major）**: 共有ディレクトリの running ジョブ（`exit.json` 無し + 所有権を確認した PID 生存）も数えるようにした。
- **古いジョブが PID 再利用で running のまま残る（major）**: 状態判定と上限判定も所有権トークンを使い、トークン不一致の孤児は `running` 扱いせず上限を消費しないようにした。
- **`writeJSON` の固定一時ファイル衝突（minor）**: `os.CreateTemp` で一意な一時ファイルを使うようにした。
- **kill 失敗時に `forced` が残る（minor）**: 失敗時は解除し、後から自然終了した実際の状態を記録できるようにした。
- **ログ無しが `null`（minor）**: 空配列を返すようにした。
- **テスト追加**: 環境変数上限、別 manager の上限共有、所有権不一致で kill しないこと、古いジョブが上限を消費しないこと、`Logs` / `Stop` の不正 ID、空ログ配列、シェル/パス付き deny 回避。deny テストのペイロードは無害な `canary` にした。

## 実行したコマンドと結果

作業ツリー（Windows amd64, Go 1.27）で実行。

| コマンド | exit | 要点 |
|---|---|---|
| `gofmt -l internal/bgjob internal/tool/background_jobs.go internal/tool/background_jobs_test.go internal/tool/defaults.go internal/approval/policy.go` | 0 | 出力なし |
| `go build ./...` | 0 | ビルド成功 |
| `GOOS=linux go build ./...` | 0 | Linux 向けビルド成功（build tag 検証） |
| `go vet ./...` | 0 | 指摘なし |
| `go test ./internal/bgjob -count=5` | 0 | ok 15.028s（反復で安定） |
| `go test ./internal/tool -count=1` | 0 | ok 25.232s |
| `go test ./internal/approval ./internal/core ./internal/agent -count=1` | 0 | ok 1.105s / 3.305s / 4.028s |
| `go test ./internal/tool -run TestBackgroundJobs -count=3` | 0 | ok 7.877s（反復で安定） |
| `go test -race ./internal/bgjob -count=1` | 0 | ok 6.456s |
| `go test -race ./internal/tool -run TestBackgroundJobs -count=1` | 0 | ok 6.585s |
| `go test ./cmd/createcode -run TestToolsEndpoint -count=1` | 0 | ok 3.605s（既定レジストリ変更の確認） |
| `git diff --check` | 0 | 空白エラーなし（autocrlf の LF→CRLF 警告のみ） |

- `cmd/createcode` は変更していないため、指示の `go test ./cmd/createcode -count=1 -timeout=900s` は未実行。レジストリ変更の影響確認として `TestToolsEndpoint` のみ実行した。
- 新規ファイルは LF・BOM なし。`internal/tool/defaults.go` と `internal/approval/policy.go` は作業ツリーで LF（Git 管理上も LF、checkout 時に autocrlf で CRLF になる）。

## 未実装・既知の問題

- ジョブディレクトリの保持期限・削除は無い。`list` は過去の全ジョブを返し、ディスクは増え続ける。上限判定も起動のたびにディレクトリを走査する。
- 別プロセスが起動したジョブ（孤児）は、そのプロセスが終了すると `exit.json` が書かれない。PID が消えた後は status=`failed`、exit_code=`null` になる。再起動をまたぐ正確な終了コード復元は未実装。
- `stop` を別プロセスから行うと `exit.json` を書くが、元の待機 goroutine も後で書くため、最後の書き込みが勝つ。所有権は照合するが、同時書き込みの直列化はしていない。
- 所有権トークンは Windows と Linux のみ。その他の Unix（darwin 等）ではトークン無しのため、PID 再利用時の kill を防げない。
- `background_jobs` は既定レジストリのみ。read-only（plan）レジストリには入れていないため、plan モードでは `list` / `get` / `logs` も使えない。
- タイムアウトは秒単位。サブ秒の指定はできない。
- ログはサイズ上限なしでファイルに書く。取得側だけ末尾 1 MiB に制限している。
- UI / HTTP API への導線は無い（本単位は UI 禁止）。
- 環境変数は bash と同じくプロセス環境を引き継ぎ、secret の除去は行わない。
- deny_cmd の判定は文字列照合のままで、シェルの難読化（base64 の `-EncodedCommand` 等）までは解釈しない。

## 次の一手

- ジョブディレクトリの保持期間・件数上限を追加し、`list` とディスク使用量を抑える。
- 孤児ジョブ用に、起動時の supervisor（PID と終了コードを `exit.json` に残す小さな常駐）を検討する。あるいは OS のプロセス監視で終了コードを復元する。
- macOS でも所有権トークンを取得する（`sysctl` の `KERN_PROC_PID` 等）。
- plan モードでも参照だけ許すなら、read-only 用の `background_jobs`（`start` / `stop` を拒否）を別ツールとして登録する。
- UI 対応は別単位で、`list` / `get` / `logs` / `stop` を HTTP API に載せる。
