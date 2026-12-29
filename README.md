# CommerceOS

CommerceOS is a back office for a multi-channel shop. Orders from WooCommerce, Bol, the built-in storefront, a POS app and WhatsApp land in one place, next to stock, buying, fulfilment, invoicing and bookkeeping.

## Modules

Every module can be switched on or off per shop under **Settings ▸ Company ▸ Modules**; each module says what it needs and what needs it.

- **Sales:** customers, quotes with online signing, sales orders, invoices and credit notes, recurring invoices, document layouts, PDFs and email.
- **Channels:** WooCommerce, Bol, the hosted storefront (with a theme editor), POS and WhatsApp, with stock and price sync.
- **Warehouse:** stock per lot with expiry dates, picking and packing, receiving, stock counts, shipping labels (PostNL, MyParcel).
- **Buying:** suppliers, purchase orders, a purchase planner.
- **Financial:** incoming invoices and receipts (OCR and email-in), bank accounts with statement import, matching and live connections (Enable Banking, Revolut Business), supplier payment batches (SEPA), a double-entry journal with automatic posting, periods and locking, the Dutch VAT return, EU sales listing and OSS, fixed assets, stock valuation, reports and the XAF audit file.
- **Marketing:** promotions, coupons, newsletters, reviews.

## Stack

- **Backend:** Go (Gin, GORM), PostgreSQL with row-level security per tenant, goose migrations, NATS with an outbox for events, OpenAPI contracts generated with oapi-codegen.
- **Admin frontend:** React, TypeScript, Tailwind, i18next (English, Dutch, Brazilian Portuguese).
- **Storefront:** a separate server-rendered React app in `storefront/`.
- **OCR:** a Go service with Tesseract and Poppler (`backend/cmd/ocrd`) plus a RapidOCR sidecar (`ocr-rapid/`).
- **Sign-in:** an external identity server ("lm2") issues the JWTs; CommerceOS validates them.

More detail: [docs/PROJECT_OVERVIEW.md](docs/PROJECT_OVERVIEW.md). Domain events: [docs/events.md](docs/events.md).

## Running locally

Requirements: Docker with Compose, and these already running on the host:

- PostgreSQL on the external Docker network `database`;
- MinIO (or another S3 store) on the external network `minio`;
- Traefik on the external network `traefik-public` for the `*.dev.localhost` routes;
- the lm2 identity server, sharing `JWT_SECRET` with CommerceOS.

```bash
cp .env.example .env        # then fill in the secrets and URLs
docker compose build
docker compose run --rm migrate
docker compose up -d
```

The admin runs at `https://commerceos.dev.localhost` and the API at `https://api-commerceos.dev.localhost/api/v1` (see `.env.example`).

An optional demo storefront theme can be created with `npm run seed:demo` in `storefront/` (see `storefront/scripts/seed-demo.ts`).

## Configuration

Environment variables hold infrastructure only: the database, NATS, storage, base URLs, the JWT secret and the encryption secret for stored credentials. Everything else is configured per shop in the admin UI: modules, integrations, email, bank connections, lookups (VIES, KVK), AI, document layouts and workflows. Optional external services are off until a shop switches them on, and their keys are stored encrypted and never returned by the API.

Setting up a shop, step by step: [docs/configuration.md](docs/configuration.md). Bank accounts, payouts and balances: [docs/bank-and-payouts.md](docs/bank-and-payouts.md).

Production deployment: [docs/deploy.md](docs/deploy.md).

## Tests

```bash
# backend
cd backend && go vet ./... && go test ./...
cd backend && go test -tags integration -timeout 30m ./...   # needs Docker (testcontainers)

# admin frontend
cd frontend && npm ci && npm run i18n:check && npx vitest run && npm run build
cd frontend && npx playwright test               # e2e against a running local stack

# storefront
cd storefront && npm ci && npm run i18n:check && npx vitest run && npm run build

# privacy guard (also runs in CI)
scripts/privacy-check.sh

# security checks (also run in CI; see SECURITY.md)
make vuln sast secrets image-scan
```

### End-to-end tests on a throwaway shop

Most e2e specs read the local dev shop (`E2E_TENANT_ID`) and put back what they change. Specs that post to the books, which can't be undone, run in a throwaway test shop instead, for example `bookkeeping-flow.e2e.ts`, which runs a whole year on screen: chart of accounts, invoice, purchase, bank import and matching, stock in the books, VAT return, year close and reports.

- `backend/cmd/e2etenant create` makes the shop: a settings row marked `is_test`. Only the database owner can set that flag (a trigger refuses any other session), so the API can never make or unmark a test shop.
- `backend/cmd/purgetenant <tenant-id>` deletes every row of a test shop in every table with a `tenant_id` column, its outbox messages and its stored files. It refuses any shop not marked `is_test`. `-dry-run` only counts.
- Both read the owner's connection string from `OWNER_DB_DSN` and run inside the backend container, where the stored files live. Playwright calls them through `docker exec` (`frontend/e2e/test-shop.ts`), builds the connection string from the repo `.env` (`POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB`) unless `E2E_OWNER_DSN` is set, and purges the shop after the spec, also when it fails. A global teardown sweeps any shop a crashed run left behind.

```bash
export E2E_JWT_SECRET="$(docker exec commerceos-backend-1 printenv JWT_SECRET)"
export E2E_TENANT_ID=<the dev shop id>   # the shared fixtures need it; this spec does not touch it
cd frontend && npx playwright test bookkeeping-flow --workers=1
```

The whole suite can also run in one throwaway shop, leaving the dev shop alone: set `E2E_TEST_SHOP=1` and no `E2E_TENANT_ID`. `frontend/e2e/global-setup.ts` makes the shop, turns on every module but the assistant, sets a timezone, a company name and a warehouse, and global teardown purges it. Specs that need a Bol or WooCommerce connection, or orders from a sales channel, skip there.

```bash
export E2E_JWT_SECRET="$(docker exec commerceos-backend-1 printenv JWT_SECRET)"
cd frontend && E2E_TEST_SHOP=1 npx playwright test
```

The `E2E` workflow (`.github/workflows/e2e.yml`) runs it that way in GitHub Actions, nightly and by hand: it builds the stack from the commit and starts it with `docker-compose.e2e.yml`, which brings its own Postgres and publishes the API on `localhost:8080` instead of the shared Traefik, Postgres and MinIO of a dev machine. It does not block pull requests.

## Moneybird importer

CommerceOS can import an existing administration from Moneybird (Settings ▸ Data & import). CommerceOS is not affiliated with, endorsed by or connected to Moneybird B.V.; the importer only reads data from an administration the user connects with their own API token.

## Licence

CommerceOS is free software under the [GNU Affero General Public License v3.0 or later](LICENSE). Copyright (C) 2026 The CommerceOS authors; see [NOTICE](NOTICE).

Contributing: [CONTRIBUTING.md](CONTRIBUTING.md). Reporting a vulnerability: [SECURITY.md](SECURITY.md).
