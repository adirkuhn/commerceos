# Contributing

Thanks for helping. A few rules keep the code base consistent:

- **Tests first.** New behaviour starts with a failing test. Backend changes need unit tests and, where the database is involved, integration tests (`go test -tags integration`). UI changes need Vitest tests; user flows get a Playwright e2e test. A new spec goes into a group in `frontend/e2e/modules.json`, the map a pull request's e2e run picks its specs from (`python3 scripts/e2e/select_specs_test.py` checks it).
- **Clean architecture.** Domain rules live in `backend/domain`, use cases in `backend/application`, adapters (HTTP, database, external services) in `backend/infrastructure`. The domain imports nothing from the outer layers.
- **API first.** Every endpoint is described in its OpenAPI contract under `backend/api`; regenerate the code with oapi-codegen and keep it in the same commit.
- **No duplicated data.** Don't add columns that copy or can be derived from other data.
- **Events carry no personal data.** Ids, counts, dates and amounts only; run `go run ./cmd/eventcatalog` after adding one.
- **Texts in three languages.** Every user-facing text exists in English, Dutch and Brazilian Portuguese (`npm run i18n:check`).
- **Settings belong in the UI.** Environment variables are for infrastructure only.
- **No real personal or company data** in code, tests, fixtures, docs or commit messages. Use placeholders such as "Example Shop B.V.", `example.com`, NL91ABNA0417164300, KVK 12345678 and VAT NL123456782B01. `scripts/privacy-check.sh` runs in CI.

Open a pull request against the default branch with a short description of the change and how you tested it. By contributing you agree that your contribution is licensed under the AGPL-3.0-or-later.
