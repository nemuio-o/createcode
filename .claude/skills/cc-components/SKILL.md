---
name: cc-components
description: Build or restyle a UI component in the CreateCode desktop app (desktop/frontend) so it matches DESIGN.md — cards, thread cards, the decision box, list rows, dialogs, menus, button rows, forms, chips. Use it whenever a CreateCode change adds or reshapes a component, when the user says a box, row, menu, dialog or button group looks off or inconsistent with the rest, or asks for a new panel or card, even if they only describe the look in plain words (「カード」「ボタンが多い」「メニュー」「ダイアログ」).
---

# CreateCode: components

Rules: `DESIGN.md` sections 3 (spacing and surface padding), 4 (component table), 5 (colour), 8 (CSS rules). Read them first. This skill is how to apply them to one component.

## Why

Users read structure from repetition: if every card puts its text 12px from its left edge and every button row uses an 8px gap, the screen reads as one product. When each component gets its own close-but-different value (8 here, 10 there, 900px width elsewhere), it looks unfinished even when nothing is broken. So reuse first, invent last.

## Steps

1. **Name the component's role** from the DESIGN.md table (card, row, dialog, menu, button row, form). If it fits none, say so and decide the rule in DESIGN.md before writing CSS.
2. **Look for an existing component with the same role** (`grep` for the class, look at a similar screen). Reuse its class or its tokens; do not create a near-copy.
3. **Apply the role's tokens:**
   - card / bordered row / decision box: `padding: var(--cc-pad-card)`; inner rows `padding-inline: 0`.
   - panel / widget / settings section: `--cc-pad-surface`. Dialog: `--cc-pad-dialog`.
   - list row and menu item: height `--cc-row-h`, inline padding 8, no separate vertical padding.
   - button row: `gap: var(--cc-gap-inline)`; icon-only toolbars `--cc-gap-inline-tight`.
   - form: label→field `--cc-gap-stack-label`, field→field `--cc-gap-field`.
   - dialogs and menus sit on `--cc-elevated`.
4. **One rule per component**, in the file that owns it (`features/<area>/*.css` where one exists). Do not add a `.conversation .x` style override; change the base rule.
5. **States and access:** hover, `:focus-visible` ring, disabled, loading/empty/error text where the component can be empty or fail. Strings via `t(en, ja)`. Icon-only buttons get an accessible name. Reduced motion stops any transition.
6. **Verify** with `cc-design-verify` (both widths, light and dark, measured edges).

## Outside skills worth pulling in

- `design-system` (audit mode) to compare the component with its siblings.
- `interaction-design` for states and feedback; `frontend-design` only when a component needs a new visual idea — and then write the idea into DESIGN.md.
- `fixing-accessibility` for names, roles and keyboard order.

## Do not

- Change Home widget internals.
- Introduce a new radius, shadow, font size or colour inside a component change; if one is truly needed, add the token and the DESIGN.md line in the same change and say so in the report.
