const rawColour = /#(?!(?:fff|000|ffffff|000000)\b)[0-9a-fA-F]{3,8}\b|\brgba?\(|\bhsla?\(/;

export default {
  rules: {

    "declaration-property-value-disallowed-list": {
      "/^(?!--).*/": [rawColour],
      "letter-spacing": [/^-/],
      "font-size": [/vw/, /clamp\(/],
      "line-height": [/vw/],
    },

    "declaration-property-value-allowed-list": {
      "/^border(-(top|bottom)-(left|right))?-radius$/": [/^0$/, /^50%$/, /^999px$/, /^inherit$/, /^var\(--cc-radius-[a-z]+\)$/],
    },
    "color-named": "never",
  },
  overrides: [

    { files: ["src/tokens.css"], rules: { "declaration-property-value-disallowed-list": { "letter-spacing": [/^-/], "font-size": [/vw/, /clamp\(/] } } },
  ],
};

