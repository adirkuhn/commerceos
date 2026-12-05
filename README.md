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

Production deployment: [docs/deploy.md](docs/deploy.md).

## Tests

```bash
# backend
cd backend && go vet ./... && go test ./...
cd backend && go test -tags integration ./...   # needs Docker (testcontainers)

# admin frontend
cd frontend && npm ci && npm run i18n:check && npx vitest run && npm run build
cd frontend && npx playwright test               # e2e against a running local stack

# storefront
cd storefront && npm ci && npm run i18n:check && npx vitest run && npm run build

# privacy guard (also runs in CI)
scripts/privacy-check.sh
```

## Moneybird importer

CommerceOS can import an existing administration from Moneybird (Settings ▸ Data & import). CommerceOS is not affiliated with, endorsed by or connected to Moneybird B.V.; the importer only reads data from an administration the user connects with their own API token.

## Licence

CommerceOS is free software under the [GNU Affero General Public License v3.0 or later](LICENSE). Copyright (C) 2026 The CommerceOS authors; see [NOTICE](NOTICE).

Contributing: [CONTRIBUTING.md](CONTRIBUTING.md). Reporting a vulnerability: [SECURITY.md](SECURITY.md).
