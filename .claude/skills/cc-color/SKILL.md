---
name: cc-color
description: Work on colour in the CreateCode desktop app (desktop/frontend) — tokens, dark mode, contrast, state colours (needs decision / running / done / failed), the accent blue, elevated surfaces for dialogs and menus. Use it whenever a CreateCode change adds or changes a colour, a background, a border, a status badge, or the user mentions 「色」「暗い」「ダーク」「見えにくい」「コントラスト」, even if the request is framed as a small visual tweak.
---

# CreateCode: colour and dark mode

Rules: `DESIGN.md` section 5, with the reasoning and measured values in `docs/createcode-color-system-2026-11.md`. Values live in `desktop/frontend/src/tokens.css` (light in `:root`, dark in the `prefers-color-scheme: dark` block).

## Why light and dark are separate jobs

Light mode separates surfaces with lines and faint shadows; dark mode cannot see shadows, so surfaces nearer the user get lighter. A value that passes in light can fail in dark (and the other way round), so each mode is checked on its own, never assumed from the other.

## Steps

1. **Use meaning tokens only** in components: `--cc-text`, `--cc-muted`, `--cc-border`, `--cc-border-control`, `--cc-accent`, `--cc-state-*`, `--cc-elevated`. Raw hex is allowed only as `#fff` / `#000`.
2. **Accent blue in three places only:** the screen's main action, selection/focus, and "needs your decision". Running is teal, never the accent, so it never looks pressable.
3. **State colour always has a word or icon** next to it (WCAG 1.4.1).
4. **New token?** Add it to both the light and dark blocks with a value chosen for each mode, and add the line to DESIGN.md.
5. **Check contrast in both modes:** text 4.5:1 on every surface it can sit on (including hover and elevated); control borders, focus rings and icon-only controls 3:1. Compute with a small script rather than by eye, and list the pairs you checked.
6. **Verify** with `cc-design-verify` in light and dark (Browser tool `resize_window` with `colorScheme`).

## Outside skills worth pulling in

- `ui-ux-pro-max` (`--domain color`, and the dark-mode rules in its pro-rules reference).
- `fixing-accessibility` / `accessibility-audit` for contrast and non-colour cues.

## Do not

- Invert the light palette to get dark.
- Use `--cc-faint` for text (it is for disabled parts and decoration).
- Recolour Home widget internals or the per-widget preview accents.
