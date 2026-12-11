#!/usr/bin/env node
// Dependency license audit for this Go module.
//
// It runs `go list -m -json all` and reads LICENSE*/COPYING* files from each
// module directory. Classification uses the SPDX line or the leading title /
// permission lines, never the whole body: the MPL text mentions the GNU Affero
// GPL in its body, so a body-wide regex would report MPL modules as AGPL.
//
// CreateCode is distributed under AGPL-3.0-only, so AGPL-3.0 dependencies are
// compatible. GPL-family licenses are warnings: GPL-3.0, LGPL and
// GPL-2.0-or-later are compatible, but GPL-2.0-only is not, and the classifier
// does not read the version, so a human must confirm it. MPL and unknown
// licenses are warnings too. Exit code 1 is reserved for licenses known to be
// incompatible (none are classified that way today). Pass --json for
// machine-readable output.

import { spawnSync } from "node:child_process";
import { readFileSync, readdirSync, statSync } from "node:fs";
import { dirname, join, resolve } from "node:path";
import { fileURLToPath } from "node:url";

const repoRoot = resolve(dirname(fileURLToPath(import.meta.url)), "..");
const jsonOutput = process.argv.includes("--json");

const LICENSE_FILE = /^(?:licen[cs]e|copying)/i;
const HEADER_LINES = 30;
const SEVERITY = {
  MIT: 1,
  BSD: 1,
  "Apache-2.0": 1,
  ISC: 1,
  "MPL-2.0": 2,
  unknown: 3,
  GPL: 4,
  AGPL: 5,
};

function goListModules() {
  const result = spawnSync("go", ["list", "-m", "-json", "all"], {
    cwd: repoRoot,
    encoding: "utf8",
    maxBuffer: 32 * 1024 * 1024,
  });
  if (result.error) {
    throw new Error(`failed to run go list: ${result.error.message}`);
  }
  if (result.status !== 0) {
    throw new Error(`go list -m -json all failed: ${(result.stderr || "").trim()}`);
  }
  return parseJSONStream(result.stdout);
}

// `go list -m -json all` emits one JSON object after another, not an array.
function parseJSONStream(text) {
  const objects = [];
  let depth = 0;
  let start = -1;
  let inString = false;
  let escaped = false;
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (inString) {
      if (escaped) {
        escaped = false;
      } else if (ch === "\\") {
        escaped = true;
      } else if (ch === '"') {
        inString = false;
      }
      continue;
    }
    if (ch === '"') {
      inString = true;
      continue;
    }
    if (ch === "{") {
      if (depth === 0) start = i;
      depth++;
    } else if (ch === "}") {
      depth--;
      if (depth === 0 && start >= 0) {
        objects.push(JSON.parse(text.slice(start, i + 1)));
        start = -1;
      }
    }
  }
  return objects;
}

function stripMarkup(line) {
  return line
    .replace(/^\uFEFF/, "")
    .replace(/^(?:\s*(?:\/\/+|#+|\/\*+|\*+|;+|!+))+/, "")
    .trim();
}

function classifyLine(line) {
  const text = stripMarkup(line);
  if (!text) return null;

  const spdx = text.match(/^SPDX-License-Identifier:\s*(.+)$/i);
  if (spdx) {
    const ids = spdx[1]
      .replace(/\*\/\s*$/, "")
      .split(/\s+(?:OR|AND)\s+|\(|\)/i)
      .map((s) => s.trim())
      .filter(Boolean);
    return mergeClassifications(ids.map(classifySPDX));
  }

  if (/^gnu\s+affero\s+general\s+public\s+license/i.test(text)) return "AGPL";
  if (/^affero\s+general\s+public\s+license/i.test(text)) return "AGPL";
  if (/^gnu\s+(?:lesser\s+|library\s+)?general\s+public\s+license/i.test(text)) return "GPL";
  if (/^mozilla\s+public\s+license/i.test(text)) return "MPL-2.0";
  if (/^apache\s+license/i.test(text)) return "Apache-2.0";
  if (/^(?:the\s+)?mit\s+license/i.test(text)) return "MIT";
  if (/^isc\s+license/i.test(text)) return "ISC";
  if (/^bsd(?:-[23]-clause)?\b.*license/i.test(text)) return "BSD";
  if (/^(?:the\s+)?(?:new\s+|revised\s+|simplified\s+|2-clause\s+|3-clause\s+|two-clause\s+|three-clause\s+)?bsd\b.*license/i.test(text)) {
    return "BSD";
  }

  if (/^permission is hereby granted,\s*free of charge/i.test(text)) return "MIT";
  if (/^redistribution and use in source and binary forms/i.test(text)) return "BSD";
  if (/^permission to use, copy, modify, and\/or distribute/i.test(text)) return "ISC";
  if (/^licensed under the apache license,?\s*version 2\.0/i.test(text)) return "Apache-2.0";

  return null;
}

function classifySPDX(id) {
  if (/^AGPL-/i.test(id)) return "AGPL";
  if (/^(?:L?GPL)-/i.test(id)) return "GPL";
  if (/^MPL-/i.test(id)) return "MPL-2.0";
  if (/^Apache-/i.test(id)) return "Apache-2.0";
  if (/^MIT$/i.test(id)) return "MIT";
  if (/^BSD-/i.test(id)) return "BSD";
  if (/^ISC$/i.test(id)) return "ISC";
  return "unknown";
}

function mergeClassifications(values) {
  // A module often ships a notice bundle next to its own LICENSE. The bundle is
  // unreadable as a single license, so ignore unknown entries when at least one
  // file states the module license plainly.
  const known = values.filter((value) => value && value !== "unknown");
  const pool = known.length > 0 ? known : values.filter(Boolean);
  let best = null;
  for (const value of pool) {
    if (best === null || SEVERITY[value] > SEVERITY[best]) best = value;
  }
  return best;
}

function classifyLicenseText(text) {
  const lines = text.replace(/^\uFEFF/, "").split(/\r?\n/);
  const nonEmpty = lines.filter((line) => line.trim()).slice(0, 5);
  if (nonEmpty.some((line) => /third[- ]party|third party/i.test(stripMarkup(line)))) {
    // Notice bundles reproduce many license texts. Their first paragraph is
    // not the module license, so require a human to review the bundle.
    return "unknown";
  }
  let seen = 0;
  for (const line of lines) {
    if (!line.trim()) continue;
    const license = classifyLine(line);
    if (license) return license;
    if (++seen >= HEADER_LINES) break;
  }
  return "unknown";
}

function licenseFiles(dir) {
  let entries;
  try {
    entries = readdirSync(dir);
  } catch {
    return [];
  }
  return entries
    .filter((name) => LICENSE_FILE.test(name))
    // Third-party notice bundles aggregate many licenses and are not the
    // module license itself.
    .filter((name) => !/3rd|third|notice/i.test(name))
    .filter((name) => {
      try {
        return statSync(join(dir, name)).isFile();
      } catch {
        return false;
      }
    })
    .sort();
}

function inspectModule(mod) {
  if (!mod.Dir) {
    return { license: "unknown", files: [] };
  }
  const files = licenseFiles(mod.Dir).map((name) => {
    let text = "";
    try {
      text = readFileSync(join(mod.Dir, name), "utf8");
    } catch {
      // Unreadable license files are treated as unknown below.
    }
    return { name, license: text ? classifyLicenseText(text) : "unknown" };
  });
  const license = mergeClassifications(files.map((f) => f.license)) || "unknown";
  return { license, files };
}

function main() {
  const modules = goListModules().map((mod) => {
    const inspected = inspectModule(mod);
    return {
      path: mod.Path,
      version: mod.Version || "",
      main: Boolean(mod.Main),
      replacement: mod.Replace ? mod.Replace.Path : undefined,
      license: inspected.license,
      files: inspected.files,
    };
  });

  const summary = {
    MIT: 0,
    BSD: 0,
    "Apache-2.0": 0,
    ISC: 0,
    "MPL-2.0": 0,
    AGPL: 0,
    GPL: 0,
    unknown: 0,
  };
  // The main module is this repository, whose own LICENSE is not a dependency
  // license. It is listed but excluded from the audit tallies.
  const deps = modules.filter((m) => !m.main);
  for (const mod of deps) summary[mod.license]++;

  const violations = [];
  const warnings = deps.filter((m) => m.license === "GPL" || m.license === "MPL-2.0" || m.license === "unknown");
  const failed = violations.length > 0;

  if (jsonOutput) {
    process.stdout.write(
      JSON.stringify(
        {
          totalModules: modules.length,
          summary,
          failed,
          violations: violations.map((m) => m.path),
          warnings: warnings.map((m) => ({ path: m.path, license: m.license })),
          modules,
        },
        null,
        2,
      ) + "\n",
    );
  } else {
    const rows = modules
      .slice()
      .sort((a, b) => a.path.localeCompare(b.path))
      .map((m) => {
        const version = m.version || "(main)";
        const files = m.files.map((f) => `${f.name}=${f.license}`).join(", ") || "-";
        return `${m.license.padEnd(12)} ${m.path} ${version} [${files}]`;
      });
    process.stdout.write(`Dependency license audit (${modules.length} modules)\n\n`);
    process.stdout.write(rows.join("\n") + "\n\n");
    for (const mod of violations) {
      process.stdout.write(
        `ERROR: ${mod.path} is ${mod.license}; incompatible with AGPL-3.0-only distribution.\n`,
      );
    }
    for (const mod of warnings) {
      const why =
        mod.license === "MPL-2.0"
          ? "MPL is file-level copyleft; publish modified files only."
          : mod.license === "GPL"
            ? "confirm the GPL version is AGPL-3.0 compatible (GPL-2.0-only is not)."
            : "license not recognized; a human must review it.";
      process.stdout.write(`WARN: ${mod.path} is ${mod.license}; ${why}\n`);
    }
    process.stdout.write(
      `\nSummary: MIT=${summary.MIT} BSD=${summary.BSD} Apache-2.0=${summary["Apache-2.0"]} ` +
        `ISC=${summary.ISC} MPL-2.0=${summary["MPL-2.0"]} AGPL=${summary.AGPL} ` +
        `GPL=${summary.GPL} unknown=${summary.unknown}\n`,
    );
    if (!failed) process.stdout.write("Result: OK (no license known to be incompatible with AGPL-3.0-only)\n");
  }

  process.exit(failed ? 1 : 0);
}

main();
