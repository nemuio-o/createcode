# R2 の計画：機能のゲート 12 件と管理者トークンの変更 — 2026-12-06

基準：master `9d14e19`（PR #89 のマージ後）。
ロードマップ：docs/archive/createcode-release-roadmap-2026-12.md の R2。
この文書は計画であり、まだ承認されていない。2 章の決定を受けてから着手する。

## 1. 機能のゲート 12 件：今のコードの状態

コードを読んで確かめた範囲。画面での確認の結果は 6 章。

| ゲート | 機能 | サーバー・CLI | 画面 | 自動テスト |
|---|---|---|---|---|
| G-PB-01 | Web 取得 | あり（`internal/tool/webfetch.go`、SSRF 対策は `internal/netguard`） | ツールなので画面は不要 | `webfetch_test.go` |
| G-PB-02 | Web 検索 | あり（exa / tavily / brave / searxng。未設定ならツールを出さない） | 不要 | `tools_cli_test.go` など |
| G-PB-03 | TODO・計画ツール | あり（`internal/tool/plan.go`。手順は `plan` イベントとして保存される） | **なし**（`TodoCard` は Run の一覧で、計画の手順は出ない。2026-12-06 に画面で確認） | `plan_test.go`、`registry_test.go` |
| G-PB-04 | 手動コンパクト | あり（CLI `/compact`、`POST /api/v1/sessions/{id}/compact`） | **なし**（画面から呼ぶ場所がない） | 要確認 |
| G-PB-05 | @メンション・ファイルツリー | あり | あり（`FileMentionList`、作業ペインのツリー） | `fileMentions.test.ts` |
| G-PB-06 | OS 通知・トレイ | — | 通知はあり（ブラウザの Notification API）。**トレイはなし** | 要確認 |
| G-PB-07 | headless JSON | あり（`run --json`） | 不要 | `run_json_test.go` |
| G-PB-08 | 作業フォルダの外の許可 | あり（`--add-dir`、`CREATECODE_ALLOW_DIRS`、設定 `external_directory`） | **なし**（10 月時点から未着手のまま） | `external_test.go`、`workspace_roots_test.go` |
| G-PB-09 | Plan の承認 | あり（`GET …/plan`、`POST …/plan/decision`） | **なし**（画面は承認 API を呼んでいない） | `plan_test.go` |
| G-PB-10 | MCP の OAuth | あり（`internal/mcp/oauth.go`、CLI `createcode mcp auth`） | **なし** | `oauth_test.go` |
| G-PB-11 | ネイティブのプロバイダと鍵の保存 | あり（Anthropic・Gemini、鍵は DPAPI） | あり（設定 > モデルで鍵を保存） | `anthropic_test.go`、`content_test.go` |
| G-PB-12 | 画像入力 | あり | あり（添付） | `wiring_test.go`、`internal/attach` |

まとめ：12 件のうち 7 件は、サーバーと画面の両方が揃っている（画面が要らないものを含む）。**5 件は画面がない、または一部がない**（04・06 のトレイ・08・09・10）。

## 2. 決めてほしいこと：画面がない 5 件をベータでどう扱うか

それぞれ「ベータまでに画面を作る」か「ベータでは CLI・API だけで提供し、ゲートを deferred にする」かを決める。

| 項目 | 作る場合の作業 | 推奨 | 理由 |
|---|---|---|---|
| G-PB-09 Plan の承認 | 計画の表示、承認・修正依頼・却下のボタン、承認後に build へ移る流れ | **作る** | Plan モードはすでに画面にある。承認できないと、計画を立てても先へ進めない |
| G-PB-04 手動コンパクト | 会話のメニューに「会話を圧縮」、任意の指示の入力 | **作る** | 小さい。長い会話で困ったときの逃げ道になる |
| G-PB-08 作業フォルダの外の許可 | 設定に許可するフォルダの一覧（追加・削除） | **作る** | 小さい。ベータの利用者が CLI の設定ファイルを触らずに済む |
| G-PB-10 MCP の OAuth | 拡張機能の設定で 401 のときにログインの導線 | **CLI だけ** | 確かめるのに外部の認可サーバーが要り、作業が大きい。ベータの利用者は CLI で `mcp auth` を使える |
| G-PB-06 トレイ | トレイ常駐、閉じたときの扱い | **作らない**（通知だけ） | 通知はある。トレイは閉じたときの動作の設計が要り、ベータには必須でない |

**決定（2026-12-06、利用者）：5 件すべての画面を作る。** Plan の承認・手動コンパクト・作業フォルダの外の許可・MCP の OAuth ログイン・トレイ常駐。管理者の越境は監査ログに残す。

決定に伴う追加の方針：
- **MCP の OAuth**：外部の認可サーバーの代わりに、ローカルで動くテスト用の認可サーバーを使って、ログイン → トークンの保存（DPAPI）→ 再接続までを画面で確かめる。
- **トレイ**：「ウィンドウを閉じたときにトレイに残るか、終了するか」は利用者の設定にし、既定は「終了する」（今までの動きを変えない）。実行中の Run があるときに終了しようとしたら、インラインで確かめる。Wails の実アプリでしか確かめられないので、確認は R5 で行う。

## 3. 各ゲートの確かめ方

各ゲートで「自動テスト」と「画面または実際の動作」の 2 つの証拠を取り、`createcode gate record <ID> --cmd …` で `docs/gates/<ID>.json` に記録する。

- 外部の AI プロバイダには送らない。ローカルの偽プロバイダがツールを呼ぶ形で確かめる（G-PB-01・03・12 など）。
- **G-PB-01 Web 取得**：自動テストに加え、偽プロバイダが公開ページ（example.com）を取りに行き、本文が返ることを 1 回確かめる。ループバックやメタデータの IP が拒否されることも確かめる。
- **G-PB-02 Web 検索**：未設定のときツールが出ないことを確かめる。実際の検索には検索サービスの鍵が要る。鍵がなければ「実検索は未確認」と書いて残す。
- **G-PB-11 鍵の保存**：画面で偽プロバイダ用の**テスト用の鍵**を保存し、DPAPI で暗号化されて平文が残らないこと、再起動後も使えることを確かめる。本物の鍵は使わない。実プロバイダでの確認は R3 の最後の 1 回で行う。
- 画面の確認は、これまでと同じ隔離した環境（一時 DB・一時設定・偽プロバイダ）で行う。本物の `~/.createcode` には触らない。

## 4. 管理者トークンの変更（R0 の決定③）

### 今の動き

一時作業場所への越境を止めている箇所は 3 つある（`internal/server/workspace_authorization.go`）。

| 箇所 | 今の判定 |
|---|---|
| `checkWorkspaceSession`（prompt・build など） | 持ち主が記録されていれば、その持ち主だけ。記録がなければ subject が `"admin"` のときだけ |
| `apiSubjectOwnsTemporarySession`（セッション・Run・通知・予定・端末の参照） | 持ち主だけ。記録がなければ admin スコープのときだけ |
| `authorizeTemporarySessionResult`（冪等な再送の結果） | 1 つ目と同じ |

管理者の見分け方が、`info.subject == "admin"` と `info.scopes["admin"]` の 2 通り混ざっている。

### 変えること

1. 「管理者」は**サーバーの設定トークン**だけとし、認証のときに印（`operator`）を付ける。admin スコープでは判定しない。workflows・isolate・parallel を使うために、一般の利用者の API トークンにも admin スコープが付いていることがあり、スコープで判定すると利用者どうしの分離が崩れるため（実装中に既存のテストで判明、2026-12-06）。
2. 上の 3 箇所で、持ち主でなくても管理者なら通す。
3. **変えないこと**：「一時作業場所は持ち主のセッションからしか使えない」（409）と、「割り当てられたフォルダの外では動かない」（409）の 2 つは、管理者にも同じく効かせる。管理者が入れるのは、そのセッションを通してだけにする。
4. 管理者が他の利用者の一時作業場所に入ったときは、サーバーのログ（`api fault` と同じ場所）に「誰が・誰のどのセッションに・どの操作で・どのリクエスト ID で」を、1 リクエスト・1 セッションにつき 1 行残す。（当初 `internal/audit` と書いたが、これは完了判定のチェックを動かす仕組みで、記録の置き場ではなかった。）
5. 一般の利用者どうしの越境は、今までどおり拒否する（403・404）。

### 確かめ方

- 自動テスト：管理者は読める・使える、一般の利用者と admin スコープだけの API トークンは今までどおり拒否される、409 は管理者にも効く、監査ログが 1 行だけ残り、拒否や持ち主自身では残らない（`internal/server/serve_operator_access_test.go`）。
- 認可の表（docs/autonomy/authorization-matrix-2026-10-21.md の 26 ケース）に管理者の行を足し、隔離した API で全件をやり直す。
- 担当は Claude（認可の変更なので、DeepSeek には渡さない）。

## 5. 進め方と担当

| 順 | 作業 | 担当 |
|---|---|---|
| 1 | 管理者トークンの変更とテスト、認可の表のやり直し | Claude |
| 2 | 画面がそろっている 7 件の確認と記録 | 自動テストの記録は DeepSeek、画面の確認は Claude |
| 3 | 画面の実装：計画の手順の表示（03）と Plan の承認（09）→ 手動コンパクト（04）→ 外の許可（08）→ MCP の OAuth（10）→ トレイ（06） | 下書きは DeepSeek、仕上げと画面の確認は Claude（スキルを使う） |
| 4 | 作った画面のゲートを確認・記録（トレイは R5 で実アプリ） | Claude |

1 と 2 は互いに触るファイルが違うので並行できる。3 は 2 章の決定のあと。各作業は小さい PR にし、CI を通してからマージする。

## 6. 画面での確認の記録（2026-12-06）

外部とつながらない環境で確かめた（一時の DB・設定・HOME・APPDATA、ループバックの偽プロバイダ、`createcode-server` と `desktop -browser-dev`。master `9d14e19` + `r2/operator-cross-access`）。

| ゲート | 確かめたこと | 結果 |
|---|---|---|
| G-PB-05 ファイルツリー | 作業フォルダを登録すると、右の Files にフォルダとファイルが出て、`src` を開くと `alpha.ts`・`beta.ts` が出る | PASS |
| G-PB-05 @メンション | 依頼の欄で `@alp` と打つと候補に `src/alpha.ts` が出て、Enter で `@src/alpha.ts` が入る。送ると、プロバイダへの依頼にそのファイルの中身が添えられる | PASS |
| G-PB-12 画像入力（非対応のモデル） | 画像を添付すると「選んだモデルは画像を読めない。Vision のモデルを選んで。添付は残る」と出て、送れない | PASS（非対応時の明示） |
| G-PB-12 画像入力（Vision のモデル） | 画像を添付して送ると、プロバイダに画像のパーツが 1 件届く。会話に添付のファイル名が残る | PASS |
| G-PB-03 計画ツール | 偽プロバイダが `update_plan` を呼ぶと、手順 3 件がサーバーに保存される。画面の会話には「Tool activity: update_plan」とだけ出て、手順は出ない | **画面がない**（1 章の表を修正。09 の Plan の承認の画面と合わせて作る） |
| G-PB-03 計画ツール（画面を作ったあと） | 同じ操作で、入力欄の上に「Plan steps · 1 of 3 done」の欄が出る。手順ごとに完了・進行中・待機中が分かれ、幅 375px でも収まる | PASS |
| G-PB-09 Plan の承認 | Plan モードで偽プロバイダが `submit_plan` を呼ぶと、入力欄の上に「Plan v1 · Awaiting your approval」の欄が自動で出る（要約・手順・ファイル・確認方法）。「Request changes」で依頼を書くと v2 が「Changes requested」になり、依頼の文を Plan モードの入力欄に入れられる。再提出した v3 を「Approve plan」で承認すると「Switch to Build」が出て、押すと実装モードと「Carry out the approved plan.」が入り、送るとビルドの道具つきで実行される。v4 を「Reject」→ 画面内の確認 →「Reject plan」で却下すると、実装モードの送信はサーバーに止められ、下書きは残る | PASS |
| G-PB-04 手動コンパクト | 会話の「…」（Session options）に「Compact conversation」の欄が出る。メッセージが 2 件のときは「まだ圧縮できるほど会話がない（4 件以上）」と出る。4 件にして、焦点に「keep the API decisions」を入れて「Compact now」を押すと、偽プロバイダに要約の依頼（焦点つき）が届き、「Compacted 4 messages into a summary.」と要約が出る。幅 375px でも欄が画面に収まる | PASS |
| G-PB-08 作業フォルダの外の許可 | 設定がないとき、偽プロバイダが作業フォルダの外のファイルを `read` しようとすると拒否される。設定 > Folder access で存在しないパスを足して「Save」を押すと、サーバーの「… does not exist」が出て一覧の編集は残る。外のフォルダを足して保存すると「Saved. New Runs can use these folders.」と出て、利用者の設定に `permissions.external_directory = ["…outside-shared"]` が書かれる。そのあとの Run では同じ `read` が通り、中身（`OUTSIDE_FOLDER_CONTENT`）がプロバイダに返る。API トークン（admin の範囲でも）からの変更は 403。幅 375px でも入力欄と「Add」が収まる | PASS |
| G-PB-10 MCP の OAuth | 手元のテスト用の認可サーバー（MCP の口つき）を `remote-test` として登録した。設定 > MCP and plugins の行に「Not signed in. Only needed if this server asks for sign-in.」と「Sign in」が出る。押すと認可のページが開き、「Allow」で戻ると「Signed in · expires …」と「Sign in again」「Sign out」になる。信頼して依頼を送ると、プロバイダに MCP の道具 `mcp__remote-test__whoami` が渡る（道具の一覧の取得にはトークンが要る）。「Sign out」→ 画面内の確認 →「Sign out」でトークンが消える。認可のページで「Deny」を選ぶと「Sign-in failed: Access was declined on the sign-in page.」と「Try again」が出る。API トークン（admin の範囲でも）からは 403。幅 375px でも収まる | PASS |
| G-PB-06 トレイ | 設定 > Desktop and power の先頭に「When you close the window」の選択（「Quit CreateCode」が既定、「Keep running in the system tray」）が出る。ブラウザ版では選べず「Available in the desktop app.」と出る。幅 375px でも収まる。閉じたときの判断（トレイなら隠す、終了で Run が動いていれば確認、確認後は終了）と、確認の欄（「Quit CreateCode?」「Quit anyway」「Keep CreateCode open」、Esc で閉じる）は自動テストで確かめた | **作った**（実機のトレイ・閉じる操作は R5 で確かめる） |
| G-PB-01 Web 取得（公開ページ） | 偽プロバイダが `webfetch https://example.com` を呼ぶと、画面に承認の欄が出る。「Allow once」で実行され、本文（171 文字、`Example Domain` から始まる）がプロバイダに返る | PASS |
| G-PB-01 Web 取得（拒否） | `http://127.0.0.1:<偽プロバイダのポート>/` と `http://169.254.169.254/latest/meta-data/` は、承認したあとでも `refusing to fetch …: resolves to non-public address` で拒否される | PASS |
| G-PB-11 鍵の保存 | サーバーの鍵の上書きがない環境で、設定 > モデルにテスト用の鍵を入れて保存すると「API key saved」と出る。`secrets.json` には `dpapi` の項目だけがあり、一時フォルダ内のファイルとログに平文はない。再起動後も「key saved」「Configured on server」と出て、「鍵がない」の案内は消えたまま | PASS（保存と再起動後の認識） |

補足：
- 画像は、ブラウザの枠から OS のファイル選択を操作できないため、添付の入力欄に小さな PNG を渡して選んだことにした。そのあとの処理はアプリの通常の流れ。
- G-PB-01・11 は master `40fc82c` から作ったバイナリで確かめた。
- G-PB-11 では、保存のあとに画面がモデル一覧を取りに行く（実際のプロバイダへテスト用の鍵が送られる）。外へ送らないため、サーバーの `HTTPS_PROXY`・`HTTP_PROXY` を使われていないループバックのポートに向け、外への接続を止めた。そのため画面には「接続の確認に失敗した」と出るが、これは意図どおり。保存した鍵で実際のプロバイダを使えるかは、R3 の実プロバイダでの 1 回で確かめる。
- G-PB-03・09 は、ブランチ `r2/plan-approval` から作ったバイナリで確かめた。`submit_plan` のあとに `plan` イベントを残すようにサーバーを 1 か所変えた（画面が承認待ちに気づくため）。
- G-PB-04 は、ブランチ `r2/manual-compact` から作ったバイナリで確かめた。あわせて、「…」の欄が左のサイドバーの下に 18px 隠れていたのを直した（見出し全体を基準に置くようにした）。
- G-PB-08 は、ブランチ `r2/folder-access` から作ったバイナリで確かめた。保存の API（`GET`・`PUT /api/v1/settings/external-directories`）はサーバーのトークンだけが使える。プロジェクトの `.createcode/config` にある一覧は画面では読むだけ。
- G-PB-10 は、ブランチ `r2/mcp-oauth` から作ったバイナリで確かめた。認可の戻り先はサーバーの PC のループバックなので、サインインはサーバーと同じ PC のブラウザで行う（デスクトップのアプリは OS のブラウザを開く）。トークンは今までどおり利用者の設定のフォルダに保存し、画面と API には値を返さない。ブラウザの枠では認可のページが同じタブで開いたため、確認のあとにアプリへ戻った。
- G-PB-06 は、ブランチ `r2/tray` から作った。ウィンドウを閉じたとき（タイトルバーの×、Alt+F4、タスクバーから閉じる）とトレイの「Quit CreateCode」は、デスクトップの殻（Go）が受け取り、画面から送られた設定と動いている Run の数で決める。トレイのアイコンは今は Wails の既定のもの。アプリのアイコンはデザインの作り直し（D2 以降）で決める。
- G-PB-02 Web 検索は、検索サービスの鍵がないため、実際の検索は未確認。自動テストだけを記録する。

## 7. 終わりの条件

- 12 件すべてが `pass`、または決定に基づく `deferred`（理由つき）。
- 管理者の変更がマージされ、認可の表が今の HEAD で取り直されている。
- release-gates.json の G-P0-F と G-PB-01〜12 が更新されている。
