#!/usr/bin/env python3
"""Tests of check.py (#348): python3 scripts/security/check_test.py"""
import datetime as dt
import io
import json
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import check  # noqa: E402

TODAY = dt.date(2026, 12, 29)


def entry(**kw):
    e = {"tool": "gosec", "id": "G402", "reason": "dev-only host, see the code", "expires": "2027-06-30"}
    e.update(kw)
    return e


def allowlist(*entries):
    f = tempfile.NamedTemporaryFile("w", suffix=".json", delete=False)
    json.dump({"entries": list(entries)}, f)
    f.close()
    return check.load_allowlist(Path(f.name))


def run(tool, findings, allow=()):
    out = io.StringIO()
    ok = check.check(tool, findings, list(allow), TODAY, out)
    return ok, out.getvalue()


class Rules(unittest.TestCase):
    def test_high_fails_medium_is_reported(self):
        ok, out = run("gosec", [check.Finding("G304", "a.go:1", "medium", "file inclusion")])
        self.assertTrue(ok)
        self.assertIn("report", out)
        ok, out = run("gosec", [check.Finding("G402", "a.go:1", "high", "tls")])
        self.assertFalse(ok)
        self.assertIn("FAIL", out)

    def test_an_entry_excuses_until_it_expires(self):
        f = check.Finding("G402", "infrastructure/x.go:46", "high", "tls")
        ok, _ = run("gosec", [f], allowlist(entry()))
        self.assertTrue(ok)
        ok, out = run("gosec", [f], allowlist(entry(expires="2026-12-01")))
        self.assertFalse(ok, "an expired entry excuses nothing")
        self.assertIn("expired", out)

    def test_an_entry_with_a_path_excuses_only_there(self):
        allow = allowlist(entry(tool="gitleaks", id="generic-api-key", path=r"\.gen\.go:"))
        ok, _ = run("gitleaks", [check.Finding("generic-api-key", "api/x.gen.go:9", "high", "")], allow)
        self.assertTrue(ok)
        ok, _ = run("gitleaks", [check.Finding("generic-api-key", "config.go:9", "high", "")], allow)
        self.assertFalse(ok)

    def test_an_entry_of_another_tool_excuses_nothing(self):
        ok, _ = run("trivy", [check.Finding("G402", "x", "high", "")], allowlist(entry()))
        self.assertFalse(ok)

    def test_entries_need_a_reason_and_an_expiry(self):
        for bad in (entry(reason=""), entry(expires="soon"), entry(tool="semgrep"), entry(id="")):
            with self.assertRaises(check.AllowlistError):
                allowlist(bad)


class Readers(unittest.TestCase):
    def test_govulncheck_called_is_high(self):
        stream = "\n".join(json.dumps(o) for o in [
            {"osv": {"id": "GO-1", "summary": "bad"}},
            {"finding": {"osv": "GO-1", "trace": [{"module": "m", "package": "m/p", "function": "F"}]}},
            {"osv": {"id": "GO-2", "summary": "meh"}},
            {"finding": {"osv": "GO-2", "trace": [{"module": "n"}]}},
        ])
        got = {f.id: f.severity for f in check.read_govulncheck(stream)}
        self.assertEqual({"GO-1": "high", "GO-2": "low"}, got)

    def test_gosec_low_confidence_high_is_reported(self):
        rep = {"Issues": [
            {"rule_id": "G101", "severity": "HIGH", "confidence": "LOW", "file": "/w/backend/a.go", "line": "3", "details": "creds"},
            {"rule_id": "G402", "severity": "HIGH", "confidence": "HIGH", "file": "/w/backend/b.go", "line": "4", "details": "tls"},
        ]}
        got = {f.id: (f.severity, f.path) for f in check.read_gosec(json.dumps(rep))}
        self.assertEqual({"G101": ("medium", "a.go:3"), "G402": ("high", "b.go:4")}, got)

    def test_gitleaks_never_prints_the_secret(self):
        rep = [{"RuleID": "generic-api-key", "File": "a.go", "StartLine": 2, "Secret": "s3cr3t-value", "Match": "key=s3cr3t-value"}]
        ok, out = run("gitleaks", check.read_gitleaks(json.dumps(rep)))
        self.assertFalse(ok)
        self.assertNotIn("s3cr3t", out)
        self.assertEqual([], list(check.read_gitleaks("")))

    def test_npm_audit_one_finding_per_advisory(self):
        rep = {"vulnerabilities": {
            "react-router": {"severity": "high", "via": [
                {"url": "https://github.com/advisories/GHSA-aaaa", "severity": "high", "title": "DoS"},
                {"url": "https://github.com/advisories/GHSA-bbbb", "severity": "moderate", "title": "x"}]},
            "react-router-dom": {"severity": "high", "via": ["react-router"]},
        }}
        got = {(f.id, f.path, f.severity) for f in check.read_npm_audit(json.dumps(rep), "frontend")}
        self.assertEqual({("GHSA-aaaa", "frontend:react-router", "high"), ("GHSA-bbbb", "frontend:react-router", "moderate")}, got)

    def test_trivy_high_without_a_fix_is_reported(self):
        rep = {"Results": [{"Target": "img (alpine)", "Vulnerabilities": [
            {"VulnerabilityID": "CVE-1", "Severity": "HIGH", "FixedVersion": "1.2", "PkgName": "openssl"},
            {"VulnerabilityID": "CVE-2", "Severity": "CRITICAL", "FixedVersion": "", "PkgName": "zlib"}],
            "Misconfigurations": [{"ID": "DS-0002", "Severity": "HIGH", "Status": "FAIL"},
                                  {"ID": "DS-0026", "Severity": "LOW", "Status": "FAIL"},
                                  {"ID": "DS-0001", "Severity": "HIGH", "Status": "PASS"}]}]}
        got = {f.id: f.severity for f in check.read_trivy(json.dumps(rep))}
        self.assertEqual({"CVE-1": "high", "CVE-2": "medium", "DS-0002": "high", "DS-0026": "low"}, got)


class Repository(unittest.TestCase):
    def allow(self):
        return check.load_allowlist(Path(__file__).resolve().parents[2] / "security" / "allowlist.json")

    def test_the_allowlist_reads(self):
        self.assertTrue(self.allow())

    def test_made_up_test_secrets_are_allowed_but_not_real_code(self):
        allow = self.allow()
        for path in ("backend/x/y_test.go:3", "frontend/src/a/__tests__/b.test.tsx:9",
                     "mobile/shared/src/commonTest/kotlin/A.kt:36", "storefront-frontend/e2e/c.spec.ts:21"):
            self.assertTrue(run("gitleaks", [check.Finding("generic-api-key", path, "high", "")], allow)[0], path)
        for path in ("backend/internal/config/config.go:3", "frontend/src/api.ts:9", ".env:1"):
            self.assertFalse(run("gitleaks", [check.Finding("generic-api-key", path, "high", "")], allow)[0], path)


if __name__ == "__main__":
    unittest.main()
