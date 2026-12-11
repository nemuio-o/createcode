export type Edit = { start: number; end: number; lines: string[] };
export type Conflict = {
  id: string;
  marker: string;
  base: string;
  local: string;
  server: string;
};
export type Merge = { text: string; conflicts: Conflict[] };
function edits(base: string[], changed: string[]): Edit[] {
  let prefix = 0;
  while (
    prefix < base.length &&
    prefix < changed.length &&
    base[prefix] === changed[prefix]
  )
    prefix++;
  let suffix = 0;
  while (
    suffix < base.length - prefix &&
    suffix < changed.length - prefix &&
    base[base.length - suffix - 1] === changed[changed.length - suffix - 1]
  )
    suffix++;
  const a = base.slice(prefix, base.length - suffix),
    b = changed.slice(prefix, changed.length - suffix);
  if (!a.length && !b.length) return [];
  if (a.length * b.length > 1_000_000)
    return [{ start: prefix, end: base.length - suffix, lines: b }];
  const matrix = Array.from(
    { length: a.length + 1 },
    () => new Uint32Array(b.length + 1),
  );
  for (let i = a.length - 1; i >= 0; i--)
    for (let j = b.length - 1; j >= 0; j--)
      matrix[i][j] =
        a[i] === b[j]
          ? matrix[i + 1][j + 1] + 1
          : Math.max(matrix[i + 1][j], matrix[i][j + 1]);
  const result: Edit[] = [];
  let i = 0,
    j = 0,
    pending: Edit | undefined;
  const flush = () => {
    if (pending) {
      result.push(pending);
      pending = undefined;
    }
  };
  while (i < a.length || j < b.length) {
    if (i < a.length && j < b.length && a[i] === b[j]) {
      flush();
      i++;
      j++;
    } else {
      pending ||= { start: prefix + i, end: prefix + i, lines: [] };
      if (
        j < b.length &&
        (i === a.length || matrix[i][j + 1] >= matrix[i + 1][j])
      )
        pending.lines.push(b[j++]);
      else {
        i++;
        pending.end = prefix + i;
      }
    }
  }
  flush();
  return result;
}
function overlaps(a: Edit, b: Edit) {
  return a.start === b.start || (a.start < b.end && b.start < a.end);
}
function apply(base: string[], start: number, end: number, changes: Edit[]) {
  let cursor = start;
  const lines: string[] = [];
  for (const edit of changes.sort((a, b) => a.start - b.start)) {
    lines.push(...base.slice(cursor, edit.start), ...edit.lines);
    cursor = edit.end;
  }
  lines.push(...base.slice(cursor, end));
  return lines.join("\n");
}
export function mergeText(
  baseText: string,
  localText: string,
  serverText: string,
): Merge {
  if (localText === serverText || baseText === serverText)
    return { text: localText, conflicts: [] };
  if (baseText === localText) return { text: serverText, conflicts: [] };
  const base = baseText.split("\n");
  const left = edits(base, localText.split("\n")).map((edit) => ({
    ...edit,
    side: "local",
  }));
  const right = edits(base, serverText.split("\n")).map((edit) => ({
    ...edit,
    side: "server",
  }));
  const all = [...left, ...right].sort(
    (a, b) => a.start - b.start || a.end - b.end,
  );
  const output: string[] = [],
    conflicts: Conflict[] = [];
  let cursor = 0;
  while (all.length) {
    const group = [all.shift()!];
    for (let i = 0; i < all.length;) {
      if (group.some((edit) => overlaps(edit, all[i]))) {
        group.push(all.splice(i, 1)[0]);
        i = 0;
      } else i++;
    }
    const start = Math.min(...group.map((edit) => edit.start)),
      end = Math.max(...group.map((edit) => edit.end));
    output.push(...base.slice(cursor, start));
    const local = group.filter((edit) => edit.side === "local"),
      server = group.filter((edit) => edit.side === "server");
    if (!local.length || !server.length) output.push(...group[0].lines);
    else {
      const localContent = apply(base, start, end, local),
        serverContent = apply(base, start, end, server);
      if (localContent === serverContent)
        output.push(...localContent.split("\n"));
      else {
        const id = String(conflicts.length + 1);
        const marker = `<<<<<<< Your edit (${id})\n${localContent}\n=======\n${serverContent}\n>>>>>>> Server update (${id})`;
        conflicts.push({
          id,
          marker,
          base: base.slice(start, end).join("\n"),
          local: localContent,
          server: serverContent,
        });
        output.push(marker);
      }
    }
    cursor = end;
  }
  output.push(...base.slice(cursor));
  return { text: output.join("\n"), conflicts };
}
