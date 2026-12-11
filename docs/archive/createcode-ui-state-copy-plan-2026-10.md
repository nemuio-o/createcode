# CreateCode UI 状態表示・文言の修正計画（接続表示／非gitエラー）

## 目的
隔離環境（API 127.0.0.1:8090 + Vite 127.0.0.1:5173 + bridge 127.0.0.1:9147、HEAD `b20df77`）で実UIを監査した結果、リリース前に直すべき表示不備が見つかった。英語UIの統一と、実際の状態と食い違わない表示を担保する。

## 監査で確認した事実（2026-10-20）
1. **英語UIに日本語文言が4箇所**（`App.tsx` 1323–1325, 1329）。他は全て英語。
   - 対応済み（本計画の対象外・下記「実施済み」参照）。
2. **非gitワークスペースでgitの生stderrが画面上部に露出**する。実測表示:
   `fatal: not a git repository (or any of the parent directories): .git exit status 128`
   一方 Git パネルは同じ状況を「`<path>` is not a git repository」と正常に表示しており、二重かつ矛盾した案内になっている。一時Workspaceは仕様上git管理外のため、New sectionから作る全セッションで再現する。原因は `handleChanges`/`handleDiff` が 400 problem の `detail` にgit出力をそのまま入れ、`api.ts` が `detail` を優先表示するため。APIの title は既に `not a git repository`。
3. **起動直後に「Not connected」と誤表示**する。実測では同時刻の `GET /desktop-api/connection` が `connected:true` を返している。`ConnectionStatus` が `connected === false` のとき `apiState` を無視して "Not connected" 固定にしているため。`apiState` には既に `"checking"` があり、`connectionLabel` も "Checking server" を返す実装済み。

## 変更対象
- `desktop/frontend/src/features/workspace/ConnectionStatus.tsx`
  - ラベル決定を純関数 `connectionStatusLabel(connected, api, stream, resyncing)` に切り出し、`api === "checking"` の間は "Checking server" を返す（`connected` が false でも）
- `desktop/frontend/src/App.tsx`
  - New section の接続待ち文言を `apiState === "checking"` のとき "Checking server connection…" にする
  - `refreshWorkspace` の catch で `APIError` かつ status 400 かつ `payload.title === "not a git repository"` の場合に "This folder is not a Git repository. Changes and diffs are unavailable." を表示（git生stderrは表示しない）
- テスト
  - `features/workspace/connection-status.test.ts`: checking ケースを追加
  - `features/workspace/api-failures.test.ts`: 非git 400 のときに生stderrが出ないことを追加

## 手順
1. `ConnectionStatus` の純関数化と App 側の checking 文言
2. 非gitエラーの分類表示
3. 上記テスト追加
4. `tsc` / `npm test` / 実ブラウザで確認

## Check
- `cd desktop/frontend; npx tsc --noEmit`
- `cd desktop/frontend; npm test`
- 隔離環境で実ブラウザ確認:
  - 初回ロードが "Checking server" を経て "Server connected" になる
  - 非gitの一時Workspaceで上部に生 `fatal:` が出ない
  - Git パネルの "is not a git repository" は維持
- 予定終了: 2026-10-21 00:20 JST

## 対象外（別計画）
- browser-dev では secure draft recovery が無効なため New section の送信ができない件（検証ハーネスの設計判断。403 が3本出る）
- Models の availability が全行 "Not checked" のままの件（仕様確認が必要）
- 非git時の Diff パネルが「No unstaged changes」と表示する件（上記2の文言修正後に再判断）

## 実施済み（本計画の承認前の軽微修正）
- 英語UI中の日本語4箇所を英語へ置換、`newSectionApp.test.tsx` の期待値を更新
- 検証: `npx tsx --test src/newSectionApp.test.tsx` 19/19 pass、`npx tsc --noEmit` exit 0、ブラウザで "Sending is disabled because secure draft recovery is unavailable." を確認

## 実施記録 2026-10-21
- `ConnectionStatus.tsx` に `connectionStatusLabel` を追加（`api === "checking"` を `connected` より優先）
- `api.ts` に `isNotGitRepository` を追加。`App.tsx` の `refreshWorkspace` はこれを "This folder is not a Git repository. Changes and diffs are unavailable." に置換
- New section の接続待ち文言は `apiState === "checking"` の間 "Checking server connection…"
- API 側（ERR-UI-01）: `serve.go` の `handleChanges`/`handleDiff` は git の stderr を detail に載せず、非git は 400 title `not a git repository` → 固定 detail、その他の git 失敗は 500 固定 detail
- Check: `npx tsc --noEmit` exit 0、`npm test` 141 pass、`go test -count=1 -run TestChangesAndDiff ./cmd/createcode` pass、`go vet ./cmd/createcode` exit 0
- 実ブラウザ（隔離環境）: 初回 "Checking server" → "API connected; events connecting"（この環境では SSE が live にならない。SSE 復帰は別項目）、非git ws の上部 alert は新文言のみで `fatal:` 0 件、Git パネルの "is not a git repository" は維持
