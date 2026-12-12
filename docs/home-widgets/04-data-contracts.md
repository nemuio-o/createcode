# 論理データ契約と例外状態

## 1 仕様と実装の境界

この資料の「論理データ源」は、意味のあるウィジェットに必要な**概念上のデータ**を定義する。実際のSQLiteのテーブル名、Goの型、HTTPエンドポイント、GitHub連携・MCP監視の実装有無はコードベース調査によって確かめる。

データが得られない場合、UIは値を生成して埋めてはならない。開発段階のモックはテスト専用の明示されたフィクスチャとして扱い、製品の実値と混同しない。

## 2 データの対象と識別子

| 概念 | 識別と関係 | 混同しやすい点 |
| --- | --- | --- |
| Project | ローカル作業対象を表すIDとルート | 1プロジェクトに複数セッション・Worktreeがあり得る |
| Worktree | Git作業ツリーのパス、リポジトリID、参照 | 同じリポジトリでも異なる作業変更を持つ |
| Session | 会話と作業履歴のID | 1セッション内に複数Runを含み得る |
| Run | 1回のエージェント実行のIDと状態遷移 | 成功Runがタスクの受入条件達成とは限らない |
| Task / Goal | 利用者の目的・条件 | Runの終了理由や単なるTo-do履歴とは違う |
| Tool call | Run内の個別呼び出しID | 重複イベントや再試行を区別する |
| Git commit / PR / Issue | Git/GitHubの固有ID | ローカルGitだけではPR/Issueを取得できない |

IDなしの表示名一致で別スコープのデータを結び付けない。

## 3 共通の問い合わせ条件

- `scope`: all / projectId / worktreeId / sessionId / runId / repositoryIdなど。どの種類が使えるかはウィジェットごとに定義する。
- `timeRange`: 期間の開始・終了とタイムゾーン。日別集計では表示タイムゾーンの日付境界を用いる。
- `unit`: token、request、円/ドル、秒、件数、bytes等。異単位を合算しない。
- `source`: 論理取得元と取得方法の識別。外部APIなら最終同期時刻が必要。
- `updatedAt`: 正常取得を確認した時刻。`stale`な場合は古い値であることを表示する。
- `permissions`: 読み取り・操作・外部通信の可否を別々に判定する。

## 4 共通の取得状態

| status | 意味 | UIの最低要件 |
| --- | --- | --- |
| `loading` | 現在取得中 | 初期値を0と置かず取得中を示す |
| `ready` | 正常取得して値あり | 値・期間・対象・単位を出す |
| `empty` | 正常取得したが対象0件 | 「該当なし」と表示し、必要なら作成・接続へ誘導 |
| `unavailable` | 未接続、未対応、認可不足、観測機能未実装 | 理由を区別し利用可能な次の行動を示す |
| `error` | 取得・変換に失敗 | 失敗を示し再試行可能なら再試行導線 |
| `stale` | 以前の値しかない | 古い観測時刻を明示し現在値と誤認させない |

特に`empty`と`unavailable`は厳密に分ける。バックアップ履歴がないこととバックアップサーバーを調べられないことは別。

## 5 単位と算出

- 費用：モデル・入力/出力・キャッシュ区分・適用時点の価格表を確認して集計する。価格不明は費用0としない。
- 使用率：上限と現在量が同じ測定対象を表すときだけ計算する。推定tokenは推定と記す。
- 時間：開始終了から求める実時間と、待機・処理・ツールなど区間内訳を区別する。区間が重なる場合に重複して積み上げない。
- 進捗：検証済み条件数/定義済み条件数。条件0件はN/A。条件の重みが異なる場合は比率計算前に定義が必要。
- 期間集計：日・週・月、表示タイムゾーン、区分の重複可否を明記する。
- エラー率やp95：分母・計測条件・サンプル数を保持。標本不足なら単純値に置き換える。
- セキュリティ：Shellの秘密引数、資格情報、ツール実行の非公開内容をカードやエクスポートに出さない。

## 6 型と責務のサンプル

以下は実装APIを宣言するものではなく、画面定義を欠けなく表すための論理スキーマ例。

```ts
type VisualProposal = 'A' | 'B' | 'C';
type DisplayState = 'min' | 'rec' | 'exp';
type DataStatus = 'loading' | 'ready' | 'empty' | 'unavailable' | 'error' | 'stale';

interface HomeWidgetInstance {
  instanceId: string;
  widgetTypeId: string; // W01 ... W52
  visualProposal: VisualProposal; // what question is answered
  desiredState: DisplayState; // density, not a change of question
  preferredFootprint: { widthColumns: number; heightRows: number };
  scope: { kind: string; id?: string };
  timeRange?: { from: string; to: string; timezone: string };
  priority: number;
}

interface WidgetDataState<T> {
  status: DataStatus;
  value?: T;
  measuredAt?: string;
  source?: string;
  unit?: string;
  reason?: string;
}
```

## 7 各種類ごとの詳細

上記は全ウィジェットに共通する契約。各種類固有の論理データ源、対象範囲、操作、空状態、A/B/C集計規則は[個別仕様](05-widget-specifications/)を参照する。
