# docs/ 索引

`docs/` 直下には現行の仕様・正本・ロードマップ・引き継ぎだけを置く。完了した作業計画・監査ログ・モックは [archive/](archive/) に移した（2026-12、Phase 4 Part 1。リンクは移動先へ更新済み）。ここから必要なものだけ辿る。

## まず読む

| ファイル | 内容 | 鮮度 |
| --- | --- | --- |
| [createcode-v0.10.0-roadmap.md](createcode-v0.10.0-roadmap.md) | **現行ロードマップ**。3 OS（Win/Mac/Linux）＆ OSS `v0.10.0` 工程（Android/iOS は `v0.11.0+`・実験的） | 2026-12-09 |
| [createcode-handoff-2026-12.md](createcode-handoff-2026-12.md) | **最新引き継ぎ書**。現状・罠・直近タスク（旧 2026-11 版を置換） | 2026-12-09 |
| [createcode-design-overhaul-roadmap-2026-12.md](createcode-design-overhaul-roadmap-2026-12.md) | デザイン全面改修の進捗台帳（残り F2/F3） | 2026-12-09 |
| [createcode-startup-help-2026-11.md](createcode-startup-help-2026-11.md) | 起動→接続→会話の仕様と実測結果 | 2026-11-19 |
| [createcode-update-2026-11.md](createcode-update-2026-11.md) | 更新機構、リリース公開、検証ルール | 2026-11-19 |
| [createcode-ui-contract.md](createcode-ui-contract.md) | UI の文言・挙動の契約 | 2026-10 |
| [createcode-handoff-2026-11.md](archive/createcode-handoff-2026-11.md) | （旧版・アーカイブ扱い）`fix/createcode-recovery-safety` 時点の引き継ぎ書 | 2026-11-19 |

## 設計・計画

| ファイル | 内容 |
| --- | --- |
| [createcode-plan-2026-10.md](archive/createcode-plan-2026-10.md) | 全体計画 |
| [createcode-app-impl-plan-2026-10.md](archive/createcode-app-impl-plan-2026-10.md) | アプリ実装計画 |
| [createcode-app-ux-plan-2026-10.md](archive/createcode-app-ux-plan-2026-10.md) | UX 計画 |
| [createcode-component-split-2026-10.md](archive/createcode-component-split-2026-10.md) | CLI / server / client の分割（実施済み） |
| [createcode-release-roadmap-2026-10.md](archive/createcode-release-roadmap-2026-10.md) | 利用可能化までの工程（2026-11-04 更新） |
| [createcode-release-process-2026-10-26.md](archive/createcode-release-process-2026-10-26.md) | リリース手順 |
| [createcode-design-roadmap-2026-10.md](archive/createcode-design-roadmap-2026-10.md) | デザイン工程 |
| [createcode-refactor-milestones-2026-10.md](archive/createcode-refactor-milestones-2026-10.md) | リファクタのマイルストーン |

## 仕様・リファレンス

| ファイル | 内容 |
| --- | --- |
| [createcode-repo-map-2026-10.md](archive/createcode-repo-map-2026-10.md) | 型とデータ契約（**UI 作業向け。古い点に注意**） |
| [createcode-model-support.md](createcode-model-support.md) | モデル対応表 |
| [createcode-model-catalog.csv](createcode-model-catalog.csv) | モデル定義の一覧 |
| [openapi.json](openapi.json) | OpenAPI 定義（`cmd/openapi-gen` で生成） |
| [createcode-tools-config-plan-2026-10.md](createcode-tools-config-plan-2026-10.md) | `tools.json` の仕様 |
| [createcode-prompt-principles-2026-10-25.md](createcode-prompt-principles-2026-10-25.md) | プロンプト設計原則 |
| [createcode-mcp-oauth-plan-2026-10.md](createcode-mcp-oauth-plan-2026-10.md) | MCP OAuth（OAuth 2.1 + PKCE + RFC 7591 は実装済み、CIMD は未着手） |
| [createcode-mcp-plugin-compat-plan-2026-10.md](archive/createcode-mcp-plugin-compat-plan-2026-10.md) | MCP / plugin 互換 |

## UI / 受け入れ

| ファイル | 内容 |
| --- | --- |
| [createcode-ui-acceptance-2026-10.md](createcode-ui-acceptance-2026-10.md) | UI 受け入れの正本（desktop/README から参照） |
| [createcode-responsive-ui-review-2026-10-30.md](archive/createcode-responsive-ui-review-2026-10-30.md) | レスポンシブ確認 |
| [createcode-ui-api-completion-plan-2026-10.md](archive/createcode-ui-api-completion-plan-2026-10.md) | UI と API の突き合わせ |
| [createcode-s12-acceptance-plan-2026-10.md](archive/createcode-s12-acceptance-plan-2026-10.md) | S12 受け入れ計画 |
| [UX_FLOW_AUDIT.md](archive/UX_FLOW_AUDIT.md) | UX フロー監査 |
| [HOME-DESIGN-DIRECTION-FOR-ASTRA.md](archive/HOME-DESIGN-DIRECTION-FOR-ASTRA.md) | Home デザイン方針 |
| [home-widgets/](home-widgets/) | Home ウィジェット仕様（13 ファイル） |
| [ui-redesign/](archive/ui-redesign/) | UI 再設計資料（3 ファイル） |
| `createcode-*-design-*.html` / `createcode-*-mock-*.md` | モック。**中のデータは架空。スキーマとして使わない** |

## 機能の台帳・棚卸し

| ファイル | 内容 |
| --- | --- |
| [createcode-trace-136.csv](archive/createcode-trace-136.csv) | 136 機能の実装状況 |
| [createcode-feature-parity-2026-10-24.md](archive/createcode-feature-parity-2026-10-24.md) | 機能パリティ |
| [createcode-feature-diff-crosswalk-2026-11-05.csv](archive/createcode-feature-diff-crosswalk-2026-11-05.csv) | 差分対応表 |
| [opencode-dsh-parity-gap-2026-10.md](archive/opencode-dsh-parity-gap-2026-10.md) | 他ツールとの差分 |
| `tmp-*-feature-inventory.md` | 一時的な棚卸しメモ |

## 安全・監査（日付付き）

`audit-*`, `review-*`, `verify-*`, `probe-*`, `validate-*`, `reproduce-*`, `rereview-*`,
`fix-*` はすべて特定の認可・境界の調査記録。日付（`20261019` 形式）が新しいほど有効。
古い PASS を再利用するときは、対象コードが変わっていないか確認すること。

- [release-gates.json](release-gates.json) — リリースゲート（2026-10-24 時点）
- [gates/](gates/) — ゲートごとの証跡（12 ファイル）

## 運用

| ファイル | 内容 |
| --- | --- |
| [autonomy/](autonomy/) | ゴールループ運用の記録（100 ファイル）。`autonomy/STATE.json` は 2026-10-25 時点 |
| [createcode-session-log-2026-10.md](createcode-session-log-2026-10.md) | **運用者のデータ。触らない** |

## 計画書の命名規則

`createcode-<分野>-<日付>.md`。`m0`〜`m9` は実装マイルストーン、`t1`〜`t69` は
個別タスクの計画書（ほとんどが実施済み）。新しい計画は `createcode-<topic>-YYYY-MM.md`
で追加し、本書に 1 行足す。
