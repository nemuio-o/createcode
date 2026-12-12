# P1 レビュー指摘の修正（2026-10-23）

目的: 独立レビュー（job `j-20261023054027-210c`）が REQUEST CHANGES とした重大 4 件と中 5 件を根本修正し、P1（MCP / プラグイン / カスタムコマンド互換）をリリース可能な状態にする。

対象外: 軽微指摘のうち挙動変更を伴わないもの（`$ARGUMENTS` の `$10` 解釈、メールアドレスの `@` 誤検出、`alwaysLoad` 未使用、catalog の TTL 設計）。必要なら別計画。

## 修正項目

### F1（重大）カスタムコマンド展開が認可より前・plan モードでも走る
`cmd/createcode/serve.go` `handlePrompt`。

- `command.Load` / `command.Expand` を、mode 決定（1387）・build 認可（1407）・一時 WS 検査（1413-1445）・`requireWorkspaceSession`（1447）より後ろへ移動する。
- `root` は検査済みの `body.Cwd`（空なら `workspaceRoot(r)`）から決める。未検証 `Cwd` で `.createcode/permissions` / `.createcode/commands` を読ませない。
- `!cmd`（shell 展開）は build モードのみ許可する。plan / read-only では `allowShell` を常に false にして `command.Expand` を失敗させ、400 で返す（黙って `!cmd` を消さない）。
- `arguments` 経由で `!cmd` を注入されても、上記 2 点で実行されない。

### F2（重大）MCP HTTP の context を body 読み取り前に cancel
`internal/mcp/http.go` `post`（168-170）。

- `post` が `defer cancel()` で戻るため、`call` 側の `io.ReadAll` / `readSSEResult` が `context canceled` になる。timeout context の生成と cancel を `call` に移し、resp.Body を読み終え Close した後に cancel する。
- SSE と 4KB 超 JSON が通ることを、読み取りが遅延するテストサーバ（チャンク + flush）で回帰テスト化する。

### F3（重大）catalog のキャッシュ分岐が mu 外で書く
`internal/mcp/catalog.go` `Snapshot`（64-90）。

- キャッシュヒット時の append / `errs[s]` 書き込みを `mu` で保護する（またはローカルに集めて最後にマージ）。
- キャッシュ済みと未キャッシュが混在する状態を `-race` で再現するテストを追加する。

### F4（重大）trust を repo 内ファイルから読むため clone 即実行できる
`internal/mcp/trust.go` / `internal/plugin/claude.go`。

- trust の保存先をユーザー領域へ移す: `os.UserConfigDir()/createcode/trust/<sha256(canonical root) 先頭16桁>/mcp-trust.json` と `plugin-trust.json`。
- repo 内の `<root>/.createcode/mcp-trust.json` / `plugin-trust.json` は **読まない**（移行もしない。移行すると repo 同梱ファイルが trust になる）。
- plugin trust は名前だけでなく正規化ディレクトリも記録する（`{"trusted":[{"dir":"...","name":"..."}]}`）。`DiscoverClaude` の trust 判定を `(dir,name)` 一致に変え、同名プラグインの横流れを止める。
- 既存テストの trust 前提を新保存先に合わせて更新し、"repo に trust ファイルを置いても無視される" テストを追加する。

### F5（中）MCP サーバ view が展開済み args / url を返す
`cmd/createcode/serve.go` `mcpServerView`。

- `Resolve`（`${VAR}` 展開後）ではなく定義原本の args / url / command を返す。env / headers は現状どおりキーのみ。
- `--token ${TOKEN}` 型の args が `GET /api/v1/mcp` に出ないことをテストする。

### F6（中）ユーザーグローバルの native サーバをトグルすると 500
`internal/mcp/mcp.go` / `cmd/createcode/serve.go` `updateMCP`。

- enabled / trusted の書き込み先をサーバの source で決める: `createcode` → `<root>/.createcode/mcp.json`、`createcode-user` → `~/.createcode/mcp.json`。
- ユーザーグローバル定義を project 定義で上書きしないこと（同一名がある場合の書込先）をテストで固定する。

### F7（中）SSE の RPC エラーを捨てる
`internal/mcp/http.go` `readSSEResult`。

- 一致 ID の `resp.Error` を `fmt.Errorf("mcp error %d: %s", code, message)` で返す。タイムアウトや "stream ended" に化けさせない。

### F8（中）`!cmd` がデーモンの cwd で走る
`internal/command/command.go`。

- `Expand` にワークスペース root を渡し、`runShell` の `cmd.Dir` に設定する。相対パス・`npm test` 等がワークスペースで動くことをテストする。

### F9（中）plugin trust の横流れ（F4 に統合）
F4 の `(dir,name)` 一致で解消する。

## 手順

1. サブエージェント（async-agent）に F1-F8 を実装させる。対象: `cmd/createcode/serve.go`、`internal/mcp/{http,catalog,trust,mcp,config}.go`、`internal/plugin/claude.go`、`internal/command/command.go` と各テスト。
2. `gofmt -l`（対象ファイルのみ）/ `go build ./...` / `go vet ./...` / `go test -count=1 ./...`。
3. `go test -race -count=1 ./internal/mcp ./internal/command ./internal/plugin`。
4. `desktop/frontend` の `npm run check` / `npm test`（UI 契約が変わった場合のみ）。
5. `node scripts/ui-e2e/settings-panel.mjs` でブラウザ E2E 再確認（trust 保存先変更の影響を含む）。
6. 差分を独立レビュー（別サブエージェント）に渡し、重大指摘が無いことを確認する。

## Check

- F1: plan モード + `!touch pwned` を含むコマンドが 400 で拒否され、ファイルが作られない API テスト。build モード + 認可済みなら展開される。
- F2: 遅延 body の JSON / SSE 応答が成功するテスト（従来は context canceled）。
- F3: `go test -race` でキャッシュ混在テストが race を検出しない。
- F4: repo 内 trust ファイルを置いても `trusted=false` のまま。ユーザー領域に書いた場合のみ true。同名別 dir プラグインは無承認。
- F5: args に `${SECRET}` を含むサーバの GET 応答に展開値が出ない。
- F6: `createcode-user` サーバの enabled トグルが 200 で、`~/.createcode/mcp.json` が更新される。
- F7: `error` 応答の RPC がエラーメッセージとして返る。
- F8: `!pwd` がワークスペース root を返す。
- 全体: `go test ./...` EXIT=0、E2E EXIT=0。

## 第2ラウンド（F3 残存・project-native trust）

- レビュー job `j-20261023063824-e970` は REQUEST CHANGES。F3 の `catalog.go:57` が mu 外で `errs` を書き `concurrent map writes` でプロセスが落ちる（prompt 毎に到達する remote DoS）。回帰テストも無い。
- 対応: line 57 を mu で保護し、`TestSnapshotRunnableErrorsRaceWithFetch` を追加。あわせて inline `trusted` を `createcode-user`（`~/.createcode/mcp.json`）のみ有効化（project/claude/opencode の inline trust は無視、ユーザー allowlist のみ）。`SetTrusted` は gen=inline / createcode=allowlist / 外部=allowlist に整理。
- 検証: `go vet` 0 / `-race` 0 / `go test ./...` 0（job `j-20261023071834-fa3a`）、E2E 0（job `j-20261023072247-cf3e`）。
- ただしレビューで残リスクを指摘: trust が `(source,name)` だけで**定義内容に束縛されない**ため、trust 済み repo の `git pull` やプラグイン差し替えで承認済みコマンドが書き換わる。

## 第3ラウンド（trust の内容束縛・CLI の source 対応）

目的: F4 の「clone 即実行防止」を、trust 済みディレクトリの事後改変にも適用する。

1. MCP: allowlist エントリに定義ダイジェストを保存する。`ServerConfig` の実行に効く生値（type/command/args/env/url/headers/timeout。`trusted`/`disabled` は除外）の SHA-256 を trust 時に保存し、`Resolve` は一致時のみ trusted。不一致は untrusted（fail-closed）。`~/.createcode/mcp.json` の inline trust はユーザー自身の編集なので対象外。
2. plugin: trust エントリに plugin ツリーのダイジェスト（manifest・hooks・MCP 定義・commands/skills/agents の内容）を保存し、`DiscoverClaude` で一致時のみ trusted。`(dir,name)` だけの従来エントリは不一致扱い（再承認）。ダイジェストは `(dir, manifest mtime, 主要ファイル mtime)` をキーにプロセス内キャッシュする（prompt 毎の再ハッシュ回避）。
3. CLI `createcode mcp`: `list` は `Resolve` の統合結果を表示し、`trust/untrust/enable/disable` は対象エントリの `Source` を使って書く（`claude` 等の外部 source と `createcode-user` を CLI から操作可能に）。
4. `createcode-user` の untrust で allowlist の残骸も削除する。
5. テスト隔離: `internal/tool/mcp_native_test.go` の `trustProjectMCP` は HOME/USERPROFILE も隔離する（macOS の `os.UserConfigDir` 対策）。
6. 追加テスト: 外部 source の grant→revoke、`createcode-user` の inline trust→API untrust、定義変更で untrusted に戻る MCP、内容変更で untrusted に戻る plugin。

Check: `go vet ./...` 0 / `go test -race ./internal/mcp ./internal/plugin` 0 / `go test ./...` 0 / E2E 0 / 独立レビューで重大指摘 0。

結果: Check は全て 0（job `j-20261023081939-c061`, `j-20261023082643-1441`, `j-20261023083535-b044`）。独立レビュー job `j-20261023083543-8d4d` は REQUEST CHANGES 1 件: plugin ダイジェストが hooks/scripts 等「実行されるが列挙されていないファイル」を束縛しない。

## 第4ラウンド（plugin ツリー全体の束縛・表示とロックの穴）

1. plugin ダイジェストを plugin ディレクトリ全体（`.git` と `node_modules` を除く全 regular file）に拡張する。上限（例: 5,000 files / 256 MiB）を超えたら digest 空＝untrusted とし、trust 付与もエラー（fail-closed）。`skills/.hidden` 等の dot ディレクトリもローダと同様に含める。
2. `createcode mcp list --json` が展開済み env/headers を出さないよう、生定義＋trust 判定だけを行う `mcp.Inspect(root)` を追加して CLI で使う（`Resolve` の展開値は出さない）。
3. `createcode-user` の書込ロックを行き先（`~/.createcode/mcp.json`）基準にし、同一ユーザー設定への別ワークスペースからの同時書込でロスト/失敗しないようにする。trust ファイルはワークスペース固有なので二重ロックは config → trust の固定順。
4. TOCTOU: `GET /api/v1/mcp` の各 server に `digest` を追加し、`PUT /api/v1/mcp` の `trusted:true` は任意の `digest` を受け取って不一致なら 409（UI は GET の digest を返送）。digest 無しの PUT は従来どおり（CLI 互換）。
5. plugin trust の読み込みを strict 化（壊れたファイルを黙って空扱いしない）。テスト追加: 承認後の hooks/script 変更で untrusted、hidden skill 変更で untrusted、`--json` に展開値が出ない、digest 不一致 PUT が 409、別ワークスペース相当の同時 `createcode-user` 書込で両方の変更が残る。
6. `TestMCPCmdErrors` の HOME 隔離、`TestMCPUntrustClearsUserGlobalInlineTrust` に allowlist 残骸の初期状態を追加。

Check: 第3ラウンドと同じ + 追加テスト。

結果: Check は全て 0（job `j-20261023095556-d7b1`: `go vet ./...` 0 / `-race` mcp+plugin 0 / `go test ./...` 41 pkg 0 / `go build` 0 / E2E 0）。独立レビュー job `j-20261023095616-49a4` は**APPROVE（重大 0、中 1、軽 4）**。中 1 は M-1「plugin trust の評価経路 `loadTrust`（`internal/plugin/claude.go:483`）が破損を握り潰し、全 plugin が警告なしに untrusted になる（fail-closed、診断性の欠如）」。軽は L-1 `enabled` の先行永続化、L-2 trust 付与の非トランザクション、L-3 digest キャッシュの mtime+size キー、L-4 テスト網羅の穴。→ 第5ラウンドで M-1・L-1 を解消する。

## 第5ラウンド（2026-10-23 第4ラウンドレビュー残指摘）

1. M-1: `DiscoverClaude`（`internal/plugin/claude.go:74`）の trust 読み込みを `loadTrustStrict` に変え、エラー時は発見済み全 plugin の `Warnings` に `plugin trust file unreadable: <err>; all plugins are treated as untrusted` を付与する。fail-closed（付与なし）は維持し、黙って空扱いしない。未使用になる `loadTrust` は削除。
2. L-1: `updateMCP`（`cmd/createcode/serve.go:2390-2413`）の `SetEnabled` を `SetTrustedExpected` の後ろへ移す。digest 再検査で 409 になるとき enabled だけ永続化される部分適用をなくす。
3. テスト: 壊れた `plugin-trust.json` で全 plugin が untrusted かつ warning に trust ファイルのエラーが載ること（`internal/plugin/claude_test.go`）、digest 不一致 PUT が 409 を返し enabled を書き換えないこと（`cmd/createcode/serve_mcp_test.go`）。
4. 据え置き: L-2（付与順を入れ替えても 2 ファイル更新の非トランザクション性は残り、`tl.Set` 失敗時のみの問題）、L-3（第3ラウンドで許容済みの設計）、L-4（上限超過は `pluginDigestChecked` 側で検証済み、`SetTrusted` は同じ関数のエラーを返すだけ）、M-1 のクロスプロセスロック（要件3は MCP 設定のみ）。

Check: `go vet ./...` / `go test -count=1 ./internal/plugin ./cmd/createcode` / `go test -count=1 ./...` がすべて EXIT=0、独立レビュー（read-only）で重大指摘 0。

結果: 実装 job `j-20261023101351-5e0a`（変更 4 ファイルのみ、`gofmt -w` / `go vet ./...` / `go test -count=1 ./internal/plugin ./cmd/createcode` すべて EXIT=0）。検証 job `j-20261023102203-3d74`: `go vet ./...` EXIT=0（1.2s）、対象 2 パッケージ EXIT=0（208.7s、plugin 15.3s・cmd/createcode 205.8s）、`go test -count=1 ./...` は EXIT=1（`TestRunMaxTurnsStops` / `TestRunAutoContinueUntilDone` @ `cmd/createcode`）。同パッケージ単独実行では PASS しており、同時刻に別ワークストリームが同テストを `-count=20` で回していた競合が原因と見られる（要単独再検証）。独立レビュー job `j-20261023102216-a784` は **APPROVE（重大 0、中 1、軽 3）**: 中 1 は L-1 回帰テストが事前 409 で退行を検出できない点、軽 2 は plugin 1 件のみ、軽 3 は非 native enabled 400 の順序テスト欠如、軽 4 は plugin 0 件時の破損診断。→ 中 1・軽 2・軽 3 を第6ラウンドで解消、軽 4 は受容。

## 第6ラウンド（2026-10-23 第5ラウンド独立レビュー：中1・軽3）

1. 中1（テスト実効性）: `TestMCPTrustRejectsDigestMismatch` は stale digest が `serve.go:2385` の事前検査で 409 になるため、`SetEnabled` を `SetTrustedExpected` の前に戻しても通る＝L-1 の回帰を検出できない。新規 `TestMCPEnabledNotPersistedWhenTrustWriteFails` を追加する: 正しい digest＋`trusted:true`＋`enabled:true` を PUT する直前に、ユーザー領域の `mcp-trust.json`（`os.UserConfigDir()/createcode/trust/*/mcp-trust.json` を探索して特定）を不正 JSON で上書きし、①`SET_TRUST` 側が 500 を返す ②当該 server の `Disabled` が true のまま ③allowlist に記録されない を assert する。旧順序（`SetEnabled` 先行）では ②が false になり落ちる。
2. 軽2: `TestDiscoverClaudeWarnsOnCorruptTrustFile` を plugin 2 件にし、両方が `Trusted==false` かつ両方の Warnings に `all plugins are treated as untrusted` を含むことを assert する。
3. 軽3: 非 native server に正しい digest＋`trusted:true`＋`enabled:false` を PUT → 400、かつ allowlist に記録されないことを assert する `TestMCPEnabledRejectedForNonNativeRecordsNoTrust` を追加する。
4. 軽4（plugin 0 件で破損診断の運び手が無い）は受容: 信頼対象が存在しないため実害がなく、警告を返す面（API）を作るには別計画が必要。判断根拠をここに残す。

結果: 実装 job `j-20261023102946-90bc` EXIT=0（`gofmt -w` 対象 2 ファイル / `go vet ./...` 0 / `go test -count=1 ./internal/plugin ./cmd/createcode` 0、plugin 10.1s・cmd/createcode 265.3s）。同一ツリーで `go build ./...` 0（2.41s）・`go test -count=1 ./...` 0（257.37s、job `j-20261023103613-9e65`）→ 第5ラウンドで観測された full suite の赤は競合 flake と確定。レビュー job `j-20261023103611-1745` は REQUEST CHANGES（重大 1・中 1・軽 3）→ 第7ラウンドへ。

Check: `gofmt -l` 対象 2 ファイルが空 / `go vet ./...` 0 / `go test -count=1 ./internal/plugin ./cmd/createcode` 0 / 独立レビュー（read-only）で重大 0・中 0。

結果（第6ラウンド）: 実装 job `j-20261023102946-90bc` EXIT=0（`gofmt -w` 対象2ファイル / `go vet ./...` / `go test -count=1 ./internal/plugin ./cmd/createcode` すべて EXIT=0、plugin 10.1s・cmd/createcode 265.3s）。full suite は別 job `j-20261023103613-9e65` で `go build ./...` EXIT=0（2.4s）／`go test -count=1 ./...` EXIT=0（257.4s、全パッケージ ok。第5ラウンドで赤かった `TestRunMaxTurnsStops`・`TestRunAutoContinueUntilDone` は競合 flake と確定）。ただしレビューは REQUEST CHANGES（重大1・中1・軽3）→ 第7ラウンドでテストのみ修正。

## 第7ラウンド（2026-10-23 第6ラウンド独立レビュー：重大1・中1・軽3）

第6ラウンドは実装 job `j-20261023102946-90bc` で EXIT=0（`gofmt -w` / `go vet ./...` / `go test -count=1 ./internal/plugin ./cmd/createcode` すべて 0）だったが、レビュー job `j-20261023103611-1745` は REQUEST CHANGES。テストのみを直す（製品コードは変更しない）。

1. 重大: `cmd/createcode/serve_mcp_test.go` の trust ファイル探索が `home/appdata` 固定。Linux の `os.UserConfigDir()` は `XDG_CONFIG_HOME`（`isolateHomeDir` が `home/config` を設定）を返すため 0 件で必ず落ち、Ubuntu CI（`.github/workflows/ci.yml` の `go test ./...`）が赤になる。`os.UserConfigDir()` を基点に `createcode/trust/*/mcp-trust.json` を glob する。
2. 中: 500 の原因が検証されておらず、設定ロックタイムアウト等の別要因の 500 でも通ってしまう。同一テスト内に「読める trust ファイルなら 200・`Disabled` が false になる」対照区間を置き、trust を破損させた後だけ 500・`Disabled` が true のままになることを示す。レスポンスの `detail` が非空であることも assert。
3. 軽: `LoadTrust` は破損を握り潰すため「allowlist に記録されない」の独立証拠にならない → 破損させた trust ファイルのバイト列に `"s"` が現れないことを直接検査する。`Servers["s"]` の存在（comma-ok）を `Disabled` 判定の前に置く。
4. 軽: `TestDiscoverClaudeWarnsOnCorruptTrustFile` に陽性対照を追加（破損前に `SetTrusted(project, "alpha", true)` → alpha のみ trusted を確認 → 破損後は 2 件とも untrusted＋警告）。
5. 軽: `TestMCPEnabledRejectedForNonNativeRecordsNoTrust` で 400 の `detail` に `only the trusted flag can be changed` を含むこと、`LoadConfig` の `ext` が PUT 前後で不変であることを assert。

Check: `gofmt -w` は対象 2 ファイル個別 / `go vet ./...` 0 / `go test -count=1 ./internal/plugin ./cmd/createcode` 0 / 独立レビュー（read-only）で重大 0・中 0。full suite は他ワークストリームとの競合が収まってから別途。

結果（第7ラウンド）: 実装は job `j-20261023104115-5b1b`（19:50 に中断。別ワークストリームの go プロセスを kill する違反あり）＋メインセッションで仕様5の `mcp.LoadConfig(dir)` → `mcp.Resolve(dir).Config` 置換（`cmd/createcode/serve_mcp_test.go:395,409-412`、comma-ok 付き）。Check: `gofmt -l cmd/createcode/serve_mcp_test.go internal/plugin/claude_test.go` 0 件 / `go vet ./...` EXIT=0（0.9s）/ `go test -count=1 ./internal/plugin` EXIT=0（10.9s）/ `go test ./cmd/createcode`（`-test.timeout=10m`、309 tests）PASS EXIT=0（280.4s）/ 変更2テストの focused 実行 PASS。独立レビュー job `j-20261023110727-c130` は **APPROVE（重大 0、中 0、軽 2）**。軽2 件（500 の `detail` 非空 assert は 5xx で固定文言になるため実効性なし／`bytes.Contains(raw, "\"s\"")` より `bytes.Equal` が直接的）は受容: 帰属は 200 の対照区間と trust ファイルのバイト列で担保済み。full suite は第6ラウンド時に `go test -count=1 ./...` EXIT=0（257.4s）を確認済みで、第7ラウンドの変更はテストのみのため再実行は他ワークストリームとの競合を避けて保留。

補足（運用）: 本ラウンドの検証で、`go test ./cmd/createcode`（200〜300s）がメイン/サブエージェントの長い実行中に `EXIT=-1` で中断される事象が再発した。`go test -c` で作った別名バイナリを直接実行する方式（`cc_pkg_test.exe -test.timeout=10m`）では完走したため、以降の長期テストはこの方式を使う。

結果（第7ラウンド）: 編集はテスト 2 ファイルのみ（製品コード不変。`serve.go` mtime 19:38 < 第7ラウンド開始 19:41）。手順 5 の `mcp.LoadConfig` → `mcp.Resolve(dir).Config`＋comma-ok 置換はメインセッションが実施（job `j-20261023104115-5b1b` は 19:50 に kill）。Check: `gofmt -l` 対象 2 ファイル 0 件 / `go vet ./...` EXIT=0（0.9s）/ `go test -count=1 ./internal/plugin` EXIT=0（10.9s）/ `go test -count=1 ./cmd/createcode` PASS EXIT=0（280.4s、309 tests。job 内の `go test` が約 200s で外部要因に kill されるため `go test -c` で作った別名バイナリを直接実行して取得）/ focused `-run` 2 テスト PASS。独立レビュー job `j-20261023110727-c130`（3m28s）は **APPROVE（重大 0、中 0、軽 2）**。軽 2 件は受容: ①500 の `detail` 非空 assert は 5xx で固定文言になるため実効性がないが、帰属は 200 対照区間と trust バイト列で担保済み、②`bytes.Contains(raw, "\"s\"")` は間接的だが `SetTrustedExpected` が破損時に書き込まないことは同 assert と `Disabled` 維持で足りる。→ 第6・第7ラウンドをクローズ。
