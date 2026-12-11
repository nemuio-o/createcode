function quotedGitPathToken(value: string): string | undefined {
  if (!value.startsWith('"')) return undefined;
  let escaped = false;
  for (let index = 1; index < value.length; index++) {
    if (escaped) {
      escaped = false;
    } else if (value[index] === "\\") {
      escaped = true;
    } else if (value[index] === '"') {
      return value.slice(0, index + 1);
    }
  }
  return undefined;
}

function readGitPathToken(value: string): string | undefined {
  if (value.startsWith('"')) {
    const token = quotedGitPathToken(value);
    if (token === undefined) return undefined;
    value = token;
  } else {
    value = value.split("\t", 1)[0];
  }

  if (!value.startsWith('"')) return value;

  const bytes: number[] = [];
  for (let index = 1; index < value.length - 1; index++) {
    const char = value[index];
    if (char !== "\\") {
      const point = value.codePointAt(index);
      if (point === undefined) return undefined;
      const text = String.fromCodePoint(point);
      bytes.push(...new TextEncoder().encode(text));
      if (point > 0xffff) index++;
      continue;
    }

    index++;
    const escaped = value[index];
    if (escaped === undefined) return undefined;
    if (/[0-7]/.test(escaped)) {
      let octal = escaped;
      while (octal.length < 3 && /[0-7]/.test(value[index + 1] || "")) {
        octal += value[++index];
      }
      bytes.push(Number.parseInt(octal, 8));
      continue;
    }
    const control: Record<string, number> = {
      a: 7,
      b: 8,
      t: 9,
      n: 10,
      v: 11,
      f: 12,
      r: 13,
    };
    if (Object.hasOwn(control, escaped)) bytes.push(control[escaped]);
    else bytes.push(...new TextEncoder().encode(escaped));
  }
  return new TextDecoder().decode(new Uint8Array(bytes));
}

function stripGitPrefix(value: string | undefined, prefix: "a/" | "b/"): string | undefined {
  if (value === undefined || value === "/dev/null") return undefined;
  return value.startsWith(prefix) ? value.slice(prefix.length) : undefined;
}

function sectionTouchesPath(section: string, path: string): boolean {
  const oldPaths: string[] = [];
  const newPaths: string[] = [];
  let hasPathMetadata = false;

  for (const line of section.split(/\r?\n/)) {
    if (line.startsWith("@@")) break;
    if (line.startsWith("--- ")) {
      hasPathMetadata = true;
      const oldPath = stripGitPrefix(readGitPathToken(line.slice(4)), "a/");
      if (oldPath !== undefined) oldPaths.push(oldPath);
    } else if (line.startsWith("+++ ")) {
      hasPathMetadata = true;
      const newPath = stripGitPrefix(readGitPathToken(line.slice(4)), "b/");
      if (newPath !== undefined) newPaths.push(newPath);
    } else if (line.startsWith("rename from ")) {
      hasPathMetadata = true;
      const oldPath = readGitPathToken(line.slice("rename from ".length));
      if (oldPath !== undefined) oldPaths.push(oldPath);
    } else if (line.startsWith("rename to ")) {
      hasPathMetadata = true;
      const newPath = readGitPathToken(line.slice("rename to ".length));
      if (newPath !== undefined) newPaths.push(newPath);
    }
  }

  if (hasPathMetadata) return oldPaths.includes(path) || newPaths.includes(path);

  const header = section.split(/\r?\n/, 1)[0] || "";
  if (!header.startsWith("diff --git ")) return false;
  // Binary patches omit ---/+++ markers. For an ordinary unchanged path, Git's
  // unquoted header remains unambiguous when compared with the complete path.
  if (header === `diff --git a/${path} b/${path}`) return true;
  const pair = header.slice("diff --git ".length);
  const firstToken = quotedGitPathToken(pair);
  if (firstToken === undefined) return false;
  const first = readGitPathToken(firstToken);
  const secondStart = pair.slice(firstToken.length).trimStart();
  const secondToken = secondStart.startsWith('"')
    ? quotedGitPathToken(secondStart)
    : secondStart.split(" ", 1)[0];
  const second = secondToken ? readGitPathToken(secondToken) : undefined;
  return stripGitPrefix(first, "a/") === path || stripGitPrefix(second, "b/") === path;
}

export function diffForPath(diff: string, path: string): string {
  if (!path) return diff;
  return diff
    .split(/(?=^diff --git )/m)
    .filter((section) => section.startsWith("diff --git ") && sectionTouchesPath(section, path))
    .join("");
}
