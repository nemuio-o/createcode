// Runs Stylelint on src/**/*.css and compares the result with stylelint-known.json,
// the list of violations that existed when the checks were introduced
// (DESIGN.md 9: the list only shrinks).
//
//   node scripts/stylelint-known.mjs           check: fail on new violations, and on
//                                              entries that were fixed but are still listed
//   node scripts/stylelint-known.mjs --prune   drop fixed entries from the list (always allowed)
//   node scripts/stylelint-known.mjs --write   rewrite the whole list (needs the user's approval)
//
// Entries are counted per file, rule and value, so moving lines does not break the check.
import { readFileSync, writeFileSync, existsSync } from "node:fs";
import { relative, resolve } from "node:path";
import stylelint from "stylelint";

const root = resolve(import.meta.dirname, "..");
const listPath = resolve(root, "stylelint-known.json");
const mode = process.argv.includes("--write") ? "write" : process.argv.includes("--prune") ? "prune" : "check";

const { results } = await stylelint.lint({ files: "src/**/*.css", cwd: root });
const found = {};
const where = {};
for (const r of results) {
  const file = relative(root, r.source).replaceAll("\\", "/");
  for (const w of r.warnings) {
    const key = `${file} | ${w.rule} | ${w.text.replace(/\s*\([^)]*\)\s*$/, "")}`;
    found[key] = (found[key] ?? 0) + 1;
    (where[key] ??= []).push(`${file}:${w.line}`);
  }
}

const sorted = (o) => Object.fromEntries(Object.entries(o).sort(([a], [b]) => a.localeCompare(b)));
const known = existsSync(listPath) ? JSON.parse(readFileSync(listPath, "utf8")) : {};

if (mode === "write") {
  writeFileSync(listPath, JSON.stringify(sorted(found), null, 2) + "\n");
  console.log(`stylelint-known.json: ${Object.values(found).reduce((a, b) => a + b, 0)} violations listed.`);
  process.exit(0);
}

const added = [];
const fixed = {};
for (const [key, n] of Object.entries(found)) {
  const allowed = known[key] ?? 0;
  if (n > allowed) added.push(`${key}  (+${n - allowed})  ${where[key].join(", ")}`);
}
for (const [key, n] of Object.entries(known)) {
  const now = found[key] ?? 0;
  if (now < n) fixed[key] = now;
}

if (mode === "prune") {
  const next = { ...known };
  for (const [key, now] of Object.entries(fixed)) {
    if (now === 0) delete next[key];
    else next[key] = now;
  }
  writeFileSync(listPath, JSON.stringify(sorted(next), null, 2) + "\n");
  console.log(`Pruned ${Object.keys(fixed).length} fixed entries.`);
  if (added.length) {
    console.error("New violations (not added to the list):\n" + added.join("\n"));
    process.exit(1);
  }
  process.exit(0);
}

let failed = false;
if (added.length) {
  failed = true;
  console.error("New Stylelint violations (fix them; DESIGN.md 5, 6, 11):\n" + added.join("\n"));
}
if (Object.keys(fixed).length) {
  failed = true;
  console.error("Fixed violations are still listed. Run: npm run lint:css -- --prune\n" + Object.keys(fixed).join("\n"));
}
if (!failed) console.log(`Stylelint: no new violations (${Object.values(known).reduce((a, b) => a + b, 0)} known).`);
process.exit(failed ? 1 : 0);
