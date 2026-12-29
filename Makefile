# Security checks (#348). Each installs its pinned scanner into .tools/bin,
# writes its report to .security-reports/ and fails on Critical and High
# findings not excused in security/allowlist.json. See SECURITY.md.
.PHONY: security vuln sast secrets image-scan security-test

security: vuln sast secrets image-scan

vuln:
	scripts/security/vuln.sh

sast:
	scripts/security/sast.sh

secrets:
	scripts/security/secrets.sh

# make image-scan IMAGES="commerceos-backend:ci ..." scans those images.
image-scan:
	scripts/security/image-scan.sh $(IMAGES)

security-test:
	python3 scripts/security/check_test.py
