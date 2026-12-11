"""Spacing audit for the CreateCode desktop CSS (DESIGN.md section 8).

Usage: python -I spacing_audit.py <desktop/frontend/src> [--max-repeats N] [--known FILE [--prune]]

Reports, outside Home widget internals:
- selectors whose spacing (padding/margin/gap) is declared in N or more rules
  outside media queries (default 3),
- clamp() used for spacing,
- raw px/rem/em spacing values other than 0 and 1px hairlines.
Exit code 1 when anything is found, so it can run as a check.

With --known FILE, findings listed in FILE (one key per line, written when the
check was introduced) are allowed; anything new fails, and listed findings that
are gone also fail until removed with --prune (the list only shrinks). Adding
lines to FILE needs the user's approval (DESIGN.md 9).
"""
import collections
import os
import re
import sys

SKIP_FILE = re.compile(r"widget|home-visuals|tokens\.css")
SKIP_SEL = re.compile(r"widget|\bwv-|home-widget")
DECL = re.compile(r"(?<![-\w])(padding(?:-[a-z-]+)?|margin(?:-[a-z-]+)?|gap|row-gap|column-gap)\s*:\s*([^;}]+)")
RAW = re.compile(r"(?<![\w-])-?\d*\.?\d+(px|rem|em)\b")
HAIRLINE = re.compile(r"(?<![\w.-])-?[01]px\b")


def split_selectors(head):
    """Split a selector list on top-level commas only (not inside :is(), :not())."""
    parts, depth, cur = [], 0, ""
    for ch in head:
        if ch == "(":
            depth += 1
        elif ch == ")":
            depth -= 1
        if ch == "," and depth == 0:
            parts.append(cur)
            cur = ""
        else:
            cur += ch
    parts.append(cur)
    return [p.strip() for p in parts if p.strip()]


def strip_comments(text):
    return re.sub(r"/\*.*?\*/", lambda m: re.sub(r"[^\n]", " ", m.group()), text, flags=re.S)


def rules(text):
    """Yield (selector, body, line, in_media) for plain rules, tracking @media depth."""
    i = 0
    buf_start = 0
    stack = []
    while i < len(text):
        ch = text[i]
        if ch == "{":
            head = " ".join(text[buf_start:i].split())
            stack.append(head)
            buf_start = i + 1
        elif ch == "}":
            head = stack.pop() if stack else ""
            body = text[buf_start:i]
            if head and not head.startswith("@"):
                in_media = any(h.startswith("@media") for h in stack)
                yield head, body, text.count("\n", 0, i) + 1, in_media
            buf_start = i + 1
        i += 1


def main():
    root = sys.argv[1]
    max_repeats = 3
    if "--max-repeats" in sys.argv:
        max_repeats = int(sys.argv[sys.argv.index("--max-repeats") + 1])
    repeats = collections.defaultdict(list)
    clamps, raws = [], []
    for dirpath, _, files in os.walk(root):
        for name in files:
            if not name.endswith(".css") or SKIP_FILE.search(name):
                continue
            path = os.path.join(dirpath, name)
            text = strip_comments(open(path, encoding="utf-8").read())
            rel = os.path.relpath(path, root).replace(os.sep, "/")
            for head, body, line, in_media in rules(text):
                # body may contain nested rules' text when braces nest; keep only own declarations
                own = re.sub(r"[^{}]*\{[^{}]*\}", "", body)
                decls = DECL.findall(own)
                if not decls:
                    continue
                for sel in split_selectors(head):
                    if SKIP_SEL.search(sel):
                        continue
                    if not in_media:
                        repeats[sel].append(f"{rel}:{line}")
                for prop, value in decls:
                    value = value.strip()
                    if "clamp(" in value:
                        clamps.append(f"{rel}:{line} {head[:60]} {prop}: {value}")
                    elif RAW.search(HAIRLINE.sub("", value)):
                        raws.append(f"{rel}:{line} {head[:60]} {prop}: {value}")
    over = {s: l for s, l in repeats.items() if len(l) >= max_repeats}
    if "--known" in sys.argv:
        return check_known(sys.argv[sys.argv.index("--known") + 1], over, clamps, raws)
    print(f"selectors with spacing in {max_repeats}+ rules: {len(over)}")
    for sel, where in sorted(over.items(), key=lambda kv: -len(kv[1])):
        print(f"  {len(where)}x {sel}  ({', '.join(where[:6])})")
    print(f"clamp() for spacing: {len(clamps)}")
    for c in clamps:
        print("  " + c)
    print(f"raw spacing values: {len(raws)}")
    for r in raws:
        print("  " + r)
    sys.exit(1 if (over or clamps or raws) else 0)


def strip_line(entry):
    """'file.css:12 rest' -> 'file.css rest' so moving lines keeps the key."""
    return re.sub(r"^(\S+?):\d+ ", r"\1 ", entry)


def check_known(path, over, clamps, raws):
    found = sorted({f"repeat {sel}" for sel in over}
                   | {"clamp " + strip_line(c) for c in clamps}
                   | {"raw " + strip_line(r) for r in raws})
    lines = open(path, encoding="utf-8").read().splitlines() if os.path.exists(path) else []
    header = [l for l in lines if l.startswith("#")]
    known = [l for l in lines if l.strip() and not l.startswith("#")]
    new = [f for f in found if f not in known]
    gone = [k for k in known if k not in found]
    if "--prune" in sys.argv:
        keep = [k for k in known if k in found]
        with open(path, "w", encoding="utf-8", newline="\n") as out:
            out.write("\n".join(header + keep) + "\n")
        print(f"pruned {len(gone)} fixed entries")
        gone = []
    for f in new:
        print("new: " + f)
    for g in gone:
        print("fixed but still listed (run with --prune): " + g)
    if not new and not gone:
        print(f"spacing: no new findings ({len(known)} known)")
    sys.exit(1 if (new or gone) else 0)


if __name__ == "__main__":
    main()
