#!/usr/bin/env python3
"""Which e2e specs a pull request runs, from the files it changes.

Reads changed paths (one per line) on stdin and frontend/e2e/modules.json,
and prints JSON: {"run": bool, "specs": [...] | null, "reasons": [...]}.
specs null means the whole suite. The rules go in order, the first that
matches a path decides it:

1. IGNORED: files the e2e stack never runs (tests, docs, other apps).
2. a changed spec runs itself.
3. SMOKE: boot-level files (API wiring, migrations, route rules, shared
   error texts) add the smoke specs: any spec shows the stack still starts.
4. FULL: shared code every spec goes through runs the whole suite.
5. the path's module adds its groups' specs; a module the shared fixtures
   use runs the whole suite.
6. anything else runs the whole suite: guessing wrong must cost time, never
   a missed test. Nightly, tags and manual runs always run it all.
"""
import json
import pathlib
import re
import sys

ROOT = pathlib.Path(__file__).resolve().parents[2]
MAP = ROOT / "frontend" / "e2e" / "modules.json"

IGNORED = [
    r"docs/.*", r"docs-site/.*", r".*\.md", r"mobile/.*", r"storefront/.*", r"deploy/.*",
    r"scripts/(?!e2e/).*", r"security/.*", r"\.github/(?!workflows/e2e\.yml).*",
    r"backend/.*_test\.go", r"backend/(.*/)?testdata/.*",
    r"backend/cmd/(?!api/|relay/|scheduler/|webhook-processor/|webhook-forwarder/|e2etenant/|purgetenant/|ocrd/)[^/]+/.*",
    r"frontend/src/(.*/)?__tests__/.*", r"frontend/src/.*\.test\.tsx?", r"frontend/src/test/.*",
    r"LICENSE.*", r"\.gitignore", r"(backend/)?\.env\.example", r"Makefile", r"\.gitattributes",
]
SPEC = re.compile(r"frontend/e2e/([a-z0-9-]+)\.e2e\.ts")
SMOKE = [
    r"backend/cmd/api/.*", r"backend/infrastructure/db/migrations/.*",
    r"frontend/src/auth/actionRules\.json", r"frontend/src/routes\.ts",
    r"frontend/src/i18n/locales/[^/]+/(errors|auth)\.json",
    r"frontend/src/pages/[A-Za-z]+Redirect\.tsx",
]
FULL = [
    r"\.github/workflows/e2e\.yml", r"docker-compose(\.e2e)?\.yml", r"frontend/playwright\.config\.ts",
    r"frontend/e2e/.*", r"scripts/e2e/.*",
    r"backend/internal/.*", r"backend/cmd/(?!ocrd/).*", r"backend/domain/(errs)/.*", r"backend/domain/[^/]+\.go",
    r"backend/domain/events/(?!actions_)[^/]+",
    r"backend/infrastructure/(middleware|db|consumers|publishers|storage|outbox|crypto)/.*",
    r"backend/infrastructure/repositories/([^/]*helper[^/]*|(outbox|processed|tenant|test)_[^/]*|[a-z]+\.go)",
    r"backend/go\.(mod|sum)", r"backend/Dockerfile.*", r"frontend/Dockerfile.*", r"frontend/docker/.*", r"ocr-rapid/.*",
    r"frontend/package(-lock)?\.json", r"frontend/vite\.config\.ts", r"frontend/tsconfig.*", r"frontend/index\.html",
    r"frontend/src/(components|api|auth|routing|context|config|format|entities|shortcuts|contracts|charts|modules)/.*",
    r"frontend/src/i18n/[^/]+", r"frontend/src/[^/]+",
]
MODULE_PATHS = [
    re.compile(r"backend/domain/events/actions_([a-z0-9]+)(?:_[a-z0-9_]+)?\.go"),
    re.compile(r"backend/infrastructure/repositories/([a-z0-9]+)_[^/]*\.go"),
    re.compile(r"backend/(?:application|domain|api)/([a-z0-9]+)/"),
    re.compile(r"backend/infrastructure/handlers/([a-z0-9]+)/"),
    re.compile(r"backend/infrastructure/([a-z0-9]+)/"),
    re.compile(r"backend/cmd/([a-z0-9]+)/"),
    re.compile(r"frontend/src/i18n/locales/[^/]+/([A-Za-z0-9]+)\.json"),
    re.compile(r"frontend/src/pages/([a-z]+)/"),
    re.compile(r"frontend/src/pages/([A-Za-z]+)\.tsx"),
    re.compile(r"frontend/src/([a-z0-9]+)/"),
]


def load():
    return json.loads(MAP.read_text())


def matches(rules, path):
    return any(re.fullmatch(rx, path) for rx in rules)


def module_of(path, m):
    """The module a path belongs to, or None when it has none the map knows."""
    known = set(m["aliases"]) | {mod for g in m["groups"].values() for mod in g["modules"]} | set(m["full_modules"])
    for rx in MODULE_PATHS:
        hit = rx.match(path)
        if hit:
            found = hit.group(1).lower()
            if found in known:
                return m["aliases"].get(found, found)
            return None
    return None


def select(paths, m=None):
    m = m or load()
    specs, reasons = set(), []
    full = False
    for p in (x.strip() for x in paths):
        if not p or matches(IGNORED, p):
            continue
        spec = SPEC.fullmatch(p)
        if spec:
            specs.add(spec.group(1))
            continue
        if matches(SMOKE, p):
            specs.update(m["smoke"])
            continue
        if matches(FULL, p):
            full = True
            reasons.append(f"{p}: shared")
            continue
        mod = module_of(p, m)
        if mod is None:
            full = True
            reasons.append(f"{p}: no module")
            continue
        if mod in m["full_modules"]:
            full = True
            reasons.append(f"{p}: {mod} (used by the shared fixtures)")
            continue
        groups = [g for g in m["groups"].values() if mod in g["modules"]]
        if not groups:
            full = True
            reasons.append(f"{p}: {mod} has no specs mapped")
            continue
        for g in groups:
            specs.update(g["specs"])
    if full:
        return {"run": True, "specs": None, "reasons": reasons}
    if not specs:
        return {"run": False, "specs": [], "reasons": ["nothing the e2e stack runs changed"]}
    return {"run": True, "specs": [f"e2e/{s}.e2e.ts" for s in sorted(specs)], "reasons": reasons}


if __name__ == "__main__":
    print(json.dumps(select(sys.stdin.read().splitlines())))
