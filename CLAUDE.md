# CommerceOS — Claude Rules

> **READ FIRST.** These rules are mandatory. Before implementing any feature or fix, run the Pre-Implementation Checklist at the bottom. No exceptions.

---

## Tech Stack

| Layer | Technology |
|---|---|
| Backend language | Go |
| HTTP router | Gin |
| ORM | GORM |
| Database | PostgreSQL 16 |
| DB migrations | goose (single-file Up/Down SQL) — **no GORM AutoMigrate ever** |
| Frontend | React + TypeScript |
| Testing | Go: testify + httptest; Frontend: Vitest + Testing Library; E2E: Playwright |
| Config loader | joho/godotenv (load .env) + plain `os.Getenv` — no struct-tag magic |
| Auth | JWT HS256 from external server **lm2** — validated in `infrastructure/middleware/auth.go` |
| JWT package | golang-jwt/jwt/v5 |
| Message broker | NATS JetStream |
| Event delivery | Transactional Outbox pattern |

---

## Architecture — DDD + Hexagonal

```
domain/          ← entities, value objects, domain events, repository interfaces (ports), event ports
application/     ← use cases (one file per use case), DTOs, service interfaces
infrastructure/  ← adapters: GORM repos, Gin handlers, NATS publishers/consumers, third-party clients
internal/        ← shared plumbing (config, tenant, txctx) — imported by infra, never by domain
```

**Rules:**
- `domain/` must have **zero** imports from `infrastructure/`, `application/`, or `internal/`.
- Repository interfaces in `domain/` accept only `context.Context` — never `*gorm.DB`.
- Transaction is passed via context using `internal/txctx`. Infrastructure repos call `txctx.FromContext(ctx)` to retrieve it. If absent, they return an error (caller violated the transaction rule).
- Use cases receive ports (interfaces), never concrete adapters.
- Gin handlers are thin: parse request → call use case → map to response. No business logic inside handlers.
- GORM models live in `infrastructure/`. Domain entities are separate structs.
- Cross-domain calls go through use cases, never directly to another domain's repository.

---

## SOLID

- **S** — One reason to change per type/file. Split if a struct has 2+ unrelated responsibilities.
- **O** — Extend via new types / strategy pattern. Do not add `if type == X` branches.
- **L** — Subtypes must honour parent contracts. No panic/return-nothing where interface says return error.
- **I** — Define small, focused interfaces at point of use. No "God interface" with 10+ methods.
- **D** — All dependencies injected via constructor. No `new(ConcreteType)` inside business logic.

---

## Database Rules

### No AutoMigrate
Never call `db.AutoMigrate()`. All schema changes live in versioned migration files.

### Index migrations
A plain `CREATE INDEX` on an existing table locks the table against writes while the index builds. A new migration that adds an index to a table it does not create itself builds the index concurrently, outside a transaction, and puts that index in a migration of its own:

```sql
-- +goose NO TRANSACTION
-- +goose Up
CREATE INDEX CONCURRENTLY IF NOT EXISTS orders_x_idx ON orders (tenant_id, x);

-- +goose Down
DROP INDEX CONCURRENTLY IF EXISTS orders_x_idx;
```

If a concurrent build fails, it leaves an INVALID index behind, and `IF NOT EXISTS` will then skip it. Drop that index before you run the migration again. An index on a table the same migration creates needs none of this. A `UNIQUE` or `PRIMARY KEY` constraint added with `ALTER TABLE … ADD CONSTRAINT` builds an index too, in place and with the same lock. On an existing table, build the unique index concurrently in its own migration as above, then add the constraint over it in the next migration (this takes only a short lock; Postgres renames the index to the constraint's name):

```sql
-- 1st migration, NO TRANSACTION as above:
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS orders_x_key ON orders (tenant_id, x);
-- 2nd migration:
ALTER TABLE orders ADD CONSTRAINT orders_x_key UNIQUE USING INDEX orders_x_key;
```

Constraints written inside `CREATE TABLE` are on a new, empty table and need none of this. `backend/infrastructure/db/migration_index_test.go` enforces these rules for every migration except the numbered ones and a closed list of older ones that broke them before they were checked. Those are never rewritten, and the list is never added to.

### Multi-tenancy via PostgreSQL Row Level Security (RLS)

Every tenant-scoped table has a `tenant_id UUID NOT NULL` column with an RLS policy:

```sql
USING (current_setting('app.current_tenant', true) = 'bypass_rls'
    OR tenant_id = NULLIF(current_setting('app.current_tenant', true), 'bypass_rls')::uuid)
```

The `NULLIF` matters: casting the literal string `'bypass_rls'` straight to `::uuid` throws (`invalid input syntax for type uuid`) once RLS is actually enforced — Postgres does not guarantee the `OR` short-circuits before the right-hand cast runs. `NULLIF(...)` evaluates to `NULL` instead of the sentinel string when it matches, and `NULL::uuid` is a valid no-op cast, so the comparison is `NULL` (not an error) while the already-true left side still makes the whole expression `true`.

RLS is only enforced at all because of two more things every table needs, added in `020_app_role_and_force_rls.sql`:
- `ALTER TABLE <table> FORCE ROW LEVEL SECURITY;` — without `FORCE`, RLS does not apply to the table's owner.
- The app must connect as `commerceos_app`, a dedicated `NOSUPERUSER NOBYPASSRLS` role — **not** `POSTGRES_USER`/`commerceos`. Postgres superusers and any `BYPASSRLS` role ignore RLS policies unconditionally, `FORCE` or not. `commerceos` stays superuser and is used only for migrations (`GOOSE_DBSTRING`); `commerceos_app` is what `DB_DSN` (backend/relay/scheduler) must point at.

**All DB access (reads and writes) must go through `tenant.WithTenant`:**

```go
err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
    return productRepo.Create(ctx, &product) // tx is inside ctx via txctx
})
```

`tenant.WithTenant` opens a transaction, runs `SET LOCAL app.current_tenant = ?`, embeds the `*gorm.DB` tx into ctx via `txctx.WithTx`, then calls `fn(ctx)`. Infrastructure repos extract the tx with `txctx.FromContext(ctx)`. The tenant ID comes from JWT claims propagated by the auth middleware. `super_admin` role sets `bypass_rls`.

Never query tenant-scoped tables with a bare `db` — always use `tenant.WithTenant`.

### All Writes Under Transaction (mandatory, no exceptions)

Every `INSERT`, `UPDATE`, `DELETE` — even single-row ops — must run inside a transaction. This is a hard rule independent of RLS.

`tenant.WithTenant` satisfies **both** rules simultaneously (it opens a transaction AND sets the tenant). Every write goes through it:

```go
err := tenant.WithTenant(ctx, db, func(ctx context.Context) error {
    if err := variantRepo.Create(ctx, &variant); err != nil {
        return err
    }
    // outbox enqueue extracts same tx from ctx — atomic with the write above
    return outboxRepo.Enqueue(ctx, subject, event.EventID, payload, event.OccurredAt)
})
```

**Forbidden patterns:**
```go
db.Create(&x)           // ❌ no transaction, no RLS
db.Save(&x)             // ❌
tx.Create(&x)           // ❌ only if tx came from outside tenant.WithTenant
```

### Repository pattern
Repositories accept `*gorm.DB` (or a `DBTX` interface) so the caller can pass a transaction.

```go
type OrderRepository interface {
    Create(ctx context.Context, tx *gorm.DB, order *domain.Order) error
}
```

---

## Event-Driven Architecture — NATS JetStream + Outbox

### Core Rules
- Domain events are **part of the domain layer**. Define them in `domain/events/`.
- Use cases raise domain events; they never call NATS directly.
- NATS publisher is an infrastructure adapter implementing a `domain.EventPublisher` port.
- Consumers live in `infrastructure/consumers/`. One consumer struct per event type.

### Outbox Pattern (mandatory for all state-changing use cases)
Publishing to NATS must be atomic with the DB write. Use the transactional outbox:

1. Inside the DB transaction, write the event to an `outbox` table (status = `pending`).
2. A background relay process reads `pending` rows and publishes to JetStream.
3. On successful publish, mark row `published`. On permanent failure, mark `failed`.

```go
// Inside a use case — tenant.WithTenant provides the transaction
err := tenant.WithTenant(ctx, db, func(tx *gorm.DB) error {
    if err := orderRepo.Create(ctx, tx, &order); err != nil {
        return err
    }
    return outboxRepo.Enqueue(ctx, tx, subject, event.EventID, payload, event.OccurredAt)
})
```

Never publish to NATS inside a transaction callback. Never publish without an outbox row.

### Event Schema
Every event must have:
```go
type OrderCreated struct {
    EventID   string    `json:"event_id"`   // UUID, for deduplication
    OccurredAt time.Time `json:"occurred_at"`
    // domain payload...
}
```

Subject naming: `{domain}.{entity}.{past-tense-verb}` — e.g., `procurement.purchase_order.created`. Full standard + catalog of every event: `docs/events.md` (generated: `go run ./cmd/eventcatalog` in backend/; a test fails when stale).

**Every state-changing action raises an event** — plain CRUD included. Register the action in `domain/events/actions_<domain>.go` and call `eventrecord.Record(ctx, outbox, events.X, id, ...)` inside the use case's `tenant.WithTenant` (updates pass `eventrecord.NewChanges().Set(field, before, after)`).

### Consumer Rules
- All consumers must be **idempotent** — duplicate delivery must produce no side effects.
- Use `EventID` to deduplicate (check a `processed_events` table before processing).
- Consumers must **ack only after** successful processing. On error: nack + requeue (JetStream handles retry).
- Consumer failures must not crash the process — log, increment metric, nack.
- No consumer calls another consumer directly. Only through new events or use cases.

### Testing Events
- Unit test: use case enqueues correct outbox row (mock outbox repo).
- Integration test: relay publishes outbox row to real NATS (testcontainers).
- Consumer test: given a NATS message, consumer produces correct DB state.

---

## Auth & RBAC

### Roles (from lm2 JWT claim `role`)
| Role | Access |
|---|---|
| `super_admin` | All tenants, all resources. Sets `bypass_rls`. |
| `customer_owner` | Full access to own tenant |
| `customer_admin` | Full access to own tenant (minus tenant management) |
| `customer_user` | Read-only by default; fine-grained rules grant extra access |

### JWT Claims structure (HS256, signed by lm2)
```go
type Claims struct {
    UserID   string `json:"user_id"`
    TenantID string `json:"tenant_id"` // empty for super_admin cross-tenant calls
    Role     string `json:"role"`
    Kind     string `json:"kind,omitempty"` // none for lm2's sign-in; "scanner" / "device" for sessions CommerceOS mints
    jwt.RegisteredClaims
}
```
`tenant.IsPersonalSignIn(ctx)` is true only for a token without `kind`; connecting a phone (`POST /iam/devices/authorizations`) requires it (403 `DEVICE_SIGNIN_REQUIRED`).

### Fine-grained RBAC
Rules are granted to groups (`iam_group_permissions`, users join groups). Rule format: `{system}.{resource}.{action}` — e.g. `pms.products.create`, `oms.invoices.send`.

### Write guard (one table for every route)
`middleware.RoleGuard` sits on the whole JWT-protected `/api/v1` and reads `backend/cmd/api/route_access.go`:
- Reads (GET/HEAD) are open to every role (a group may still add `RequireRole` for a restricted read).
- Every write is owner/admin/super_admin only by default. A `customer_user` passes when one of their groups holds the route's rule (#208: one kind of change on one kind of record), derived from the route by `RouteAccess.Rules`: system from the table's `Systems` (by first path segment); resource = the non-parameter segments after the namespace, each one followed by an id in singular (`/customers/:id/shipping-addresses/:addressId` → `customer_shipping_addresses`; `bulk` is skipped); action = `delete`/`update` by method, for POST `create` on a collection (a path also addressed as `path/:id…`, or a record's listed sub-collection), else the POST's last segment (`POST /invoices/:id/send` → `oms.invoices.send`). `Named` overrides a route's rule where the path tells it wrong; `ByParam` takes it from a path parameter (`/incoming-documents/bulk/:action`); `UseCaseRules` lists rules a use case checks itself; `Includes` lets a rule also allow the sub-steps of its action (#222: `pms.products.create` → the variant and SKU creates; the route then accepts its own rule or the including one, and the golden shows `(also …)`). A refusal is 403 `READ_ONLY_ROLE` with the route's own rule as detail.
- `cmd/api/testdata/route_rules.golden` is the rule of every write route: a change shows in review (`go test ./cmd/api -run TestRouteRulesGolden -update`). `TestRouteRulesNeverWiden` compares it with the frozen pre-#208 snapshot so no existing grant silently allows more.
- The Users page offers exactly these rules (`GET /iam/permission-rules`, the guard's catalogue); assigning any other is 422 `IAM_PERMISSION_UNKNOWN`.
- `Staff` lists the writes any role may make (scan, pick, pack, labels from packing, receiving, handover, marking notifications read, working quotes); `Read` lists POSTs that only read.
- Frontend: `useCanWrite(rule | rules)` (auth/useCanWrite.ts) hides an action from a `customer_user` unless they hold its rule(s). A button takes its rules from `auth/actionRules.json`, which also lists every write route its action calls; `TestEveryAdminActionIsCoveredByItsRules` (cmd/api) sends each as a `customer_user` holding just those rules, and the action's vitest (`test/actionWrites.ts`) fails on a call missing from the list.
- `route_access_test.go` walks every registered route: a new write route fails until classified; routes outside the JWT (webhooks, storefront, POS, public quote page, scanner claim, theme editor) must be listed in `publicWrites` with the reason.

### Auth middleware flow
1. `middleware.JWT` extracts + validates Bearer token → stores claims in gin context + propagates tenant to `context.Context`.
2. `middleware.RoleGuard` (on `/api/v1`) refuses writes the role may not make; `middleware.RequireRole(...)` restricts a whole group further.
3. Use case reads claims from context via `tenant.IDFromContext` / `tenant.IsSuperAdmin`.

---

## Error Handling

- No silent `_ = err` or empty `catch` blocks.
- Wrap errors with context: `fmt.Errorf("createOrder: %w", err)`.
- Define typed domain errors (`ErrOrderNotFound`, `ErrInsufficientStock`) — do not leak DB errors to HTTP layer.
- Gin handlers map domain errors to HTTP status codes in one place (error middleware).
- Frontend: all API errors surface in UI (toast / inline message). No swallowed promise rejections.

---

## API / Contract Design

- REST: `noun-plural/id` paths. `GET /orders`, `POST /orders`, `PATCH /orders/:id`.
- Versioned from day one: `/api/v1/...`.
- Request bodies validated with a DTO struct + binding tags (`binding:"required,email"`).
- Response envelopes consistent: `{ "data": ..., "error": null }` or `{ "data": null, "error": { "code": "...", "message": "..." } }`.
- No business IDs (auto-increment PKs) exposed in URLs. Use UUIDs.
- Pagination on all list endpoints: `limit` + `cursor` or `page`+`per_page`.

---

## Entities — Own URL + Events

Every entity (anything the user creates, opens or acts on — e.g. a courier payout, not only "big" records like orders) is a first-class record:

- **Own URL.** Each entity has its own route: a view page at a stable URL (e.g. `/couriers/:courierId/payouts/:payoutId`), plus an edit page/URL when it is editable. Lists link to it; refresh, Back and sharing the link must work. Never show an entity only inside a modal or an expandable row with no URL.
- **Own events.** Every state change of the entity raises its own domain event (`{domain}.{entity}.{past-tense-verb}`, registered in `domain/events/actions_<domain>.go`, recorded through the outbox) — created, updated, status changes, deleted/voided, attachments added/removed.
- **Hover card everywhere.** Every entity has a hover card (`EntityHoverCard`, a type in `entities/entityTypes.ts` + its summary): wherever an entity is shown — lists, tables, other entities' pages — hovering it shows its key facts and a link to open it. **Exception — never itself:** a list or page does not hover-card its own records (the Couriers list rows open the courier on click, so the courier name gets no card; a record's own page header neither). Cards are for the *other* entities shown there (the customer in an orders list, the courier on a payout). If a row is not clickable, give the record a plain link, no card.
- **Linked, not copied.** References to other entities (order, customer, supplier, courier, payout…) render as links to that entity's URL with its hover card (`EntityLink`), so the user can open whatever they are looking at.

## Testing Requirements

### Backend (Go)
- Unit tests for every use case (mock repos with interfaces).
- Integration tests for every repository (real PostgreSQL via testcontainers).
- Handler tests with `httptest` for every route (happy path + error cases).
- Coverage gate: **≥ 80%** on `domain/` and `application/`.

### Frontend (React + TypeScript)
- Unit tests for every hook and utility function (Vitest).
- Component tests for every form and complex UI component (Testing Library).
- No `any` type. TypeScript strict mode on.

### E2E (Playwright)
- Cover every critical user flow (checkout, auth, order management).
- Run against a real stack (Docker Compose).

---

## Third-Party Packages & External APIs

**STOP before adding any external package or integrating any third-party API.**

Ask the user:
1. Is there already a package approved for this?
2. Is there a specific vendor package required (e.g., WooCommerce, MyParcel, Revolut, Stripe, Shopify)?

Do not `go get` or `npm install` any new dependency without explicit user approval.

---

## Pre-Implementation Checklist

Run this before writing any code for a new feature or bug fix:

```
[ ] Architecture layer correct? (no domain → infra import)
[ ] All DB writes inside a transaction? (tenant.WithTenant satisfies this)
[ ] All DB access goes through tenant.WithTenant? (RLS + transaction in one)
[ ] New tenant-scoped table has tenant_id + RLS policy?
[ ] No AutoMigrate called?
[ ] New migration file created for schema changes (goose Up/Down)?
[ ] Errors wrapped + typed? No silent catch?
[ ] Dependencies injected (no new ConcreteType inside business logic)?
[ ] Request DTO validated?
[ ] API path follows REST + versioning conventions?
[ ] Route protected by middleware.JWT + middleware.RequireRole?
[ ] Use case unit tests written? (mock all repo interfaces, cover happy path + each error branch)
[ ] Repository integration tests written? (real PostgreSQL via testcontainers)
[ ] Handler tests written? (httptest, happy path + 401/403/422/404 error cases)
[ ] Frontend hook/utility unit tests written? (Vitest)
[ ] Frontend component tests written? (Testing Library, for every form + complex UI)
[ ] E2E tests written for user-facing flow? (Playwright, real Docker Compose stack)
[ ] Coverage ≥ 80% on domain/ and application/?
[ ] Any new external package → asked user first?
[ ] Any new third-party API (Stripe, Shopify, etc.) → asked user first?
[ ] New entity has its own URL (view page, edit page if editable), its own hover card type, and links to related entities via EntityLink?
[ ] Every state change of the entity raises its own event?
[ ] Domain event defined in domain/events/?
[ ] Use case writes outbox row inside same DB transaction (never direct NATS publish)?
[ ] Consumer is idempotent (deduplication via EventID)?
[ ] Event subject follows naming convention: {domain}.{entity}.{verb}?
[ ] Consumer tests planned?
```

If any box is unchecked, resolve it before implementation starts.
