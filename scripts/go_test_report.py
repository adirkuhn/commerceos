#!/usr/bin/env python3
"""Reads `go test -json` output and reports it for CI (GitHub issue 168).

    go test -json ./... > test.json; python3 scripts/go_test_report.py test.json

Prints one line per package (as `go test` does), the full output of every
failed test, package and build, and lists the slowest tests: in the job
summary when $GITHUB_STEP_SUMMARY is set, else on stdout. A test slower
than --warn-after seconds gets a warning annotation: a slow test belongs
behind the `volume` build tag, or needs a smaller seed. Exits 1 when
anything failed.
"""

import argparse
import json
import os
import sys
from collections import defaultdict


def main() -> int:
    ap = argparse.ArgumentParser()
    ap.add_argument("json_file")
    ap.add_argument("--slowest", type=int, default=10)
    ap.add_argument("--warn-after", type=float, default=5.0)
    args = ap.parse_args()

    output = defaultdict(list)  # (package, test or "") -> lines
    build_output = defaultdict(list)  # import path -> lines
    results = {}  # (package, test) -> (action, elapsed)
    packages = {}  # package -> (action, elapsed)
    failed = False

    with open(args.json_file, encoding="utf-8", errors="replace") as f:
        for raw in f:
            raw = raw.strip()
            if not raw.startswith("{"):
                # go test prints a few lines outside JSON (a failed build).
                if raw:
                    print(raw)
                continue
            try:
                ev = json.loads(raw)
            except json.JSONDecodeError:
                print(raw)
                continue
            action = ev.get("Action")
            pkg, test = ev.get("Package", ""), ev.get("Test", "")
            if action == "build-output":
                build_output[ev.get("ImportPath", "")].append(ev.get("Output", ""))
            elif action == "build-fail":
                failed = True
            elif action == "output":
                output[(pkg, test)].append(ev.get("Output", ""))
            elif action in ("pass", "fail", "skip"):
                if test:
                    results[(pkg, test)] = (action, ev.get("Elapsed", 0.0))
                else:
                    packages[pkg] = (action, ev.get("Elapsed", 0.0))

    for path, lines in build_output.items():
        failed = True
        print(f"--- build {path}")
        sys.stdout.write("".join(lines))

    for (pkg, test), (action, _) in sorted(results.items()):
        if action == "fail":
            failed = True
            print(f"--- FAIL {pkg} {test}")
            sys.stdout.write("".join(output[(pkg, test)]))

    for pkg, (action, elapsed) in sorted(packages.items()):
        if action == "fail":
            failed = True
            if not any(p == pkg and r[0] == "fail" for (p, _), r in results.items()):
                sys.stdout.write("".join(output[(pkg, "")]))
        label = {"pass": "ok  ", "fail": "FAIL", "skip": "?   "}[action]
        print(f"{label}\t{pkg}\t{elapsed:.3f}s")

    # Only the leaves: a parent's time is its subtests'.
    parents = {(p, t.rsplit("/", 1)[0]) for (p, t) in results if "/" in t}
    leaves = [
        (elapsed, pkg, test)
        for (pkg, test), (action, elapsed) in results.items()
        if action != "skip" and (pkg, test) not in parents
    ]
    leaves.sort(reverse=True)
    slowest = leaves[: args.slowest]

    for elapsed, pkg, test in leaves:
        if elapsed > args.warn_after:
            print(f"::warning title=Slow test::{test} ({pkg.rsplit('/', 1)[-1]}) took {elapsed:.1f}s, "
                  f"over {args.warn_after:g}s: seed fewer rows, or move it behind the volume build tag")

    lines = [f"### {len(slowest)} slowest tests", "", "| Test | Package | Seconds |", "|---|---|---:|"]
    lines += [f"| `{test}` | `{pkg.rsplit('/', 1)[-1]}` | {elapsed:.2f} |" for elapsed, pkg, test in slowest]
    lines += ["", "Package times: " + ", ".join(
        f"`{p.rsplit('/', 1)[-1]}` {e:.0f}s" for p, (_, e) in sorted(packages.items(), key=lambda kv: -kv[1][1])[:5])]
    report = "\n".join(lines) + "\n"
    summary = os.environ.get("GITHUB_STEP_SUMMARY")
    if summary:
        with open(summary, "a", encoding="utf-8") as f:
            f.write(report)
    print(report)
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
