# CreateCode — モデルサポート

更新: 2026-10-11

CreateCode は OpenAI 互換 provider を 1 系統だけ持つ。モデルは **OpenAI 互換の `model ID`**
で指定し、`internal/model` のカタログが「表示名 → API ID」と能力/状態を管理する。
接続先・認証は既存 provider 設定（`CREATECODE_BASE_URL` / `CREATECODE_API_KEY`）をそのまま使う。

## 使い方

- モデル選択: `createcode run --model "<名前 or ID>" "<prompt>"`、`chat`/`serve` も同様。
  - 表示名（例: `Qwen 3.8 Max`, `V4.1 Flash`）、`Group Name`、厳密ID のいずれも解決する。
- 既定: `CREATECODE_MODEL`（または `.createcode/config` の `model`）。
- 一覧/状態: `createcode models`（ライブ `/models` と突き合わせて状態表示）。
- カタログ出力: `createcode models --csv --out docs/createcode-model-catalog.csv`。

## 状態の分類

| 状態 | 意味 |
|---|---|
| `verified-available` | ライブ `/models` カタログ（または実リクエスト）で存在を確認 |
| `configured-not-tested` | 設定可能だがライブ未確認（キー無し/カタログ取得失敗時） |
| `unavailable` | 現在の実カタログ/契約で存在を確認できない |
| `capability-limited` | 存在するが画像・tool calls 等の一部能力が未確認/非対応 |

- 2026-10-11 時点で、ユーザー指定モデルは **全件 `verified-available`**（`/models` に存在）。
- 実リクエスト検証済み: 対話（`deepseek-v4.1-flash`, `zai-org/GLM-5.3`, `Qwen/Qwen3.8-Max`）、
  **tool calls**（`Qwen 3.8 Max` 名前解決 → `write` 実行 → `q.txt` 作成）、usage 集計。
- **vision**: 名前が画像入力を示す `V4 Flash Vision`（`deepseek/deepseek-v4-flash-vision-exp`）のみ `[vision]`。
  他モデルの画像入力は未確認（必要になれば個別に検証して `capability-limited`/対応を記録）。
- **無料枠**は別グループ `free`（`Free=true`）で管理し、有料 Go 対象群と混同しない。

## Claude について

ユーザー指定で **Claude 系は対象なし**。汎用設定で後から追加は可能だが、必須対象には含めない。
（なお CommandCode の `/models` には `claude-*` も存在するが、本リストでは扱わない。）

## 実装

- `internal/model/catalog.go`: カタログ（ID/Name/Group/Free/Vision）、`Resolve`（表記ゆれ吸収）、
  `FetchIDs`（`/models` 取得）、`Entries`（ライブ突き合わせで状態付与）。
- CLI `models`（`--csv` / `--out`）、`--model` の名前解決（run/chat/serve/schedule）。
- カタログ取得失敗時は **ローカル設定のモデルを消さず**、状態を `configured-not-tested` として表示。
- テスト: `internal/model/catalog_test.go`（解決・網羅・状態・取得・異常系）。

## 未確認・制約

- 各モデルの context limit / max output / rate limit / timeout は **未取得**（APIメタデータに依存）。
- モデルごとの stream 挙動は provider が非ストリームのため一律非ストリーム（UI 工程で streaming 追加）。
- tool calls は OpenAI 互換形式で送信。全モデルでの多段 tool calls / tool result 継続は未検証
  （代表3モデルで確認済み）。必要時に当該モデルを `capability-limited` として記録する。
