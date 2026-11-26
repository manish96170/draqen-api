#!/usr/bin/env python3
"""Fail CI when golangci-lint reports a diagnostic absent from the reviewed baseline."""

import json
import sys
from hashlib import sha256
from pathlib import Path


def signature(issue):
    pos = issue.get("Pos", {})
    source = "\n".join(issue.get("SourceLines", []))
    return (issue.get("FromLinter", ""), pos.get("Filename", ""), issue.get("Text", ""), sha256(source.encode()).hexdigest())


def load(path):
    try:
        with Path(path).open() as source:
            value = json.load(source)
    except (OSError, json.JSONDecodeError) as err:
        raise SystemExit(f"golangci baseline: cannot read {path}: {err}") from err
    if not isinstance(value, dict):
        raise SystemExit(f"golangci baseline: {path} is not a JSON object")
    return value


def main():
    if len(sys.argv) != 3:
        raise SystemExit("usage: check-golangci-baseline.py BASELINE.json CANDIDATE.json")
    baseline = load(sys.argv[1])
    candidate = load(sys.argv[2])
    rows = baseline.get("issues")
    issues = candidate.get("Issues")
    if not isinstance(rows, list) or not all(isinstance(row, list) and len(row) == 4 for row in rows):
        raise SystemExit("golangci baseline: invalid baseline issue list")
    if not isinstance(issues, list):
        raise SystemExit("golangci baseline: candidate has no Issues list")
    known = {tuple(row) for row in rows}
    fresh = [issue for issue in issues if signature(issue) not in known]
    if not fresh:
        print(f"golangci baseline: {len(known)} approved, no new diagnostics")
        return
    print("golangci baseline: new diagnostics:", file=sys.stderr)
    for issue in fresh:
        pos = issue.get("Pos", {})
        print(f"{pos.get('Filename')}:{pos.get('Line')}: {issue.get('FromLinter')}: {issue.get('Text')}", file=sys.stderr)
    raise SystemExit(1)


if __name__ == "__main__":
    main()
