# CreateCode 引き継ぎ書（2026-12-13 更新）

Claude Code および他のコーディングエージェントが現在の作業を引き継ぐための最新ブリーフ。
旧版 [`createcode-handoff-2026-11.md`](archive/createcode-handoff-2026-11.md)（`fix/createcode-recovery-safety` / `c58d722`）を置き換える正本。

> **2026-12-11 決定（スコープ縮小）**: `v0.10.0` の対象を Android / iPhone（iOS）を含む 5 OS から **Windows / macOS / Linux の 3 デスクトップ OS** へ縮小した。対象はデスクトップアプリ（Wails）・CLI・`createcode serve --web` のデスクトップブラウザ UI。モバイル関連コード（`serve --web` ペアリング・Tailscale `tsnet`・PWA・Web Push）はコードベースに残すが、`v0.10.0` では**実験的**（未対応・リリース検証なし・実機受け入れなし）。正式なモバイル対応（PWA 堅牢化・Capacitor ネイティブシェル）は `v0.11.0` 以降。`v0.10.0` の実機受け入れは Windows を実機、macOS / Linux を GitHub Actions ランナーの起動・スクリーンショットスモークジョブで行う（未署名 macOS の Gatekeeper 初回起動フローはこのジョブの対象外）。これ以降の記述は決定時点の履歴として残す。

- **対象ツリー**: `C:\src\createcode\.claude\worktrees\auto-skill-selection-02a954`
- **ブランチ / コミット**: Phase 0（PR #143）・Phase 1 Part 1（PR #144、`phase1/workspace-trust`）は `master` へマージ済み。Phase 1 Part 2（PR #145、`phase1/sandbox-mcp-control`）も `master` へマージ済み。Phase 1 Part 3（PR #146）・Part 4（PR #147）も `master` へマージ済み（Phase 1 完了）。Phase 2 Part 1（資格情報ストア刷新＋PTY 統一、PR #148）も `master` へマージ済み。Phase 2 Part 2（PR #149、`phase2/desktop-3os-cli`）も `master` へマージ済み（Phase 2 完了）。Phase 3 Part 1（Web 統合配信＋`tsnet`＋QR ペアリング）は `phase3/web-serve-tsnet`（`origin/master` @ `3fbf29d` から分岐）で PR 作成、`master` へのマージは利用者の承認待ち。
- **目標**: Linux / Windows / macOS / Android / iPhone の 5 OS で既製品レベル以上の UX を備えた OSS 初回リリース **`v0.10.0`**（詳細工程：[`docs/createcode-v0.10.0-roadmap.md`](createcode-v0.10.0-roadmap.md)）

## 1. 現在の到達点（確認済み・2026-12-10）

- **コアエンジン（Go 1.27）**: CLI・HTTP API（`internal/server.Serve`＋OpenAPI 3.1 自動同期）・複数プロバイダ（OpenAI 互換 / Anthropic / Gemini）・Worktree / Workflow / Schedule / MCP（OAuth 2.1 + PKCE + RFC 7591 済み）/ Skill / Hooks 基盤が稼働。
- **デスクトップ UI（Wails v3 + React 19）**: デザイン全面改修の段 0〜段 6・F1・C1〜C4・F2・Playwright e2e CI まで完了。
- **Phase 0 完了状況**:
  | 項目 | 状態 | 実測 |
  |---|---|---|
  | F2 画面確認（cc-design-verify） | 完了 | e2e 8 窓 × 5 場面 + axe：レビュー修正後の最終実行で 40/40 通過（再試行なし）。既知指摘 36 件 → **0 件**（color-contrast 15・target-size 21 を解消）。新規の切れ・はみ出し・コントラスト指摘 0 |
  | F3 文書整合 | 完了 | 読み取り専用監査 4 本で 200 主張を照合、確認済み不一致 26 件を修正 |
  | `/code-review`（high） | 完了 | 6 件（重要 1・軽微 5）すべて修正 |
  | `/security-review` | 完了 | 高信頼の脆弱性 0 件（トークンの扱い・HTML 出力・新規スクリプトを確認） |
  | フロントのゲート | 通過 | `npm run typecheck`・`lint`・`check:design`・`build` 成功、`npm test` 797/797 |
  | `master` マージ | 完了 | PR #143 を利用者の承認でマージ |
- **未検証（別ゲート）**: Wails 実機ウィンドウ・スクリーンリーダー・ダーク表示の axe（e2e の axe はライト表示のみ）・実機スマホ。
- **既知の不安定さ**: e2e は負荷時に 1〜2 本が待ち時間超過（後片付けフック等）で落ちることがある。単独再実行で通過を確認済み。

## 2. Phase 1 の進捗

### 完了：Part 1（PR #144、`phase1/workspace-trust`、マージ済み）

| 項目 | 内容 | 検証 |
|---|---|---|
| Workspace Trust（VS Code モデル） | `internal/workspacetrust`：信頼一覧は `os.UserConfigDir()/createcode/workspace-trust.json`（リポジトリ同梱の信頼は無視）。親フォルダの信頼を継承し、最も近い記録が優先（子の「信頼しない」が親に勝つ）。ファイルシステムのルートは信頼不可。一覧が壊れていれば未信頼扱い（fail closed）かつ上書き拒否。書き込みは O_EXCL ロック（3 秒待ち・30 秒で失効）＋一時ファイル置換 | 単体 8 本（継承・兄弟の接頭辞一致を拒否・symlink・ルート拒否・破損・同梱信頼無視・並行 8 書き込み・失効ロック） |
| Restricted Mode の遮断 | 未信頼なら `.createcode/permissions` の `allow` / `allow=…:pattern` / `allow_cmd` を無効化（`deny` / `ask` / `deny_path` / `deny_cmd` は有効のまま）。`.createcode/hooks.json` も読まない（警告を出す）。`.createcode/config` の `env.*`（`PATH`・`GIT_CONFIG_*`・`NODE_OPTIONS` 等）も子プロセスへ渡さない（`/security-review` の指摘で追加） | `approval` / `hooks` の回帰テスト。既存テスト 7 本は `workspacetrust.TrustForTest` で明示的に信頼付与 |
| API / CLI / UI | `GET/PUT /api/v1/workspace/trust?cwd=`（PUT は管理者のみ、`scope: "workspace"|"parent"`）。`createcode trust status|grant|revoke|forget|list [--parent]`。設定「メモリとフォルダのモード」に「作業場所の信頼」欄 | サーバーテスト 2 本・フロント単体 3 本。隔離環境で 1280×720 ライト／375px ダークを実測（はみ出しなし、信頼付与の反映 27ms） |
| `plugin trust` 堅牢化 | digest キャッシュを 256 件の LRU に変更、信頼ファイル更新をクロスプロセスロックで直列化、付与直前にキャッシュを使わず digest を再計算し不一致なら拒否 | `cmdc` 実装＋Claude レビュー。テスト 4 本（LRU・並行 8 付与・失効ロック・途中変更で拒否） |

### 完了：Part 2（PR #145、`phase1/sandbox-mcp-control`、マージ済み）

| 項目 | 内容 | 検証 |
|---|---|---|
| classify モードの穴 | 未信頼フォルダーでは許可リストの `go build` / `go vet` / `go test`（リポジトリのコードを実行）を自動許可しない（`ClassifyCommandRestricted`、`Policy.Restricted()`） | `approval` 回帰テスト（未信頼は確認へ、信頼済みは自動、`git status` は両方自動） |
| `plugins.json` ツール | 未信頼フォルダーでは実行用に登録しない（`plugin.LoadForRun`、登録箇所 2 つ＝`core/registry.go`・`serve_schedule.go`）。一覧 API は `restricted` を返す | `plugin` 単体テスト・`/security-review` で他の実行経路なしを確認 |
| 開発サーバー | `createcode devserver --serve` は未信頼フォルダーで起動を拒否しコマンド全文を表示（`--allow-untrusted` で明示的に許可）。検出 API は `workspaceTrusted` を返す。サーバー側に起動経路はなし | CLI テスト |
| `plugin trust` 期待値 digest | `plugin.SetTrustedExpected`（ロック中と非キャッシュ再計算の両方で照合）、`PUT /api/v1/plugins` の `digest`（不一致 409）、`createcode plugin trust <name> --digest`・`plugin show`。一覧 API は全プラグインに `digest` | 単体・サーバーテスト（一致で付与、不一致で 409 かつ信頼ファイル不変） |
| 外部 MCP の `enabled` | `.mcp.json` 等の外部定義はファイルを書き換えず、利用者側の上書き（信頼ファイルの `disabled`）で無効化。上書きは無効化のみ有効で信頼は付与しない。外部定義への `trusted`＋`enabled` 同時変更は 400 | サーバーテスト（定義ファイル不変・信頼未記録・同時変更拒否）＋隔離環境で実機確認 |
| ローカル MCP 起動前同意 | 信頼付与前にコマンド全文（引数ごとに折り返し、`${NAME}` 展開の注記）・定義元・環境変数名を表示する同意ダイアログ。付与は表示時の digest に結び付け | フロント単体 5 本（全文表示・digest 送信・取消で未信頼・Esc で設定画面を閉じない・見出し ID）＋隔離環境実測 |
| MCP CIMD | 認可サーバーが `client_id_metadata_document_supported` を示し、`CREATECODE_MCP_CLIENT_METADATA_URL`（https・パス必須・フラグメント不可）が設定されていれば、その URL を `client_id` に使用（動的登録より優先、登録は保存しない）。どちらも不可なら明示エラー | OAuth テスト 3 本（CIMD 使用時は登録エンドポイント未呼び出し、非対応時は DCR、http URL は無視） |
| 会話画面の Restricted Mode | 未信頼フォルダーの会話に 1 行通知（「フォルダーの信頼を確認」で設定へ）。承認ボックスは未信頼時に「常に許可」を出さず理由を表示。CreateCode 自身が作る非公開セクションの作業場所ルートは、利用者の判断が未記録なら一度だけ信頼を付与 | 隔離環境で 1280×720 ライト／375px ダークを実測：左端は composer と一致（322.5px／16px）、はみ出しなし |

検証の実測（Part 2）：`go test -race -count=1 -timeout=1200s ./...` はレビュー修正後の最終実行で失敗 0（74 パッケージ）。途中の実行で `internal/githubflow` の既存テスト 1 本が Windows のロックファイル `Access is denied` で一度落ちた（本 PR 未変更、`-count=5` 単独・最終実行とも通過）。`npm test` 806/806、`typecheck`・`lint`・`check:design`・`build` 通過。e2e 8 窓 × 5 場面 + axe は 39/40（1 本は後片付けフックの待ち時間超過＝既知の負荷時不安定、単独再実行で通過）。`/security-review` は高信頼の脆弱性 0 件、`/code-review`（high）は 7 件（重要 1・軽微 6）すべて修正。

### 完了：Part 3 項目 1（PR #146、`phase1/sandbox-and-control`、マージ済み）

| 項目 | 内容 | 検証 |
|---|---|---|
| 既定の承認モード `sandbox` | `CREATECODE_APPROVAL_MODE` 未設定（または `sandbox` / `auto`）で有効。境界内の呼び出し（フォルダー内の編集、OS サンドボックス内のコマンド、`sandbox.json` の `auto_allow_domains` に載ったホストへの `webfetch`）は確認なしで実行し、監査ログに `sandbox boundary` と記録。build モードの編集一括許可はこのモードでは外し、リスク判定に置き換え（`serve.go` の `policyMode`）。繰り返し呼び出しガードと明示的な `deny` / `ask` は従来どおり優先 | `approval` / `risk` 単体、サーバーテスト 2 本（フォルダー内は確認なしで書ける、承認済み契約計画の対象外ファイルは `risk_outside_plan` で止まる） |
| 2 段階リスク分類 | `internal/risk`：`TierBoundary` / `TierHigh`。高リスク理由は `network`・`destructive`・`outside_workspace`・`protected_path`・`outside_plan`・`unsandboxed`・`unknown_tool`（承認理由コード `risk_*`、UI は承認ボックスに理由文を表示）。保護パスは `.git`・`.createcode`・`.claude`・`.vscode`・`.idea`・`.husky`・`.github/workflows`・`.mcp.json`・`.envrc`・`.env*`。未信頼フォルダーのコマンドは `risk_untrusted_workspace` で確認へ | `risk` 表テスト（引数キーの大小違い・NTFS 別名・symlink 脱出を含む） |
| Windows の OS サンドボックス実行 | bash は AppContainer 内の `cmd.exe` で実行（書き込みはフォルダーと作業用一時領域のみ、ネットワークなし、PATH は全アプリパッケージが読める場所のみ追加）。起動できなければ実行せず `sandbox: false` での再試行（＝承認）を促す。保護パスは実行前に写しを取り、実行後に変更を復元・追加分を削除（上書き前の内容は `.createcode/sandbox-undone/` に保存）。保護ディレクトリとその上位は実行中ずっと削除共有なしで開いて改名を防ぐ。macOS / Linux はコマンドを毎回確認し、会話画面に 1 行通知 | Windows 実機テスト（フォルダー内書き込み可・外は不可・`cd` 分割／キャレット／改名／`icacls` での保護パス改変がすべて元に戻る） |
| 契約型／助言型の計画 | `submit_plan` の計画は `kind: "contract"`。承認後はファイル一覧の外への編集を確認へ回す（一覧が空なら制限なし）。`update_plan` は「チェックリスト」（助言のみ）と表示 | 計画パネル単体テスト、隔離環境で 1280×720 ライト／375px ダークを実測 |
| API / UI | `GET /api/v1/sandbox/status?cwd=`（モード・サンドボックス有無・理由・信頼・自動許可ドメイン・保護パス）。設定「メモリとフォルダのモード」に読み取り専用の「サンドボックス」欄 | サーバーテスト、フロント単体 5 本 |

検証の実測（Part 3 項目 1）：`go test -race -count=1 -timeout=1200s ./...` は 76 パッケージ失敗 0、レビュー修正後に変更 6 パッケージ（`tool`・`risk`・`sandbox`・`sandboxmode`・`approval`・`server`）を `-race` で再実行し失敗 0。desktop モジュールの build / vet / test 通過。`npm test` 811/811、`check`・`check:design`（新規指摘 0）・`build` 通過。e2e 8 窓 × 5 場面 + axe：計画の 1 行追加で 960×516 の「Plan details」がウィンドウ外に出たため、待機中は本文内へ移して解消。Go の race テストと同時実行した全体は 35/40（後片付けフックの停止・実行中表示の待ち超過）、負荷なしで該当 4 場面を再実行して 31/32、残る 1 本（場面 1・960×1032 の後片付けフック停止）は単独 3 回連続で通過＝Part 2 と同じ既知の不安定。`/code-review`（high）は 3 件（重要 3）すべて修正。

`/security-review` の指摘 4 件（引数キーの大小違いでの判定すり抜け、NTFS 別名パス、`replace` の全体走査、サンドボックス内からの保護パス書き換え）はすべて修正済み。AppContainer SID への拒否 ACE はこの開発機で効かなかったため使っていない（KNOWN-ISSUES 11）。

### 完了：Part 4 実行制御 API と UI（`phase1/execution-control`、PR 作成済み・マージ承認待ち）

Phase 1 の残り項目（ロードマップ Phase 1 タスク 2・3）を実装し、Phase 1 の完了ゲート（主要 UI 操作 `< 100ms`）を実測した。Go の API・テストは `cmdc`（DeepSeek、`--no-skills --skill .claude/skills/cc-go-backend`）、UI と境界レビューは Claude。

| 項目 | 内容 | 検証 |
|---|---|---|
| wall-clock timeout | `POST /api/v1/prompt` の `timeoutSeconds`（0＝サーバー既定、1〜86400）、既定は `CREATECODE_RUN_TIMEOUT`（Go の duration、未設定＝上限なし）。`run.timeout_ms` に記録し、`context.WithTimeoutCause` で適用。上限で止まった実行は `failed`＋`stop_reason: "wall-clock"`＋`wall-clock timeout after 30m0s`（利用者の停止＝`cancelled` と区別）。`GET /api/v1/runs/limits`。設定「メモリとフォルダのモード」に「実行の時間上限」（サーバーの既定／15 分〜4 時間）、既定値を取得できなければ「取得できません」と表示。会話の実行カードに「30分の時間上限で停止しました。」 | サーバーテスト（1 秒上限で failed＋wall-clock＋失敗通知、範囲外は 400、limits）、フロント単体 |
| 失敗ステップからの再試行 | `run.RetryEligibility`（理由コード：`not_agent`・`already_retried`・`completed`・`unknown_outcome`・`not_failed`・`use_resume`・`open_intents`・`newer_run`・`session_busy`、詳細 API ではさらに `active`・`workspace_missing`）、Run 詳細の `retry`（`failed_tool` 付き）、`POST /api/v1/runs/{id}/retry`（所有者ガード・`Idempotency-Key` 必須・1 実行につき 1 回＝`run_retry`）。新しい実行は元の会話・フォルダー・モード・エージェント・時間上限を引き継ぎ「失敗した手順から続け、成功済みの手順はやり直さない」指示で始まる。UI は実行カードに「bash から再試行」等、不可なら理由文、旧サーバーでは「再試行の可否はサーバーから提供されていません」 | `run` 単体（全理由コード）、サーバーテスト（202/409/404・キー必須・詳細の `retry`）、フロント単体 |
| 実行中のキュー | `GET /api/v1/inject?session=&runID=`（POST と同じ所有者・作業フォルダー確認、別セッションの runID は空一覧）。実行中に追加した指示を会話の末尾にグレーで「あなた · 待機中」と表示し、モデルが読むと消える（送信直後＋2 秒ごとに再取得）。取得できないサーバーでは「待機中の指示をこのサーバーから取得できません」 | サーバーテスト、フロント単体 |
| `Esc` 単押し中断 | 会話タブで実行中に `Esc`：実行を止め、下書きとここまでの変更は残す（「実行を止めています。下書きとここまでの変更は残ります。」）。ダイアログ・メニュー・候補一覧・会話オプションが開いているとき、入力欄（メッセージ入力欄以外）や作業ペインにフォーカスがあるときは反応しない | フロント単体（判定関数）。実画面での中断操作は未確認（偽モデルの実行が即時に終わるため） |
| `Esc×2` / `/rewind` 粒度別復元 | 実行していないときに 500ms 以内の `Esc` 2 回、または入力欄の `/rewind`（コマンド候補にも表示、サーバーへは送らない）で巻き戻しパネルを開く。直近 8 件の依頼から選び、「コードと会話」「会話のみ」「コードのみ」を選択。サーバーは `POST /sessions/{id}/rewind` の `mode: both|conversation|code`（`code` はファイルだけ戻し、メッセージとチェックポイントは残す）、CLI は `createcode rewind --code-only`。会話を戻すと選んだ依頼文を入力欄に戻す（下書きがあれば下書きを優先）。「コードのみ」は再生成・「ここまで巻き戻す」では出さない（会話が残るため重複送信になる） | `rewind` 単体（3 モード）、サーバーテスト（mode 検証）、CLI テスト、フロント単体、隔離環境で Esc×2 → 依頼選択 → 「会話のみ」で依頼文が入力欄へ戻ることを確認 |
| 新規会話の初回添付 | 既存の「＋」メニュー・ドロップ・貼り付けに加え、空の「新しいタスク」入力欄に「ファイルを添付」ボタンと「ドロップや貼り付けでも添付できます。最初のメッセージと一緒に送信されます。」を常時表示（文字入力・添付後は隠す） | 隔離環境 1280×720 で表示確認 |
| 400ms 未満のスピナー禁止 | `useDelayedFlag`（400ms 経過後だけ true）。送信ボタンと巻き戻しの読み込み・適用に適用 | フロント単体 |
| ストリーム描画の非ブロック化 | トークン／差分イベントごとの会話再読み込みで、メッセージ・イベントの state 更新を `startTransition` に入れ、入力・スクロール・クリックを優先 | 下記の実測 |
| 費用・トークン合計の UI | `/api/v1/usage` は Home の「使用量」ウィジェットに接続済み（単価のないモデルを使った期間は費用を出さず「値段のないモデルを使ったため、費用は出していません。」） | 既存テスト |

**主要 UI 操作の実測（Phase 1 完了ゲート）**：隔離環境（`design_env.py`、偽モデル）を headless Chromium（Playwright、アニメーション無効）で操作し、Event Timing API で入力から次の描画までの最大時間を測定（16ms 未満の操作は記録されないため 0 と表示）。

| 操作 | 1280×720 ライト | 375×812 ダーク |
|---|---|---|
| 会話タブへの切替 | 32ms | 24ms |
| 入力欄への 20 文字入力（1 文字ごとの最大） | 16ms | 16ms |
| `Esc×2` で巻き戻しパネルを開く | 16ms 未満 | 16ms 未満 |
| `Esc` で巻き戻しパネルを閉じる | 16ms 未満 | 16ms 未満 |
| 実行記録の展開 | 16ms | 16ms |
| Home タブへの切替 | 24ms | 16ms |
| 横方向のはみ出し | なし | なし |

すべて `< 100ms`。差分ビューの展開は偽モデルの会話に差分がないため測っていない。

検証の実測（Part 4）：`go build ./...`・`go vet ./...` 通過（desktop モジュールも）。`go test -race -count=1 -timeout=1200s ./...` は 76 パッケージ通過、失敗は `internal/githubflow` の 1 本（ロックファイル `Access is denied`、本 PR 未変更、単独 `-count=3` で通過＝Part 2 と同じ既知の不安定）。レビュー修正後に変更パッケージ（`run`・`rewind`・`agent`・`cmd/createcode`）を `-race` で再実行し通過。`npm test` 817/817、`check`・`lint`・`check:design`（新規指摘 0、既知リストの変更なし）・`build` 通過。e2e 8 窓 × 5 場面 + axe はレビュー修正後の最終実行で 40/40 通過（再試行なし）。`/security-review` は高信頼の脆弱性 0 件（再試行・キュー一覧・limits・rewind code の認可と経路を確認）。`/code-review`（high）は 7 件（重要 4・軽微 3）すべて修正：「コードのみ」が再生成で重複送信になる、時間上限の記録失敗で受付済みの実行が残る、再試行の冪等キー固定で一時的な失敗が再生される、入力欄の `Esc` で実行が止まる、ほか。

**未検証（別ゲート）**：実画面での `Esc` 中断・キュー表示・時間上限停止・再試行ボタン（偽モデルでは実行が即時に終わる。API と表示はテストで確認）、Wails 実機ウィンドウ、スクリーンリーダー、実機スマホ。

### Phase 1 の完了状況と Phase 2 への引き継ぎ

Phase 1 のタスク 1〜5（承認疲労の解消、割り込み・復元・速度、実行可視性 API、Workspace Trust、Plugin / MCP 堅牢化）は Part 1〜4 で実装済み。完了ゲートの「主要 UI 操作 `< 100ms`」は上の実測で満たした。「Workspace Trust / MCP / Plugin のセキュリティ回帰テスト全通過」は Part 1〜3 のテストが今回の `-race` 全体実行で通過。Part 4 の `master` マージ後に Phase 1 完了とする。

Phase 2（Desktop 3 OS ネイティブ完成＋CLI 磨き込み）へ持ち越すもの：

1. **OS サンドボックスの残り**：macOS（Seatbelt）／Linux（Landlock / bubblewrap）のコマンド用サンドボックス。AppContainer でユーザープロファイル配下のツールが見つからない問題、サンドボックス内の `git init` 失敗。
2. **CLI の実行制御**：今回の API（timeout・retry・rewind `code`）を対話 CLI の `/rewind` `/tree` `/fork` と合わせて TUI へ接続（ロードマップ Phase 2 タスク 4）。`createcode rewind --code-only` は実装済み。
3. **実機受け入れ**：Windows 11 / macOS / Linux 実機で `Esc` 中断・キュー・再試行・時間上限を通し確認（Phase 2 完了ゲートに含める）。
4. **Part 2 の残課題（軽）**：CIMD メタデータ文書の既定 URL、同意ダイアログの展開後表示。

## 2b. Phase 2 の進捗

Phase 2 はレビューしやすさのため 2 本に分割する。Part 1＝OS 基盤（資格情報ストア＋PTY）、Part 2＝3 OS ネイティブデスクトップ UX＋CLI 磨き込み。

### 完了（実装）：Part 1 資格情報ストア刷新＋PTY 統一（PR #148、`phase2/secretstore-pty`、マージ済み）

暗号設計・鍵管理・信頼境界・レビューは Claude、OS 別バックエンド（wincred / DPAPI ファイル / Keychain / Secret Service）と go-pty 移行・テストは `cmdc`（DeepSeek、`--no-skills --skill .claude/skills/cc-go-backend`）。

| 項目 | 内容 | 検証 |
|---|---|---|
| `secrets.json` v3（封筒暗号） | 乱数 32 バイトの KEK を OS 資格情報ストアにだけ置き、KEK が乱数 32 バイトの DEK を AES-256-GCM で包む。各エントリーは DEK で AES-256-GCM（書き込みごとに新しい 96bit nonce）。AAD：DEK＝`createcode-secrets-v3`＋バックエンド名＋kid、エントリー＝kid＋名前（名前間の入れ替え・別ストアへの持ち込みは復号失敗）。新しい KEK は保存後に読み戻して定数時間比較してから使う。KEK はプロセス内にキャッシュ、バックエンドの失敗は 30 秒だけ記憶（鍵束が開かないときに毎リクエスト待たない） | `internal/config` 単体：平文が残らない・名前入れ替えで復号不可・nonce 再利用なし・KEK が `secrets.json` に出ない・バックエンド名書き換えで復号不可・並行 12 書き込みで欠落なし・失敗キャッシュ |
| 保存先（`kek.backend`） | Windows：`wincred`（汎用資格情報、`CRED_PERSIST_LOCAL_MACHINE`＝ローミングなし、32 バイトのみ＝2,560 バイト上限と無関係）→ 失敗時 `dpapi-file`（`secrets.kek.dpapi`、DPAPI＋用途エントロピー）。macOS：`keybase/go-keychain`（汎用パスワード、同期なし、`/usr/bin/security` は使わない。cgo 必須、cgo なしビルドはファイルへ）。Linux：Secret Service（godbus、セッションバス、`plain` セッション、ロック時は解錠プロンプト 60 秒）→ デーモンなしは `file`（`secrets.kek`、0600）。自動選択では OS バックエンドが書き込みを拒否しても次へ落ちる。`CREATECODE_SECRETS_BACKEND` の明示指定はその保存先だけ（黙って切り替えない） | 単体（偽バックエンドで拒否→ファイルへ、未知の明示指定はエラー）。DPAPI ファイルの往復・改ざん検出、`CREDENTIALW` のサイズ（amd64 80 / 386 52） |
| 鍵を失ったとき | 記録された保存先から KEK が取れなければストアを「ロック」扱い：値は読めないが暗号文は保持し、書き込み・削除は拒否（勝手に鍵を作り直して消さない）。`createcode doctor` に保存先とロック理由を表示 | 単体（KEK 削除→空・書き込み拒否・ファイル不変） |
| 移行 | v1（平文）・v2（Windows は DPAPI、それ以外は base64 平文）は最初の読み取りで v3 に書き換え（平文を次の書き込みまで残さない）。平文のバックアップは作らない。Windows の v2 は DPAPI 暗号文のまま `secrets.json.v2.bak` に一度だけ保存。この PC で読めない v2 エントリーは `legacy_dpapi` として保持。旧 v1→v2 移行が残した平文 `secrets.json.bak` は移行成功後に削除。別 OS から来た DPAPI 塊を平文と誤認しない | 単体（v1・v2 移行、外来 DPAPI 塊の保持、旧平文 `.bak` 削除、タブ入りの値） |
| ファイル書き込み | 同じフォルダーの一時ファイルを、1 バイト書く前に 0600／保護付き所有者のみ DACL（`SetNamedSecurityInfo`、`icacls` の PATH 起動を廃止）にしてから sync → 置換。Windows は読み取り中の置換失敗（共有違反）を短く再試行。`.createcode-secrets.lock` でプロセス間直列化 | 既存の ACL テスト（継承 ACE なし）・権限テスト |
| PTY 統一 | `aymanbagabas/go-pty` v0.2.3 で Windows ConPTY と macOS/Linux の Unix PTY を共通化（`internal/terminal/terminal_pty*.go`）。Windows：従来の `cmd.exe` コマンドラインと win32-input-mode 変換を維持、kill-on-close のジョブオブジェクト（go-pty が主スレッドハンドルを閉じるため起動直後に割り当て。入力はプロンプト表示まで止めるので子プロセスは漏れない）。Unix：`$SHELL`（絶対パスの実行可能ファイルのみ）か `/bin/sh`、`TERM=xterm-256color`、親側のスレーブを閉じて終了を検知、プロセスグループへ SIGHUP→SIGKILL（回収後は送らない）。終了コードを `exitCode` として返す。`Close` は冪等 | `internal/terminal`：出力・リサイズ・`exit 3` の終了コード・停止後のリサイズ拒否・二重停止・5 本起動停止でゴルーチンが戻る（Windows 実行、Linux は CI の ubuntu で実行） |
| CI | macOS ジョブ追加（cgo 有効で build、`internal/config` と `internal/terminal` の vet・race テスト）。Keychain 実装はここで初めてコンパイルされる | 本 PR の CI で確認 |

検証の実測（Part 1）：`go build ./...`・`go vet ./...` 通過。`GOOS=linux/darwin/windows × amd64/arm64`（`CGO_ENABLED=0`）の `go vet ./...` 通過、`windows/386` の build 通過。darwin＋cgo（Keychain）は Windows からクロスコンパイルできない（macOS SDK が要る）ため CI の macOS ジョブで確認する。`go test -race -count=1 -timeout=1200s ./...` はレビュー修正後の最終実行で 77 パッケージ通過・失敗 0（途中の 1 回は `internal/githubflow` の既知の不安定テスト 1 本がロックファイル `Access is denied` で失敗、本 PR 未変更、単独 `-count=3` で通過）。desktop モジュールの build / vet / test 通過（本 PR は desktop を変更していない）。`/security-review` は高・中の脆弱性 0 件。`/code-review`（high）は 6 件（重要 2・既存 2・軽微 2）すべて修正：Windows で読み取り中の置換が失敗する、ロックされた鍵束で毎回 60 秒待つ、読めない資格情報を `auth add` が上書きする、ほか。

**未検証（実機受け入れ、Phase 2 完了ゲートに含める）**：

1. **Windows 11 実機**：`createcode auth set` で資格情報マネージャーに `CreateCode/secrets-kek-<kid>` が 1 件でき、`secrets.json` が v3・`kek.backend = wincred` になること。既存 v2 からの移行（`secrets.json.v2.bak` 作成）と、Wails デスクトップ・`createcode-server` の同時起動中の保存。OS ストアの実往復テストは `CREATECODE_TEST_OS_KEYRING=1 go test -run TestPlatformKEKBackendsRoundTrip ./internal/config` で実行できる（既定では実ストアに触れない）。
2. **macOS 実機**：未署名ビルドで Keychain への保存・読み出し、ビルドし直したときの Keychain アクセス確認ダイアログ（バイナリのハッシュが変わるため「常に許可」が引き継がれない想定）、`AccessibleWhenUnlockedThisDeviceOnly` がログインキーチェーンで拒否された場合の再試行経路。
3. **Linux 実機**：GNOME Keyring / KWallet（Secret Service）での保存、ロック中の解錠プロンプト、SSH・デーモンなしで `file` へ落ちること、Wayland / X11。
4. **端末**：3 OS の実機で、デスクトップの端末ペインで対話シェル・リサイズ・`exit` の終了コード・停止後に子プロセスが残らないこと（Windows はタスクマネージャー、Unix は `ps -g`）。

**既知の制約**：`file` バックエンドは `secrets.json` 単体の持ち出しには有効だが、同じユーザーで動く他のプログラムからは守れない（`createcode doctor` に表示）。Secret Service は `plain` セッション（ユーザー専用のセッションバス上で、libsecret と同じ）。端末の子プロセスはサーバーの環境変数を引き継ぐ（従来どおり）。

### 完了（実装）：Part 2 3 OS ネイティブデスクトップ UX＋CLI 磨き込み（`phase2/desktop-3os-cli`、PR 作成済み・マージ承認待ち）

3 OS の HIG・画面設計・React/CSS・`InvokeSync` などの安全境界・レビューは Claude、CLI のストリーミング／コマンド配線／単体テストは `cmdc`（DeepSeek、`--no-skills --skill .claude/skills/cc-go-backend`）。`cmdc` は 100 ターン上限で停止したが成果物はそろっており、レビューで見つけた不具合は Claude が直した。

| 項目 | 内容 | 検証 |
|---|---|---|
| ウィンドウ外殻（`desktop/native_chrome.go`） | OS ごとの `WebviewWindowOptions` を純関数 `windowOptionsFor` で決める。Windows：枠なし＋`BackgroundTypeTranslucent`＋`Mica`。macOS：透明タイトルバー＋全面コンテンツ＋統合コンパクトツールバー（本物のトラフィックライトを使い、描かない）。Linux：枠あり＋GTK4 Header Bar（`LinuxMenuStylePrimaryMenu`）にメニューを渡す | `TestWindowOptionsPerOS`（全 OS の選択を Windows 上で検証） |
| メニュー（`desktop/app_menu.go`） | macOS：グローバルメニューバー（CreateCode／File／Edit／View／Window）。Edit メニューは必須（無いと WKWebView で ⌘C/⌘V/⌘A が効かない）。Quit は Quit ロールではなく自前の項目で、閉じるボタン・トレイと同じ「実行中の Run があれば確認」を通る。Linux：Header Bar の主メニューに同じコマンド＋「Hardware Acceleration」切替。Windows：メニューなし（枠なしバーとショートカット）。各コマンドは `createcode:menu {action}` をフロントへ送り、キー操作と同じ処理を通る（同じ操作が 300ms 以内に二重に届いたら 1 回だけ実行） | `TestBuildAppMenuPerOS`、フロント `createCommandGate` テスト |
| Linux GTK4 の安全境界 | `(*Menu).Update()` とラベル変更は必ず `application.InvokeSync` で包む（GMenu はスレッド安全でなく、メニューのコールバックは別ゴルーチンで走るため。Wails #6649）。コールバックは主スレッド外なので待っても固まらない | `TestGPUToggleRunsMenuUpdateThroughInvoker`（呼び出しが必ず invoker を通る） |
| GPU ポリシー（`desktop/gpu_policy.go`） | WebKitGTK のハードウェアアクセラレーション。優先順：`--webview-gpu` → `CREATECODE_WEBVIEW_GPU` → 主メニューで保存した選択（`os.UserConfigDir()/CreateCode/desktop-prefs.json`、0600、一時ファイル→置換）→ 自動（Nvidia 専用ドライバー `/proc/driver/nvidia/version` があれば `WebviewGpuPolicyNever`、なければ `OnDemand`）。フラグ・環境変数で決めたときはメニューの切替を無効表示。変更は再起動後に効く旨をラベルで示す | `TestResolveGPUPolicy`（9 通り）・`TestNvidiaDetection`・`TestDesktopPrefsRoundTrip`・`TestGPUToggleLockedWhenSetAtLaunch` |
| フロントの OS 判定（`features/app/platform.ts`） | `data-platform` / `data-chrome` を最初の描画前に `<html>` へ付ける。ネイティブ判定はホスト名 `wails.localhost`。ブラウザ検証では `?chrome=windows|mac|linux` で外殻だけを再現できる（実ウィンドウでは無視）。修飾キーは Apple＝Command、ほか＝Ctrl（Mac の Ctrl+K などは入力欄の Emacs キーに残す）。表記は `shortcutLabel`：Mac は `⇧⌘F` の記号順、ほかは `Ctrl+Shift+F`。設定ボタンの `kbd`・`aria-keyshortcuts`、検索ボタンのツールチップ、エディターの保存表記を置き換え | `platform.test.ts` 6 件 |
| OS 別の見た目（`nativeChrome.css`、`tokens.css` 末尾） | Windows：バー 32px、キャプションボタン 46px、Mica はバーだけに透かす（ページ本体は不透明）、Mica が無い環境でも読める 55% の色。macOS：バー 38px＋左 78px をトラフィックライトに空ける、`-apple-system`。Linux：バー 40px のツールバー（アプリ名なし・ドラッグ領域なし・窓ボタンなし）、`system-ui`。Web は従来どおり 44px | 下記の実測 |
| CI | `CI-B Desktop Go (ubuntu-24.04 / macos-latest)` を追加：GTK4＋WebKitGTK 6.0／Cocoa で cgo ビルド・vet・テスト。Wails は Linux・macOS で cgo 必須のため、Windows からのクロスビルドでは OS 固有部分を確認できない | 本 PR の CI で確認 |
| CLI ストリーミング | `provider.(*Client).ChatStreamResponse`：SSE を受けながら本文・ツール呼び出し（index ごとに断片を連結）・終了理由・使用量を組み立て、非ストリームと同じ形の応答を返す（画像パーツの事前検証と「choices なし」エラーも同じ）。`agent.SetStreamHandler`：対応クライアント（OpenAI 互換）のときだけストリームし、ツール呼び出しをはさむと次の文章を改行から始める。要約（compact）はストリームしない。対話 TTY のチャットだけが使い、最初の断片でスピナーを止め、2 文字の字下げで書き出す。パイプ実行・`--no-stream`・`CREATECODE_NO_STREAM=1` は従来どおり一括表示。Anthropic / Gemini ネイティブは従来どおり一括 | `internal/provider`（本文・ツール 2 本の断片・使用量・HTTP 500・取消・choices なし）、`internal/agent/stream_test.go`、`chat_stream_test.go` |
| 対話 CLI の `/rewind` `/tree` `/fork` | `/rewind [code\|conversation\|both] [seq]`：TTY では利用者の発言を新しい順に選び、範囲（コードと会話／会話のみ／コードのみ）を選び、ドライランの結果（消える発言数・戻るファイル数・消えるファイル数）を見てから実行。会話を戻したら履歴を読み直す。`/fork [seq]`：`session.(*Store).Fork` で分岐して新しいセッションへ切り替え。サーバーの `POST /sessions/{id}/fork` も同じ関数を使う（実装の二重化をなくした）。分岐の系譜は新テーブル `session_forks`（マイグレーション 20）。`/tree`：親・現在・子の分岐と、直近 30 件の発言（ファイル変更のあった発言に印） | `chat_control_test.go`、`internal/session/fork_test.go`、既存のサーバー fork テスト |
| Phase 1 実行制御との整合 | `/timeout [duration\|off]`：1 ターンの時間上限（上限 24h はサーバーの `maxRunTimeoutSeconds` と同じ、既定は `CREATECODE_RUN_TIMEOUT`）。`/retry`：失敗・時間切れ・中断したターンをもう一度送る。失敗したターンは保存されないので、プロンプトをメモリに保持して再送する（レビューで修正：当初は保存済みの発言だけを見ていて、失敗直後に必ず「nothing to retry」になっていた）。失敗時は常に保存済みの履歴へ戻し、メモリ上の途中経過を残さない。再開したセッションの末尾に返答のない発言が残っていれば、それを消して再送 | `TestSendTimesOutAndKeepsSessionUsable`・`TestRetryResendsTheTimedOutPrompt` |
| C2 選択式質問の TUI 統一 | `ask_user` の質問を、TTY ではモデル選択などと同じピッカーで表示（単一選択は `SelectItems`、複数選択は新しい `cliui.MultiSelect`：Space で切替・Enter で確定・`[x]`/`[ ]`、自由記述可なら「Other (type an answer)」）。対話チャットと TTY の `createcode run` の両方。非 TTY は従来の行入力。質問・承認プロンプトを出す前に実行中のスピナーを止め、ストリームの途中行を改行で閉じる（スピナーが選択肢を上書きする問題と、承認プロンプトが途中行につながる問題をレビューで修正） | `internal/cliui/multiselect_test.go`、`TestTurnIndicatorIsPausedBeforeQuestions`・`TestApprovalPromptEndsTheStreamedLineFirst` |

検証の実測（Part 2）：`go build ./...`・`go vet ./...` 通過。`go test -race -count=1 -timeout=1200s ./...` は 77 パッケージ失敗 0。レビュー修正後に変更パッケージ（`cmd/createcode`・`internal/provider`・`internal/agent`）を `-race` で再実行し通過。desktop モジュールの build・vet・test 通過（Linux・macOS の cgo 部分は CI の `CI-B Desktop Go` で確認）。フロント：`typecheck`・`lint`・`check:design`（新規違反 0、既知リストの変更なし）・`npm test` 823/823・`build` 通過。cc-design-verify：隔離環境で外殻ごとのバー高さ（Windows 32 / macOS 38＋左 78 / Linux 40 / Web 44 / 375px 42）・横はみ出しなしを実測。E2E 8 窓 × 5 場面 + axe：全体 38/40（2 件は場面 1 の後片付けフックの待ち超過＝既知の負荷時不安定）、場面 1 を単独で再実行して 8/8 通過。`/security-review` は高信頼の脆弱性 0 件。`/code-review`（high）は 5 件：重要 1（ストリームの途中行に承認プロンプトがつながって表示される）と軽微 1（ツール名を毎回送るプロバイダーで名前が二重になる）を修正しテスト追加、軽微 2（質問待ちの時間も `/timeout` に数える・ストリーム開始後にスピナーが戻らない）は下の既知の制約へ、1 件は変更不要と判断。

**未検証（実機受け入れ、Phase 2 完了ゲートに含める）**：

1. **Windows 11**：今回は隔離した Wails ウィンドウ（`APPDATA`・`LOCALAPPDATA`・`USERPROFILE`・WebView データを一時フォルダーへ、API は隔離サーバー）を 1 回起動し、32px のバー・46px のキャプションボタン・バーの Mica の色味を撮影で確認しただけ。非アクティブ時の Mica の変化、Windows 10（Mica なし）での見え方、バーのダブルクリック最大化、スナップレイアウト（最大化ボタンのホバー）、高 DPI・複数モニターは未確認。
2. **macOS**：トラフィックライトが 38px のバーの縦中央に来るか（統合コンパクトツールバーの実高さ）、左 78px の余白、全画面時（トラフィックライトが消える）に余白が残る点、メニューバーの各項目と ⌘ ショートカット、Edit メニューでのコピー・貼り付け、⌘Q で実行中の Run があるときの確認。
3. **Linux（Wayland＋X11、GNOME と KDE）**：GTK4 Header Bar の主メニュー、`InvokeSync` 経由の切替でクラッシュしないこと、Nvidia 専用ドライバーで自動的に `Never` になり白画面にならないこと、`--webview-gpu`・`CREATECODE_WEBVIEW_GPU`、メニューのアクセラレーター（Ctrl+N など）とページのキー操作が二重に動かないこと。`F10` で主メニューが開かないのは既知（Wails beta.30 が `gtk_menu_button_set_primary` を設定しない）。
4. **CLI**：実プロバイダーでのトークン単位表示（Windows Terminal・macOS Terminal・GNOME Terminal）、`ask_user` のピッカー、`/rewind` `/fork` `/tree` `/retry` `/timeout` の通し確認。
5. Part 1 から持ち越しの実機受け入れ（資格情報ストア・端末）と Phase 1 の `Esc` 中断・キュー・再試行・時間上限。

**既知の制約**：ストリーム中にネットワークが切れてエージェントが再試行すると、途中まで表示した文章がもう一度流れる（保存される履歴は 1 回分）。`/timeout` は質問・承認への回答待ちの時間も数える。ストリームが始まるとスピナーを止めたままにするので、その後の長いツール実行中は進行表示が出ない（どちらも Phase 3 で対応）。

### 次：Phase 3（Web 統合配信＆モバイル：`tsnet`＋PWA）への引き継ぎ

1. Phase 2 完了ゲート：上の未検証 1〜5 と Part 1 の未検証 1〜4 を 3 OS 実機で通し、`Esc` 中断・キュー・再試行・時間上限も確認してから Phase 2 完了とする。
2. Phase 3 タスク（ロードマップ Phase 3）：`createcode serve --web` の統合配信、`tailscale.com/tsnet` の `ListenTLS`＋`WhoIs`＋QR ペアリング、PWA（iOS / Android、Declarative Web Push、SSE 再接続）。`platform.ts` は `ios` / `android` を判定済み（修飾キーと表記は iPad の外付けキーボードで Command）。モバイルの外殻は `data-chrome="web"` のまま、`viewport-fit=cover` と `env(safe-area-inset-*)` を足す（DESIGN.md 8-1）。
3. Phase 1・2 からの持ち越し：macOS（Seatbelt）／Linux（Landlock / bubblewrap）の OS サンドボックス、AppContainer のツール探索、CIMD 既定 URL、端末ペインの `exitCode` 表示、Linux の `F10`（Wails 側の対応待ち、または `gtk_menu_button_set_primary` を呼ぶ修正の上流提案）。

### 残り（優先順）

1. Phase 3 Part 1 の PR レビューと `master` マージ（利用者の承認待ち）。
2. Phase 3 Part 1 の実機受け入れ（下の 2c 未検証 1〜5）。
3. Phase 3 Part 2（PWA・Declarative Web Push・SSE 復帰同期・モバイル承認 UX、2c 参照）。
4. Phase 2 完了ゲート（3 OS 実機受け入れ、上記）は並行して継続。
```powershell
git fetch origin
git switch phase3/web-serve-tsnet
go build ./...
go vet ./...
go test -race -count=1 -timeout=1200s ./...
cd desktop; go build ./...; go vet ./...; go test ./...
```
## 2c. Phase 3 の進捗

Phase 3 はレビューしやすさと信頼境界の検証のため 2 本に分割する。Part 1＝`serve --web` 統合配信・リモート認証 / CSRF・OS 非依存アップロード・`tsnet`＋`WhoIs`＋QR ペアリング、Part 2＝PWA・Declarative Web Push・SSE 復帰同期・モバイル承認 UX。信頼境界の仕様は [`docs/createcode-web-remote-access.md`](createcode-web-remote-access.md)（正本）。

### 完了（実装）：Part 1 Web 統合配信＋`tsnet`＋QR ペアリング（`phase3/web-serve-tsnet`、PR 作成済み・マージ承認待ち）

- **`createcode serve --web [--web-root DIR]`**：`internal/webui` が `os.Root` 経由でビルド済みフロント（`--web-root` → `CREATECODE_WEB_ROOT` → `<実行ファイル>/web` → `./desktop/frontend/dist`）を配信。SPA フォールバック、CSP・`nosniff`・`no-referrer`・`DENY`・COOP・Permissions-Policy、TLS 時 HSTS、`/assets/*` は immutable キャッシュ。`..`・ドットファイル・`\`・NUL・`:`・symlink 逸脱は 404。Host 許可リスト（DNS リバインディング対策、外れは 421）。`--web` はループバック `--addr` 専用（`--tailscale` 時も同じ。リモートは tailnet HTTPS のみ）、`--pipe` とは併用不可。
- **ブラウザセッション**：生トークンを入れていた `createcode_ui` Cookie を廃止。ランダム ID（サーバー側は `sha256` で保持）の `HttpOnly`・`SameSite=Strict` Cookie（TLS では `__Host-` ＋ `Secure`）。アイドル 12 時間・絶対 7 日・最大 64、ログインごとに ID 再発行、発行元リスナーと tailnet ログインに束縛。サーバー再起動で全ブラウザがログアウト。
- **CSRF 二重検証**：Cookie 認証の変更系は Origin 完全一致（＋`Sec-Fetch-Site: same-origin`）とセッション束縛の `X-CreateCode-CSRF`（`/desktop-api/connection` の応答本文でのみ配布、読める Cookie には置かない）。ログイン系は Origin のみ。Bearer は対象外。フロントは `api.ts` の `desktopApiHeaders` で付与。
- **`/desktop-api/*` の in-process 実装**：フロントは無変更で Web 配信に乗る（envelope・ヘッダ許可リスト・サイズ上限・承認の `expectedOrigin` は `desktop/bridge.go` と同じ）。下書き保存・バックアップは 501（fail closed）。`/desktop-api/pair`・`/desktop-api/logout` を追加。
- **ペアリング**：`?pair=<token>`（32 バイト、`sha256` 保存、5 分、単回消費、未消費最大 8）。GET では消費せず（リンクプレビュー対策）、`/_createcode/pair.js` が URL から除去して POST。ログ・診断バッファ・Referer・冪等キャッシュに残さない。発行は起動時（TTY のときだけ URL＋QR を `fmt` で表示）、`createcode pair`（新サブコマンド）、`POST /api/v1/web/pairings`（運用者のみ）。
- **Tailscale `tsnet`（v1.106.4）**：`--tailscale [--tailscale-hostname createcode] [--tailscale-allow a@x,b@y] [--tailscale-dir DIR]`、`TS_AUTHKEY` は環境変数のみ。`ListenTLS(":443")` の別 `http.Server`、全リクエストで `WhoIs`（ヘッダは一切信用しない）。タグ付き端末・共有されてきた端末・許可リスト外は 403。既定の許可リストは自ノード所有者、タグ付きノードは `--tailscale-allow` 必須。許可された端末は `GET /desktop-api/connection` でパスワードレスにセッション発行。CT ログ注意を起動時・ペアリング画面・文書に表示。tsnet のログイン URL は `log`（診断バッファ）を通さず端末へ直接。
- **`POST /api/v1/uploads?sessionID=`**：生バイト＋`X-Filename`（パーセントエンコード）。25 MiB、危険名（区切り・制御/書式文字・U+202E・前後の空白/ドット・Windows 予約名・128 バイト超）拒否、`<作業フォルダ>/.createcode/uploads/` へ `os.Root`＋`O_EXCL`＋0600、`.gitignore` に `*`、symlink 拒否、admin 必須。返る `path` はそのまま `prompt` の `images` に使える。
- **OpenAPI**：`/api/v1/web/pairings`・`/api/v1/uploads` とセッション Cookie を `docs/openapi.json` に同期。`go.mod` の `go` は `tailscale.com` の要求で `1.27.4` へ。

検証の実測（Part 1）：`go test -race -count=1 -timeout=1200s ./...` は 79 パッケージ失敗 0。レビュー修正後に変更パッケージ（`internal/server`・`internal/webui`・`internal/tailnet`・`cmd/createcode`・`internal/apiroutes`・`cmd/openapi-gen`）を `-race` で再実行し通過。`go build ./...`・`go vet ./...`・クロス OS `go vet`（linux / darwin / windows）通過。desktop モジュールの build・vet・test 通過。フロント：`check`・`lint`・`check:design`（新規指摘 0）・`npm test` 824/824・`build` 通過。隔離環境（一時 DB・一時 HOME/APPDATA・ポート 8191）で実バイナリの `serve --web` を起動し、Browser pane で確認：ペアリング URL を開くと接続済みになりトークンが URL から消える、同じトークンの再利用は 401、CSRF ありの作成は 201・なしは 403、セッション Cookie は JS から見えない、偽 Host は 421、`..` は 404、サーバーログにペアリングトークンなし。`/security-review` は高信頼の脆弱性 0 件（低信頼の 2 件＝冪等キャッシュ経由のペアリング URL 再取得、tailnet 上のトークンログイン失敗も修正しテスト追加）。`/code-review`（high）は 4 件：重要 1（`--tailscale` 時に非ループバック `--addr` で平文の Web 面が LAN に出る）と軽微 1（冪等バッファがアップロード上限前に全体を読む）を修正しテスト追加、軽微 2 件（ブリッジ経由ではアップロードできない＝Part 2 で直接 API を使う、`/desktop-api/*` を `apiroutes` に載せない理由）は仕様書に明記。

**未検証（実機受け入れ）**：
1. 実 Tailnet での `tsnet` ログイン（対話 URL / `TS_AUTHKEY`）と Let's Encrypt 証明書の発行、`<host>.<tailnet>.ts.net` での HTTPS 配信。
2. iPhone（Safari）・Android（Chrome）実機での QR 読み取り → ペアリング → 接続済み表示、`WhoIs` 許可外の端末・タグ付き端末が 403 になること。
3. 実ブラウザでの `__Host-` Cookie・`SameSite=Strict`・HSTS の挙動（Safari の ITP を含む）。
4. Windows / macOS / Linux 実機での `serve --web` 配信（`<実行ファイル>/web` 配置は Phase 4 のパッケージングで確定）。
5. 長時間（12 時間超）のアイドル失効と再ペアリングの導線。

### 次：Phase 3 Part 2 への引き継ぎ

1. PWA：`manifest.json`（`display: standalone`）・アイコン・`viewport-fit=cover`・`env(safe-area-inset-*)`（DESIGN.md 8-1）。CSP は `script-src 'self'` のため Service Worker も同一オリジンのファイルで置く。
2. iOS 18.4+ Declarative Web Push（`Urgency: high`・`Topic`・`navigate` ディープリンク）。購読エンドポイントは運用者セッション（`admin`）に限定。
3. `visibilitychange` 時の SSE 再接続（`Last-Event-ID`、`/desktop-api/events` は転送済み）＋`GET /api/v1/approvals?status=pending` の並列同期。
4. モバイル承認 UX（`visualViewport`・親指ゾーン・冪等承認・2 段階確認・`MediaRecorder`・ホーム画面追加ガイド）と、composer からの `/api/v1/uploads` 直接呼び出し（Cookie＋`X-CreateCode-CSRF`）。
5. 接続ダイアログの Web 版（`connection.web === true` のとき URL 欄を隠し、トークン入力とペアリングの案内だけにする）とログアウト導線（`POST /desktop-api/logout`）。

### 完了（実装）：Part 2 PWA＋Declarative Web Push＋SSE 復帰同期＋モバイル承認 UX（`phase3/pwa-push-mobile`、PR 作成済み・マージ承認待ち）

- **PWA**：`public/manifest.webmanifest`（`display: standalone`、scope/start_url `/`、192/512/maskable アイコン）、`apple-touch-icon`・バッジ、`viewport-fit=cover`＋`interactive-widget=resizes-content`、`.app-shell` に `env(safe-area-inset-*)`。`/sw.js` は同一オリジンのファイル（CSP `script-src 'self'` のまま）で、`webui` が `Cache-Control: no-cache`＋`Service-Worker-Allowed: /` を付ける。SW は fetch を横取りせずキャッシュも持たない（push 表示と通知クリックだけ）。
- **Web Push（`internal/webpush`、標準ライブラリのみ）**：VAPID P-256（秘密鍵はシークレット `webpush.vapid`、ログに出さない）、ES256 JWT（aud＝エンドポイントのオリジン、12 時間）、RFC 8291 aes128gcm（RFC のテストベクタで検証）、Declarative Web Push（`web_push: 8030`、`navigate` ディープリンク）、`Urgency: high`・`Topic`（`approval-<id>`）。エンドポイントは https・既定ポート・IP リテラル禁止・既知のプッシュサービス（FCM / Mozilla / Apple / WNS）だけ、リダイレクト非追従、10 秒タイムアウト。404/410 で購読削除、5 回連続失敗で削除。端末ごとに並列送信（同時 4）。通知本文はツール名だけで、コマンド・パス・引数は送らない。
- **購読 API（すべて `requireAdmin`）**：`GET /api/v1/push/vapid-public-key`、`GET/POST /api/v1/push/subscriptions`（8 KiB、未知フィールド拒否、鍵検証、最大 32 件、一覧はホスト名だけ返す）、`DELETE /api/v1/push/subscriptions/{id}`、`POST /api/v1/push/test`。DB マイグレーション 21（`push_subscriptions`）。OpenAPI 同期（215 パス / 268 操作）。
- **SSE 復帰同期**：`/api/v1/events` は `retry: 3000` を送り、`Last-Event-ID` と `?since=` の大きい方から再開。`/desktop-api/*` は `r.TLS` を引き継ぎ tailnet でも https オリジンになる。フロントは最後のイベント ID を保持し、15 秒超の非表示から戻る / 接続が閉じていれば `?since=` 付きで張り直し、並行して `GET /api/v1/approvals?status=pending` を含む状態を再取得。`?status=` は pending/approved/denied/expired/all 以外 400。
- **冪等承認**：同じ `allow` / `deny` の再送は 200＋`X-CreateCode-Idempotent-Replay: true`（副作用なし）、異なる決定・期限切れは 409。ルールを保存する `allow-session` / `allow-always` は決定済みなら 409（記録からどの allow か判別できないため。再送は `Idempotency-Key` キャッシュが返す）。フロントは `Idempotency-Key: approval-<id>-<action>` 固定で、到達不能時だけ 600ms 後に 1 回再送。
- **モバイル承認 UX**：`visualViewport` でキーボード分を `--cc-keyboard-inset` に反映、親指ゾーン配置（最下段 Deny / Allow once、全ボタン 44px 以上）、`risk_destructive` は 2 段階確認（取り消せない旨と Back、ラベルに「cannot be rewound」）、`MediaRecorder.isTypeSupported` で録音形式選択（webm/opus → mp4 → ogg）。
- **Web 接続画面**：`connection.web` のとき URL 欄・ローカルパイプ欄を隠し、トークン入力＋`createcode pair` の案内、サインイン方法表示、`Sign out of this browser`（`POST /desktop-api/logout`）、ホーム画面追加ガイド（iOS 手順 / Chrome のインストールボタン）、承認通知のオン/テスト/オフ。通知リンク（`?session=&approval=`、同一オリジンのみ）は URL から除去して該当セッションを開く。Web では画像添付を `POST /api/v1/uploads`（Cookie＋`X-CreateCode-CSRF`）へ直接送り、パスだけを prompt に載せる。

検証の実測（Part 2）：`go build ./...`・`go vet ./...` 通過。`go test -race -count=1 -timeout=1200s ./...` は `internal/githubflow` の `TestFileStoreClaimIsExclusiveAcrossInstances` 1 件だけ失敗（本 PR で未変更。全体実行の負荷下で Windows のロックファイルが Access denied。単独で `-race -count=3` 再実行し通過＝既存のフレーク）、他は通過。desktop モジュール build・vet・test 通過。フロント：`check`・`lint`・`check:design`（新規指摘 0、既知リスト変更なし）・`npm test` 835/835・`build` 通過。隔離環境（一時 DB・一時 HOME/APPDATA、実バイナリの `serve --web`、偽モデル）で Playwright E2E 33/33：manifest/SW ヘッダ、SW がスコープ `/` で登録、トークンでサインイン、ディープリンクで承認ボックスが開き URL から除去、375px ダークで最下段 Deny/Allow once・全ボタン 44px 以上・横はみ出しなし、axe 違反 0（承認ボックス・設定）、15 秒超の非表示→復帰で `?since=<id>` 付き再接続、同じ決定の再送 200＋replay ヘッダ、異なる決定 409、`status=bogus` 400、破壊的操作は 1 回目のタップで決定されない、設定（375px ダーク / 1280×720 ライト）で URL 欄なし・サインアウトでセッション終了。`/security-review` は高信頼の脆弱性 0 件。`/code-review`（high）は 7 件：重要 2（決定済み承認への allow-always が 200 を返しルール未保存、プッシュ送信が端末ごとに直列）を修正しテスト更新、1 件（CLI の `createcode queue run` は通知しない）は別プロセスで送信者がいないため仕様、軽微 4 件のうち書式 1 件を修正、3 件は下の Phase 4 引き継ぎへ。

**未検証（実機受け入れ）**：
1. iPhone（iOS 18.4 以降、Safari からホーム画面に追加した PWA）：QR ペアリング → スリープ → 承認通知の到達 → タップで該当承認が開く → 1 分以内に承認、の一連。Declarative Web Push の実配信（Apple Push Service）とバッジ。
2. Android（Chrome PWA）：同じ一連と FCM 実配信、インストールボタン。
3. 実キーボード表示時の `visualViewport` 補正、ノッチ / ホームインジケータの safe-area、実機での 44px タップ領域と 2 段階確認の押しやすさ。
4. 実機の `MediaRecorder`（iOS は `audio/mp4`）での音声入力、実回線での SSE 復帰（Wi-Fi ↔ モバイル切り替えを含む）。
5. 実ブラウザでの通知許可拒否 / 再許可、購読の失効（410）からの再登録。

### 次：Phase 4 への引き継ぎ

1. Web モードで「Secure live-instruction recovery is unavailable…」の赤いバナーが常に出る（Part 1 の fail closed 設計。実行中 Run への追加指示が Web では使えない）。ブラウザ側の安全な保存先を用意するか、Web 向けの文言 / 導線を決める。
2. 375px で承認待ちがあると、会話列の下にメッセージ入力欄が隠れる（実測 top=840 / 画面 812）。承認ボックスと入力欄の縦配分を見直す。
3. 通知リンクの対象セッションがセッション一覧に未読込（アーカイブ・ページ外）だと何も開かない。ID 指定で開くか Home に承認を出すフォールバックを足す。
4. Web の画像添付は添付時にアップロードするため、添付を外す / 同じバッチの後続ファイルが検証で落ちると `.createcode/uploads` に参照のないファイルが残る。送信時アップロードか削除処理を足す。
5. 承認の再送が処理中のサーバーに届くと、冪等キャッシュの「処理中」応答でエラー表示になり得る（決定自体は適用される）。再送時の 409 は承認を読み直して判定する。
6. 冪等キャッシュの範囲が「メソッド＋パス＋サーバートークン」で呼び出し元ごとに分かれていない（低リスク、承認 ID は推測不能）。呼び出し元ごとに分ける。
7. 5 OS パッケージング時に `<実行ファイル>/web` へ `public/`（manifest・sw.js・アイコン）が含まれることを確認する。
## 2d. Phase 4 の進捗

### 完了（実装）：Part 1 OSS 公開衛生＋AGPL-3.0＋OpenSSF 文書（`phase4/oss-hygiene-docs`、PR 作成済み・マージ承認待ち）

- **ライセンス**：`LICENSE` を gnu.org 公式 `agpl-3.0.txt` 全文（661 行、SHA-256 `8486a10c…07ef` で照合）へ差し替え。SPDX は `AGPL-3.0-only`（`-or-later` にするかは利用者判断。変える場合は `LICENSE` 以外の表記 5 箇所を揃える）。`desktop/frontend/package.json` の `license`、`createcode help` 末尾（`cli.usage.license`、en/ja）、Settings > Updates にライセンスとソース URL を表示（AGPL 第 13 条：`serve --web` 利用者へのソース提示）。
- **依存ライセンス監査**：`scripts/check-licenses.mjs` を AGPL 前提に変更（AGPL は許容、GPL 系は「GPL-2.0-only は非互換」の警告、MPL / unknown は警告）。`unknown` 540 件はローカルのモジュールキャッシュに無いツール依存が大半で、リリース前に `go mod download all` 後の再確認が必要。
- **サニタイズ**：追跡ファイルから個人パス（`C:\my project\...`・`C:\Users\<user>`）と私的プロジェクト名を架空名（`C:\src\...`・`Gradebook` / `StudyPlanner` / `RoomBoard`）へ置換。残すのは `.claude/settings.json` の `claudeMdExcludes`（親ワークスペースの CLAUDE.md 除外。ユーザー名なし）のみ。検査パターンは追跡しないローカルファイル `.claude/private-terms.txt` に置く。
- **追跡解除**：`work/`（スクショ 35 枚）と `desktop/work/`（20 MB の `createcode.exe~`）を `git rm --cached`（ローカルには残存）。`/desktop/work/` を `.gitignore` に追加。
- **E2E・テスト隔離**：`scripts/ui-e2e/isolation.mjs`（新規）で 8 本の UI スクリプトすべてに一時 HOME / USERPROFILE / APPDATA / LOCALAPPDATA / XDG_* と `CREATECODE_SECRETS_BACKEND=file` を与え、temp 外なら起動前に停止（従来は 8 本とも実プロファイルを継承していた）。`design_env.py` と Playwright `global-setup.ts` にも temp 外拒否を追加。Go 側は `TestWorkspaceTreeAndFileBoundaries` と `TestDesktopBrowserHarness` に隔離を追加（`isolateHomeDir` に LOCALAPPDATA / XDG_DATA_HOME を追加）。
- **`docs/` 整理**：旧計画・監査ログ・モック 316 件を `docs/archive/` へ移動（`autonomy/`・`gates/`・`home-widgets/`・`design/` と現行仕様・正本は `docs/` 直下に維持）。参照 128 ファイルを機械的に書き換え、相対リンク切れ 0 件（検査スクリプトで確認）。
- **OpenSSF OSPS Baseline 文書**：英語ファーストの `README.md`（機能・設計原則・SHA-256 と `gh attestation verify` の検証手順・macOS Gatekeeper / Windows SmartScreen の初回起動・AGPL 表記）、`CONTRIBUTING.md`（開発・隔離テスト・ゲート・DCO サインオフ・行動規範）、`SECURITY.md`（GitHub Private Vulnerability Reporting、14 日以内の初期応答、90 日の協調開示、対象範囲・対象バージョン）、`CHANGELOG.md`（`0.x` の破壊的変更ポリシーと `v0.10.0` リリースドラフト）。
- **リリースチェックリスト**（`.claude/skills/cc-release-v010/SKILL.md`）：`docs/createcode-session-log-2026-10.md` は未追跡だが **git 履歴（`5b25e9b`・`486dec6`）に残っている**。公開前に利用者が新規履歴で公開するか `git filter-repo` で除去し、ローカルの実ファイルを手動で作業ツリー外へ移すこと（エージェントは触らない）。履歴上のコミット作成者名・`work/` スクショも同様に確認。

### 次：Phase 4 Part 2（二段構成リリース CI＋5 OS 品質磨き）への引き継ぎ

1. **CLI リリース CI（GoReleaser OSS）**：GitHub Releases＋`checksums.txt`＋`actions/attest@v4`＋`homebrew_casks`（独自 Tap）＋`scoop`＋`winget`＋`nfpm`（`.deb` / `.rpm`）。README の成果物名（`createcode_0.10.0_<os>_<arch>`、`CreateCode-0.10.0-x86_64.AppImage`）を実際の命名に合わせて更新する。
2. **Desktop GUI CI（OS ネイティブランナー）**：Windows（NSIS / ZIP）、macOS（`.app` アーカイブ）、Linux（`linuxdeploy` AppImage）。全成果物に SHA-256 と Attestations。`<実行ファイル>/web` に `public/`（manifest・sw.js・アイコン）が入ることを確認（Phase 3 の残り 7）。
3. **`createcode update` の `checksums.txt` 対応**：現行は ZIP ごとの `.sha256`＋`*_update.json`。GoReleaser の出力に合わせて更新マニフェストを生成するか、`checksums.txt` を読むよう変更する。
4. **5 OS 品質磨き**：Phase 3 の残り 1〜6（Web の赤いバナー、375px で入力欄が隠れる、通知リンクのフォールバック、未参照アップロード、承認再送の 409、冪等キャッシュの呼び出し元分離）とボタン高さ・改行・フォーカス・翻訳漏れ。
5. **公開前の利用者作業**：git 履歴の私的ファイル除去（上記）、GitHub の Private Vulnerability Reporting 有効化（Settings > Code security）、SPDX を `-only` のままにするかの確認、DCO を必須にするなら DCO App / ルールセットの設定。

### 完了（実装）：Part 2 二段構成リリース CI＋`createcode update` 整合＋5 OS 品質磨き（`phase4/release-ci-quality-pass`、PR 作成済み・マージ承認待ち）

- **CLI リリース（`.goreleaser.yaml`＋`.github/workflows/release.yml`）**：GoReleaser OSS v2.20.6。`createcode`／`createcode-server` を linux・darwin・windows × amd64・arm64（`CGO_ENABLED=0`、`-trimpath`、`mod_timestamp`）。アーカイブ `createcode_<ver>_<os>_<arch>.tar.gz`（Windows は `.zip`）の直下にバイナリと `web/`（`index.html`・`sw.js`・`manifest.webmanifest`・`icons/`・`assets/`）。`checksums.txt`（SHA-256）→ `actions/attest@v4`（`subject-checksums`）。`nfpm` の `.deb`／`.rpm` は `/usr/lib/createcode/{createcode,createcode-server,web}`＋`/usr/bin` へのシンボリックリンク。リリースは **draft**（利用者が手で公開）。`homebrew_casks`・`scoop`・`winget` は設定済みだが **既定で無効**（リポジトリ変数 `PUBLISH_PACKAGE_INDEXES=true`＋各トークンがあるときだけ。draft の URL は公開まで 404 で、winget は microsoft/winget-pkgs に PR を開くため）。
- **Desktop GUI リリース（`.github/workflows/release-desktop.yml`＋`packaging/`）**：Windows（`go build -H windowsgui`、ZIP＋NSIS のユーザー単位インストーラ `CreateCode_<ver>_windows_amd64_setup.exe`）、macOS arm64／amd64（`CreateCode.app` を `ditto` で ZIP、未署名）、Linux（ubuntu-22.04、`-tags gtk3`＝GTK3＋WebKit2GTK 4.1、`linuxdeploy` 1-alpha-20251107-1 を SHA-256 照合して AppImage）。各ビルドジョブのハッシュを publish ジョブで `sha256sum -c` してから `desktop-checksums.txt`→ Attestation → draft へ `gh release upload`。
- **サプライチェーン**：全ワークフローが `permissions: {}` 起点でジョブごとに最小権限（ビルドは `contents: read`、公開ジョブのみ `contents: write`＋`id-token: write`＋`attestations: write`）。新規ジョブの Action はすべてコミット SHA 固定（タグはコメント）、`persist-credentials: false`、リリースではキャッシュ不使用。`npm ci` は秘密情報も OIDC も無い別ジョブ（`web`）で実行し、成果物だけを GoReleaser ジョブへ渡す。`ci.yml` に `release-config` ジョブ（`goreleaser check`＋`actionlint` v1.7.12）を追加。
- **`createcode update`**：GoReleaser の命名（`_<goos>_<goarch>.tar.gz|.zip`）で自 OS／アーキの成果物を選び、`checksums.txt` の該当行（ファイル名完全一致、矛盾する重複行は拒否、該当行が無ければ更新拒否）で SHA-256 を得る。旧形式（`*_update.json`／`.sha256`）も継続対応。`.tar.gz` 展開（通常ファイルのみ、絶対パス・`..`・symlink・hardlink・デバイス拒否、サイズ上限）。実行ファイルの隣に `web/` があればアーカイブの `web/` で原子的に置き換え（`web.new` → `web.old-<ts>`、2000 ファイル／64 MiB 上限）。`internal/webui` は `<実行ファイル>/web` に加えて symlink 解決後の実体側も探す（Homebrew・`.deb`・winget の Links 経由起動）。
- **Phase 3 残課題 1〜6**：(1) Web では赤い「Secure live-instruction recovery is unavailable…」を出さず、「ブラウザでは Run の終了後に送れる。今すぐ方針を変えるには停止かデスクトップアプリ」という通常の状態表示に変更。(2) 375px で承認待ち時に入力欄が隠れる件：会話下部の状態表示・警告が先に縮んでスクロールし（最低 1 行）、狭い画面で承認待ちのときは下部領域を 60%→70% まで使えるように。(3) 通知リンクのセッションが一覧に無いときは `GET /sessions/{id}` で読み込んで開き、一覧更新後も保持。存在しなければホームに留まり理由を表示。(4) Web の画像添付は送信時にアップロード（外した添付・同じバッチの検証失敗でファイルが残らない。アップロード済みは即座に状態へ反映し再試行で再送しない）。(5) 承認の再送が 409 のときは承認を読み直し、同じ決定が適用済みなら成功扱い、処理中なら最大 4 回 500ms 間隔で再確認。(6) 冪等キャッシュのスコープに呼び出し元（Bearer の主体／ブラウザセッション ID のハッシュ＋tailnet ログイン、`/desktop-api/request` の内部要求にも引き継ぐ）を追加。

検証の実測（Part 2）：`go build ./...`・`go vet ./...`・クロス OS `go vet`（linux / darwin / windows）通過、`go test -race -count=1 -timeout=1500s ./...` は 80 パッケージ通過・失敗 0。desktop モジュール build・vet・test 通過。フロント：`check`・`lint`・`check:design`（新規指摘 0、既知リスト変更なし）・`npm test` 837/837・`build` 通過。隔離 E2E（Playwright、8 ウィンドウ × 5 シナリオ）40/40。`goreleaser check`（v2.20.6）・`actionlint` v1.7.12 通過、ローカルの `goreleaser release --snapshot` で CLI 6 アーカイブ＋`.deb`／`.rpm` 4 件＋`checksums.txt` を生成し、Windows 版を展開した実バイナリの `serve --web`（隔離 HOME）で `/`・`/sw.js`・`/manifest.webmanifest`・`/icons/icon-192.png` が 200。375px ダーク（承認待ち＋注意文 2 件を挿入）で入力欄 bottom 824→756・メタ行 872→804（画面 812）、横はみ出しなし、1280×720 ライトで変化なし。`/security-review` は信頼度 8 以上の脆弱性 0 件。`/code-review`（high）は 6 件（送信中フラグが残る、通知リンクのセッションが一覧に残り続ける、`web/` 置き換え失敗時にバイナリだけ更新される、再試行時の不要なアップロード、`lh` 未対応エンジンの代替値、本記載の空欄）をすべて修正。cmdc 実装の冪等スコープは `/desktop-api/request` 経由（Web の主経路）で全ブラウザが operator 扱いになり分離されない欠陥があったため、内部要求のコンテキストにセッション識別子を載せる形で修正しテストを追加。

**未検証（実機受け入れ）**：
1. GitHub Actions 上での実行（`release.yml` の snapshot dispatch、`release-desktop.yml` の 4 ランナー。特に NSIS の有無、macOS の cgo ビルド、Linux の `-tags gtk3` ビルドと AppImage が素の環境で起動するか）。本 PR ではローカルで `goreleaser check`・`actionlint`・`goreleaser release --snapshot` のみ。
2. 5 OS 実機での Desktop 起動（Windows SmartScreen・macOS Gatekeeper の初回起動、Linux の AppImage）と `serve --web` 配信。
3. `createcode update` を実際の GitHub Release に対して実行（現状は `httptest` のモックで検証）。
4. 実機スマホ（iPhone / Android）での 375px 承認＋入力欄、通知リンクのフォールバック、送信時アップロード。

### Phase 4 完了と `v0.10.0` 最終リリースチェックリスト

**実装として完了済み（Part 1・Part 2）**：AGPL-3.0 化と依存ライセンス監査、個人情報サニタイズ、E2E／テスト隔離、OpenSSF 文書（README・CONTRIBUTING・SECURITY・CHANGELOG）、二段構成リリース CI（GoReleaser＋Desktop ネイティブ）、SHA-256＋Attestations、`createcode update` の `checksums.txt` 対応、Phase 3 残課題 1〜6、5 OS 向け UI 磨き。

**利用者の手作業（エージェントは行わない。上から順に）**（2026-12-13 時点の状態）：
1. **git 履歴の私的ファイル除去**：完了。2026-12-11 に新規履歴の公開リポジトリ `nemuio-o/createcode`（remote `public`）へ分離し、旧履歴は非公開の `createcode-private`（remote `origin`）に残した。`public` には `public/master` 由来のコミットだけを載せる。
2. **GitHub 設定**：Actions は公開リポジトリで稼働中（macOS ランナー含む）。Private Vulnerability Reporting の有効化は未確認。`PUBLISH_PACKAGE_INDEXES` と tap・bucket・winget のトークンは `v0.10.0` では未設定のまま（Homebrew / Scoop / winget への公開はしない）。
3. **事前の試走**：完了（下の「`v0.10.0` リリース直前の状態」）。macOS / Linux の受け入れは `release-desktop.yml` の `smoke` ジョブ（起動・接続・描画）で代替し、Gatekeeper の初回起動は対象外。
4. **Windows 実機受け入れ**：未実施（利用者）。手順は下の「Windows 実機での確認」。Android / iPhone は `v0.10.0` の対象外。
5. **`createcode update` 実動作**：公開後、一つ前のバージョンを入れた環境で実行し、バイナリと `web/` が置き換わること。
6. **タグと公開（最後に、利用者だけが実行）**：
   ```powershell
   git fetch public
   git switch --detach public/master
   git tag v0.10.0
   git push public v0.10.0
   ```
   タグの push で `release`（CLI、draft リリースを作成）と `release-desktop`（GUI、draft に添付）が走る。両方の完了後、draft の成果物（CLI 10 件＋`checksums.txt`、Desktop 7 件＋`desktop-checksums.txt`）と `gh attestation verify` を確認してから手動で Publish。

### `v0.10.0` リリース直前の状態（2026-12-13）

- 公開リポジトリの PR #4（Linux deb / rpm＋薄い AppImage、3 OS への縮小、起動スモーク）・#5（DB ロックと WAL、Playwright の後半失敗の解消）・#6（一時的な 5xx からのフロント自動回復、Go テレメトリーによるテスト後片付けの不安定さ）は `master` へマージ済み。#5 は #4 の CI を通すため #4 のブランチへ取り込んでからマージした。
- `master` @ `72b4e34` での試走：`ci` 48988277702・`release`（`workflow_dispatch`＝snapshot）48988298809・`release-desktop`（`workflow_dispatch`、`smoke` 含む）48988301429 がすべて success。
- 試走の成果物（版は snapshot 名。タグ時は `0.10.0`）：
  - CLI（`release` の Artifact `createcode-snapshot`）：`createcode_<ver>_{linux,darwin}_{amd64,arm64}.tar.gz`・`createcode_<ver>_windows_{amd64,arm64}.zip`（直下に `createcode`・`createcode-server`・`web/`）、`createcode_<ver>_linux_{amd64,arm64}.{deb,rpm}`、`checksums.txt`。
  - Desktop（`release-desktop` の Artifact `desktop-*`）：`CreateCode_<ver>_windows_amd64_setup.exe`・`CreateCode_<ver>_windows_amd64.zip`、`CreateCode_<ver>_darwin_{arm64,amd64}.zip`、`CreateCode_<ver>_linux_x86_64.AppImage`・`CreateCode_<ver>_linux_amd64.{deb,rpm}`。各ジョブの `.sha256` を `smoke` が照合（OK）。
  - `smoke`：darwin-arm64・darwin-amd64・linux-x86_64 が起動・接続・描画を確認（Artifact `smoke-*` にスクリーンショット）。
  - `desktop-checksums.txt` の生成・Attestation（`actions/attest`）・draft への添付は **タグ push 時のみ**（試走では publish ジョブが skipped）。
- Windows 実機での確認（利用者）：試走の Artifact `desktop-windows-amd64` と `createcode-snapshot` を Actions の実行ページからダウンロードし、`.sha256` / `checksums.txt` と照合 → インストーラ（SmartScreen の「詳細情報」→「実行」）と ZIP 版の起動・Home の「Server connected」・会話の送受信・資格情報マネージャーへの保存 → CLI ZIP の `createcode version`・`createcode serve --web` でブラウザ表示。

## 3. 起動と隔離テスト環境

```powershell
# 開発サーバー（通常は createcode 起動時に自動起動）
go run ./cmd/createcode serve --addr 127.0.0.1:8090

# UI 検証用の完全隔離環境（実 ~/.createcode に一切触らない）
# 手順の詳細は .claude/skills/cc-design-verify/SKILL.md を参照
cd desktop/frontend
Remove-Item Env:NODE_ENV -ErrorAction SilentlyContinue
npm run check
npm test
npm run check:design
```

## 4. 絶対に踏まない罠

- `NODE_ENV=production` のまま `npm ci` / `npm test` を走らせない（~229 件の偽失敗）。
- テスト終了後にサーバー（8090）・`browser-dev`（9147）・Chromium を残さない。ただしイメージ名一括 kill は利用者の本番サーバーを落とすため禁止。
- `docs/createcode-session-log-2026-10.md`・`teapot.config.json`・他 worktree は触らない（`.claude/settings.json` でも遮断済み）。
- 実装完了と実機受け入れを混同しない（Wails 実機・OS 資格情報ストア・SSE 再接続・実機スマホ確認は別ゲート）。
