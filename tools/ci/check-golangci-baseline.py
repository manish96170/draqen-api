#!/usr/bin/env python3
"""Fail CI when golangci-lint reports a diagnostic absent from the reviewed baseline."""

import json
import sys
from pathlib import Path


def signature(issue):
    pos = issue.get("Pos", {})
    return (issue.get("FromLinter", ""), pos.get("Filename", ""), issue.get("Text", ""), pos.get("Line", 0))


def load(path):
    try:
        with Path(path).open() as source:
            return json.load(source)
    except (OSError, json.JSONDecodeError) as err:
        raise SystemExit(f"golangci baseline: cannot read {path}: {err}") from err


def main():
    if len(sys.argv) != 3:
        raise SystemExit("usage: check-golangci-baseline.py BASELINE.json CANDIDATE.json")
    baseline = load(sys.argv[1])
    candidate = load(sys.argv[2])
    known = {tuple(row) for row in baseline.get("issues", [])}
    fresh = [issue for issue in candidate.get("Issues", []) if signature(issue) not in known]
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
