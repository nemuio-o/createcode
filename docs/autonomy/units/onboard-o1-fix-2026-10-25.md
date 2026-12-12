# onboard 縺ｮ驥榊､ｧ謖・遭 O-1 菫ｮ豁｣・・026-10-25・・
## 謖・遭・医Ξ繝薙Η繝ｼ `review-unmerged-2026-10-25.md`・・- 繝励Ο繧ｸ繧ｧ繧ｯ繝郁ｨｭ螳壹・ `api_key_env` 縺御ｻｻ諢上・迺ｰ蠅・､画焚・井ｾ・`AWS_SECRET_ACCESS_KEY`・峨ｒ API 繧ｭ繝ｼ縺ｨ縺励※謗｡逕ｨ縺励・  繝励Ο繧ｸ繧ｧ繧ｯ繝域欠螳壹・ `base_url` 縺ｸ騾∽ｿ｡縺ｧ縺阪◆縲・- `init` 縺ｯ縺昴・蛟､繧偵げ繝ｭ繝ｼ繝舌Ν遘伜ｯ・せ繝医い縺ｸ菫晏ｭ倥＠縲～--verify` 縺ｧ蜊ｳ譎る∽ｿ｡縺励※縺・◆縲・
## 蜀咲樟・井ｿｮ豁｣蜑阪・迥ｶ諷九〒遒ｺ隱搾ｼ・`internal/config/config_test.go` 縺ｮ譁ｰ隕上ユ繧ｹ繝医ｒ蜈医↓霑ｽ蜉縺励∽ｿｮ豁｣蜑阪・繧ｳ繝ｼ繝峨〒螟ｱ謨励☆繧九％縺ｨ繧堤｢ｺ隱阪＠縺・
- `TestResolveRejectsUnrelatedKeyEnv` 窶・`AWS_SECRET_ACCESS_KEY` 縺・API 繧ｭ繝ｼ縺ｨ縺励※謗｡逕ｨ縺輔ｌ繧・- `TestResolveDropsKeyForUntrustedBaseURL` 窶・譛ｪ菫｡鬆ｼ繝帙せ繝医∈ `COMMANDCODE_API_KEY` 縺梧ｸ｡繧・・井ｿｮ豁｣蜑阪・螳溯｡檎ｵ先棡縺ｯ縲渓ey = \"aws-secret\", want empty縲阪〒螟ｱ謨励ゆｿｮ豁｣蠕後・邱代ゑｼ・
## 菫ｮ豁｣蜀・ｮｹ
1. `internal/config`:
   - `resolveAPIKey` 繧呈眠險ｭ縲りｳ・ｼ諠・ｱ縺ｮ騾∽ｿ｡蜈医ｒ `trustedBaseURL` 縺ｧ蛻ｶ髯・     ・域里遏･繝励Ο繝舌う繝繝帙せ繝・+ 繝ｫ繝ｼ繝励ヰ繝・け縲ＡCREATECODE_TRUSTED_HOSTS` 縺ｧ霑ｽ蜉蜿ｯ・峨・   - `KeyEnvAllowed`・域立 `keyEnvAllowed`・・ `api_key_env` 縺ｯ `*_API_KEY` / `*_KEY` / `*_TOKEN` 縺九▽
     譌｢遏･繝励Ο繝舌う繝謗･鬆ｭ霎橸ｼ・OMMANDCODE / DEEPSEEK / OPENAI / ANTHROPIC / GEMINI / GOOGLE / TAVILY / SERPER / BRAVE / EXA / CREATECODE・・     縺ｮ縺ｿ蜿礼炊縲ＡCREATECODE_ALLOW_ENV` 縺ｧ譏守､ｺ險ｱ蜿ｯ蜿ｯ縲・   - 辟｡隕悶＠縺溯ｨｭ螳壹・ `Config.Warnings` 縺ｫ谿九☆・亥､縺ｯ蜷ｫ繧√↑縺・ｼ峨・2. `cmd/createcode/init.go`:
   - `--allow-env NAME` 繧定ｿｽ蜉・医・繝ｭ繧ｻ繧ｹ蜀・〒 `CREATECODE_ALLOW_ENV` 縺ｫ霑ｽ險假ｼ峨・   - 險ｱ蜿ｯ螟悶・ `--api-key-env` 縺ｯ譏守､ｺ繧ｨ繝ｩ繝ｼ・亥､繧定｡ｨ遉ｺ縺励↑縺・ｼ峨・
## 螟画峩繝輔ぃ繧､繝ｫ
- `internal/config/config.go`
- `internal/config/config_test.go`・・繝・せ繝郁ｿｽ蜉・・- `cmd/createcode/init.go`

## 讀懆ｨｼ
- `gofmt -l` 螟画峩3繝輔ぃ繧､繝ｫ: 蜃ｺ蜉帙↑縺・- `go build ./...`: 0
- `go vet ./...`: 0
- `go test ./internal/config -count=1`: ok
- `go test ./cmd/createcode -run TestInit -count=1`: ok
- `go test ./cmd/createcode -count=1 -timeout=900s`: ・井ｸ玖ｨ倥・螳溯｡檎ｵ先棡縺ｧ霑ｽ險假ｼ・- BOM/CRLF 豺ｷ蜈･縺ｪ縺暦ｼ・ofmt 蠕後↓遒ｺ隱搾ｼ・
## 谿九ｋ蛻ｶ邏・- `init` 縺檎腸蠅・､画焚蛟､繧偵げ繝ｭ繝ｼ繝舌Ν遘伜ｯ・せ繝医い縺ｸ菫晏ｭ倥☆繧区嫌蜍輔・邯ｭ謖・ｼ郁ｨｱ蜿ｯ貂医∩縺ｮ螟画焚蜷阪・縺ｿ・峨・  繝励Ο繧ｸ繧ｧ繧ｯ繝郁ｨｭ螳夂罰譚･縺ｮ繧ｭ繝ｼ繧剃ｿ晏ｭ倥＠縺ｪ縺・ｦ∽ｻｶ縺ｯ縲∬ｨｱ蜿ｯ繝ｪ繧ｹ繝茨ｼ医・繝ｭ繝舌う繝螟峨∩縺ｮ縺ｿ・峨〒螳溯ｳｪ逧・↓貅縺溘☆縲・- 菫｡鬆ｼ繝帙せ繝井ｸ隕ｧ縺ｯ繧ｳ繝ｼ繝牙・ + 迺ｰ蠅・､画焚縲６I 縺九ｉ縺ｮ邱ｨ髮・・譛ｪ蟇ｾ蠢懊・