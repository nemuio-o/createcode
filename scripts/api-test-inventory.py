#!/usr/bin/env python3
"""Build a static test-source inventory for OpenAPI operations.

A literal source reference does not prove that a test ran, used the matching
HTTP method, or asserted the operation's behavior. Helper-composed and dynamic
paths may not appear as full literals. Runtime evidence is recorded separately.
"""

from __future__ import annotations

import argparse
import csv
import json
from pathlib import Path

HTTP_METHODS = ("get", "post", "put", "patch", "delete", "head", "options")


def main() -> int:
    parser = argparse.ArgumentParser()
    parser.add_argument("--root", type=Path, default=Path(__file__).resolve().parents[1])
    parser.add_argument(
        "--output",
        type=Path,
        default=Path("docs/autonomy/api-operation-test-map-2026-11-02.csv"),
    )
    args = parser.parse_args()
    root = args.root.resolve()
    output = args.output if args.output.is_absolute() else root / args.output

    spec = json.loads((root / "docs/openapi.json").read_text(encoding="utf-8"))
    test_files = sorted((root / "cmd/createcode").rglob("*_test.go"))
    sources: list[tuple[str, str]] = []
    for path in test_files:
        relative = path.relative_to(root).as_posix()
        try:
            sources.append((relative, path.read_text(encoding="utf-8")))
        except UnicodeDecodeError:
            continue

    previous_rows = {}
    if output.exists():
        with output.open(encoding="utf-8-sig", newline="") as stream:
            previous_rows = {
                row["operation_id"]: row for row in csv.DictReader(stream)
            }

    rows = []
    seen_ids: set[str] = set()
    for route, operations in spec["paths"].items():
        for method in HTTP_METHODS:
            operation = operations.get(method)
            if operation is None:
                continue
            operation_id = operation.get("operationId", "")
            if not operation_id or operation_id in seen_ids:
                raise SystemExit(f"missing or duplicate operationId: {operation_id!r}")
            seen_ids.add(operation_id)
            candidates = []
            for filename, content in sources:
                offset = content.find(route)
                if offset >= 0:
                    line = content.count("\n", 0, offset) + 1
                    candidates.append(f"{filename}:{line}")
            prior = previous_rows.get(operation_id, {})
            rows.append(
                {
                    "operation_id": operation_id,
                    "method": method.upper(),
                    "path": route,
                    "summary": operation.get("summary", ""),
                    "literal_test_sources": ";".join(candidates),
                    "literal_source_count": len(candidates),
                    "runtime_status": prior.get("runtime_status", "UNVERIFIED"),
                    "runtime_tests": prior.get("runtime_tests", ""),
                }
            )

    output.parent.mkdir(parents=True, exist_ok=True)
    with output.open("w", encoding="utf-8-sig", newline="") as stream:
        writer = csv.DictWriter(stream, fieldnames=list(rows[0]))
        writer.writeheader()
        writer.writerows(rows)

    matched = sum(bool(row["literal_test_sources"]) for row in rows)
    verified = sum(row["runtime_status"] == "VERIFIED_SUCCESS" for row in rows)
    print(f"wrote {output.relative_to(root)}: {len(rows)} operations")
    print(f"literal test-source references: {matched}; runtime-success rows: {verified}")
    print("Static references are not execution evidence; composed paths may be absent.")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
