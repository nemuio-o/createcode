import assert from "node:assert/strict";
import test from "node:test";
import { syntaxLanguageForPath, tokenizeCode } from "./SyntaxHighlight.tsx";

test("syntax highlighting chooses a language from Windows and POSIX paths", () => {
  assert.equal(syntaxLanguageForPath("src\\client.tsx"), "typescript");
  assert.equal(syntaxLanguageForPath("src/client.go"), "go");
  assert.equal(syntaxLanguageForPath("config.json"), "json");
  assert.equal(syntaxLanguageForPath("README.md"), "plain");
});

test("JavaScript strings containing comment markers stay strings", () => {
  const tokens = tokenizeCode(`const url = "https://example.test/#fragment"; // actual comment\nconst count = 42;`, "typescript");
  assert.equal(tokens.find((token) => token.text === "const")?.kind, "keyword");
  assert.equal(tokens.find((token) => token.text === `"https://example.test/#fragment"`)?.kind, "string");
  assert.equal(tokens.find((token) => token.text === "// actual comment")?.kind, "comment");
  assert.equal(tokens.find((token) => token.text === "42")?.kind, "number");
  assert.equal(tokens.some((token) => token.kind === "comment" && token.text.includes("#fragment")), false);
});

test("Python triple-quoted text may contain hash characters without becoming comments", () => {
  const tokens = tokenizeCode(`message = """line one\n# still in the string\n""" # actual`, "python");
  assert.equal(tokens.find((token) => token.text.includes("# still in the string"))?.kind, "string");
  assert.equal(tokens.find((token) => token.text === "# actual")?.kind, "comment");
});

test("Go raw strings containing slash pairs stay strings", () => {
  const tokens = tokenizeCode("value := `// raw text` // actual", "go");
  assert.equal(tokens.find((token) => token.text === "`// raw text`")?.kind, "string");
  assert.equal(tokens.find((token) => token.text === "// actual")?.kind, "comment");
});

test("JSON literals, numbers, and strings receive separate token kinds", () => {
  const tokens = tokenizeCode(`{"ok":true,"count":12,"url":"https://host/#fragment"}`, syntaxLanguageForPath("settings.json"));
  assert.equal(tokens.find((token) => token.text === "true")?.kind, "literal");
  assert.equal(tokens.find((token) => token.text === "12")?.kind, "number");
  assert.equal(tokens.find((token) => token.text === `"https://host/#fragment"`)?.kind, "string");
});

test("unknown text files are preserved without guessed syntax colors", () => {
  const content = `status: ready # ordinary text`;
  assert.deepEqual(tokenizeCode(content, syntaxLanguageForPath("notes.txt")), [{ text: content }]);
});
