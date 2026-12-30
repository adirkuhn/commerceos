# Deploying CommerceOS

Production runs images that CI builds and publishes. Nothing is built on the server.

```
git tag v1.2.3 ──► CI: tests ──► arm64 images ──► GHCR ──► approval ──► ssh deploy@server 1.2.3
                                                                          └─ deploy.sh: pull, migrate, start, wait
```

- **CI** (`.github/workflows/ci.yml`) runs on every push to `master`, every pull request and every `v*` tag:
  - backend: vet, generated-code check, unit tests and integration tests
  - admin frontend and storefront: i18n check, tests, type check and build
  - `deploy.sh` tests and a check that the production compose file is valid
- **Images:** only code that passed those checks gets built. CI builds `commerceos-backend`, `commerceos-frontend` and `commerceos-storefront` for `linux/arm64` (set the platforms in CI for your hosts). Pushes and tags publish them to `ghcr.io/<owner>/` (override with `COMMERCEOS_IMAGE_PREFIX`), tagged with the version (`1.2.3`, `1.2`), the branch (`master`) and the commit (`sha-…`).
- **Deploy** (`.github/workflows/deploy.yml`) runs for a release tag after the images are published. It waits for approval in the `production` environment, then connects over SSH with a key that can only run `deploy/prod/deploy.sh`.
- **`deploy.sh <version>`:**
  1. pulls the images
  2. records the version in `.env` and keeps the version it replaced
  3. starts the stack: `migrate` first, then the app services only if migrate succeeded
  4. waits until everything is up

  If the new version fails to start, the previous version is started again automatically.

## Releasing

```bash
git tag v1.2.3
git push origin v1.2.3
```

Then go to GitHub → Actions → the CI run → **Review deployments** → approve `production`.

## Rolling back

Any of these works:

- **GitHub:** Actions → **Deploy** → Run workflow → version `rollback`, to go back to the version the current one replaced. You can also enter any published release, e.g. `1.2.2`.
- **On the server:** `cd /var/www/commerceos && ./deploy.sh rollback`, or `./deploy.sh 1.2.2`.
- **Automatic:** a deploy whose new version fails to start puts the previous version back by itself and reports the deploy as failed.

A rollback starts from images already on the server if the registry can't be reached. Every deploy and rollback is logged in `.deploy-history`.

**Migrations are never rolled back.** The older image's `goose up` finds nothing to apply on the newer database and simply continues. So every migration must keep working with the previous release:

- add columns or tables; don't drop or rename them in the same release
- when something has to be dropped or renamed, stop using it in release N and remove it in release N+1

**The images run without root.** The backend programs run as user `10001`, and the admin frontend's nginx as `nginx`. Both still listen on port 80: Docker lets any user in a container bind it. Before the backend and the scheduler start, the one-shot `media-owner` service hands over to `10001` any stored file it does not own yet, such as files written by a release that ran as root. After the first run it finds nothing to change. Rolling back to such a release still works, because root reads every file.

## One-time setup

### GitHub

1. **Settings → Environments → New environment** `production`.
   - Required reviewers: yourself.
   - Deployment branches and tags: tags matching `v*`.
2. **Secrets for the `production` environment:**

   | Secret | Value |
   |---|---|
   | `DEPLOY_HOST` | server hostname or IP |
   | `DEPLOY_PORT` | SSH port (optional, default 22) |
   | `DEPLOY_USER` | `deploy` |
   | `DEPLOY_SSH_KEY` | private key of a new key pair made only for this: `ssh-keygen -t ed25519 -f commerceos-deploy -N ''` |
   | `DEPLOY_KNOWN_HOSTS` | output of `ssh-keyscan -p <port> <host>` |

All server settings, the admin frontend's `VITE_*` URLs included, live only in the server's `.env`. The images carry none of them: the frontend container writes them to `/config.js` when it starts. Changing a URL means editing `.env` and restarting the frontend (`docker compose up -d frontend`), not a new release.

### Server

These steps work on any Docker host with Traefik (network `traefik-public`), Postgres (container `postgres` on network `database`) and MinIO (network `minio`) already running.

`/var/www/commerceos` becomes the deploy folder: `docker-compose.yml` (the production one), `deploy.sh`, `nats.conf` and `.env` side by side. Compose reads `.env` from the compose file's own folder, so they must stay together (`deploy.sh` refuses to run otherwise). The server needs no source checkout: CI builds the images.

1. **Deploy user.** One `deploy` user can serve several projects. Each project gets its **own SSH key**, and each key is locked to that project's `deploy.sh` (step 4). If the user already exists, skip to the group lines. The `docker` group is root-equivalent on that host.
   ```bash
   sudo adduser --disabled-password --gecos '' deploy   # only if it doesn't exist yet
   sudo usermod -aG docker deploy
   sudo groupadd -f commerceos && sudo usermod -aG commerceos deploy && sudo usermod -aG commerceos "$USER"
   ```
2. **Deploy folder.** Needs the `commerceos` group from step 1. Fill it from a checkout of this repository (`/var/www/commerceos-src` below). The copies use `sudo` because a new group membership only applies after you log in again. `-L` copies `nats.conf` instead of the repo's symlink.
   ```bash
   git clone https://github.com/<owner>/commerceos /var/www/commerceos-src
   cd /var/www/commerceos-src
   sudo install -d -o deploy -g commerceos -m 2770 /var/www/commerceos
   sudo cp -L deploy/prod/{docker-compose.yml,deploy.sh,nats.conf} /var/www/commerceos/
   sudo cp deploy/prod/.env.example /var/www/commerceos/.env   # then fill it in
   echo 'COMMERCEOS_VERSION=1.0.0' | sudo tee -a /var/www/commerceos/.env >/dev/null   # the first release you tag
   cd /var/www/commerceos
   sudo chown deploy:commerceos docker-compose.yml deploy.sh nats.conf .env
   sudo chmod 770 deploy.sh && sudo chmod 660 .env docker-compose.yml nats.conf
   ```
   Fill in `.env`: `HTTP_PORT` must be `80`, and anything the example lists must be set.
3. **GHCR login as `deploy`** (only when your images are private). A classic GitHub token with only `read:packages` covers every package you own.
   ```bash
   sudo -iu deploy docker login ghcr.io -u <github-user>   # paste the token as the password
   ```
4. **Forced command: a second key, next to the other projects' lines.** Make a key just for CommerceOS (`ssh-keygen -t ed25519 -f commerceos-deploy -N ''`), put the private key in this repo's `DEPLOY_SSH_KEY` secret, and **add** a line to `/home/deploy/.ssh/authorized_keys` (directory `700`, file `600`, owned by `deploy`). Keep the existing lines:
   ```
   restrict,command="/var/www/other-project/deploy.sh" ssh-ed25519 AAAA…(other project's key) github-actions-deploy
   restrict,command="/var/www/commerceos/deploy.sh" ssh-ed25519 AAAA…(commerceos-deploy.pub) github-actions-commerceos
   ```
   SSH picks the line by the key that connects, so each repo's key can only run its own `deploy.sh <version>` or `deploy.sh rollback`.

### First release

Tag the first release (`git tag v1.0.0 && git push origin v1.0.0`), let CI publish the images, and approve the deployment.

## Day to day

- **The deploy files changed** (`docker-compose.yml`, `nats.conf`, `deploy.sh` or `move-nats-store.sh` in `deploy/prod/`): copy them from your checkout (after `git pull`) to `/var/www/commerceos` before the release that needs them. `deploy.sh` only ever changes the version. A server set up before 1.0.88 must then move its NATS store once, before anything starts NATS again: see [Moving the NATS store onto its volume](#moving-the-nats-store-onto-its-volume).
- **One-off commands** (repair or backfill programs in the backend image) run in the `tools` service:
  ```bash
  cd /var/www/commerceos
  docker compose run --rm tools /repair-unmanaged-woo-stock
  ```
  `tools` has the backend's image, settings and volumes, but Traefik never sends it a request. Don't run a command in the `backend` service (`docker compose run backend …`): that container gets the backend's Traefik labels, so Traefik sends it part of the API's requests, and they fail with 502 for as long as the command runs. `tools` is in `deploy/prod/docker-compose.yml` from 1.0.87 on: copy that file to the server first, and move the NATS store before anything else (see the first point).
- **What's running:** `grep COMMERCEOS_ .env`, `tail .deploy-history`, `docker compose ps`.

### Moving the NATS store onto its volume

Up to 1.0.87, NATS kept its event queue (every stream, and how far each service has read it) inside its container instead of on the `nats_data` volume. Recreating the container lost all of it, including events not yet handled; a restart kept it. A changed `docker-compose.yml` or `nats.conf` recreates the container on the next `docker compose up` or deploy. From 1.0.88, `nats.conf` stores the queue on the volume, and `deploy.sh` refuses to deploy while it is still in the container.

Move it once, right after copying the new deploy files and before any `docker compose up` or deploy:

```bash
cd /var/www/commerceos
./move-nats-store.sh
```

It stops the services, notes every stream's messages and every consumer's position, copies the store out of the stopped NATS container into `nats-store-backup-<time>/`, puts it on the volume and starts NATS with the new config. When the streams and positions are the same as before, it starts the services again; when they are not, it leaves them stopped and says so, with the old store still in the backup. The API is down while it runs, usually under a minute. Run on a server that already stores on the volume, it does nothing. Delete the backup folder once everything works.

### After releasing WooCommerce image fixes

A release that changes which images a WooCommerce product gets, or how they are sent ([Product images in WooCommerce](woocommerce-images.md)), corrects each product at its next sync. To correct them all now, sync every product listed on WooCommerce once, one at a time:

```bash
cd /var/www/commerceos
docker compose run --rm tools /resync-woo-products -dry-run   # how many products
docker compose run --rm tools /resync-woo-products            # sync them, 1 second apart
```

`-connection-id=<id>` limits it to one shop, `-pause=2s` waits longer between products. It is safe to run again.
