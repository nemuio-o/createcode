---
name: cc-spacing
description: Fix spacing and alignment in the CreateCode desktop app (desktop/frontend) the DESIGN.md way — padding, margin, gap, page margins, the 840px conversation column, left edges that do not line up, rules that override each other. Use this whenever the user says the gaps look uneven, things are misaligned, 「空白」「間隔」「余白」「そろえて」「ずれ」, asks to tidy a screen's layout, or when a CreateCode CSS change touches padding/margin/gap, even if they do not say "spacing".
---

# CreateCode: spacing and alignment

The rules live in `DESIGN.md` at the repo root (sections 2, 3, 8). Read those sections first; this skill is the way of working, not a second copy of the rules. If a rule here and DESIGN.md disagree, DESIGN.md wins — and fix this file.

## Why it goes wrong in this codebase

`desktop/frontend/src/styles.css` grew in layers: a base rule near the top and a later "redesign" rule such as `.conversation .run-state` near the bottom that overrides it. Changing one of them often does nothing, or fixes one screen and breaks another. Most "the gaps don't line up" reports come from that, or from a box using its own width (800/900px) instead of `--cc-conversation-column`.

## Steps

1. **Measure before touching CSS.** Open the screen in the isolated env (skill `cc-design-verify`) and read the left edge, width and padding of the parts that should line up. Write the numbers down — they are the "before" for the report.
2. **Find every rule for the selector**, including the override layer and `features/**/*.css`:
   `grep -n "\.run-state\b" -r desktop/frontend/src --include=*.css`
3. **Merge into one rule.** Put the final spacing in the base rule (or the one feature file that owns the part) and delete the overriding copies, keeping their non-spacing properties. Only the 760px and 480px media queries may override. Lowering specificity by removing `.conversation` can let another rule win — check the screen after.
4. **Pick values by relation, not by eye** (DESIGN.md 3): row-internal 4, between controls 8, between cards 12, surface edge 16, sections/dialogs 24. Card-like boxes use `--cc-pad-card`; rows inside a card use `padding-inline: 0` so all text sits on the card's 12px line.
5. **Tokens only.** No `clamp()`, no raw px (a 1px hairline offset is the one exception). If a value you need has no token, add the token to `tokens.css` and to DESIGN.md in the same change.
6. **Measure again** at 1280×720 and 375px; the left edges that should match differ by 0.

## Helpful one-liners

- Count repeated spacing rules per selector: `python -I .claude/skills/cc-spacing/scripts/spacing_audit.py desktop/frontend/src`
- Measure left edges in the page (run in the browser tool):
  `[...document.querySelectorAll(SELECTORS)].map(e=>[e.className, Math.round(e.getBoundingClientRect().left)])`

## Outside skills worth pulling in

- `ui-ux-pro-max` with `--domain ux "spacing scale proximity"` when a relation is unclear.
- `baseline-ui` for a fast pass over hierarchy once the numbers are right.

## Do not

- Touch Home widget internals (`features/home/widget*`, `home-visuals.css`, `wv-*`, `home-widget-*`). Home's page margin and grid gutter are in scope; the inside of widgets is not.
- Change colour, font, radius or control height while fixing spacing — those are separate changes.
