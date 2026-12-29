# Security policy

Please report vulnerabilities privately through GitHub: open the repository's **Security** tab and choose **Report a vulnerability** (GitHub security advisories). Don't open a public issue for a security problem.

Include what is affected, how to reproduce it, and the impact you expect. You will get an answer as soon as possible, and a fix is released before the details are made public.

Only the latest release is supported with security fixes.

## Automated checks

CI runs these on every pull request and every push to master. Each fails the build on a Critical or High finding, unless an entry of [`security/allowlist.json`](security/allowlist.json) excuses it. Medium and lower findings are listed in the job log but do not fail it. The reports are kept as artifacts of the run (`security-reports`, `image-scan-<image>`).

| Check | Tool | Run it locally | Fails on |
|---|---|---|---|
| Vulnerable dependencies | govulncheck (backend), `npm audit --omit=dev` (frontend, storefront, docs-site) | `make vuln` | a vulnerability the code calls; a high or critical npm advisory |
| Static analysis | gosec (backend) | `make sast` | a High finding, unless gosec rates its own confidence Low |
| Secrets | gitleaks | `make secrets` | any leak in any commit of the history, or in what could be committed next (changed or new files) |
| Images and Dockerfiles | Trivy | `make image-scan` | a Critical or High vulnerability with a fixed version; a Critical or High Dockerfile misconfiguration |

`make security` runs them all. The first run installs the pinned versions of the scanners into `.tools/bin`. The versions are listed in `scripts/security/versions.env`. `make image-scan` never builds an image. It scans the `commerceos-*:ci` images if they exist, or the ones you name: `make image-scan IMAGES="commerceos-backend:latest"`.

gitleaks prints redacted findings, and the checker prints only a rule, a file and a line, so no secret reaches a log or a report.

A weekly run (`.github/workflows/security-weekly.yml`, Mondays, or by hand from the Actions tab) catches advisories published since the last push. It runs the same checks on master, and rebuilds every image without the layer cache, so the newest fixes in each base image are in, then scans it. The fresh layers go back to the build cache, so the next release is built with them. A failure shows as a failed run, and GitHub mails the repository's watchers. The findings stay in that run's log and artifacts, and are never posted in a public issue.

### Exceptions

A finding that is not a real problem, or has no fix yet, gets an entry in `security/allowlist.json` with:

- `tool` and `id`: the scanner and its advisory, rule or check id;
- `path` (optional): a regular expression the finding's file or package must match;
- `reason`: why it is safe, or what is waited for;
- `expires`: the date the entry stops working.

An expired entry excuses nothing, so the build fails until the finding is fixed or the entry is renewed with a reason. For gosec, a single line can also be excused with `// #nosec <rule> -- <reason>`. `make security-test` tests the checker and reads the allowlist.

### Scan of the whole history

The first gitleaks scan of every commit (December 2026) found no real secret. Every finding was one of these:

- OpenAPI specs embedded in generated code;
- made-up keys in tests;
- the e2e stack's throwaway secrets;
- the published demo key from Revolut's signing guide.

Nothing needed rotating. These are excused by path in the allowlist.

### Known open items

- The backend and admin frontend images run as root (Trivy DS-0002, allowlisted until 2027-03-31). Running them as another user needs a deploy change of its own: the production volumes' ownership, and nginx on another port.
- The Ollama advisories have no fixed version (allowlisted until 2027-03-31). CommerceOS only uses Ollama's API client.
- Trivy does not check Docker Compose files, so the compose files are not scanned.
