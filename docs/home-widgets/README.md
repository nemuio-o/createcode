# CreateCode 中央ホーム ウィジェット設計仕様

> **状態：設計草案。** 既存コードの実装状況とは別。最初にこのREADMEと共通原則を読み、必要なウィジェット仕様へ進む。

## 対象と結論

Windowsデスクトップ版CreateCodeの中央ホームを、利用者が自由に選んだウィジェットで構成する。WQHD全画面の基準グリッドは**横12列×縦6行**。画面・中央領域・カードの実寸が変わった場合は再配置と情報量の切り替えで対応する。

**52種類 × 3つの判断目的 = 156の表示案。各案に3サイズ = 468の表示状態。**

A/B/Cは別の問いを解く案であり、min/rec/expはその案の詳細度。全カードの固定表示はせず、配置・種類・案はユーザーが選択する。

## 読む順番

1. [設計原則](01-design-principles.md)：目的、確定事項と草案、A/B/Cとサイズの区別。
2. [グリッド](02-grid-layout.md)：12×6基準、画面変化時の再配置、保存項目。
3. [情報表現](03-visualization-rules.md)：円・棒・線・リスト・依存グラフの選び方。
4. [データ契約](04-data-contracts.md)：対象ID、単位、期間、未取得・0件などの状態。
5. [52種類の個別仕様](05-widget-specifications/)：判断目的、算出、表示方法、採用理由、面積別内容。
6. [受け入れ条件](06-acceptance-criteria.md)：実装前調査、テスト、未確定事項。

機械的な欠落検証や他ツールとの連携には[`widget-catalog.json`](widget-catalog.json)を利用できる。このJSONはMarkdownと同じソースデータから自動生成した派生ファイルであり、独立した設計決定の保管場所ではない。

## ウィジェット索引

| ID | 名称 | カテゴリ |
| --- | --- | --- |
| `W01` | [対応待ち](05-widget-specifications/01-task-management.md#w01-対応待ち) | 日常操作・タスク管理 |
| `W02` | [実行中のタスク](05-widget-specifications/01-task-management.md#w02-実行中のタスク) | 日常操作・タスク管理 |
| `W03` | [最近のセッション](05-widget-specifications/01-task-management.md#w03-最近のセッション) | 日常操作・タスク管理 |
| `W04` | [プロジェクト一覧](05-widget-specifications/01-task-management.md#w04-プロジェクト一覧) | 日常操作・タスク管理 |
| `W05` | [完了したタスク](05-widget-specifications/01-task-management.md#w05-完了したタスク) | 日常操作・タスク管理 |
| `W06` | [通知・警告](05-widget-specifications/01-task-management.md#w06-通知・警告) | 日常操作・タスク管理 |
| `W07` | [クイックアクション](05-widget-specifications/01-task-management.md#w07-クイックアクション) | 日常操作・タスク管理 |
| `W08` | [未完了To-do](05-widget-specifications/01-task-management.md#w08-未完了To-do) | 日常操作・タスク管理 |
| `W09` | [Git変更状況](05-widget-specifications/02-development-status.md#w09-Git変更状況) | 開発状況・実行環境 |
| `W10` | [最近のコミット](05-widget-specifications/02-development-status.md#w10-最近のコミット) | 開発状況・実行環境 |
| `W11` | [AI使用量・コスト](05-widget-specifications/02-development-status.md#w11-AI使用量・コスト) | 開発状況・実行環境 |
| `W12` | [Shell状態](05-widget-specifications/02-development-status.md#w12-Shell状態) | 開発状況・実行環境 |
| `W13` | [アクティビティ履歴](05-widget-specifications/02-development-status.md#w13-アクティビティ履歴) | 開発状況・実行環境 |
| `W14` | [プロジェクト進捗](05-widget-specifications/02-development-status.md#w14-プロジェクト進捗) | 開発状況・実行環境 |
| `W15` | [システム状態](05-widget-specifications/02-development-status.md#w15-システム状態) | 開発状況・実行環境 |
| `W16` | [固定・お気に入り](05-widget-specifications/02-development-status.md#w16-固定・お気に入り) | 開発状況・実行環境 |
| `W17` | [コンテキスト使用状況](05-widget-specifications/02-development-status.md#w17-コンテキスト使用状況) | 開発状況・実行環境 |
| `W18` | [PR・レビュー](05-widget-specifications/02-development-status.md#w18-PR・レビュー) | 開発状況・実行環境 |
| `W19` | [復旧・チェックポイント](05-widget-specifications/02-development-status.md#w19-復旧・チェックポイント) | 開発状況・実行環境 |
| `W20` | [実行キュー](05-widget-specifications/02-development-status.md#w20-実行キュー) | 開発状況・実行環境 |
| `W21` | [今日のフォーカス](05-widget-specifications/02-development-status.md#w21-今日のフォーカス) | 開発状況・実行環境 |
| `W22` | [モデル・プロバイダー](05-widget-specifications/02-development-status.md#w22-モデル・プロバイダー) | 開発状況・実行環境 |
| `W23` | [最近編集したファイル](05-widget-specifications/03-code-quality.md#w23-最近編集したファイル) | コーディング・品質管理 |
| `W24` | [テスト結果](05-widget-specifications/03-code-quality.md#w24-テスト結果) | コーディング・品質管理 |
| `W25` | [エラー・診断一覧](05-widget-specifications/03-code-quality.md#w25-エラー・診断一覧) | コーディング・品質管理 |
| `W26` | [プロジェクト構造プレビュー](05-widget-specifications/03-code-quality.md#w26-プロジェクト構造プレビュー) | コーディング・品質管理 |
| `W27` | [差分プレビュー](05-widget-specifications/03-code-quality.md#w27-差分プレビュー) | コーディング・品質管理 |
| `W28` | [ファイル変更履歴](05-widget-specifications/03-code-quality.md#w28-ファイル変更履歴) | コーディング・品質管理 |
| `W29` | [エージェント実行フロー](05-widget-specifications/04-agent-analysis.md#w29-エージェント実行フロー) | AIエージェント・実行分析 |
| `W30` | [ツール実行履歴](05-widget-specifications/04-agent-analysis.md#w30-ツール実行履歴) | AIエージェント・実行分析 |
| `W31` | [Run実行時間分析](05-widget-specifications/04-agent-analysis.md#w31-Run実行時間分析) | AIエージェント・実行分析 |
| `W32` | [エージェント構成](05-widget-specifications/04-agent-analysis.md#w32-エージェント構成) | AIエージェント・実行分析 |
| `W33` | [タスク依存関係](05-widget-specifications/04-agent-analysis.md#w33-タスク依存関係) | AIエージェント・実行分析 |
| `W34` | [承認・権限履歴](05-widget-specifications/04-agent-analysis.md#w34-承認・権限履歴) | AIエージェント・実行分析 |
| `W35` | [GitHub Issues](05-widget-specifications/05-github-workflow.md#w35-GitHub Issues) | GitHub・開発ワークフロー |
| `W36` | [CI/CD結果](05-widget-specifications/05-github-workflow.md#w36-CI/CD結果) | GitHub・開発ワークフロー |
| `W37` | [ブランチ状況](05-widget-specifications/05-github-workflow.md#w37-ブランチ状況) | GitHub・開発ワークフロー |
| `W38` | [コードレビューコメント](05-widget-specifications/05-github-workflow.md#w38-コードレビューコメント) | GitHub・開発ワークフロー |
| `W39` | [リリース情報](05-widget-specifications/05-github-workflow.md#w39-リリース情報) | GitHub・開発ワークフロー |
| `W40` | [Worktree管理](05-widget-specifications/05-github-workflow.md#w40-Worktree管理) | GitHub・開発ワークフロー |
| `W41` | [メモ・付箋](05-widget-specifications/06-workspace.md#w41-メモ・付箋) | 個人ワークスペース・拡張機能 |
| `W42` | [ブックマーク](05-widget-specifications/06-workspace.md#w42-ブックマーク) | 個人ワークスペース・拡張機能 |
| `W43` | [作業時間統計](05-widget-specifications/06-workspace.md#w43-作業時間統計) | 個人ワークスペース・拡張機能 |
| `W44` | [カレンダー](05-widget-specifications/06-workspace.md#w44-カレンダー) | 個人ワークスペース・拡張機能 |
| `W45` | [目標・達成条件](05-widget-specifications/06-workspace.md#w45-目標・達成条件) | 個人ワークスペース・拡張機能 |
| `W46` | [作業再開ナビゲーター](05-widget-specifications/06-workspace.md#w46-作業再開ナビゲーター) | 個人ワークスペース・拡張機能 |
| `W47` | [MCPサーバー状態](05-widget-specifications/06-workspace.md#w47-MCPサーバー状態) | 個人ワークスペース・拡張機能 |
| `W48` | [プラグイン・スキル](05-widget-specifications/06-workspace.md#w48-プラグイン・スキル) | 個人ワークスペース・拡張機能 |
| `W49` | [ストレージ使用量](05-widget-specifications/06-workspace.md#w49-ストレージ使用量) | 個人ワークスペース・拡張機能 |
| `W50` | [スケジュール実行](05-widget-specifications/06-workspace.md#w50-スケジュール実行) | 個人ワークスペース・拡張機能 |
| `W51` | [接続先・サービス状態](05-widget-specifications/06-workspace.md#w51-接続先・サービス状態) | 個人ワークスペース・拡張機能 |
| `W52` | [バックアップ・保護状態](05-widget-specifications/06-workspace.md#w52-バックアップ・保護状態) | 個人ワークスペース・拡張機能 |

## AI実装時の扱い

- ここに書かれたGo/SQLite/API/イベントの名前は論理的な概念であり、未調査のバックエンド実装を断定しない。
- カードを選んだら対象のA/B/Cとサイズ状態だけを実装する。別の案の表現を混ぜない。
- 52種のうち実装可能性は差がある。取得できないデータは架空値で埋めず、未接続・未計測・取得失敗等を区別する。
- UIの詳細なピクセル寸法・列数ブレークポイントは設定で扱い、実画面を測った後に確定する。
- 本仕様と実装コードが矛盾する場合は、既存コードの観測事実とこの設計意図を区別して報告する。
