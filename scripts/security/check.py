#!/usr/bin/env python3
"""Reads a security scanner's JSON report and decides whether CI fails (#348).

    check.py <tool> <report.json> [--allowlist security/allowlist.json] [--today YYYY-MM-DD]

tool is govulncheck, gosec, gitleaks, npm-audit or trivy. Critical and High
findings fail the run; Medium and below are listed without failing. A
finding is excused by an entry of the allowlist with the same tool and id
(and, when the entry names one, a path matching its regex), until the
entry's expiry date. Each entry must give a reason and an expiry; an expired
entry excuses nothing, so the finding fails again and the entry is renewed
or the finding fixed.

Only ids, severities and file locations are printed, never what a finding
matched: a secret stays out of the CI log (gitleaks also runs --redact).
"""
from __future__ import annotations

import argparse
import datetime as dt
import json
import re
import sys
from dataclasses import dataclass
from pathlib import Path

TOOLS = ("govulncheck", "gosec", "gitleaks", "npm-audit", "trivy")


@dataclass(frozen=True)
class Finding:
    id: str
    path: str
    severity: str  # critical, high, medium, low
    title: str

    @property
    def blocking(self) -> bool:
        return self.severity in ("critical", "high")


@dataclass(frozen=True)
class Entry:
    tool: str
    id: str
    path: str | None
    reason: str
    expires: dt.date

    def excuses(self, tool: str, f: Finding, today: dt.date) -> bool:
        if self.tool != tool or self.id != f.id or today > self.expires:
            return False
        return self.path is None or re.search(self.path, f.path) is not None


class AllowlistError(ValueError):
    pass


def load_allowlist(path: Path) -> list[Entry]:
    data = json.loads(path.read_text(encoding="utf-8"))
    out = []
    for n, e in enumerate(data.get("entries", []), 1):
        where = f"allowlist entry {n}"
        if e.get("tool") not in TOOLS:
            raise AllowlistError(f"{where}: tool must be one of {', '.join(TOOLS)}")
        if not str(e.get("id", "")).strip():
            raise AllowlistError(f"{where}: id is required")
        if len(str(e.get("reason", "")).strip()) < 10:
            raise AllowlistError(f"{where}: give a reason")
        try:
            expires = dt.date.fromisoformat(str(e.get("expires", "")))
        except ValueError:
            raise AllowlistError(f"{where}: expires must be a date (YYYY-MM-DD)") from None
        p = e.get("path")
        if p is not None:
            re.compile(p)
        out.append(Entry(e["tool"], str(e["id"]), p, e["reason"], expires))
    return out


# --- readers: one per scanner, each yields Findings -------------------------

def read_govulncheck(text: str):
    """govulncheck -format json: a stream of objects. A vulnerability the
    code calls is High (govulncheck gives no severity); one only in an
    imported package or a required module is reported (Medium/Low)."""
    dec, i, osv, best = json.JSONDecoder(), 0, {}, {}
    rank = {"module": 0, "imported": 1, "called": 2}
    while i < len(text):
        while i < len(text) and text[i].isspace():
            i += 1
        if i >= len(text):
            break
        obj, i = dec.raw_decode(text, i)
        if "osv" in obj:
            osv[obj["osv"]["id"]] = obj["osv"]
        if "finding" in obj:
            f = obj["finding"]
            frame = f["trace"][0]
            level = "called" if frame.get("function") else "imported" if frame.get("package") else "module"
            if rank[level] >= rank[best.get(f["osv"], ("module", ""))[0]]:
                best[f["osv"]] = (level, frame.get("module", ""))
    sev = {"called": "high", "imported": "medium", "module": "low"}
    for vid, (level, module) in best.items():
        yield Finding(vid, module, sev[level], osv.get(vid, {}).get("summary", ""))


def read_gosec(text: str):
    """gosec -fmt json. HIGH severity fails unless gosec itself is unsure
    (LOW confidence: its secret-looking-string heuristic, G101, mostly)."""
    for issue in json.loads(text).get("Issues") or []:
        sev = issue["severity"].lower()
        if sev == "high" and issue["confidence"].upper() == "LOW":
            sev = "medium"
        path = issue["file"].split("/backend/", 1)[-1]
        yield Finding(issue["rule_id"], f"{path}:{issue['line']}", sev, issue["details"])


def read_gitleaks(text: str):
    """gitleaks -f json: every leak fails."""
    for leak in json.loads(text or "[]") or []:
        yield Finding(leak["RuleID"], f"{leak['File']}:{leak['StartLine']}", "high", leak.get("Description", ""))


def read_npm_audit(text: str, project: str = ""):
    """npm audit --json: one finding per advisory (GHSA id) of a package."""
    for name, v in (json.loads(text).get("vulnerabilities") or {}).items():
        for via in v.get("via", []):
            if not isinstance(via, dict):
                continue  # names the package the advisory came through
            ghsa = via.get("url", "").rsplit("/", 1)[-1] or name
            yield Finding(ghsa, f"{project}:{name}" if project else name, via.get("severity", v["severity"]).lower(), via.get("title", ""))


def read_trivy(text: str):
    """trivy --format json (image, fs or config). A vulnerability fails when
    Critical or High and a fixed version exists; a misconfiguration when
    Critical or High."""
    for r in json.loads(text).get("Results") or []:
        target = r.get("Target", "")
        for v in r.get("Vulnerabilities") or []:
            sev = v["Severity"].lower()
            if sev in ("critical", "high") and not v.get("FixedVersion"):
                sev = "medium"  # no fix to take yet: reported, not failing
            yield Finding(v["VulnerabilityID"], f"{target}:{v.get('PkgName', '')}", sev, v.get("Title", ""))
        for m in r.get("Misconfigurations") or []:
            if m.get("Status") == "FAIL":
                yield Finding(m["ID"], target, m["Severity"].lower(), m.get("Title", ""))


READERS = {"govulncheck": read_govulncheck, "gosec": read_gosec, "gitleaks": read_gitleaks,
           "npm-audit": read_npm_audit, "trivy": read_trivy}


def check(tool: str, findings, allow: list[Entry], today: dt.date, out=sys.stdout) -> bool:
    """Prints the findings and returns whether the run passes."""
    failing, excused, reported = [], [], []
    for f in sorted(set(findings), key=lambda f: (f.severity, f.id, f.path)):
        if any(e.excuses(tool, f, today) for e in allow):
            excused.append(f)
        elif f.blocking:
            failing.append(f)
        else:
            reported.append(f)
    for label, group in (("FAIL", failing), ("allowed", excused), ("report", reported)):
        for f in group:
            print(f"{label:8} {f.severity:8} {f.id}  {f.path}  {f.title[:100]}", file=out)
    for e in allow:
        if e.tool == tool and today > e.expires:
            print(f"expired  allowlist entry {e.id} ({e.expires}): it no longer excuses anything", file=out)
    print(f"{tool}: {len(failing)} failing, {len(excused)} allowed, {len(reported)} reported", file=out)
    return not failing


def main(argv=None) -> int:
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("tool", choices=TOOLS)
    ap.add_argument("report", type=Path)
    ap.add_argument("--allowlist", type=Path, default=Path(__file__).resolve().parents[2] / "security" / "allowlist.json")
    ap.add_argument("--project", default="", help="npm-audit: the project the report is of")
    ap.add_argument("--today", type=dt.date.fromisoformat, default=dt.date.today())
    a = ap.parse_args(argv)
    try:
        allow = load_allowlist(a.allowlist)
    except (AllowlistError, ValueError, re.error) as err:
        print(f"security/allowlist.json: {err}", file=sys.stderr)
        return 2
    text = a.report.read_text(encoding="utf-8")
    findings = read_npm_audit(text, a.project) if a.tool == "npm-audit" else READERS[a.tool](text)
    return 0 if check(a.tool, findings, allow, a.today) else 1


if __name__ == "__main__":
    sys.exit(main())
