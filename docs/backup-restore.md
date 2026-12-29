# Backup and restore

A CommerceOS server keeps its data in four places. Back up all four: a restore needs every one of them.

| What | Where | Why it matters |
|---|---|---|
| The database | Postgres, database `POSTGRES_DB` (default `commerceos`) | Every record: orders, stock, invoices, the books |
| Product images | MinIO bucket `S3_BUCKET` (default `product-media`) | Pictures of products, the storefront's images |
| Private documents | MinIO bucket `S3_PRIVATE_BUCKET` (default `commerceos-documents`) | Purchase invoices, receipts, payout proofs |
| The deploy folder's `.env` | `/var/www/commerceos/.env` | Above all `INTEGRATIONS_ENCRYPTION_SECRET` |

`INTEGRATIONS_ENCRYPTION_SECRET` encrypts the stored keys of every connection (WooCommerce, Bol, MyParcel, PostNL, banks, AI providers). A database restored without the same secret still works, but every connection has to be set up again. Keep a copy of `.env` somewhere other than the server, such as a password manager.

NATS (the `nats_data` volume) needs no backup. Events wait in the database's outbox until they are published, and every consumer skips an event it already handled.

## Back up

Run these from the deploy folder, `/var/www/commerceos`, as a user in the `docker` group. Replace `commerceos` with your `POSTGRES_USER` and `POSTGRES_DB` if you changed them.

1. **Database**, in Postgres's custom format (compressed, restorable table by table):
   ```bash
   docker exec postgres pg_dump -U commerceos -Fc commerceos > commerceos-$(date +%F).dump
   ```
2. **Both buckets**, with the MinIO client (`mc`), here with an alias `backup` pointing at your MinIO:
   ```bash
   mc mirror --overwrite backup/product-media ./product-media
   mc mirror --overwrite backup/commerceos-documents ./commerceos-documents
   ```
3. **`.env`**: copy it once, and again whenever you change it.

Copy the results off the server. Run steps 1 and 2 every day, for example from cron, and keep several days.

A backup taken while the shop runs is consistent for the database (`pg_dump` reads one snapshot). A file added between the dump and the mirror is in the bucket but not yet in the database, which does no harm.

## Restore

To the same server, or to a new one set up as in [Deployment](deploy.md).

1. **Stop the app** so nothing writes during the restore:
   ```bash
   cd /var/www/commerceos
   docker compose stop backend relay scheduler webhook-processor webhook-forwarder
   ```
2. **On a new Postgres server only:** create the app role first. A dump does not hold roles, and the migration that makes it has already run in the dump. Use the `APP_DB_PASSWORD` from `.env`:
   ```bash
   docker exec -i postgres psql -U commerceos -d postgres -c "CREATE ROLE commerceos_app LOGIN NOSUPERUSER NOBYPASSRLS PASSWORD 'the-app-password'"
   ```
3. **Database:** restore it. `--clean` removes what is there first:
   ```bash
   docker exec -i postgres pg_restore -U commerceos -d commerceos --clean --if-exists < commerceos-2026-12-28.dump
   ```
4. **Buckets:** mirror them back:
   ```bash
   mc mirror --overwrite ./product-media backup/product-media
   mc mirror --overwrite ./commerceos-documents backup/commerceos-documents
   ```
5. **`.env`:** put back the one from the backup, with the same `INTEGRATIONS_ENCRYPTION_SECRET`.
6. **Start again** with the version that made the backup, or a later one: `./deploy.sh <version>`. `migrate` runs first, applies any newer migrations and sets the app role's password.

Then sign in and check a few recent orders, an invoice's PDF and a product image.

## Test your backup

A backup that was never restored is a guess. Restore one to a test server now and then, and check it as in the last step.
