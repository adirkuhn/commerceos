# Troubleshooting

Symptom, likely cause, what to do. For balances that look wrong, see [Bank, payouts and balances](bank-and-payouts.md#5-when-a-balance-is-wrong).

## Signing in

| Symptom | Likely cause | What to do |
|---|---|---|
| After signing in at lm2 you come back signed out, or every page says you are not signed in | `JWT_SECRET` in `.env` is not lm2's `JWT_SECRET` | Set the same value on both and restart the backend |
| The sign-in button goes to the wrong page | `VITE_LM2_LOGIN_URL` or `VITE_LM2_CALLBACK_PATH` is wrong | Fix them in `.env` and restart the frontend |

## After a release

| Symptom | Likely cause | What to do |
|---|---|---|
| `deploy.sh` says the new version failed and the previous one runs again | A migration failed, or a service did not start | `docker compose logs migrate`, then `docker compose logs backend`. Fix the cause and release again |
| A service will not start with "is required" | A value in `.env` is missing | Compare `.env` with `deploy/prod/.env.example` of the release |

## Connections

| Symptom | Likely cause | What to do |
|---|---|---|
| Every connection asks for its keys again | `INTEGRATIONS_ENCRYPTION_SECRET` changed | Put the old value back from your backup ([Backup and restore](backup-restore.md)). Without it, connect each again |
| The webshop refuses CommerceOS (401 or 403) and stock or orders stop syncing | The key was revoked, or a firewall on the shop's server (such as CrowdSec) blocks the CommerceOS server | Check the key under **Integrations**. Ask the shop's host to allow the CommerceOS server's address. Updates that failed are sent again by a scheduled job once the shop answers |
| A webshop order is missing | The webhook did not arrive or failed | Look under **Webhooks** and **Sync History** |
| An order line has no product | Its SKU is not linked to a product | Link it under **Unmatched SKUs** |

## Background work

| Symptom | Likely cause | What to do |
|---|---|---|
| Something that should follow an action did not happen (a message, a stock update, a journal entry) | Its event failed after several tries | Open **Dead letters**, read the error, fix the cause and retry the event |
| A daily job did not run | It is switched off or failed | Look under **Scheduled Jobs** |

## Files and images

| Symptom | Likely cause | What to do |
|---|---|---|
| Product images do not show | `S3_PUBLIC_BASE_URL` is wrong, or the bucket does not allow public reads | Open an image URL in the browser to see which |
| Uploading a document fails | The private bucket is missing or `S3_PRIVATE_BUCKET` equals `S3_BUCKET` | Create the bucket and set its name in `.env` |
