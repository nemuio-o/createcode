# GAP-40: 添付画像のリサイズ（アップロード前）

作業日: 2026-10-24 / ブランチ: `unit/imgresize` / ベース: `1debdf8`

## 目的

大きい画像添付をモデル送信前に縮小し、トークン数と転送量を抑える。`internal/attach` 内で完結させ、UI（`desktop/**`）は変更しない。

## 仕様（実装済み）

- `attach.Resize(data, mediaType)` を追加。長辺の上限は既定 1568px、環境変数 `CREATECODE_IMAGE_MAX_DIM` で上書き、`0` で無効。未設定・数値でない値は既定に戻る。
- 対象は `image/png` / `image/jpeg` のみ。`image.DecodeConfig` で寸法を確認し、上限超過時だけ `image.Decode` → 面積平均（box）で縮小 → 元形式で再エンコード（JPEG 品質 85）。
- GIF/WebP などその他の形式、デコード不能なデータは一切変更せず返す。
- 再エンコード後のバイト数が元以上の場合は元データを返す。
- 既に上限以下なら無変換（デコードもしない）。
- 再エンコードにより EXIF 等のメタデータは落ちる。
- `LoadImages` の読み込み直後に `Resize` を通す（`Image.MediaType` は維持）。

## 変更ファイル

- `internal/attach/resize.go`（新規）: `Resize`、`DefaultMaxImageDim`、面積平均縮小。
- `internal/attach/images.go`: `LoadImages` から `Resize` を呼ぶ。doc コメント更新。
- `internal/attach/resize_test.go`（新規）: 画像はテスト内生成（バイナリはコミットしない）。
- `docs/autonomy/units/gap-40-image-resize-2026-10-24.md`（新規、本ファイル）。

## コマンドと結果（2026-10-24、Windows x64 / Go 1.27.0）

- `gofmt -l internal/attach/resize.go internal/attach/images.go internal/attach/resize_test.go` → 出力なし
- `go vet ./...` → exit 0
- `go build ./...` → exit 0
- `go test ./internal/attach -count=1` → ok 4.670s（Resize 8 件 + LoadImages 統合 1 件を含む）
- `go test ./... -count=1 -timeout=600s` → `internal/attach` を含め全パッケージ ok。ただし `internal/agent` の `TestProcessStopLeavesUnknownIntentWithoutReplay` が `TerminateProcess: Access is denied.` で失敗。本変更と無関係な環境依存（プロセス終了権限）で、同テストは添付画像の経路を触らない。
- CRLF/BOM: 変更 3 ファイルをバイト検査し、BOM なし・CRLF なしを確認。

## 実測（テスト内生成画像、既定上限 1568px）

| 入力 | 元 | 縮小後 | 寸法 |
| --- | --- | --- | --- |
| PNG 4000x2000 | 156,593 B | 81,200 B | 1568x784 |
| JPEG 3200x1600 (q95) | 319,743 B | 44,726 B | 1568x784 |

テスト検証項目: (a) 上限以下はバイト一致で無変換、(b) 超過は縮小＋縦横比維持（PNG/JPEG）、(c) GIF/WebP は原文一致、(d) `CREATECODE_IMAGE_MAX_DIM=0` で無効、環境変数上書き（200px）と不正値の既定フォールバック、(e) `LoadImages` 経由で縮小されること。

## 未実装（配線の残り）

- `LoadImages` は現状テストからのみ呼ばれており、CLI / API / Wails からは未配線（`docs/autonomy/parity-loop-2026-10-24.md` の RV-12 記載どおり）。したがってリサイズは「`LoadImages` を使う経路」でのみ効く。UI 側の導線追加は本単位の対象外。
- `provider.MaxImageBytes`（10 MiB）超のファイルはリサイズ前に拒否されるため、巨大ファイルは縮小されない。上限引き上げやストリーム縮小は未対応。
- EXIF の再付与、ICC プロファイル保持、GIF/WebP の縮小、可逆圧縮の最適化は未対応（EXIF 等は落ちる仕様）。

## 次の一手

- 添付画像の CLI/API 配線（`run --image` 等）と、その経路でのリサイズ実測。
- 10 MiB 超の画像を読み込み前に寸法だけ見て縮小するか、上限を設定可能にするかの判断。
