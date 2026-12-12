# 拒否パターンの正規化 (2026-10-26)

- 作業ツリー: `C:\src\cc-nonui\denynorm`
- ブランチ: `unit/denynorm` / base `origin/master` (`f181bc2`)
- 対象: `internal/approval/policy.go` の `MatchCommand` / `MatchAllowCommand` / `MatchPath`
- 非対象: `desktop/**`、外部依存、`cmd/createcode`（未変更）
- 課題: opencode #58775 相当。deny パターンの照合が表記依存で、大文字小文字・引用符・
  パス区切り・連続空白・先頭 `./` の差により拒否を回避できていた。

## 正規化規則

比較キーは両辺（パターンと入力）に同じ処理を適用して作る。

- 小文字化する。
- 連続する空白（スペース、タブなど）を 1 個のスペースに圧縮する。改行 `\n` / `\r` は
  シェル制御文字として保持し、セグメント分割と allow の制御文字判定を壊さない。
- 引用符 `"` と `'` を除去する。
- `\` を `/` に変換する（Windows パス）。
- 先頭の `./` を除去する（パターン・コマンドの両方）。
- `$env:FOO` や `%FOO%` は展開しない。リテラル文字列として比較する。

適用範囲:

- deny (`MatchCommand`): 正規化後の完全一致 / 前方一致。加えて既存のセグメント分割
  (`; | & \` $ < > ( )` 改行) 後の各セグメントも正規化して照合する。
- allow (`MatchAllowCommand`): 正規化は同じ。前方一致パターンは、入力に制御文字
  (`; | & \` $ < > ( )` 改行) を含む場合に一致させない（既存方針を維持）。
- `deny_path` (`MatchPath`): 小文字化、`\`→`/`、重複スラッシュの圧縮、先頭 `./` と
  末尾スラッシュの除去、引用符除去を行う。glob の `**` / `*` の意味は変えない。

## 修正前に回避できていた例

| 設定 | 入力 | 修正前 | 修正後 |
|---|---|---|---|
| `deny_cmd = rm -rf /` | `RM -RF /` | 通過 | 拒否 |
| `deny_cmd = rm -rf /` | `rm   -rf /` | 通過 | 拒否 |
| `deny_cmd = rm -rf c:/windows` | `rm -rf C:\Windows` | 通過 | 拒否 |
| `deny_cmd = rm -rf /` | `rm -rf "/"` | 通過 | 拒否 |
| `deny_cmd = rm -rf /` | `./rm -rf /` | 通過 | 拒否 |
| `deny_cmd = rm -rf /` | `echo hi; RM -RF /` | 通過 | 拒否（セグメント照合） |
| `deny_path = secrets/**` | `Secrets/Token.txt` | 通過 | 拒否 |
| `deny_path = C:/Windows/**` | `c:\windows\system32` | 通過 | 拒否 |
| `allow_cmd = go test *` | `GO TEST ./...` | 不許可（安全側） | 許可（正規化） |

誤って過剰一致しないことも確認する。`rm -rf` は `rm -rfx` に一致せず、
`rm -rf *` は `rm -rfx` に一致しない。`rm -rf c:/windows` は
`rm -rf c:/windows/system32` に一致しない（完全一致ルール）。

## テスト

`internal/approval/command_policy_test.go`:

- `TestMatchCommandNormalization`: 36 ケース（大小文字、`C:\Windows` と `c:/windows`、
  引用符、連続空白、タブ、`./`、前方一致、チェーン、環境変数の非展開、過剰一致の否定、
  空入力）。
- `TestMatchAllowCommandNormalization`: 17 ケース（同じ正規化に加え、`;` `&&` `|`
  バッククォート、`$()`、リダイレクト、改行、`&` を含む前方一致の拒否）。
- `TestDenyCommandNormalizedSegments`: チェーン後半の `RM -RF /`、大小文字・空白・
  タブ・改行・引用符・先頭 `./` の各変種を拒否すること。
- `TestDenyCommandWindowsPathNormalization`: Windows パス表記の拒否と、完全一致の
  非過剰一致。

`internal/approval/policy_test.go` の `TestMatchPath` に 13 ケースを追加
（大小文字、`\`/`/`、`./`、重複スラッシュ、末尾スラッシュ、引用符、非一致）。

## 検証結果

すべて作業ツリーで実行。

| コマンド | 結果 |
|---|---|
| `gofmt -l internal/approval/policy.go internal/approval/policy_test.go internal/approval/command_policy_test.go` | 出力なし |
| `go vet ./...` | exit 0 |
| `go test ./internal/approval -count=1` | ok |
| `go test ./internal/rules ./internal/trigger ./internal/tool -count=1` | all ok |
| `git diff --check` | 問題なし |

`cmd/createcode` は変更していないため、追加の長時間テストは未実行。

## 残る制約

- シェル全体のパーサではなく、既存の制御文字によるセグメント分割を維持している。
  クォート内の `;` なども分割対象になるため deny 側は広めに倒れる（安全側）。allow は
  制御文字を含む時点で前方一致を拒否する。
- 環境変数は展開しない。`$HOME` と実際のパス、`%USERPROFILE%` と `C:\Users\me` は
  別物として扱う（仕様どおり）。
- `\` を一律 `/` に変換するため、バックスラッシュをエスケープとして使うシェル表記は
  同一視される。deny は広く、allow は制御文字で狭く保つ方針の範囲内。
- パス照合は glob (`path.Match`) ベースで、シンボリックリンクや実ファイルシステムの
  解決は行わない。これは本修正の対象外。
