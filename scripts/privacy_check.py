#!/usr/bin/env python3
"""Fails when tracked files contain known private data.

The denylist in scripts/privacy-denylist.txt holds only salted SHA-256
hashes of normalised tokens (single words and runs of up to three words),
so the guard itself leaks nothing. Text is normalised before hashing:
accents removed, lower-cased, split on anything that is not a letter or a
digit. Two generic checks run as well: IBANs with a valid checksum that are
not on the allowlist, and addresses at free-mail providers that are not on
the allowlist.

Usage:
  scripts/privacy-check.sh                 check every tracked file
  scripts/privacy-check.sh --root DIR      check every file under DIR (tests)
  scripts/privacy-check.sh --hash "text"   print the hashes to add for a term
"""
from __future__ import annotations

import argparse
import hashlib
import os
import re
import subprocess
import sys
import unicodedata

HERE = os.path.dirname(os.path.abspath(__file__))
# Overridable so the guard's own test can use a list of made-up terms.
DENYLIST = os.environ.get("PRIVACY_DENYLIST", os.path.join(HERE, "privacy-denylist.txt"))
ALLOWLIST = os.environ.get("PRIVACY_ALLOWLIST", os.path.join(HERE, "privacy-allowlist.txt"))
MAX_NGRAM = 3
MAX_BYTES = 2_000_000

# Files that are generated or vendored and can't be fixed by hand.
SKIP_SUFFIXES = (".sum", "package-lock.json", ".gen.go", ".gen.d.ts")
SKIP_FILES = {"scripts/privacy-denylist.txt", "scripts/privacy-allowlist.txt"}

IBAN_RE = re.compile(r"\b([A-Z]{2}\d{2}(?: ?[A-Z0-9]{4}){2,7}(?: ?[A-Z0-9]{1,3})?)\b")
FREEMAIL_RE = re.compile(
    r"[A-Za-z0-9._%+-]+@(?:gmail|googlemail|hotmail|outlook|live|yahoo|icloud|me|proton|protonmail)\.(?:com|nl|me)\b",
    re.IGNORECASE,
)
WORD_RE = re.compile(r"[a-z0-9]+")


def normalise(text: str) -> list[str]:
    if not text.isascii():
        text = unicodedata.normalize("NFKD", text)
        text = "".join(c for c in text if not unicodedata.combining(c))
    return WORD_RE.findall(text.lower())


def read_list(path: str) -> tuple[str, set[str]]:
    salt, entries = "", set()
    with open(path, encoding="utf-8") as fh:
        for raw in fh:
            line = raw.strip()
            if not line or line.startswith("#"):
                continue
            if line.startswith("salt:"):
                salt = line[len("salt:"):].strip()
                continue
            entries.add(line)
    return salt, entries


def digest(salt: str, token: str) -> str:
    return hashlib.sha256((salt + token).encode("utf-8")).hexdigest()


def ngrams(words: list[str]):
    for i in range(len(words)):
        for n in range(1, MAX_NGRAM + 1):
            if i + n > len(words):
                break
            yield i, " ".join(words[i:i + n])


def gram_set(words: list[str]) -> set[str]:
    grams = set(words)
    for n in range(2, MAX_NGRAM + 1):
        grams.update(map(" ".join, zip(*(words[i:] for i in range(n)))))
    return grams


def iban_valid(iban: str) -> bool:
    compact = iban.replace(" ", "")
    if len(compact) < 15 or len(compact) > 34:
        return False
    moved = compact[4:] + compact[:4]
    digits = "".join(str(int(c, 36)) for c in moved)
    return int(digits) % 97 == 1


def tracked_files(root: str | None) -> list[str]:
    if root:
        out = []
        for base, _, files in os.walk(root):
            out += [os.path.relpath(os.path.join(base, f), root) for f in files]
        return out
    res = subprocess.run(["git", "ls-files", "-z"], capture_output=True, check=True)
    return [p for p in res.stdout.decode("utf-8").split("\0") if p]


def check(root: str | None) -> int:
    salt, denied = read_list(DENYLIST)
    _, allowed = read_list(ALLOWLIST)
    allowed_compact = {a.replace(" ", "").lower() for a in allowed}
    base = root or os.getcwd()
    findings = []
    checked: set[str] = set()
    bad: set[str] = set()

    def denied_in(grams: set[str]) -> set[str]:
        new = grams - checked
        bad.update(tok for tok in new if digest(salt, tok) in denied)
        checked.update(new)
        return grams & bad

    def is_denied(token: str) -> bool:
        return bool(denied_in({token}))

    for rel in tracked_files(root):
        if rel in SKIP_FILES or rel.endswith(SKIP_SUFFIXES):
            continue
        path = os.path.join(base, rel)
        try:
            if os.path.getsize(path) > MAX_BYTES:
                continue
            data = open(path, "rb").read()
        except OSError:
            continue
        if b"\0" in data[:8000]:
            continue  # binary
        text = data.decode("utf-8", errors="ignore")
        # Whole file first (fast); line numbers only for what is found.
        if denied_in(gram_set(normalise(text))):
            for lineno, line in enumerate(text.splitlines(), 1):
                hit = next((tok for _, tok in ngrams(normalise(line)) if is_denied(tok)), None)
                if hit is not None:
                    findings.append((rel, lineno, "private term (" + str(len(hit.split())) + " word(s))"))
        line_of = lambda pos: text.count("\n", 0, pos) + 1
        for m in IBAN_RE.finditer(text):
            iban = m.group(1)
            if iban_valid(iban) and iban.replace(" ", "").lower() not in allowed_compact:
                findings.append((rel, line_of(m.start()), "IBAN not on the allowlist"))
        for m in FREEMAIL_RE.finditer(text):
            if m.group(0).lower() not in allowed_compact:
                findings.append((rel, line_of(m.start()), "free-mail address not on the allowlist"))
    for rel, lineno, why in findings:
        print(f"{rel}:{lineno}: {why}")
    if findings:
        print(f"\nprivacy check failed: {len(findings)} finding(s). Replace them with placeholders "
              "(see CONTRIBUTING.md), or add a public example to scripts/privacy-allowlist.txt.")
        return 1
    print("privacy check passed")
    return 0


def main() -> int:
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("--root", help="check every file under this directory instead of git's tracked files")
    parser.add_argument("--hash", help="print the denylist lines for this term")
    args = parser.parse_args()
    if args.hash is not None:
        salt, _ = read_list(DENYLIST)
        words = normalise(args.hash)
        if not words or len(words) > MAX_NGRAM:
            print(f"a term must be 1 to {MAX_NGRAM} words after normalising", file=sys.stderr)
            return 2
        print(digest(salt, " ".join(words)))
        return 0
    return check(args.root)


if __name__ == "__main__":
    sys.exit(main())
