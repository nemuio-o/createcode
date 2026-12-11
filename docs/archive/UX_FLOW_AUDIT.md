# CreateCode 操作フロー棚卸し

最終更新: 2026-11-08  
基準: branch `fix/ui-empty-new-section-recovery-20261104`, HEAD `31439c8`; server-folder route所見は2026-11-08に再確認。
状態: ソース、focused React tests、隔離headless Chromium E2Eを確認。Browser server-folder browserの階層移動・選択・キャンセルと500件超のcursor pagingを確認。scheduleを開き直した時のdate-stop期限も回帰testで確認。Providerのkey発行ページをCreateCode presetに追加し、UIと初回E2Eでlinkを確認。初回メッセージでPNG・DOCX・WebMを添付して明示送信し、Office抽出・ローカル動画プレビューを初回promptに含める流れを隔離E2Eで確認。既存会話の画像/PDF/DOCX/video添付レビュー、週次予約の作成、名前だけのAgent作成から会話での選択・明示送信までを隔離E2Eで確認。Agent作成直後にcomposer一覧が古いままになる不具合を直し、即時選択できることを確認。Team実行のAPIがadmin scopeを要求する一方、画面に事前確認がなかったため、実行前に権限を読み、非adminでは説明して送信を止めるよう修正。選択数をAPI上限2〜8件に制限。Extensionsは合成カタログで検索・install・enable・update状態遷移を隔離Chromiumで確認。Triggerはsession/workspace自動引継ぎ、相対globの説明、入れ子ファイル変更からPlan jobをqueueへ登録する実UI/APIフローを隔離Chromiumで確認。下書き確認ではpromptが送られないこと、scheduleにmodel/workspace/timezoneが引き継がれることも確認。今回のCodex内ブラウザーはタブ一覧が空で、現行画面の直接観察はできていない。Wails実画面・外部プロバイダー実呼び出し・実Marketplace package適用は未確認。

## まず使い始めるまで

```mermaid
flowchart TD
  A[Start-CreateCode.ps1] --> B{CLI / Desktop}
  B -->|CLI| C{起動場所}
  C -->|プロジェクト内| D[その場所をworkspaceにして起動]
  C -->|配布フォルダー| E[workspaceフォルダーを選択]
  B -->|Desktop| F[ユーザー専用Named PipeでAPIを起動・接続]
  D --> G[providerを選びAPI keyを保存]
  E --> G
  F --> H{作業場所}
  H -->|既存プロジェクト| I[フォルダーを登録]
  H -->|新規| J[private sectionを作る]
  I --> G
  J --> G
  G --> K[最初の指示を入力]
  K --> L[sessionとRunを開始]
```

初回利用時の具体的なユーザー入力とアプリ側の準備:

| 項目 | ユーザーが決める/用意する | アプリが補う/既定にする | 残る摩擦・制約 |
|---|---|---|---|
| 起動 | CLIかDesktopか | Desktopは現在のWindowsユーザー専用Named Pipeでサーバーを接続し、サーバー用Bearer tokenを求めない。`Start-CreateCode.ps1` は同じSID由来のpipe名を使い、pipeがなければ同梱APIを起動してから画面アプリを開く | 独立HTTPサーバーでは運用者が起動前にBearer tokenを設定し、接続先URLと一緒に利用者へ渡す。DesktopのHTTP接続先は数値ループバックIPのみで、リモートは直接指定できず、安全なトンネルが別途必要。CLIは起動cwdを利用し、配布フォルダーから起動した時だけworkspaceを選ばせる。AI providerのAPI keyは別途必要 |
| 作業場所 | 既存フォルダーを使うかprivate sectionにするか。どのserver folderをProjectに使うかはユーザーが選ぶ | Wailsはnative picker、browserは接続先serverのユーザーホームを初期位置とするfolder treeから選択可能。任意pathへのjumpもできる。project名はbasenameから自動提案し、変更欄は折りたたむ。private workspaceは初回送信時に作成 | 参照場所は接続先serverで、この端末のExplorerではない。ユーザーホーム外や一覧外の場所はserver pathの入力が必要。private workspaceではプロジェクト内path添付は不可だが、端末から画像/PDF/UTF-8テキストを添付できる |
| AI接続 | 選んだproviderのAPI key。provider側で必要な登録・利用枠・支払い設定 | Provider presetからendpoint・既定modelとキー取得リンクを提示（CreateCodeはCommand Code Studio）。API keyだけで保存でき、保存後model listで認証/一覧アクセスを確認 | model list確認はprompt実行やtool callingの確認ではない。既定modelが一覧にない場合だけ利用可能modelの選択が必要。env/profile/project overrideが優先されると保存した既定値が効かないことがあり、その修正は利用者に残る |
| 最初のタスク | 何を達成したいか、作業場所で扱うデータ、必要なら承認 | New sectionは既定Build、モデルは解決済み既定値、effortはAuto、AgentはNone。画像/PDF/DOCX・XLSX・PPTX/MP4・WebM/UTF-8テキストを初回に添付できる。Office本文は送信操作後に接続先サーバーで抽出し、動画は端末内で4場面のcontact sheetを作る | これらの既定値は初回に自分で選ばなくてよい。Officeの生ファイルは明示送信時にだけ接続先サーバーへ渡り、動画本体はアップロードしない。添付選択だけではサーバー呼び出しもprompt送信も発生しない |
| Agent | 独自の役割やsystem instructionが必要な場合のみ | 既定はAgentなし。Agent model overrideは空欄なら会話モデルを継承 | 名前付きAgentの作成は初回必須ではない |

## 操作フロー別の現状と改善順

| 優先 | フロー | 現在の実装 | 課題/次の改善 |
|---|---|---|---|
| P0 | Providerを接続して最初のtaskへ進む | Home first-runとcomposerにprovider設定CTA。Settings > Modelsは未設定時にsetupを展開し、現在のendpointと一致するprovider（なければCommand Code）を初期選択。利用者はAPI keyだけ入力し、endpoint/modelはpreset。保存後model list取得でアクセスを確認するがpromptは送らない。失敗時はkey欄を空にして再入力を求める | 初回E2Eで合成keyの401→失敗表示/key消去→再入力→成功→明示promptを確認。失敗確認時prompt 0回、API key以外のmodel/endpoint入力不要。実Provider認証・実key/Wailsは未確認 |
| P1 | Provider presetが有効か確認 | API listに選択した既定modelが含まれるかを表示。静的catalogにないlive IDも一覧化して既定モデルに明示選択できる。environment/flag model overrideがある場合は実効モデルをNew taskへ表示し、選択を無効化する | model listは利用可否の一指標だけ。生成・tool useは未検証と明示。未知能力（画像入力等）は対応扱いにしない |
| P1 | 高優先度の設定がある環境でProviderを切り替える | 設定元を表示し、provider setupと設定編集の両方でoverrideを警告。provider接続時は環境変数名、configの場所・キー名、環境変数の場合の再起動を案内。live modelを選んでも高優先度override中はユーザー既定値のボタンを無効化 | 外部configの画面を直接開いたり自動編集する機能はない。Agentを選んだ場合もenv/flag model overrideが優先し、Agentの指示は適用されるがAgent modelは使われない旨をcomposerで表示する。 |
| P1 | 既存Projectを追加 | Home > Add projectでpathを登録。Desktopはnative folder picker、browserは「Browse server…」から接続先serverのユーザーホームを初期位置とするfolder treeを表示し、親移動・「server home」復帰・path jump・folder名filter・cursorによる追加読み込み・選択が可能。選択pathから名前を自動提案し、登録は最後に明示実行 | 一度に最大500件、以後は「さらに表示」。server filesystemの列挙であり、この端末のExplorerではない。Homeから始めるAPI選択肢を追加したが、新しい認可境界ではない。Project GET/POSTは共有pathカタログでsubject単位に分離されない。multi-userの所有分離/root制限は全関連APIで扱う別のsecurity要件 |
| P1 | New conversation / section | Homeからprivate section。Project viewまたはHome scopeから始めるproject-scoped conversationはselected pathを引き継ぐ。初回送信時にsession作成。初回composerから画像/PDF/Office Open XML/動画/UTF-8テキストを追加でき、添付選択はローカル下書きに留める。Officeは明示送信時にサーバー抽出し、動画はローカル4場面previewをprompt画像にする。暗号化回復下書きにはOffice bytes、動画はpreviewのみを保存 | 入力欄は空のとき44px、文字量に合わせて伸び、上限で内部スクロールする。Codex IABで空欄と6行入力を実測。隔離Chromiumで初回PNG+DOCX+WebMの選択だけではAPI/prompt 0件、送信後のOffice抽出・contact sheet添付・raw video非送信を確認。画像がある場合、Vision対応不明/非対応モデルでは送信を止める。Wails実画面・実Providerは未確認 |
| P1 | 既存会話でファイル/画像を扱う | OS pickerまたはbrowser file input。PNG/JPEG/WebP/GIF、PDF、DOCX/XLSX/PPTX、UTF-8テキスト/コードを抽出し、MP4/WebMは4場面プレビューに変換。既存sessionでは添付を下書きに反映してから明示送信 | 隔離Chromiumの実UIで合成PNGの正確なbytes preview/削除、PDFのテキスト抽出・先頭ページpreview/削除時の抽出文削除、DOCX本文抽出と選択bytesだけのローカルAPI送信、WebMの4場面previewと動画本体を送らないことを確認。4形式を見ただけではfollow-up prompt POSTが0件。実OS picker、他のOffice形式/実ファイル、多様な動画codec、明示送信後の実Provider処理、Wailsは未確認 |
| P1 | Tool承認を判断して結果を確かめる | tool名・run・理由を示し、JSON argsを整形表示してラベル付け、長い引数欄はkeyboard focus/scroll可能。拒否/今回のみ/このprojectで常に許可を提示。曖昧な応答後は状態GETで再確認し、二重送信しない | React test/API testsと隔離Chromium full E2Eで表示・決定・unknown result recoveryを確認。Wails実画面は未確認 |
| P1 | セッションのファイル変更を確認し、一部だけ戻す | Workspace > Restoreからセッション前後で変わるファイルを確認。各ファイルの復元/再作成/削除内容を表示し、既定は全件選択だが個別に選択できる | 今回、以前はpreviewが個別表示でもAPIが全差分を一括適用し、部分復元できないと確認。チェックしたpathだけを最新revision条件付きで適用するよう修正。不正/重複pathをAPI拒否。UI/API focused testsと型確認は通過。実画面/Wailsは未確認。checkpointはsessionが初めて記録した変更前状態であり、任意時点への汎用restoreではない |
| P1 | Shellでコマンドを実行し、Git変更を扱う | Shellはserver上で、session/workspace/terminal IDは画面が紐付ける。Environment setupは検出したコマンドを入力欄へ置くだけで自動実行しない。Gitは現在のstatus・file list・選択したdiff hunks・branch/upstreamを表示する。 | 利用者が決めるのは実行/応答するコマンド、stageするfile/hunk、commit message、操作ごとの明示範囲。作業pathやterminal IDを入力する必要はない。Shellの端末内キー入力と別の入力欄の違いが曖昧だったため、直接入力が即時送信されるとトグルに明記。Gitのstage選択とstaged-only commitは対象件数付きの明示ボタンで実行し、余分な確認を挟まない。全変更commit・switch・push/pull・restore・stash・hunk選択は確認画面を出す。隔離Chromiumでstage→staged件数表示→message入力→commitの実操作を確認。Shellのサーバー再起動後はプロセスが終わり、新しいShell作成が必要 |
| P2 | Agentを作成して使う | Settings > Agentsで作成し、conversation composerで任意選択。model overrideは任意 | 隔離Chromiumで名前だけの作成→既定Plan/model空欄→直後に会話のselectorへ反映→選択して明示送信まで確認。model IDやCLI workspaceは作成に不要。直後に選べなかった原因は設定側だけAgent一覧を再取得しcomposer一覧を更新していなかったこと。作成/更新/複製/削除後にcomposer側も再取得するよう修正。実Provider/Wailsは未確認 |
| P2 | Team run / scheduled prompt / integrations | 既存conversationの操作としてTeamRunControl、SchedulePromptControl、Triggers、Settings > MCP and pluginsを提供。Extensions画面ではMarketplace検索、install/update/enable、MCPとClaude pluginの信頼設定を提供 | Schedule実UIで週次予約まで確認。利用者が用意するのは予約する下書き、実行日時、周期/間隔、停止条件。timezone・会話・workspace・model・Agentは現在の文脈からアプリが補い、timezone selectorも不要。繰り返しは1週ごと/5回で始まり、追いつき実行はしない。添付物はscheduleに含まず、下書きに抽出済みのPDF文章のみ残るため添付あり時は確認が必要。scheduleを長時間開いた後のdate-stop既定値も修正済み。Teamはadmin scopeが必要で、設定APIの権限値とサーバーの認可条件が一致するため、非adminではprofile一覧を読まず実行前に説明するよう修正し、隔離Chromiumで確認。選択数もAPI制約の2〜8件と一致させ、件数を表示して9件目を無効化。非admin拒否と上限の実UI分岐は確認済み。Triggerでユーザーが用意するのはルール名・workspace相対パターン・Plan指示で、会話と作業場所は自動継承する。`*` は1階層、`**` は0個以上のフォルダーを示し、不正/外部相対globは保存時に拒否する。起動したtaskの変更も再一致し得るためUIで対象を狭くするよう警告。隔離Chromiumで入れ子ファイル変更から実queue登録まで確認済み。Marketplace mutation応答消失も隔離ChromiumでInstall→状態再取得→完了表示/disabled維持/POST 1回まで確認。Teamのadmin実行成功、Extensionsのadmin拒否はcomponent testのみ。実Provider・実Extension package・Wails・長時間稼働/再起動後のWatcherは未確認 |

### Start-CreateCode.ps1 からDesktop接続・再接続まで

**確認できたフロー:** scriptは最初にCLI/Desktopを選ばせる。CLIは現在のfilesystem cwdをworkspaceにし、配布フォルダーから起動された場合は作業フォルダー選択を出す。DesktopはWindows SIDからpipe名を作り、既存pipeがなければ同梱APIを非表示で起動して待機し、Desktop exeを起動する。Desktop用にBearer URL/tokenの環境変数を消し、bridgeは`CREATECODE_PIPE`を通じてpipeを利用する。APIプロセスが終了した後も、同じユーザーがscriptから再起動すれば同じpipe名でAPIが起動する。Desktop画面は同じ接続先を再検査するため、サーバー用tokenを入力する手順は不要。

**ユーザーが用意する情報:** 起動モード（CLI/Desktop）、CLIまたはDesktopで作業する実フォルダー、AI providerアカウント/API key。API keyはAI provider認証で、Windows pipeが不要にするサーバーBearer tokenとは別物。Desktopのユーザー専用pipe名、同梱API起動、APIの接続先URL、ローカル接続資格はアプリ側が用意する。

**証拠と限界:** `scripts/Start-CreateCode.ps1`, `desktop/main.go`, `desktop/bridge.go`, `desktop/pipe_transport_windows.go`を確認。`desktop/pipe_transport_windows_test.go`は同じHTTP clientを保持したままpipe HTTP serverを停止・再起動し、後続のGETが新serverの応答を受けるWindows transport regressionを持つ。既存Notion記録ではWindows Desktop moduleの`go test .`が通過。これはnamed-pipe transportの証拠で、scriptの実起動・Desktop Wails画面・API server再起動後の目視再接続を証明しない。Wailsは延期中のため今回も起動していない。`Start-CreateCode.ps1` の直接起動を介さずDesktop exeだけを起動した場合の接続は、このフローの対象外として実機確認していない。

### Provider setupの実際の分岐

1. `Settings > Models > Connect an AI provider`を開き、Providerを選択する。現在の接続先に対応するProviderは初期選択され、未設定時はsetup欄が展開される。
2. 各Providerの「Get an API key」リンクから発行ページへ進み、API keyを戻して貼り付ける。CreateCode presetはCommand Code Studioにリンクする。公式の[Command Code Provider API案内](https://commandcode.ai/blog/command-code-provider-api)ではPro以上で利用できると記載（確認日: 2026-11-08）。
3. `Save provider and key`で保存する。endpointと既定modelは入力不要。保存成功後にmodel listを取得するが、promptは送らない。
4. 既定modelがProviderの一覧にない場合は権限を確認するか、一覧から利用可能なmodelを選ぶ。HTTP 401/403は認証/権限の失敗として区別される。model list自体の取得失敗ではキーは保存済みとして示し、同じ保存を自動再送しない。
5. endpoint/modelがenvironment・project・profile設定に上書きされていれば、設定元と修正先を確認する。これはアプリから編集できないため、環境/設定ファイルにアクセスできる利用者の作業として残る。

この確認から、通常の初回接続にmodel IDやendpoint入力を要求するUX欠落は見つからなかった。Provider選択・API key・Provider側アカウント/利用枠は利用者に残す必要がある情報。次の優先課題は実Provider/runtime検証と、multi-user remoteでProject/file APIのユーザー所有・workspace境界をどう強制するかの要件確認である。これはfolder browserだけでは解決しない。

### Extensions / MCPの実操作と権限分岐

1. `Settings > Extensions`を開く。マーケット検索は設定済みカタログから行う。カタログ未設定なら、server adminが`CREATECODE_PLUGIN_CATALOG`またはサーバー実行ユーザーの`~/.createcode/plugins/catalog`を設定する必要があり、一般ユーザーは管理者へ依頼する。
2. 利用者は名前/説明で拡張機能を検索し、選択したものをinstallする。サーバーがID・版・説明・install済み状態・update有無を返すため、ID・版番号・パッケージURLの入力は不要。新規installはdisabledのまま。
3. Marketplaceのmanifestにはpermissions/capabilitiesがなく、画面から実行権限を確認できない。Extensions画面はこの制約をenable操作の前に明示し、信頼できる情報源で確認してから有効化するよう案内する。enable後の通知もカタログが権限を宣言していないことを明示する。これは権限を技術的に検証する機能ではない。機能ごとの影響表示を実現するには、信頼可能な宣言を含むカタログ/API契約とパッケージ検証が別途必要。
4. Claude pluginのtrustとMarketplace pluginのenableは別状態である。Marketplace pluginはdisabledのままinstall後、enable/disableを切り替える。Claude pluginは別一覧でtrustを切り替え、plugin内MCP serverはさらに個別trustが必要。操作後の結果と現在状態をそれぞれ確認する。

**実装した摩擦低減:** 現在は変更APIがadmin scopeを要求する一方、画面は事前権限確認なしでinstall/update/enable/trust/Webhook変更を表示し、操作後の403で初めて権限不足が分かっていた。`GET /settings`の`canEditUserConfig`がadmin scopeと同じ判定であることを確認し、Extensions画面で変更前に権限を確認するよう変更。非adminでは管理者への依頼を表示して変更コントロールを無効化し、権限確認自体の失敗も安全側でread-onlyにする。Catalog検索・情報閲覧は維持。

**Marketplaceの権限情報に関する追加改善:** API manifestにpermissions/capabilitiesがないため、enable前の説明を追加し、enable後の通知から「権限を確認してください」という実行不能な表現を除いた。現在のUIで確認できないこと、信頼できる情報源で内容を確認する必要、これが技術的な検証ではないことを明示。`Extensions.test.tsx` 2/2 pass、TypeScript check pass。

**隔離ブラウザーで確認:** Settings > MCP and pluginsで検索語だけを入力し、合成カタログが返すID・説明・版を表示。Install後は無効状態を確認し、別途明示操作でEnable。カタログ版が進んだ検索結果では現在のインストール版と更新可能版を表示し、Update後に最新版表示へ戻る。実プラグインのダウンロード・インストール、権限/実行動作、Wailsは未確認。

### Agent・Team・予約の具体的な手順

1. **名前付きAgentを作る:** Settings > Agents > New agent → 名前を入力 → 作成。作成時は名前以外を「任意設定」に折りたたみ、役割指示・モード・モデル上書きは必要な場合だけ開く。実UIでは作成値がnameのみでも受理され、APIには既定mode `plan`、空model/cwd/systemが送られる。モデル欄が空なら会話モデルを継承し、CLI workspaceは詳細欄にありDesktopの作業場所を変えない。作成直後にcomposer側Agent一覧も再取得して選択できる。選択時はAgentの既定modeが会話に反映され、model IDを別途指定しなくてもAgent名をpromptと一緒に明示送信できる。既存会話・New taskともenv/flag model overrideがある場合はそのmodelが優先され、Agentの指示だけが適用される。New taskは実効モデルを表示し、Agent modelが使われない場合は理由をcomposerに示す。
2. **Teamで相談する:** 既存会話でTeamアイコン → 権限をアプリが確認 → admin scopeがある場合に限りAgent一覧を読む → Agent profileを2つ以上選択 → 現在の下書きを各profileへPlan専用会話として送信。admin権限がない場合は管理者への依頼を案内し、実行しない。ユーザーが決めるのは依頼内容と参加profile。認証状態や権限はアプリが取得し、model overrideがないprofileには元会話のmodelを使う。profileがない場合はSettings > Agentsへ移動。複数のmodel callが発生し、一時workspaceでは利用不可。
3. **予約する:** 既存会話でSchedule → 現在の下書き・モード・実効モデル・選択Agentを確認 → 初回日時を決定 → 任意でdaily/weekly/monthly・間隔・停止条件を指定 → 予約。timezoneは端末から自動取得する。1回予約でも入力時刻が端末の現地timezoneであることを表示する。初回時刻は現在から30分後、停止回数は5回を初期値にする。モデルとAgentは予約時点の選択値を保存する。失敗時は一覧を先に更新して結果を確認する。composerに添付がある場合は「予約にファイル自体は含まれない」と確認してから確定する。PDFから既にdraftへ抽出されたテキストはprompt文字列に残る。

これらの画面で利用者が追加する情報は、Agentを使う場合の役割指示、Teamで比較するprofile、予約日時と必要なら繰り返し周期・停止条件。model ID、timezone、初期モード、予約対象の会話と下書きはアプリが現在値から補う。Teamの複数呼び出しコストとscheduleの停止条件は送信・保存前に表示する。

## ユーザーが必ず取得する値 / アプリが用意する値

**ユーザーから必要:** providerアカウントで発行したAPI key、作業対象folderの選択、解決したいtask、データ送信先の選択と必要な承認。provider側で課金や利用枠設定が必要かはproviderに依存する。

**アプリで準備できる:** provider presetのAPI key取得リンク、標準endpointとdefault model、modelの表示名、Desktopのローカル再接続先、section/session識別子、初回mode/effort/Agentの既定値、project名の候補。通常利用でユーザーにmodel IDやserver tokenを手入力させない（Desktop経路）。

**ユーザー入力が必要になる例外:** 独立HTTP serverを使う場合は、運用者から接続URLとサーバー起動時に設定したaccess tokenを受け取る。CreateCodeに発行・再表示機能はない。DesktopのHTTP接続は数値ループバックIP限定のため、remote hostは直接指定できず、安全なトンネルの設定が別途必要。ほかに、preset外のcustom endpoint/model、env/project/profile overrideの修正、provider側のアカウント・課金操作。

## ソース上の根拠

- 起動分岐とDesktop pipe: `scripts/Start-CreateCode.ps1`
- 初回HomeとCTA: `desktop/frontend/src/features/home/FirstRunGuide.tsx`, `desktop/frontend/src/App.tsx`
- Provider preset/secret保存: `internal/providerpreset/presets.go`, `cmd/createcode/serve_providers.go`, `cmd/createcode/provider.go`
- Provider/model UI: `desktop/frontend/src/features/settings/ModelsOverview.tsx`
- Agent/team/schedule UI: `desktop/frontend/src/features/settings/AgentManagement.tsx`, `desktop/frontend/src/features/conversation/TeamRunControl.tsx`, `desktop/frontend/src/features/conversation/SchedulePromptControl.tsx`
- Project登録: `desktop/frontend/src/features/home/AddProjectDialog.tsx`
- New section添付とsession開始: `desktop/frontend/src/App.tsx`, `desktop/frontend/src/features/workspace/newSectionRecovery.ts`
- model catalog / availability: `internal/model/catalog.go`, `desktop/frontend/src/features/settings/ModelsOverview.tsx`

## 添付フローの前後条件差と残課題

| 状態 | 現行の添付方法 | 利用者への影響 |
|---|---|---|
| Existing conversation / browser | OSではなく標準browser file input。画像/PDF/Office/テキスト/動画をクライアントでpreviewまたは抽出し、添付内容を確認してから送信 | ローカルPCから添付可能。画像/PDF previewとファイルchipsを確認できる |
| Existing conversation / Desktop | Wails pickerから選ぶ。選択ファイルはsession workspace内に限定。browser経由の選択も別に存在 | workspace外を選ぶと拒否される。添付方法が2種類ある |
| New section / project workspace / Desktop | 端末の画像/PDF/Office Open XML/動画/UTF-8テキストは標準file inputで選択。さらにnative pickerでproject配下のpathをdraftに保存し、初回送信前にserver側でrender | 初回promptへ添付可能。プロジェクト内のpath選択はDesktop限定。Officeは明示送信時にserverで抽出し、動画は端末内でpreviewを作成 |
| New section / project workspace / browser | 標準file inputで画像/PDF/Office Open XML/動画/UTF-8テキストをローカルから選択。画像はinline image、PDFは抽出テキストまたはスキャン時の1ページ目、Office本文は送信時抽出、動画は端末内previewをfirst promptに含め、encrypted recovery recordに保存 | Office bytesは明示送信までローカル下書きに保持。動画本体はアップロードしない。プロジェクト内の任意pathを選ぶ機能はない |
| New section / private workspace | project workspaceと同じ標準file inputで端末の画像/PDF/Office Open XML/動画/UTF-8テキストを初回promptへ添付できる。Office bytes/preview画像は暗号化下書きに保存。Vision能力不明/非対応なら添付を保持して送信を止める | プロジェクト内のpath参照は使えない。Officeは明示送信時にserverで抽出、動画は端末内でpreviewを作成し動画本体は送らない。task本文は引き続きユーザーが書く |

**既存会話の添付ガイド:** composerの添付ボタン直下に折りたたみ式の「対応形式と読み取り範囲」を設けた。PNG/JPEG/WebP/GIFは1件10 MiB、最大4画像・合計20 MiB。PDFは1件10 MiB・100ページ、最大4件・合計20 MiBで、選択文字を最大250,000文字まで下書きに追加し、1ページ目をpreviewする。文字層のないPDFは先頭ページだけ画像化し、OCRは行わない。UTF-8 text/codeは1件1 MiB・合計5 MiB。DOCX本文、XLSXセル値、PPTXスライド文字を最大8件・合計20 MiBで抽出し、レイアウト/数式実行/マクロ/旧形式/埋め込み物は扱わない。MP4/WebMは最大250 MiB・1秒〜60分で、端末内で4場面と時間を作成し、動画本体は送らない。動画デコード可否はブラウザーのコーデック次第。ガイドの数値は既存クライアント/抽出器の制限に合わせた。既存会話と初回メッセージの添付レビューは隔離Chromium E2Eで操作確認済み。Codex IABに現在開いているタブはなく、Wailsの見た目と実OS pickerは未確認。

**Project登録の任意名:** `AddProjectDialog` は入力pathまたは選択folderから末尾名を自動提案し、APIでもnameは任意。従来は提案済みの値が常に編集欄として表示され、ユーザーが名前を入力するものに見えた。通常は提案名を表示し、必要な場合だけ折りたたみ欄を開いて変更できるようにした。browserではfolder treeで辿って選べる。手入力のpath jumpは別volumeや一覧外の場所に移動する場合のみ必要。

**Browserのserver-folder探索の境界:** `cmd/createcode/serve_fs_tree.go` の `/api/v1/fs/tree` は `workspaceRoot(r)` をrootにし、`cwd` が省略された場合はAPI processのcurrent working directoryを使う。今回レスポンスへ `rootPath` を追加し、UIが現在の絶対pathを表示できるようにした。`path` はそのroot内の相対path。`internal/apiroutes/routes.go` では非public、`GET=read` scope。`requireScope`は認証済みmethod scopeを確認し、`checkWorkspaceSession`は一時workspaceでのみsession owner/rootを検査する。通常workspaceにはroot制約がない。さらに `/api/v1/fs`、`/api/v1/files/tree`、`/api/v1/files/content` も `cwd` でrootを選ぶ。Project一覧/登録APIは共有SQLiteの`projects`表（pathを主キーとしowner列なし）を読み書きし、subject単位の所有確認やpath許可rootの検証をしない。したがってfolder browserは既存のread-scope能力をUIから使いやすくする変更で、multi-user認可境界ではない。UIは接続先serverのfilesystemであることを明示し、現在のserver path、親移動、手入力path jump、folder名filterを提供する。Project所有分離や任意root制限はmulti-user remoteに必要な場合、全関連APIで別途設計・実装する。

**Project追加の実装範囲と制約:** browserではfolderを選んでも即時登録せず、選択pathとbasename由来の名前提案をフォームへ戻し、ユーザーが最後にAdd projectを押す。folder listingはdirectoryだけ表示し、APIのcursorを使い最大500件ずつ追加読み込みできる。初期位置と「接続先サーバーのホームへ移動」はAPI実行ユーザーのhome directoryを使い、path jumpで別volume/rootへも移動できる。`GET /api/v1/fs/tree?home=1` はhome directoryをrootにするProject選択用のread-scope経路で、同時に`cwd`を指定すると曖昧なrootとして拒否する。これは既存filesystem scope内の利便機能で、新しい認可境界ではない。Desktop native pickerの動作は変えていない。

**完了した改善:** New sectionのbrowser/Desktop共通「ファイル・画像を追加」からローカル画像/PDF/Office Open XML/MP4・WebM/UTF-8テキストを選べる。画像はサムネイルと削除操作を表示し、PDFは抽出テキスト、スキャンPDFは先頭ページの画像を使う。添付bytesと本文はDPAPIで暗号化されるNew section recovery recordに一緒に保存されるため、復旧後も同じ初回prompt payloadを再構成できる。Office bytesは明示送信後にだけserverへ渡し、動画は端末内の4-frame previewだけを保存/送信する。画像4枚/20 MiB、テキスト5 MiB、Office 8件/20 MiB、動画1件/250 MiB、ファイル20件、暗号化record 34 MiBの上限を設け、7日保持・総容量上限を維持する。Vision能力が未確認/非対応のモデルでは添付を保持したまま送信を止め、Settings > Modelsでの再確認を案内する。

## 今回確認した証拠と未確認

- `npx tsx --test src/features/settings/ModelsOverview.test.tsx src/features/home/AddProjectDialog.test.tsx`: 16/16 pass。provider preset、API keyのみの保存、catalog外live model選択/ETag保存、曖昧な保存後の状態再読込・自動再送なし、promptを送らないこと、認証失敗と設定override、browser/server path案内を確認。
- `npx tsx --test src/features/settings/ModelsOverview.test.tsx` (2026-11-08): 12/12 pass。Provider設定はpreset modelを使い、API keyのみ保存。モデル一覧到達の成功/失敗、一覧にないpreset、任意のlive model選択、曖昧な保存時に自動再送しないことを確認。
- `npx tsx --test src/features/settings/ModelsOverview.test.tsx` (2026-11-08 follow-up): provider list から CreateCode が選択された場合、公式 Command Code Studio API-key pageへのリンクが表示され、provider+key以外の入力が不要なことを確認。
- `go test ./cmd/createcode -run '^TestProviderPresetEndpointRedactsCredentialValues$' -count=1`: provider list API includes the CreateCode key portal URL without exposing credential values.
- `npx tsx --test src/features/home/AddProjectDialog.test.tsx`: Project名がpathから自動提案され、任意の変更欄は初期状態で折りたたまれることを含むfocused tests pass。
- `npm run check`: TypeScript `tsc --noEmit` pass。
- `npx tsx --test src/features/workspace/newSectionRecovery.test.ts src/newSectionApp.test.tsx src/features/settings/ModelsOverview.test.tsx`: 86/86 pass。private New taskの画像添付と暗号化recovery、Vision能力不明時の送信停止/案内、provider overrideの具体的な変更場所、既存のsession復旧・送信挙動を確認。Reactの重複key警告は既存fixture由来で、テスト失敗はなし。
- `npx tsx --test src/features/settings/AgentManagement.test.tsx src/features/conversation/TeamRunControl.test.tsx src/features/settings/Extensions.test.tsx`: 6/6 pass。Agentの任意設定・ETag競合・曖昧結果後の自動再送なし、Teamのunknown結果で同じidempotency keyを使うこと、extension secretを表示/送信しないことを確認。
- `npx tsx --test src/features/settings/AgentManagement.test.tsx` (2026-11-08): 5/5 pass。Agent作成はnameだけで送信可能で、任意設定は初期状態で折りたたまれる。既存のETag conflict保持、unknown作成結果の自動再送なし、duplicate/delete確認も維持。
- `go test .` (`desktop` module, 2026-11-08): pass。新しいWindows限定pipe transport testは、同じHTTP clientからuser-SID ACL付きのnamed-pipe serverへ要求し、listener restart後に同じpipe名へ再接続して新しいserver応答を取得する。Go transportの再接続を検証したが、`Start-CreateCode.ps1`の実起動やWails画面までは起動していない。
- `npx tsx --test src/features/settings/Extensions.test.tsx`: 2/2 pass。adminありのWebhook保存/削除に加え、adminなしでMarketplace install・MCP/Claude plugin trust・Webhook保存が無効になり、変更POSTが発生しないことを確認。`npm run check`もexit 0。
- `npx tsx --test src/features/conversation/SchedulePromptControl.test.tsx` (2026-11-08 follow-up): 3/3 pass。既存の添付同意・timezone・payloadチェックに加え、日付停止を選択したscheduleを閉じ、60日経過後に開き直してもstop dateが更新後first runより後になる regressionを確認。`npm run check` pass。API behavior / Wails画面での操作確認は未実施。
- `npx tsx --test src/features/home/AddProjectDialog.test.tsx` (2026-11-08 follow-up): 4/4 pass。server folder listingのnextCursorを使い、初回500件以降のfolderを読み込み、選択path/name提案まで確認。
- `npx tsx --test src/newSectionApp.test.tsx`: 56/56 pass。env model override中もAgentを選択してAgent指示を送信でき、Agent modelが適用されないことを表示し、overrideされているsession modelのPUTを書かないことを確認。`npm run check` pass。実ブラウザー/Wailsの操作確認は未実施。
- `npx tsx --test src/newSectionApp.test.tsx`: 57/57 pass。New taskでもSettings APIの`configSources.model`を使い、environment/flag override中は実効サーバーモデルを表示してモデル選択を無効化する。異なるモデルのAgentを選んでもAgent指示は送信し、環境overrideで無視されるAgentモデルを明示する。session作成には実効モデルを渡す。`npm run check`と`git diff --check` pass。React fixtureの重複key警告は残る。実ブラウザー/Wailsでの確認は未実施。
- `node scripts/ui-e2e/first-run-private-section.mjs` (2026-11-08): isolated headless Chromiumで first-run guide → Provider選択前のCreateCode API-key portal URL確認 → DeepSeek選択と合成API key保存 → モデル設定の手動変更なし → private sectionで合成PNGを添付 → preset model `deepseek-flash` で初回prompt/Run完了 → shell候補を確認。provider setup PUTは1回でbodyはproviderとkeyだけ、設定確認後にkey入力欄は空になり、model settings PUTは0回、session作成modelはpresetのまま、session create=1/prompt=1、画像bytesも選択ファイルと一致。実行時に作られたshell候補は明示送信前には実行されず、pageErrors=0、ローカル合成fixtureのみでsource worktree変更なし。実provider接続はなし。
- `node scripts/ui-e2e/first-run-private-section.mjs` (2026-11-08): isolated headless Chromiumの実UIでHome > Add project > Browse serverを操作。API serverの実行ユーザーhomeが初期位置、別pathへのjump、親folder移動、child folder選択と自動提案名を確認。Cancel後にProject登録APIを呼ばない。続けてsynthetic provider/private section first-run flowとexisting-conversation image preview/removalも完了し、pageErrors=0。実provider/Wailsなし。
- `node scripts/ui-e2e/first-run-private-section.mjs` (2026-11-08 follow-up): after the synthetic first Run completed, the same existing conversation selected a local PNG in isolated Chromium. The exact PNG bytes appeared in the inline preview; removing it removed the preview and disabled the empty send button; image selection/removal made no follow-up prompt POST; pageErrors=0, source worktree unchanged. Synthetic local data only; no real provider/Wails acceptance.
- `node scripts/ui-e2e/first-run-private-section.mjs` (2026-11-08 follow-up): isolated Chromium selected a synthetic PDF, DOCX and 3-second VP8 WebM in the same existing conversation. PDF page-one PNG preview rendered, extracted text appeared in the draft, and removing the unchanged preview removed its generated text; DOCX body text appeared and the captured local `/api/v1/attachments/render` request contained the exact chosen DOCX bytes; WebM produced a 1280x720 four-frame contact sheet with the notice `Raw video was not uploaded.`. Image/PDF/Office/video review created no additional `/api/v1/prompt` POST; `pageErrors=0`; E2E and local harness passed. This uses synthetic files and a synthetic local API: it does not establish OS picker behavior, real-provider processing, broad file/codec compatibility, or Wails acceptance.
- `npx tsx --test src/features/home/AddProjectDialog.test.tsx`: server-folder browserの初期root、child navigation、selectionとname suggestionを確認。
- `go test ./cmd/createcode -run '^TestWorkspaceTreeAndFileBoundaries$' -count=1`: `/api/v1/fs/tree` の `rootPath` が選択されたserver workspace rootを返すことを確認。
- `go test ./cmd/createcode -run '^TestWorkspaceTreeAndFileBoundaries$' -count=1` (2026-11-08 follow-up): `home=1` returns the server process user's home directory, and simultaneous `home` plus `cwd` is rejected as ambiguous.
- Codex IAB live check (2026-11-08): `go test ./cmd/createcode -run '^TestDesktopBrowserHarness$' -v -count=1 -timeout=11m` passed (269s) after the browser posted the harness's explicit completion signal. Loopback-only API + existing bridge stub + Vite used a disposable temp DB/workspace and fake runner. Connected state rendered. In the actual New task textarea, empty height was 142px and remained 142px with six lines before the CSS change. After auto-sizing CSS, empty height measured 44px and six lines 144px. Cleared the synthetic text without creating a session or sending a prompt; browser console errors=0. The temporary harness is not a real-provider or Wails test.
- Official model references (2026-11-08): [DeepSeek API models](https://api-docs.deepseek.com/quick_start/agent_integrations/) は `deepseek-flash` を案内、[OpenAI models/pricing](https://platform.openai.com/pricing) は `gpt-6.1-sol` を掲載、[Anthropic model deprecations](https://docs.anthropic.com/en/docs/about-claude/model-deprecations) は `claude-sonnet-5` をActive、[Gemini API models](https://ai.google.dev/gemini-api/docs/models) は `gemini-3.8-flash` を掲載。これは名称/一覧上の適合確認で、当該アカウントの権限や実際の生成は未確認。
- Wails/native pickerと実provider接続は未確認。Browser E2Eと今回のCodex IABは本物のfrontendを操作したが、API key・model list・executorはsynthetic/mockである。実アカウントの接続受け入れとは混同しない。
- `node scripts/ui-e2e/first-run-private-section.mjs` (2026-11-08 follow-up): the same existing conversation opened the real Schedule dialog, reviewed the draft/model/Agent/local-timezone summary, selected weekly recurrence, and saved a synthetic schedule. Captured POST inherited the current prompt, session, workspace path, `deepseek-flash` model and browser timezone; recurrence was weekly, default interval 1 and finite default stop count 5, with an `Idempotency-Key`. Schedule creation and attachment review sent no additional `/api/v1/prompt`; `pageErrors=0`. Local synthetic API only; no actual scheduler execution or missed-run timing was exercised. E2E passed.
- `npm run check` and `npx tsx --test src/features/settings/AgentManagement.test.tsx`: TypeScript check passed and 5/5 Agent UI tests passed after composer refresh wiring.
- `node scripts/ui-e2e/first-run-private-section.mjs` (2026-11-08 follow-up): the isolated Chromium flow created a named Agent with only a name, confirmed the collapsed optional settings and API defaults (`model`, `cwd`, `system` blank; mode `plan`), returned to the same conversation, immediately selected the new Agent, and explicitly sent a follow-up prompt with `agentName=Workflow helper` and no model field. Before the fix, the newly created Agent did not appear in the composer selector; after refreshing the parent Agent list on successful or ambiguous CRUD refresh, it appeared immediately. The fake local Run completed; `pageErrors=0`. No real provider/Wails execution.
- `npx tsx --test src/features/conversation/TeamRunControl.test.tsx`: 2/2 pass. Existing unknown-result retry still reuses the same idempotency key. New denial case confirms `canEditUserConfig=false` does not fetch Agent profiles and cannot POST `/teams/run`. Source comparison confirms `/settings.canEditUserConfig` and `/teams/run`'s `requireAdmin` enforce the same admin scope.
- `node scripts/ui-e2e/first-run-private-section.mjs` (2026-11-08 follow-up): isolated Chromium simulated non-admin settings and confirmed the Team dialog explains the admin requirement and sends no `/teams/run`; then an authorized synthetic profile fixture exposed 9 profiles, showed the `x/8 selected` count, disabled the ninth checkbox after eight selections, and left eight as a valid selection. The rest of the first-run, attachment, scheduling and Agent browser scenarios passed; `pageErrors=0`. Synthetic API only; admin Team execution, real provider and Wails are unverified.
- `node scripts/ui-e2e/first-run-private-section.mjs` (2026-11-08 follow-up): the same real frontend flow exercised Settings > MCP and plugins with a synthetic catalog: query by name, catalog-supplied ID/description/version, install left the plugin disabled, separate enable showed the missing-permissions disclosure, a newer catalog version exposed Update with the installed version, and update returned the item to Up to date. Exactly one install/enable/update request was observed and no external plugin package was applied. This verifies UI state transitions only, not real package retrieval, installation, plugin execution, or Wails.


- node scripts/ui-e2e/first-run-private-section.mjs (2026-11-08 Trigger follow-up): isolated Chromium used the real Trigger dialog and local Go API in a disposable workspace. The selected conversation supplied session and workspace to GET/PUT /triggers. A synthetic nested ux-trigger-fixture/nested/change.txt change created a queued Plan job visible from /queue; the rule was removed in the UI. Local fake runner/provider only, pageErrors=0; Wails, external-provider behavior, and watcher recovery after restart remain unverified.

## 2026-11-08 — recurring schedule interrupted-outcome recovery

**Finding:** schedule claims were durable but had no owner, heartbeat, or recovery state. A process termination could strand `running` rows outside the conversation's pending-only list. Blindly resetting them to `pending` could repeat already-completed AI or tool side effects.

**Implemented flow:** claims now store a worker owner and lease timestamp. Active executions heartbeat every 15 seconds; the 90-second lease is refreshed for all claimed items in the worker batch. A due-schedule pass changes expired claims to `interrupted_unknown`, never back to `pending`. Owner-checked settlement prevents an old worker from overwriting a claim after it has become unknown. The composer loads pending/running/unknown states for the selected conversation. Running items have no cancel control; unknown items explain the uncertainty, advise checking the conversation and workspace before rescheduling, and can be dismissed explicitly. The API rejects cancellation after execution starts. The user does not need to know worker IDs, lease duration, or model ID; the task prompt/context are retained, and rescheduling remains a deliberate user action.

**Evidence:** focused Go schedule/store and handler tests pass, including heartbeat freshness, stale-to-unknown transition, no automatic reclaim, old-owner settlement rejection, active schedule listing, and rejection of cancellation while running. `go test ./cmd/createcode -run '^TestScheduleUnknownOutcomeSurvivesHardProcessRestartWithoutReplay$' -count=3 -timeout=90s` passes: a child process enters the real `runDueSchedules` path, reaches a local synthetic OpenAI-compatible endpoint, is hard-killed while the response is withheld, then a second child process recovers the persisted claim to `interrupted_unknown` without a second provider request. The test ages `claimed_at` by 91 seconds in the disposable SQLite database instead of waiting 90 seconds; process restart is real, elapsed lease time is simulated. No paid/real provider was contacted. `npm run check` passes; `npx tsx --test src/features/conversation/SchedulePromptControl.test.tsx` passes 4/4. `node scripts/ui-e2e/first-run-private-section.mjs` passes in isolated Chromium with a local synthetic API: unknown status/warning shown, running cancel absent, unknown dismissal issued once, `pageErrors=0`. Wails and the current Codex in-app-browser server remain unverified.

**Safety limit:** an expired lease means the result is uncertain, not proof the process died. The UI says it may still be running, may have completed, or may have changed files. Nothing is automatically replayed. Before creating a new schedule, the user checks the existing conversation and workspace; retry can still intentionally duplicate an external effect.

## 2026-11-08 — Project selection: user input versus server-provided context

**Confirmed flow:** Home > Add project asks for the folder path on the connected CreateCode server. In Desktop, the OS directory picker supplies a local path. In a browser, “Browse server…” starts at the server process user's home, lists folders in pages, and supports parent/home navigation, path jump, and filtering. Selecting a folder fills the path and suggests the project name from its final component. The user must still choose the actual project directory and explicitly submit “Add project”; registering does not move or edit files. `App.tsx` first checks that the server can enumerate the path, then posts the registration with an application-generated `Idempotency-Key`, refreshes, and opens the project.

**Information ownership:** the user must identify which existing directory contains the intended work. The app cannot infer that choice from a browser because the browser's files are on a different machine from the API server. The app already supplies server-home navigation, folder listing and pagination, a project-name suggestion, path validation, request idempotency, and opening the resulting project. No model ID, project name, or manual idempotency value is required.

**Security contract observed in source:** the API authenticates tokens into distinct subjects and enforces `read`/`write` scopes. Temporary workspaces are checked against session and subject ownership. Ordinary filesystem paths are not: `requireWorkspaceSession` returns success when `TemporaryWorkspaceOwner` says the path is not temporary, and `/api/v1/fs/tree` accepts an authenticated `cwd` or arbitrary absolute path as its root. Project GET/POST/favorite/delete use a server-wide SQLite `projects` table keyed only by path, with no subject column or subject-filtered query. Thus separate non-admin subjects can share the ordinary project catalog, and a read-scoped token can request directory listings for ordinary paths readable to the server process. This is broader than a project-name UX issue.

**Impact and limits:** a disposable local HTTP probe using an isolated SQLite database and two synthetic read-only subjects reproduced the boundary: the second subject received the first subject's project marker from `GET /api/v1/projects` and saw an ordinary folder marker from `GET /api/v1/fs/tree?cwd=...` (both HTTP 200). This proves the current handler behavior, not exposure of a particular remote deployment. It is expected for a trusted single-operator server where tokens are delegated to that operator's own devices. It is unsafe as an isolation boundary for untrusted remote users. The product's supported deployment contract must decide which of those models applies before changing APIs: a multi-user model needs configured allowed roots and consistent subject/workspace ownership across folder listing, project catalog, and every path-taking workspace API; a single-operator model should say clearly that authenticated subjects share the server filesystem and project list. Do not solve this only by hiding the path field or changing the browser picker; the server currently accepts direct API paths.

**Evidence scope:** source inspection of `desktop/frontend/src/features/home/AddProjectDialog.tsx`, `desktop/frontend/src/App.tsx`, `desktop/frontend/src/api.ts`, `cmd/createcode/serve.go`, `cmd/createcode/serve_fs_tree.go`, `cmd/createcode/workspace_authorization.go`, `internal/session/auth.go`, and the `projects` schema/query in `internal/session/store.go`. An ephemeral `httptest` audit probe with two synthetic subjects passed and was removed; no regression that codifies the shared behavior was added. This is local handler evidence, not browser, Wails, or external remote-deployment acceptance.

## 2026-11-08 — Approval review and decision flow

**Verified flow:** a pending request appears in the active conversation's Approval dock. It shows the tool, run ID, and raw arguments; the user can deny, allow once, or allow that tool for the project. Duplicate clicks are blocked in the component and App handler. If the decision POST response is ambiguous, the client reads the approval state; if that read also fails, it marks the outcome unknown and offers only “Verify status,” never an automatic second decision. API reads require read scope; decision POSTs require write scope, reject already-decided/expired rows, and item routes check temporary-session ownership. Existing API tests cover read-only denial, duplicate decision conflict, and foreign temporary-session read/decision denial.

**Finding and change:** the persisted `reason_code` was never shown, so users saw only a tool name and raw arguments without knowing why confirmation appeared. The dock now explains known causes (`tool_requires_approval`, `policy_explicit_ask`, `repeated_tool_call`) in English and Japanese, with a safe generic explanation for legacy/unknown codes. This is a display-only change; it does not alter authorization or decisions.

**Persistent-choice scope:** “Always allow this tool in this project” writes `allow=<tool>` to `<project>/.createcode/permissions`; it is tool-wide in that project, not a one-command exception. The dock now says the choice applies to every future call of that tool in this project. It does not imply command-level matching.

**Finding and change (argument review):** raw JSON made nested tool arguments difficult to scan, and the panel did not identify what the code block represented. The dock now pretty-prints valid JSON, labels it “Requested arguments,” and makes the bounded code area keyboard-focusable; non-JSON legacy values remain unchanged. All fields remain visible and React renders them as text. This changes presentation only, not authorization or the action sent to the server.

**Evidence:** `npx tsx --test src/features/conversation/ApprovalDock.test.tsx` passed 4/4, including nested JSON formatting and unchanged non-JSON fallback; `npm run check`, `node --check scripts/ui-e2e/run-lifecycle.mjs`, and `git diff --check` passed. The first isolated Chromium E2E attempt reached the production ApprovalDock and completed an approval, then hit HTTP 429 (“too many requests”) at a later connection-state wait. A fresh run of the full `node scripts/ui-e2e/run-lifecycle.mjs` passed, including the new assertion that rendered arguments exactly match the approval record's JSON, and saved an approval-state screenshot. The screenshot was visually reviewed: label, formatted arguments, reason, and distinct decision/scope copy fit in the dock. This is isolated Chromium plus synthetic local-provider evidence, not Wails or external-provider acceptance. Source reviewed: `ApprovalDock.tsx`, `ApprovalDock.test.tsx`, `App.tsx` decision/reconciliation handlers, `internal/approval/approval.go`, `internal/session/approvals.go`, `cmd/createcode/serve.go`, and the corresponding endpoint/authorization tests.

## 2026-11-08 — Marketplace mutation response recovery

**Finding:** Install/Update/Enable/Disable already refreshed the catalog after a failed mutation response, but then always left an error message. If the server had completed the action before the response was lost, the refreshed state contradicted the “failed” impression. If the refresh also failed, the user was not clearly told the result remained unknown.

**Change:** after a mutation error, the UI now checks the refreshed catalog state. If the intended install/update or enabled state is present, it reports the current server state without assuming whether the original action failed or only its response was lost. If the read also fails or the item disappears, it says the result could not be confirmed and asks the user to search again before retrying. It never automatically resends the mutation. An install shown as complete remains disabled as before.

**Evidence:** `npx tsx --test src/features/settings/Extensions.test.tsx` passed 3/3. The added component regression uses a synthetic local API which commits the install, drops the POST response, and then returns the installed/disabled catalog state. The existing isolated Chromium flow now performs the same fault at the route boundary in the actual frontend: it confirmed the state-only notice, saw the disabled state, and captured exactly one install POST. The full `node scripts/ui-e2e/first-run-private-section.mjs` passed before and after the notice wording correction with `pageErrors=0`; `npm run check`, `node --check scripts/ui-e2e/first-run-private-section.mjs`, and `git diff --check` passed. The E2E uses synthetic local fixtures; no real Marketplace package was downloaded or executed. Codex IAB/Wails remain unverified.

## 2026-11-08 — Provider credential correction in first-run flow

The isolated Chromium scenario now exercises a failed first connection: a synthetic wrong key is saved, the model-list check returns HTTP 401, the UI distinguishes “key saved” from “connection check failed,” clears the password field, and does not create/send a task. The user then enters a second synthetic key; the provider/model-list flow succeeds without asking for an endpoint or model ID, then the first task uses the preset model. Exactly two explicit setup PUTs and one later explicit prompt were captured; there was no prompt during the failed connection check. The complete integrated flow passed with `pageErrors=0`. This is local synthetic API/provider evidence; no real credentials or provider call.

## 2026-11-08 — Selective session checkpoint restore

**Observed issue:** Workspace exposed a session-restore action and previewed each changed path, but the frontend sent only the checkpoint revision and the API restored every path whose current state differed. Users could not leave an unrelated file untouched during recovery.

**Change:** The preview now selects all changed paths by default and lets the user check or uncheck each file. The button reports the number selected. The request includes `selectedPaths`; the server validates that every submitted path is unique and present in the exact current preview, while continuing to check `expectedRevision`. Requests from older clients that omit `selectedPaths` retain the previous all-changed behavior. Preview refresh after an uncertain outcome resets the selection to the refreshed remaining changes and never replays the restore request.

**Safety/evidence:** Active sessions and unsaved editor state remain blocked. API regression covers one-file restore leaving another modified file unchanged, rejecting an out-of-preview path and duplicate paths, then showing the remaining diff. `go test ./cmd/createcode -run 'TestRevertRestoresOnlySelectedPreviewPaths|TestRevertRequiresCurrentPreviewAndRejectsReplay|TestCheckpointRestoreReportsAndRecoversFromPartialFailure' -count=1` passed. `npx tsx --test src/features/workspace/CheckpointRestoreDialog.test.tsx src/features/workspace/WorkspaceCheckpointRestoreSafety.test.tsx` passed 6/6; it caught and drove a fix for stale selection after preview refresh. `npm run check` and `git diff --check` passed.

**Browser flow follow-up (2026-11-08):** `node scripts/ui-e2e/run-lifecycle.mjs` now opens the pre-seeded disposable `DC-01 and GT-01 native validation` session, opens Workspace > Restore files, clears the default all-files selection, restores only `example.go`, and checks exactly one POST with the reviewed revision/path. The UI reports `1 file(s) restored; 0 created file(s) deleted`; the temporary file bytes equal the fixture's exact original content. The end-to-end lifecycle passed with the local API, fake provider, bridge stub, and isolated Chromium. This validates the visible selective-restore path and local filesystem effect, not Wails.

**Recovery boundary and UX correction:** The same flow's Build `bash` side effects did not appear in that session's checkpoint preview. Current hooks capture writes made through the workspace write/edit tool path; arbitrary shell commands that modify files do not register their before-state. The dialog now says shell-command changes are not included. `npx tsx --test src/features/workspace/CheckpointRestoreDialog.test.tsx` passed 5/5, including the new disclosure assertion. A separately designed snapshot mechanism would be needed to recover arbitrary shell mutations.

## 2026-11-08 — Shell and Git operator flow

**Information split from source:** Shell requests already inherit `cwd`, session, and selected terminal from Workspace. A newly created Shell is server-owned; a server restart ends that process. The Environment setup panel detects workspace install steps and can place a suggested command in the Shell input, but never executes it. Users still provide the command or interactive response and explicitly send it. When typing inside xterm is enabled, key events are delivered immediately; the separate Shell input textarea is sent through its explicit button/Enter action.

The Git panel supplies repository state, changed file paths, branch/upstream, staged state, and hunk preview. The user chooses what to stage, supplies the commit message, and confirms operations that change or publish the working tree. The panel rechecks editor dirtiness and repository state at confirmation; push/pull/restore/stash and stage-hunk operations have review steps. These controls are already present, so this inspection did not justify changing their decision flow.

**Small UX change:** Renamed the Shell checkbox to `Type in terminal (send keys immediately)` / `ターミナルへ直接入力（キーを即時送信）`. The former label did not distinguish immediate xterm key delivery from the separate explicit-send field. Existing Shell delivery handling remains fail-closed for unknown results. Git UI and Shell behavior were traced in source; no browser/Wails visual review was performed for this wording change.

## 2026-11-08 — Provider settings context and conversation model

**Verified mismatch:** Settings > Models loads `/api/v1/settings` and provider availability through server endpoints. The server resolves those values against its process startup context. `Start-CreateCode.ps1` starts the API with the launcher package directory as its working directory, so a source labeled only “Project config/profile” could be mistaken for the currently selected conversation's project. Separately, the app already resolves the selected conversation's effective model through `GET /sessions/{id}/model`, but Models did not display that value.

**Change:** The Models page now labels source values as server-launch-folder config/profile, displays the selected conversation's effective model and source when available, and states that provider setup/availability checks use server startup context and do not validate the conversation's endpoint or credential. The override warning now says user-level defaults are what the provider form changes and that each conversation may resolve its own workspace settings. The provider success message is scoped to server-default provider access. No endpoint, project config, environment variable, or credential override is changed automatically.

**Evidence:** `npx tsx --test src/features/settings/ModelsOverview.test.tsx` passed 12/12, including provider setup, server override messaging, and current-conversation context. `npm run check` (`tsc --noEmit`) passed. `git diff --check` passed. Source inspected: `scripts/Start-CreateCode.ps1`, `cmd/createcode/serve_runtime_settings.go`, `cmd/createcode/serve.go`, `desktop/frontend/src/App.tsx`, and `desktop/frontend/src/features/settings/ModelsOverview.tsx`. This is source/component evidence; no browser, real provider, or Wails check was run for this change.

## 2026-11-08 — Standalone HTTP connection and server-token acquisition

**Verified flow constraint:** Desktop's `validateBase` accepts only `http` URLs with a numeric loopback IP. The Settings action was labeled “Connect to another server,” which suggested direct remote-host support. It also exposed an access-token field without saying who issues the token. The standalone API requires `CREATECODE_SERVE_TOKEN` (or legacy `CREATECODE_TOKEN`) at server startup, seeds it as the admin credential, and has no token issue/recovery endpoint.

**Change:** The connection screen now says direct remote addresses are blocked and a secure local tunnel must already exist for a remote host. A collapsed help section distinguishes the tokenless bundled Desktop/named-pipe path from standalone HTTP: the server operator configures and provides the bearer token; if lost, a new secret must be configured and the server restarted. It says the Desktop screen does not create the tunnel. The UI also states that the URL is retained but the bearer token is not saved and must be entered again after Desktop restarts. README wording no longer implies direct remote HTTP is accepted.

**Evidence:** Source inspected: `desktop/bridge.go::validateBase`, `cmd/createcode/serve.go` token loading and mandatory-auth initialization, Settings UI in `desktop/frontend/src/App.tsx`, and `desktop/README.md`. `go test . -run '^TestPathBoundary$' -count=1` in `desktop` passed, confirming remote IP/hostname, HTTPS, path, and user-info URLs are rejected. `npx tsx --test src/newSectionApp.test.tsx` passed 58/58, including assertions for token source, loopback restriction, tunnel disclosure, and re-entry after restart. The updated `node scripts/ui-e2e/settings-panel.mjs` passed against the real frontend, a disposable local Go server, and a local bridge stub; isolated Chromium visibly opened Settings > Connection, expanded the token help, and captured `createcode-goal-flow-connection.png`. The same scenario completed its existing MCP settings and Shell interaction with `pageErrors=0`. `npm run check`, `node --check scripts/ui-e2e/settings-panel.mjs`, and `git diff --check` passed. This is isolated browser-flow evidence only: no packaged Wails launch, external provider, or live remote/tunnel connection was tested; no credential was used beyond the disposable fixture token.

## 2026-11-08 — Git stage-to-commit browser flow

The source/component audit described GitPanel's decisions but had not exercised the complete visible path. Extended `scripts/ui-e2e/isolated-command-ui.mjs` to use only its disposable synthetic Git repository and the local CreateCode API/frontend. In isolated Chromium, the user selected `CHANGE.md`, staged it, entered a commit message, and clicked `Commit staged (1)`. The staged-only action correctly avoided a redundant confirmation because both the selection and button named its scope. Server status returned to clean; `git show` confirmed the exact message and file content in the synthetic repository. Broader/scope-changing operations still use confirmation. No remote was configured or pushed to.

Evidence: `node --check scripts/ui-e2e/isolated-command-ui.mjs` and `node scripts/ui-e2e/isolated-command-ui.mjs` passed. The scenario also passed its existing isolated command replay/recovery checks; two UI requests reused one idempotency key and exact body. `pageErrors=0`; duplicate React-key console warnings remain in the fixture, and the deliberate dropped response emits `ERR_FAILED`. Screenshot visually reviewed: `C:\Users\dev\AppData\Local\Temp\cc-isolated-shell-ui-srr2rB\isolated-command-completed.png`. This is isolated Chromium, synthetic repo, and local API evidence—not Wails/native Git or an external remote push.
