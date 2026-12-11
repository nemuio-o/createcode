// Design and accessibility checks for the desktop UI (DESIGN.md section 9).
// Only rules about what the user sees and operates live here, not code style.
// Existing violations are listed in eslint-suppressions.json; adding, disabling
// or loosening a rule, or adding entries to that file, needs the user's approval.
import tseslint from "typescript-eslint";
import jsxA11y from "eslint-plugin-jsx-a11y";
import reactHooks from "eslint-plugin-react-hooks";

export default tseslint.config(
  { ignores: ["dist/**", "node_modules/**", "e2e/**", "**/*.test.ts", "**/*.test.tsx"] },
  {
    files: ["src/**/*.{ts,tsx}"],
    languageOptions: {
      parser: tseslint.parser,
      parserOptions: { ecmaFeatures: { jsx: true } },
    },
    // react-hooks is registered only so existing disable comments resolve; its rules stay off here.
    linterOptions: { reportUnusedDisableDirectives: "off" },
    plugins: { "jsx-a11y": jsxA11y, "react-hooks": reactHooks },
    rules: {
      ...jsxA11y.flatConfigs.recommended.rules,
      // DESIGN.md 5: components use tokens; raw colours only #fff / #000.
      "no-restricted-syntax": [
        "error",
        {
          selector: "JSXAttribute[name.name='style'] Literal[value=/#(?!(?:fff|000|ffffff|000000)\\b)[0-9a-fA-F]{3,8}\\b/]",
          message: "Use a colour token (var(--cc-…)) instead of a raw colour (DESIGN.md 5).",
        },
        {
          selector: "JSXAttribute[name.name='style'] Literal[value=/\\brgba?\\(|\\bhsla?\\(/]",
          message: "Use a colour token (var(--cc-…)) instead of a raw colour (DESIGN.md 5).",
        },
      ],
      // DESIGN.md 8: no window.confirm(); use an inline confirmation.
      "no-restricted-globals": ["error", { name: "confirm", message: "Use an inline confirmation, not window.confirm() (DESIGN.md 8)." }],
      "no-restricted-properties": ["error", { object: "window", property: "confirm", message: "Use an inline confirmation, not window.confirm() (DESIGN.md 8)." }],
    },
  },
);
