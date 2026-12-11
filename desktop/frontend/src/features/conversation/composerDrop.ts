export type TransferItemLike = {
  kind?: string;
  getAsFile?: () => unknown;
};

export type TransferLike = {
  files?: ArrayLike<unknown> | null;
  items?: ArrayLike<TransferItemLike> | null;
  types?: ArrayLike<string> | null;
};

function looksLikeFile(value: unknown): value is File {
  if (!value || typeof value !== "object") return false;
  const candidate = value as { name?: unknown; size?: unknown; type?: unknown };
  return typeof candidate.name === "string" && typeof candidate.size === "number" && typeof candidate.type === "string";
}

function fileKey(file: File): string {
  return `${file.name}\u0000${file.size}\u0000${file.type}\u0000${file.lastModified ?? ""}`;
}

function itemFiles(data: TransferLike): unknown[] {
  if (!data.items) return [];
  const files: unknown[] = [];
  for (const item of Array.from(data.items)) {
    if (!item || item.kind !== "file") continue;
    const file = typeof item.getAsFile === "function" ? item.getAsFile() : null;
    if (file) files.push(file);
  }
  return files;
}

export function uniqueFiles(candidates: readonly unknown[]): File[] {
  const seen = new Set<string>();
  const files: File[] = [];
  for (const candidate of candidates) {
    if (!looksLikeFile(candidate)) continue;
    const key = fileKey(candidate);
    if (seen.has(key)) continue;
    seen.add(key);
    files.push(candidate);
  }
  return files;
}

export function transferHasFiles(data: TransferLike | null | undefined): boolean {
  if (!data) return false;
  if (data.types && Array.from(data.types).includes("Files")) return true;
  if (data.files && Array.from(data.files).length > 0) return true;
  return itemFiles(data).length > 0;
}

export function extractTransferFiles(data: TransferLike | null | undefined): File[] {
  if (!data) return [];
  const candidates: unknown[] = [];
  if (data.files) candidates.push(...Array.from(data.files));
  candidates.push(...itemFiles(data));
  return uniqueFiles(candidates);
}
