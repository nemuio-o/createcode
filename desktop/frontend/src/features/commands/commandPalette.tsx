import type { CSSProperties } from "react";

export type CommandChoice = {
  name: string;
  description: string;
  agent: string;
  model: string;
  source: string;
};

export const commandLimit = 8;

export function commandQuery(value: string): string | null {
  if (!value.startsWith("/")) return null;
  const rest = value.slice(1);
  return /\s/.test(rest) ? null : rest;
}

export function filterCommands(
  commands: CommandChoice[],
  query: string | null,
): CommandChoice[] {
  if (query === null) return [];
  const needle = query.toLowerCase();
  return commands
    .filter((command) => command.name.toLowerCase().includes(needle))
    .slice(0, commandLimit);
}

export function parseCommandDraft(
  value: string,
): { name: string; arguments: string } | null {
  if (!value.startsWith("/")) return null;
  const match = /^\/([^\s]+)(?:\s([\s\S]*))?$/.exec(value);
  if (!match) return null;
  return { name: match[1], arguments: match[2] || "" };
}

export function resolveCommand(
  commands: CommandChoice[],
  name: string,
): CommandChoice | undefined {
  const needle = name.toLowerCase();
  return commands.find((command) => command.name.toLowerCase() === needle);
}

const listStyle: CSSProperties = {
  display: "grid",
  gap: 2,
  margin: "4px 0",
  padding: 4,
  border: "1px solid var(--cc-border)",
  borderRadius: "var(--cc-radius-lg)",
  background: "var(--cc-surface)",
};

const itemStyle = (active: boolean): CSSProperties => ({
  display: "grid",
  gridTemplateColumns: "minmax(90px, auto) minmax(0, 1fr) auto",
  alignItems: "center",
  gap: 8,
  padding: "5px 8px",
  border: 0,
  borderRadius: "var(--cc-radius-md)",
  background: active ? "var(--cc-overlay)" : "transparent",
  boxShadow: active ? "inset 2px 0 0 var(--cc-accent)" : "none",
  color: "inherit",
  textAlign: "left",
  cursor: "pointer",
});

export function CommandPalette({
  commands,
  activeIndex,
  onSelect,
}: {
  commands: CommandChoice[];
  activeIndex: number;
  onSelect: (name: string) => void;
}) {
  return (
    <div role="listbox" aria-label="Commands" style={listStyle}>
      {commands.map((command, index) => (
        <button
          key={`${command.source}:${command.name}`}
          type="button"
          role="option"
          aria-selected={index === activeIndex}
          onMouseDown={(event) => event.preventDefault()}
          onClick={() => onSelect(command.name)}
          style={itemStyle(index === activeIndex)}
        >
          <span style={{ fontSize: "var(--cc-type-md)", fontWeight: "var(--cc-weight-strong)" }}>/{command.name}</span>
          <span
            style={{
              overflow: "hidden",
              color: "var(--cc-muted)",
              fontSize: "var(--cc-type-sm)",
              textOverflow: "ellipsis",
              whiteSpace: "nowrap",
            }}
          >
            {command.description}
          </span>
          <span
            style={{
              padding: "1px 6px",
              border: "1px solid var(--cc-border)",
              borderRadius: 999,
              color: "var(--cc-muted)",
              fontSize: "var(--cc-type-xs)",
              whiteSpace: "nowrap",
            }}
          >
            {command.source}
          </span>
        </button>
      ))}
    </div>
  );
}
