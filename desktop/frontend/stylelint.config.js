// Design checks for the desktop CSS (DESIGN.md sections 5, 6 and 11).
// Existing violations are listed in stylelint-known.json and checked by
// scripts/stylelint-known.mjs; adding, disabling or loosening a rule, or adding
// entries to that file, needs the user's approval.
const rawColour = /#(?!(?:fff|000|ffffff|000000)\b)[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(/;

export default {
  rules: {
    // DESIGN.md 5: components use colour tokens; raw colours only #fff / #000.
    "declaration-property-value-disallowed-list": {
      "/^(?!--).*/": [rawColour],
      "letter-spacing": [/^-/],
      "font-size": [/vw/, /clamp\(/],
      "line-height": [/vw/],
    },
    // DESIGN.md 11: radii come from --cc-radius-* tokens (0, 50% and 999px for pills allowed).
    "declaration-property-value-allowed-list": {
      "/^border(-(top|bottom)-(left|right))?-radius$/": [/^0$/, /^50%$/, /^999px$/, /^inherit$/, /^var\(--cc-radius-[a-z]+\)$/],
    },
    "color-named": "never",
  },
  overrides: [
    // Tokens are where raw colours belong.
    { files: ["src/tokens.css"], rules: { "declaration-property-value-disallowed-list": { "letter-spacing": [/^-/], "font-size": [/vw/, /clamp\(/] } } },
  ],
};
