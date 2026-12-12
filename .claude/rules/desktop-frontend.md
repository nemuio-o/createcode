---
paths:
  - "desktop/frontend/**"
---

# Desktop / Web / Mobile Frontend Rules

- Read `DESIGN.md` and `PRODUCT.md` before changing layout, spacing, color, or screen content. Use `tokens.css` variables only (never raw colors, raw border-radii, raw font-size px, negative `letter-spacing`, or `vw`/`clamp()` font sizes).
- Use `windowShape.ts` (`data-shape`, `data-nav`, `data-narrow`, `data-short`) and CSS container queries instead of adding new `@media (max-width/min-width)` rules.
- Write all UI strings in English wrapped in `t(en, ja)` with zero emoji and work-focused wording (never anthropomorphic copy). Never display unknown values (cost, outcome) as `0`.
- Keep direct UI interactions under 100ms, never show loading spinners for operations under 400ms, and do not block the main thread during token/diff streaming.
- Clear `NODE_ENV` before running npm (`Remove-Item Env:NODE_ENV -ErrorAction SilentlyContinue`); `NODE_ENV=production` causes ~229 fake test failures.
- Never relax lint/axe/spacing/e2e known-violation lists without explicit user approval. Pruning fixed entries is encouraged.
- Gate before finishing: `npm run check`, `npm test` (all tests pass; a `VoiceInput` failure is a real regression), `npm run check:design`, `npm run build`, and visual verification via `.claude/skills/cc-design-verify` for UI changes.
