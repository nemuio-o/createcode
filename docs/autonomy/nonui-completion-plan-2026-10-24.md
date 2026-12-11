# createcode 非UIロードマップ 完遂計画（2026-10-24）

目的: handoff `memory/handoff-20261024-createcode-non-ui.md` §7 のロードマップのうち UI を除くすべてを、
1単位=1コミット・検証付きで完遂する。UI（`desktop/**`, `desktop/frontend/**`, `docs/createcode-ui-acceptance-2026-10.md`）は編集しない。

## 運用
- モデル: `mycommandcode2/deepseek/deepseek-v4.1-flash` のみ。
- 実行: `scripts/async-agent.mjs spawn --dir <worktree> --model <上記> --notify --notify-session ses_e923bc4efffe60xtwtcmo6oOvO`
  （完了時に oc-remote 経由でセッションが自動再開する）
- 並列: 1ウェーブ3単位。ファイル所有権を分離し、同一ホットファイル（`cmd/createcode/serve.go`）を触る単位は直列化。
- 各単位は専用 worktree（`C:\src\cc-nonui\<unit>`）+ ブランチ `unit/<name>`（base = 統合ブランチ先端）。
- 証拠: `docs/autonomy/units/<unit>-2026-10-24.md`（単位ごとに別ファイル＝衝突なし）。統合時に本表と `parity-loop` に集約。
- マージ: 単位完了ごとに統合側が build/vet/test を実行してから `master` へ積む（push は統合側のみ）。

## 対象単位（非UI）

### RM-P0 統合線（先行・実行中）
- P0-2: PR #45–#60 を master へ順次マージ（job `j-20261024121838-277e`、#56 まで完了）
- #41 `parallel/a`: 差分精査のうえ必要分のみ取り込み（別単位）

### ウェーブ1（起動済み 2026-10-24 21:46）
| 単位 | 内容 | ジョブ | worktree |
|---|---|---|---|
| GAP-01 | LSP ツール（定義/参照/診断） | j-20261024124613-92ef | cc-nonui\lsp |
| GAP-27 | OpenAPI 3.1 + ルート同期テスト | j-20261024124614-b25c | cc-nonui\openapi |
| GAP-40 | 添付画像リサイズ | j-20261024124615-2460 | cc-nonui\imgresize |

### ウェーブ2（予定）
- GAP-38 ask_user ツール（1h）
- GAP-30 バックグラウンドジョブツール（2-3h）
- GAP-02 書込後の自動フォーマット（1-2h）
- GAP-29 RV-12 配線（画像入力の CLI/API 経路）

### ウェーブ3（予定）
- GAP-05 MCP resources/prompts 公開
- GAP-09 子待機（idle park / wait_children）
- GAP-11 ゴール完了の独立監査（fail-closed）
- GAP-12 自動継続ナッジ

### ウェーブ4（予定）
- GAP-16 メモリ階層/import、decisions/feedback
- GAP-17 メッセージ単位 rewind
- GAP-08 サブエージェント personas / 参照fork

### ウェーブ5（予定）
- GAP-21 自動更新チェック / 版表示
- GAP-35 GitHub mention/PR 起点ワークフロー
- GAP-37 自動承認モード（分類器/bypass）

### ウェーブ6（予定）
- GAP-07 プラグインマーケット/配布（探索→配布）
- GAP-26 ACP / app-server 相当
- GAP-31 Notebook 編集

### ウェーブ7（予定）
- GAP-32 SSH リモート実行
- GAP-33 共有リンク
- GAP-34 OS サンドボックス

### ウェーブ8（予定）
- GAP-25 i18n
- GAP-42 知識検索
- GAP-43 DeepSeek 検索アダプタ
- RM-P3 更新確認・診断 API（serve.go 直列）

### 対象外（ブロッカーとして記録）
- RV-05/06/07, GAP-18/19/20/22/23/24, RM-P1 受入: UI（Astra 管轄）
- RM-P2 署名/installer/offline: D6 決定待ち
- RM-P4 clean CI: Astra の未コミット解消待ち
- GAP-36 テレメトリ: 非目標（D5）
- GitHub Actions: アカウント側で runner 未割当（復旧不可）

## Check
- 各単位: `gofmt -l <変更ファイル>` 空 / `go vet ./...` 0 / 対象 `go test` 緑 / `cmd/createcode` 変更時は `go test ./cmd/createcode -count=1 -timeout=900s`
- 統合後: `go run ./cmd/ci -report ci-report-nonui.json` 相当のローカルゲート
- 台帳更新: `docs/archive/createcode-feature-parity-2026-10-24.md` の状態欄、`docs/autonomy/parity-loop-2026-10-24.md` にイテレーション追記
