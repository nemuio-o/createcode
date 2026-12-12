# effort 受け渡し契約（2026-10）

対象: ERR-EFF-01（effort が UI から provider まで届く）と ERR-EFF-02（製品契約と委譲ハーネス契約の突き合わせ）。実装は変更せず、現行コードの契約と検証結果を記録する。

## 製品側の契約

- API: `POST /api/v1/prompt` の `effort` は `""`（Auto）/ `low` / `medium` / `high` のみ受理する。それ以外は 400 で `effort must be empty, low, medium, or high`（`cmd/createcode/serve.go:1267`）。
- UI: `desktop/frontend/src/App.tsx:146` の state をメインコンポーザの `Effort` select（`:1721`）が更新する。新規セクション作成時は `newDrafts[].effort`（`:1342`）が別の入力になる。選択肢は `Auto effort` / `Low effort` / `Medium effort` / `High effort`。Auto は空文字を送る。
- 送信: `App.tsx:977-982` が `{sessionID, cwd, prompt, mode, effort, agentName, async: true}` を送る（`effort` は `:967` の `requestEffort` で、再送時は送信時点の値を優先する）。UI からの送信は常に `async: true` で、effort はリクエスト単位のヒント。
- サーバ: `withPromptEffort`（`serve.go:60-68`）で ctx に載せ、同期 `serve.go:1389` / 非同期 `serve.go:1434` の両経路が同じ値を使う。Agent へは `core.AgentOptions.Effort`（`serve.go:4262`）→ `SetEffort`（`internal/core/agent.go:80-81`）→ `ChatWithOptions{ChatOptions{Effort: ...}}`（`internal/agent/agent.go:356-361`）の順で渡る。
- provider: `internal/provider/openai.go:143` が `reasoning_effort` として送信し、空文字は `omitempty` で省略する（`ChatOptions.Effort` の doc コメントも同じ）。空 = provider 既定。
- 永続化しない: `internal/run/run.go` の `Run` / `Job` に effort フィールドは無く、`EnqueueJob` も受け取らない。再起動後は provider 既定に戻る。effort は会話履歴や監査の対象ではなく、送信時点の一時ヒントという位置づけ。

## 委譲ハーネス側の契約

- `scripts/autonomy/codex-cycle.ps1` の `-ReasoningEffort` は `""` / `minimal` / `low` / `medium` / `high` / `xhigh`（ValidateSet、11 行目）。
- 付与は `Invoke-Codex` 内の `exec` 実行時のみ `-c model_reasoning_effort="X"`。`login` / preflight には付けない（認証確認の引数解釈を壊さないため）。
- 実行レポートに `reasoningEffort` を記録する。記録するのは要求値で、exec 前に停止したレポートにも入る。空なら「CLI 既定」を意味する。
- 不正値は PowerShell の ValidateSet が起動前に拒否し、有効値一覧を含むメッセージで非 0 終了する。

## 差分

| 項目 | 製品 | 委譲ハーネス |
|---|---|---|
| 値 | 空 / low / medium / high | 空 / minimal / low / medium / high / xhigh |
| 空の意味 | provider 既定 | Codex CLI 既定 |
| 適用範囲 | 1 プロンプト | 1 サイクル（exec のみ） |
| 永続化 | なし | レポートに記録 |

`minimal` と `xhigh` は Codex CLI 固有で、製品 API には存在しない。ハーネスの値域を製品に合わせて狭めると CLI の選択肢を失うため、差分として明示する（製品 API へ流し込まない）。

## 検証（2026-10-21）

- `go test ./cmd/createcode ./internal/agent ./internal/provider -count=1` → 全て ok（cmd/createcode は約 2 分）。effort 系は 4 本: 非同期 high、同期 medium、Auto（空）、不正値 400。serve_test が検証するのは `s.runFn` に届く ctx の値までで、provider へ `reasoning_effort` が載り空なら省略されることは `internal/provider/stream_test.go` が検証する。
- `desktop/frontend`: `tsc --noEmit` exit 0、ユニットテスト 141/141 pass。
- 実ブラウザ（隔離 API 8090 / bridge 9147 / Vite 5173、session `ses_687513e877f7d16e`）: プロンプトが空のとき Send は disabled（Auto effort では送信可能）。Auto / Low / Medium / High を順に選び送信すると、`/desktop-api/request` の envelope 内 `/api/v1/prompt` が各 1 回だけ発生し、body の `effort` はそれぞれ `""` / `low` / `medium` / `high`、`mode` は `plan`、`async` は `true` だった。
- `pwsh -NoProfile -File scripts/autonomy/director.test.ps1`（`OPENAI_API_KEY` / `OPENAI_BASE_URL` をテストプロセスのみ除去）→ `Director harness: PASS`。`-ReasoningEffort xhigh` で fake CLI の全 exec 呼び出しが `xhigh`、レポートも `xhigh`。`login` / sandbox preflight の実引数に `model_reasoning_effort` が入らないことも assert する。`bogus` は非 0 終了し、メッセージに有効値 `minimal` を含む。

## 既知の制約

- effort は run metadata に残らないため、再起動後の表示・再実行は provider 既定に戻る。永続化が必要になった場合は migration と API 変更を伴う別計画とする。
- 実ブラウザ検証は browser-dev（DPAPI draft store 無効）で行った。draft 保存系は 403 のままで、effort の受け渡しには影響しない。
