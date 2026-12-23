# Home ウィジェット一覧（Home widget catalog, 2026-12）

入力: `docs/createcode-home-widget-redesign-brief-2026-12.md`（利用者の決定と Apple HIG）。5 つのファミリー（判断・実行・コード・作業場所・個人）の設計を 1 つにまとめた一覧。実装前の設計書であり、ここに書いた新しい操作・データ項目は「要実装」として末尾にまとめる。

## 原則（Principles）

1. 1 つのウィジェット = 1 つの情報のベクトル（1 つの問い）。2 つの問いに答えるなら 2 つのウィジェットに分ける。表示の切り替え（views）は置かない。
2. 表示の形は情報の種類で決まる（下の文法表）。サイズで変わるのは「同じベクトルをどれだけ見せるか」だけ。大きくしても別の問いの答えは足さない。ただし、縦に 3 行以上ある量・割合・時系列のウィジェットは、同じ対象の内訳と件数（何が入っているか、合計や平均）まで出す（2026-12-15 見直し）。
3. **最小サイズは「問いの答えが読める大きさ」**（2026-12-15 見直し）：短い数字 1 つで答えになるものだけ 1x1（名前も必ず見せる）、名前 1 行で答えになるものは 2x1、名前の行の一覧は 2x2、名前と理由を並べて読むものは 3x2。
   サイズは列 x 行（1x1〜6x4 セル、セル 112x96px 以上）。行が増えると項目数が増え、列が増えると文字（パス・題名）が長く見えるだけ。表に書いていない中間サイズはこの規則で決める。
   見出しの形は 3 つ（2026-12-23 決定、案 A）。**値**: 小さな名前の下に答えを 28px。**件数**: 44px の数字の横に名前（判断待ち・実行中・開いている PR）。**1 行**: 名前と答えを同じ行に置き、中身を主役にする。読んだ時刻は 3 行以上で足元に出し、低いときは名前に重ねたときに出す。
4. 行は必ず実物の名前を出す（スレッド名＋プロジェクト名、PR 番号と題名、プロジェクト相対のファイル名）。内部 ID・生のパスは出さない。不明な値は「—」で、0 にしない。
5. アプリが実際に取れるデータ（関数・エンドポイントを明記）だけを使う。状態を変える操作（承認・拒否・止める・解決）は確認の段を経る。色は意味を足すだけで、必ず印（glyph）と言葉を併記する。

## 表示の文法（Display grammar by information type）

| 情報の種類 | 最小サイズの形 | 大きくなると | 該当ウィジェット |
|---|---|---|---|
| 対象の集合・一覧（object-list） | 件数の大きな数字＋印、または先頭 1 件 | 数字＋先頭 1 件 → 行の一覧（FitList）→ 行ごとの 2 行目（同じ対象の詳細）とインライン操作 | approvals, needs-check, running, scheduled, results, resume, uncommitted-files, branch-sync, recent-commits, open-prs, failing-checks, releases, projects, pinned, restore-points, todos, news |
| 対象ごとの時間（duration-per-object） | 最長の時間を数字で | 最長＋その対象名 → 対象ごとの時計（上限で 1 周する輪、値は中に文字で） | decision-wait, run-silence |
| 対象ごとの大きさ（magnitude per object） | 合計の数字 | 対象ごとの行＋追加と削除の割合の四角（大きい順） | changed-lines |
| 割合・内訳（ratio） | 「4 / 5」や割合の数字 | 1 本の横棒（件数の少ないものは 1 件 1 つの四角、対象が多いものは対象ごとの横棒）＋凡例（値を文字で）→ 内訳の中身・対象ごとの縦棒 | outcome-mix, storage-room, usage-by-model, week-progress |
| 時系列（time-series） | 今日の値 | 棒（今日だけ濃い色）→ 長い期間 → 日 x 時刻の濃淡表、合計や平均 | activity, timeline, ci-history, usage-daily |
| 系統の状態（system-status） | 状態の印＋一語 | 問題のある系統の行 → すべての系統を見出しでまとめた行 | connections |
| 自由文（free-text） | 1 行目 | 入るだけの行 → その場で編集 | note |

## ファミリー別の一覧

表記: 最小〜最大は「列x行」。「既定」は最初の Home に置くもの。

### 判断（Decisions）

| id | 名前 | 問い | 種類 | 最小〜最大 | サイズごとの見せ方 | データの出どころ |
|---|---|---|---|---|---|---|
| approvals | 判断待ち（Waiting for you） | 今、自分の判断を待っているのはどれか | object-list | 3x2〜6x4 | 件数を 44px、カード全体を「判断待ち」の色にする。いちばん古い 1 件のスレッド名・求めている内容（コマンド／ファイル／質問の 1 行）・主ボタン「内容を見て決める」（スレッドを開くだけ。許可と拒否はスレッドの判断の箱で行う）と「次：…」。3 行以上: 残りを依頼順の行で続ける | App.tsx `items<Approval>('/approvals?status=pending')` ＋ `items<PendingQuestion>('/questions')`、widgets.tsx `waitingItems()`、`approvalTitle()`、`sessionTitle()`、プロジェクト名は `projects[].name`（パスは出さない）。要実装: `approvalsState` / `questionsState` |
| decision-wait | 待ち時間（Wait time） | 判断待ちのそれぞれは、許された時間のうちどれだけ待たされているか | duration-per-object | 1x1〜6x4 | 見出しと最長の経過を 1 行に。1 行: 最長＋スレッド名。2 行以上: 判断ごとの時計（許された時間で 1 周する輪、長い順）、輪の中に経過、下にスレッド名と上限。2 個なら輪を大きくする。上限が不明なら点線の輪 | approvals と同じ。経過 = `data.now - requested_at / created_at`、窓 = `expires_at - 開始`（既定 300 秒: `agentrun.ApprovalTimeout()` serve.go、`askTimeout()` serve_questions.go）。`expires_at` 不明なら上限「—」 |
| needs-check | 確認が必要（Needs checking） | 失敗・中断したまま片づいていない実行はどのスレッドか | object-list | 3x2〜6x4 | 理由を 16px の見出しにした行（失敗は赤、中断は通常の色）、下に種類・スレッド名・プロジェクト名。4x3 以上: 行末「確認した」→「確定」の 2 段で解決 | `GET /notifications?limit=500` を `category==='run_failure' && !resolved_at` で絞り `incident_id` で重複除去（run.interrupted を含む）。解決は要実装 `resolveNotice` → `POST /notifications/{id}/resolve`（Idempotency-Key 付き）。要実装 `noticesState` |

### 実行（Runs）

すべて `!ParentRunID`（サブエージェントの子実行を除く）で絞る。

| id | 名前 | 問い | 種類 | 最小〜最大 | サイズごとの見せ方 | データの出どころ |
|---|---|---|---|---|---|---|
| running | 実行中（Running） | 今、どの作業が動いていて、どれが順番待ちか | object-list | 2x2〜4x3 | 件数を 44px、横に最長の経過。1 件 1 行: スレッド名・プロジェクト（実行中以外は状態の語）・経過の横棒（1 時間で満ちる）・分。4x3: 依頼文・エージェント名・サブエージェント数と「止める」（確認つき） | App.tsx `json('/status')`（ListRuns、limit 100、kind!='job'）、`sessionTitle()`、`projectName(run.CWD)`、判断待ちは `data.approvals[].run_id` と `data.questions`。要実装: Home 用の止める確認、`statusAt` |
| run-silence | 更新の止まった実行（No recent update） | 動いている実行のうち、どれがどれだけ長く記録を更新していないか | duration-per-object | 2x1〜3x3 | 2-3x1: 最長＋スレッド名・プロジェクト。2 行以上: 実行ごとの時計（10 分で 1 周、超えたら色が変わる）。3x3: 10 分超の行に「止める」（確認つき）。判断待ちの実行は数だけ注記 | `/status` の RUNNING、判断待ち（`approvals[].run_id`・`questions` の session）を除外。無音 = `data.now - run.UpdatedAt`、`STUCK_AFTER`（10 分）は目盛りのみ。charts.tsx `HBars` |
| scheduled | 予定された実行（Scheduled） | 次にどの作業がいつ動く予定か | object-list | 2x1〜4x3 | 次の時刻を大きく、横に「25 分後」。次の作業名とプロジェクト。2 行以上: RunAt 順の行。4x3: 繰り返し・終了・依頼文 | 要実装 `feedPathsFor('scheduled')` → `GET /schedules?status=active`（serve_monitor.go `handleSchedules`、SchedulePromptControl.tsx と同じ） |
| results | 最近の結果（Recent results） | 最近どの実行が終わり、それぞれどう終わったか | object-list | 2x2〜4x4 | 最新の結果の語を大きく、横に何分前。行: 結果の印（完了は四角・失敗は丸・止めたは灰色）・スレッド名・時刻。4 列: 失敗と止めた行に理由 | `/status` の DONE/FAILED/STOPPED、`EndedAt‖UpdatedAt` の新しい順 |
| outcome-mix | 結果の割合（Outcome mix） | この 24 時間に終わった実行のうち、どれだけ成功し、どれだけ失敗したか | ratio | 1x1〜4x3 | 「6 / 8 完了」を大きく。1 行: 結果ごとの件数。2 行以上: 完了・失敗・止めたの 1 本の横棒＋凡例。4 列か 3 行以上: プロジェクトごとの縦棒（失敗の多い順） | `/status` または activity と同じ `/runs?limit=200`、`resultParts()`、`ShareBar`。24 時間に何もなければ「—」 |
| resume | 続きから（Pick up） | 止まっているスレッドのうち、最後に触ったのはどれか | object-list | 2x2〜4x4 | 先頭 1 件の題名を 16px、下にプロジェクト、行末に何分前。2 件目からは普通の行。4x3 以上: プロジェクトの見出しでまとめる | `items('/sessions?limit=200')` の非アーカイブ、`/status` の RUNNING/WAITING と approvals/questions の session を除外、`updated_at` 順 |
| activity | 始めた実行の数（Runs started） | いつ、どれだけの実行を始めたか | time-series | 1x1〜6x4 | 今日の数を大きく。1 行: 24 時間の棒。2 行: 7 日（5 列以上は 14 日）の棒、今日だけ濃い色。3 行以上: 7 日 x 24 時間の濃淡表と日ごとの合計。読み込んだ範囲より前は空の枠（0 にしない） | 要実装 `feedPathsFor('activity')` → `GET /runs?limit=200`（serve.go `handleRuns` → `ListRunsPage`）、無ければ `/status`。`localDay()`、charts.tsx `Bars`（missingLabel） |
| timeline | 実行の時間帯（Run timeline） | この数時間、どのプロジェクトでいつ実行が動いていたか | time-series | 3x1〜6x4 | 動いていた時間の合計（「2 時間 19 分」）を大きく。1 行: 6 時間の合算 1 本。2 行以上: プロジェクトごとの帯（3〜4 列 6 時間・5 列 12 時間・6 列 24 時間）。帯は単色、結果の色は付けない | `/runs?limit=200` または `/status`、開始 `CreatedAt‖UpdatedAt`、終了 `EndedAt` か now、`projectKey(run.CWD)`、charts.tsx `TimeBands` |

### コード（Code）

すべて 1 つのプロジェクトを読む。1x1/2x1 は説明文に、2 行以上は見出しにプロジェクト名を出し、見出しの選択でプロジェクトを替える。足元に「N 分前に更新」。1 列で 2 行以上の形は許さない。

| id | 名前 | 問い | 種類 | 最小〜最大 | サイズごとの見せ方 | データの出どころ |
|---|---|---|---|---|---|---|
| uncommitted-files | コミット前のファイル（Uncommitted files） | このプロジェクトでまだコミットしていないファイルはどれか | object-list | 2x1〜4x4 | 1x1: ファイル数＋プロジェクト名。2-4x1: 数＋並びの先頭 1 件（! > M > A > D > U、同順位はパス順。「最新」とは言わない）。2-4x2: 4 行。x3: 7 行、x4: 11 行（印ごとにまとめる、rename は「from 元パス」の副行で 2 行分）。タップ先はすべて openProjectGit(path,'changes',file)（無ければ openProject） | gitSummary.ts `useGitSummaries` → `GET /git/status?cwd=`（Files[].Path/OrigPath/Index/Worktree）、`changeMark()`、`middlePath()` |
| changed-lines | 変更の行数（Changed lines） | コミット前の変更はどのファイルでどれだけ大きいか | magnitude per object | 2x2〜6x4 | 合計「+169 −31」を大きく（増えた行は緑・減った行は赤）、割合の横棒。2x2: 合計・横棒・ファイル数とプロジェクト。3 列以上: ファイルの行（文字「+a −d」と 5 つの四角、大きい順）。不明は「—」 | `GET /git/status?cwd&includeLineStats=true`（LineStats、LineStatsTruncated、LineStatsAvailable）。413（ErrNumstatOutputTooLarge）は「行数を読めませんでした」 |
| branch-sync | ブランチの遅れ（Branch sync） | どのブランチが upstream より遅れている・未送信か | object-list | 2x1〜4x4 | ずれている本数を大きく。行: ブランチ名・遅れと未送信の数・中央から左が遅れ、右が未送信の横棒（遅れの多い順） | 1 行のサイズ: `/git/status`（Branch, Upstream, Ahead, Behind。要実装: StatusReply に追加）、Upstream が空なら「—」＋「upstream なし」。2 行以上: `GET /git/branch-admin?cwd&limit=50` を `local === true` で絞る。nil は「—」 |
| recent-commits | 最近のコミット（Recent commits） | このプロジェクトに最近入ったコミットは何か | object-list | 3x2〜4x4 | 見出しと最新の時刻を 1 行に。コミットを 1 本の線でつないだ行（件名／短いハッシュ・時刻・作者）、最新の点だけ塗る。行 → 履歴のそのコミット | `GET /git/history?cwd=&limit=<件数+1>`（hash, subject, author, date, decorations, nextCursor） |
| open-prs | 開いている PR（Open pull requests） | このリポジトリで開いている PR はどれか | object-list | 3x2〜4x4 | 件数を 44px。2 行の行（「#n 題名」／「head → base・日付・作者」）、新しい順。CI とレビューの状態は出さない | githubSummary.ts `readGithubSummary()`: `GET /github?cwd`、`GET /github/prs?cwd&state=open&limit=50`。`externalGithubURL()` |
| failing-checks | 失敗している CI（Failing CI） | 今、失敗したままの CI（GitHub Actions）はどれか | object-list | 2x1〜4x4 | 1x1: 失敗中の数（関連する run があり失敗なしの時だけ「Passing」）。2-4x1: 数＋最新の失敗「workflow · PR #n または branch」。2-4x2-4: 2 行の行（workflow／PR 題名か branch・時刻）、x2: 3、x3: 5、x4: 8。行 → その run を GitHub で開く | `readGithubSummary()` の `GET /github/runs?repo&limit=50`、workflow@branch ごとの最新で `githubRunState(run).tone==='bad'`。対象は既定ブランチ（`/git/branch-admin.defaultBranch`）と開いている PR の headRefName のみ |
| ci-history | CI の推移（CI history） | 既定ブランチの CI は最近安定しているか | time-series | 3x1〜6x3 | 1 行: 最近動いた 1 workflow の印の並び（1 列に 6 回分）＋最後の状態の語。2 行: 3 workflow × 最大 10 回、3 行: 6 workflow × 最大 15 回（ある分だけ）。成功は緑の角丸の四角、失敗は赤い丸 | 別取得 `GET /github/runs?repo&branch=<defaultBranch>&limit=100`。既定ブランチ不明なら絞らず「全ブランチ」と注記。`runTone()`、charts.tsx `DotStrip` |
| releases | リリース（Releases） | このリポジトリで最近公開したのはどの版か | object-list | 2x1〜3x3 | 最新の tag を大きく。下にその名前か公開日、続けて前の版の行 | `GET /github/releases?cwd=&limit=<件数+1>`（`handleGitHubReleases`）、`isDraft` を除外。`/updates`（CreateCode 自身の CHANGELOG）は使わない |

### 作業場所（Workspace）

| id | 名前 | 問い | 種類 | 最小〜最大 | サイズごとの見せ方 | データの出どころ |
|---|---|---|---|---|---|---|
| projects | プロジェクト（Projects） | 各プロジェクトは今どの状態か（先に手を入れるべきはどれか） | object-list | 2x2〜6x4 | 状態は 1 つの序列: 判断待ち > 失敗（24 時間）> 実行中 > 変更あり > 待機、または「—」（不明）。1x1: 先頭のプロジェクト名＋状態の印と語。2x1・1x2・2x2: 上位 2〜4 件。3-4x2-4: 上位 6〜12 件、「ほか N 件」。5 列以上: 全件（最大 24）を 2 段に、当てはまる状態の語をすべて小さく並べる。件数・表は出さない。語には状態の色を付ける（判断待ち・失敗） | `GET /api/v1/projects`（`uniqueByFolder` / `projectKey`）、状態は `projectLines()` と同じ計算（approvals、runs、`data.git` の useGitSummaries）。`runState !== 'ready'` なら「—」＋「実行の状態は不明」 |
| pinned | 固定したもの（Pinned） | 自分で固定したスレッドとプロジェクトはどれか | object-list | 2x1〜3x4 | 1x1: 最初の 1 件の名前＋種類の印。2x1・1x2・2x2: 2〜4 件。3x2-4: 最大 12 件、スレッドにプロジェクト名を添える。ギャラリーの説明で「サイドバーを閉じている時に」と明記 | `projects` の favorite（/projects の順）→ `sessions` の pinned && !archived（サイドバーの順）。名前の代わりは `folderName(path)`（生のパスは出さない） |
| connections | つながり（Connections） | サーバー・点検項目・MCP は動いているか、壊れているのはどれか | system-status | 2x1〜4x4 | 1x1: 全体の状態を一語（動作中／問題あり／未接続／一部不明）、「問題 2」は小さく。2x1〜3x2: 問題のある系統 2〜5 件、無ければ「N 個とも動作中」。3x3 以上: すべての系統を問題を先頭に、サーバー／点検／MCP の見出しでまとめる。タップ先はすべて openSettings() | `data.connected`、`GET /api/v1/diagnostics`（checks）、`GET /api/v1/mcp`（servers）。`/terminals` は外す。読めない系統は「不明 —」で動作中に数えない |
| storage-room | 空き容量（Disk space） | データを置くディスクに余裕はあるか | ratio | 1x1〜4x4 | 「84 GiB 空き」を大きく。1 行: 内訳の横棒。2 行: 横棒＋凡例（データベース・ほかのファイル・空き）。3 行以上: データベースの中身の横棒と、スレッド・保管済み・ゴミ箱・メッセージの件数。回収は設定の確認画面で行う | `GET /api/v1/storage`（`handleStorage` → StorageStats: db_bytes, reclaim_bytes, observed_at, disk_volume?）。disk_volume が無ければ「ディスクの大きさは不明」、db_bytes 無しは「—」 |
| restore-points | 戻れる地点（Restore points） | 最近のスレッドのうち、ファイルを戻せるのはどれか | object-list | 3x2〜4x4 | 1x1: 戻せる直近のスレッド名＋「N ファイルを戻せる」。2x1・2x2: 2〜4 件。3x2 以上: 最大 10 件、プロジェクト名つき。戻す操作はスレッドの確認の中だけ | 直近 10 件の非アーカイブ session ごとに `GET /api/v1/sessions/{id}/checkpoints`（`handleCheckpoints` → `{items:[{path,existed,action}], revision}`）、`action` が空でない数。409 は「作業場所が変わった」で足元の注記に回す |
| usage-daily | 日ごとの使用量（Daily usage） | 毎日どれだけトークンを使っているか、今日は多いか | time-series | 1x1〜6x4 | 今日の量を大きく。1 行: 7 日の棒。2 行: 14 日（5 列以上は 30 日）の棒、今日だけ濃い色、記録前の日は「記録なし」の空き。3 行以上: 期間の合計・1 日の平均・最も多い日・送信 / 受信。費用は出さない | `GET /api/v1/usage?bucket=day&days=N`（`handleUsage` → DailyReport: recording_since, days） |
| usage-by-model | モデル別の使用量（Usage by model） | 直近 30 日のトークンはどのモデルに偏っているか | ratio | 2x1〜4x3 | 1 位の割合を大きく。行: モデル名・割合の横棒・%。入らない分は「その他（n）」の 1 行。3 行以上: 量も出す。費用は出さない | `GET /api/v1/usage?since=30d`（Report.models）。トークン不明が過半なら「—」＋「トークンが報告されていません」 |

### 個人（Personal）

| id | 名前 | 問い | 種類 | 最小〜最大 | サイズごとの見せ方 | データの出どころ |
|---|---|---|---|---|---|---|
| todos | やること（To-do） | 自分で決めた、まだ済んでいないやることは何か（期日の近い順） | object-list | 2x1〜4x4 | 1x1: 次の 1 件（期日の近いもの）＋残り件数、タップで一覧のポップオーバー。2x1〜2x2: チェックボックスの行 2〜4 件、期限切れは印＋「Overdue」。3x2〜4x4: 追加欄＋最大 10 件＋「済み N 件」と「済みを消す」（済みの中身は出さない）。期日なしの行には何も付けない | localStorage `createcode.home-todos.v2:<server>`、厳密な読み書き（localNotes.ts `readTodos` の型、readFailed / saveFailed）。v1 の checklist と plans から一度だけ移す（どちらかが壊れていれば移さない、v1 は消さない） |
| week-progress | 今週の進み（This week's to-dos） | 今週が期日のやることのうち、いくつ済んだか | ratio | 1x1〜3x2 | 「2 / 4 済み」と、1 件 1 つの四角（済みは緑、期限切れは印と語）。1 列: 名前と「2 / 4」。タップで一覧のポップオーバー | todos と同じキーから計算。窓は暦の週（ロケールの週始め）。今週に期日のものが無ければ「—」 |
| note | メモ（Note） | 覚えておきたいことは何か | free-text | 2x1〜4x4 | 1x1: 1 行目。2x1〜2x2: 入るだけの行（読み取りのみ）。この 2 つはタップで編集のポップオーバー。3x2〜4x4: その場で編集。失敗時だけ「保存できませんでした」 | localStorage `createcode.home-note.v1:<server>`、checklist とは別の読み書きフラグ（`useLocalNotes` から分ける） |
| news | ニュース（News） | 設定したフィードの新しい記事は何か | object-list | 2x2〜3x4 | 最新の 1 件の題名を 16px、2 件目からは普通の行。24 時間以内は「New」。見出しに「N 分前に更新」。行 → 外部で開く（http/https のみ） | `GET /api/v1/ui/news`（feeds.ts `feedPathsFor('news')`、serve_news.go、15 分キャッシュ、fetchedAt）。失敗時は「—」＋「読み込めませんでした」＋もう一度（生のエラー文は出さない） |

合計 30 ウィジェット（判断 3・実行 8・コード 8・作業場所 7・個人 4）。

## ファミリー間の重複の整理

| 重複 | 残したもの | 理由 |
|---|---|---|
| 判断ファミリー案「results は割合だけ」 と 実行ファミリーの results（一覧）＋ outcome-mix（割合） | 実行ファミリー版 | 一覧と割合を別ウィジェットに分けた方が 1 ベクトルの原則に沿う |
| results の失敗行 と needs-check | 両方残す。既定は needs-check のみ | results は「終わった実行すべて」、needs-check は「未解決の失敗」で問いが違う。既定 Home で同じ失敗が 2 度出ないよう results は既定から外す |
| timeline の「止まっていそう」・結果の色 と run-silence / outcome-mix | run-silence / outcome-mix | 時間帯の占有だけを timeline に残す |
| running の「次の予定 3 件」・経過時間 と scheduled / run-silence | scheduled / run-silence | 別ベクトル |
| run-silence の判断待ちの実行 と decision-wait | decision-wait | 判断待ちの実行は run-silence から除外し、注記で件数だけ示す |
| 旧 notifications の未読とウィンドウ枠のベル・results | ベル（NotificationsPopover）・results | notifications ウィジェットは廃止（2026-12-15 決定） |
| projects の件数列（判断待ち・失敗・変更）と approvals / results / uncommitted-files | 各ファミリーの専用ウィジェット | projects は状態の語だけ |
| connections と 旧 title の「未接続」行 | connections（＋固定の Home 見出し） | title はウィジェットではない |
| github の PR 行の CI 表示 と failing-checks | failing-checks | — |
| decision-expiry（提案）と decision-wait | decision-wait | 残り時間 = 窓 − 経過で同じベクトル |
| restore-points の戻せないスレッド と resume / サイドバー | resume | 戻せるスレッドだけを restore-points に出す |

## 既定の配置（Default layout, 1280x720・サイドバーあり・8 列 x 5 行）

列数は窓の幅から決める（セル最小幅 112px・間隔 12px、上限 12 列）。1280x720 でサイドバーを開いた状態は 8 列。既定は 8 個、40 セルちょうど。スクロールなし（2026-12-23 見直し。並べ替えて保存した Home は変えない）。

| id | 位置（列・行） | セル | 選んだ理由 |
|---|---|---|---|
| approvals | 列 1-4・行 1-2 | 4x2 | 最優先の問い。何を求められているかまで読める |
| running | 列 5-8・行 1-2 | 4x2 | 今動いているものと、どれだけ動いているか |
| needs-check | 列 1-3・行 3-4 | 3x2 | 未解決の失敗とその理由 |
| usage-daily | 列 4-6・行 3-4 | 3x2 | 今日の使用量とこの 2 週間 |
| changed-lines | 列 7-8・行 3-4 | 2x2 | コミット前の変更の大きさ |
| ci-history | 列 1-3・行 5 | 3x1 | CI の最近の結果 |
| todos | 列 4-6・行 5 | 3x1 | 自分のやること 2 件 |
| scheduled | 列 7-8・行 5 | 2x1 | 次に動く作業 |

```
     1  2  3  4 | 5  6 | 7  8
r1  approvals   | running
r2  approvals   | running
r3  needs-check | usage   | changed
r4  needs-check | usage   | changed
r5  ci-history  | todos   | scheduled
```

9 列以上の窓では、同じ順番と大きさのまま左上から詰め、空いた列は右に残す（位置は保存しない。保存するのは順番と大きさだけ）。

既定から外したもの（ギャラリーから追加）: decision-wait, run-silence, results, outcome-mix, resume, activity, timeline, uncommitted-files, branch-sync, recent-commits, open-prs, failing-checks, releases, projects, pinned, connections, storage-room, restore-points, usage-by-model, week-progress, note, news（22 個）。

## 廃止・分割の対応表（Removed or split）

| 旧 id（view） | 新 id | 扱い |
|---|---|---|
| approvals（list） | approvals | 待ち時間の表示（decisionAgeLabel）・インライン許可／拒否・openAllApprovals を外す |
| approvals（ages） | decision-wait | 分割 |
| decision-expiry（提案のみ） | decision-wait | 廃止（同じベクトル） |
| notifications | needs-check | 廃止。run_failure は needs-check、approval は approvals、その他の未読はウィンドウ枠のベル（2026-12-15 決定） |
| running | running, scheduled, run-silence | 分割（予定と経過・無音を外へ） |
| results（list） | results | 1x1 に対象名を出す、「失敗した所を開く」は廃止 |
| results（share） | outcome-mix | 分割。7 日の積み上げ（大サイズ）は廃止 |
| resume | resume | 動いている・判断待ちのスレッドを除く |
| activity（week / today） | activity | 切り替えを廃止し、サイズで窓を変える。所要時間の分布は廃止 |
| timeline（6h / 24h） | timeline | 切り替えを廃止し、サイズで窓を変える。止まっている印は run-silence、結果の色は outcome-mix へ |
| changes（list） | uncommitted-files | 分割。追加／削除の割合の帯は廃止 |
| changes（lines） | changed-lines | 分割 |
| commits | recent-commits, branch-sync | 分割。今日のコミット数は廃止 |
| github（list） | open-prs, failing-checks | 分割。「N PR, M 失敗」の合成の答えとレビュー状態の注記は廃止 |
| github（signals） | ci-history | 分割（既定ブランチのみ） |
| releases | releases | 下書きを除外、間隔と `/updates` は廃止 |
| projects | projects | 件数の列と表・スレッド数・「CI はまだ」の注記を廃止 |
| shortcuts | pinned | 改名 |
| connections | connections | `/terminals` を外す |
| restore | storage-room, restore-points | 分割。手入力のバックアップ記録は廃止 |
| usage（total） | usage-by-model | 分割。費用は廃止 |
| usage（daily） | usage-daily | 分割。費用（ツールチップ含む）は廃止 |
| notes | todos, note | 分割（チェックリストと自由文） |
| plans | todos, week-progress | todos に統合、週の帯は week-progress。目標は廃止（データなし） |
| title | — | 廃止。見出しと「未接続」は固定の Home 見出しへ。保存済みの配置は移行で落とす |
| news | news | 1x1 の「今日 N 件」を廃止 |

## 要実装（Required work before these designs hold）

- NextHomeData: `approvalsState` / `questionsState` / `noticesState`（'ready'|'failed'）、`statusAt`（最後に成功した `/status` の時刻）。Feed に `fetchedAt`。
- NextHomeActions: `openProjectGit(path, tab, target?)`、`resolveNotice(id)`（Idempotency-Key）、Home の「止める」の確認の段、`openSettings(section)`（後回し、それまでは引数なし）。
- feeds: `/schedules?status=active`、`/runs?limit=200`、`/github/runs?branch=<default>&limit=100`。`/git/status` の StatusReply に Branch/Upstream/Ahead/Behind。
- localStorage: `createcode.home-todos.v2` と移行、note の読み書きフラグの分離。
- 全ウィジェット: `!ParentRunID` の絞り込み、プロジェクト名は `projects[].name` から（パスを出さない）。

## 編集の操作（Editing, 案 B: 押しのけ＋置き場, 2026-12-15）

調べた製品: iPhone（押し出し・ページ・スタック・複数持ち）、macOS Sonoma（下半分のギャラリー、クリックで空きへ・ドラッグで好きな場所へ）、Windows 11（「+」でピッカー）、Android（場所がなければ「No more room」で拒否）、gridstack（上詰め、同じ大きさは入れ替え、ほかは押し下げ）。利用者が選んだのは B。

### 置き場（Holding shelf）

- Home の各ウィジェットは「盤面」か「置き場」のどちらかにいる。置き場は今の「残りのウィジェット」（盤面の下の 1 行）を広げたもので、新しい場所は作らない。1 行のままなので Home はスクロールしない。
- 置き場は通常の Home でも編集中でも盤面の下の 1 行に出し、その 1 行分は配置の計算で 1 回だけ差し引く。編集中は、編集に入ったときの盤面の行数を「完了」まで変えない（編集に入っても、しまっても、外しても、ウィジェットが動かない）。その間に初めて置き場や「元に戻す」の行が要るときは、行を足さずに盤面の下端に重ねて出す。
- 置き場には 2 種類が並ぶ。**しまったもの**（利用者が置き場へ入れたもの、押しのけで置き場へ行ったもの。`held: true` を保存）は、盤面に空きができても自分からは戻らない。**入りきらないもの**（窓が小さくて自動で外に出たもの）は、空きができれば元の場所へ戻る。
- 置き場の項目は名前と答え（件数など）だけを小さく出し、押すと中身を開く（今の「残りのウィジェット」と同じ）。編集中は各項目をつかんで盤面へドラッグでき、「戻す」ボタンもある（空きの最初の場所へ。置けなければ「場所がありません」と読み上げる）。
- 置き場も Home の 12 個に数える。

### 移動と大きさ変更（Push）

- 動かしている間、ぶつかる相手は **押しのけ先をその場で見せる**（半透明の枠）。離すと確定、Esc で取り消し。
- 押しのけの順: (1) 同じ大きさの 1 枚とちょうど重なったら **入れ替え**。(2) それ以外は相手を **すぐ下へ押し下げ**（その下にいるものも順に下がる）。(3) 下に入らなければ、近い空きへ移す。(4) どこにも入らなければ **置き場へ**（しまったもの扱い。勝手に戻って配置が変わらないように）。押しのけで相手の大きさは変えない。
- 盤面に入る前に置き場へ行くものがある間、置き場に「ここへ移ります」の印を出す。
- 空きは詰めない（上に寄せない）。置いた場所はそのまま残る（macOS のデスクトップと同じ）。
- 編集中はカードの上に絵のボタンを並べない。カード全体がつかむ所で、右上に「外す」だけを置く。中身は薄くし、押せなくする。
- 盤面のマス目は、ポインターがなくても常に全部見せる（カードの上では薄く）。
- 大きさはカードの 4 つの角をつかんで変える。角には、ポインターがなくても見えるアクセント色の L 字の印を常に出す（ボタンではない）。動かしているカードは薄いアクセント色で塗る。
- キーボード: カードにフォーカスして矢印キーで動かし、Shift と矢印キーで大きさを変え（右下の角を動かす）、Delete で外す。どちらも同じ押しのけをする。
- 複製・置き場へ移す・外すは、カードの右クリック（長押し、メニューキー）のメニューに置く。

### 足す（Add）

- 通常の Home: 右上の「…」のメニューの「Home を編集」で編集に入り、そこで足す（「+」は並べない）。
- 編集中: 編集バーの行は作らず、「…」の場所に「+」（ウィジェットを足す）と「完了」を出す。
- 編集中: 空いたマスには常に「+」を出す。押すとギャラリーが開き、選んだウィジェットはそのマスを左上にして置く（既定の大きさが入らなければ、入る大きさまで小さくする。最小でも入らなければ押しのける）。
- ギャラリーは画面の下半分に開き、上の盤面は見えたまま。見本を盤面へドラッグすると、その場所に置ける（押しのけも同じ規則）。「足す」ボタンは空きの最初の場所へ置き、どこにも入らなければ置き場に入れて「置き場に入れました」と読み上げる。
- 12 個で満杯のときは今と同じく「入れ替える相手」を選ぶ。

### 決めたこと（2026-12-15）

1. 空きは残す（macOS 型）。上へ詰めない。
2. ~~「+」は通常の Home にも出す（「…」の左）。~~ → 「…」のメニューにまとめる（2026-12-15 見直し）。
3. 角のつまみのボタンはなくし、カードの角をつかむだけにする。編集中も盤面は通常と同じ配置にする（2026-12-15 見直し）。
4. 絵のボタンの列（移動・複製・置き場へ）はなくし、マス目・角の印・空きマスの「+」は常に見せる（2026-12-15 見直し）。

## 決めたこと（Decisions）

決定済み（2026-12-15）:

- decision-wait は approvals とは別のウィジェットにする（2026-12-23 に既定からは外した。残り時間は approvals の見出しにも出る）。
- 列数は窓の幅から決める。1280x720 でサイドバーを開いた状態は 8 列（上の既定の配置）。
- コード系ウィジェットの既定プロジェクトは `changesProjectFor()` を流用し、ウィジェットごとに変えられるようにする。
- notifications ウィジェットは廃止する。未読の出来事はウィンドウ枠のベル（NotificationsPopover）で見る。

未決の問いは残っていない。
