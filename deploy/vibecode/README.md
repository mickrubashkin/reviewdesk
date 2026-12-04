# VibeCode deploy

ReviewDesk for colleagues runs on a dedicated VibeCode VM (Bitrix24's app platform), next to the Railway deploy, which stays for the demo. It's the same code: the deploys differ only in their variables. Background and decisions: #171 (pilot), #172.

## How it runs

- **The VM:** a dedicated server created in the VibeCode console (`kind: STANDALONE`, Ubuntu 24.04), set to run 24/7. Galaxy apps can't run PostgreSQL, so a Galaxy app won't do.
- **Deploy steps** (`scripts/vibecode-deploy.sh` sends them):

  | Step | Runs as | What |
  | --- | --- | --- |
  | `install` | root | `install.sh` installs `postgresql-16` once |
  | `preStart` | root | `prestart.mjs` creates the role and database in `DATABASE_URL`, then runs `goose up` |
  | `start` | `vibeapp` | `./bin/server` on port 3000; it serves the web app from `WEB_DIST_DIR` too |
- **Files:** each deploy replaces `/opt/app`. The database lives in `/var/lib/postgresql` and survives deploys. The app's variables are in `/opt/app/.env`, which the service loads. `preStart` doesn't get them, so `prestart.mjs` reads the file itself. Application secrets are in `/var/lib/vibe/app-secrets/app.env` (root only), which the service loads after `.env`.

## Build and deploy

```sh
make deploy                       # ./scripts/vibecode-build.sh && ./scripts/vibecode-deploy.sh
make deploy MSG="changelog line"
make logs N=200                   # the app's log on the VM
```

The build puts the API and goose (static linux/amd64), the migrations, the AI prompts and the web app into this folder; all of that is gitignored. The deploy needs:

- `VIBECODE_API_KEY` in `.env`: a `vibe_api_` key with only `vibe:infra`. The VM is bound to the key that manages it: another key gets an empty server list and 404, and only the owner can rebind the VM to a new key, in the console («Серверы Black Hole»). A VibeCode session can't deploy here: its key may not call `/infra`.
- In `personal-notes/vibecode/` (gitignored):
  - `server-id`: the VM's ID;
  - `app-id`: the application card's ID (`GET /v1/applications`; not the server's ID);
  - `server.env`: the app's settings as `KEY=value` lines, such as `AUTH_ALLOWED_ORIGINS` (the app URL). No tokens: those are secrets (below);
  - `web.env`: optional `VITE_*` settings for the web build. Dev and demo sign-in are always off.
  - `db-password`: generated on the first deploy.

The app calls the platform with its own key, the `BITRIX_API_KEY` secret: `vibe:ai` for AI, `user` for Bitrix24 IDs, `imbot` for the bot, `vibe:storage` for backups. A bot, too, works only with the key it's bound to; `POST /v1/bots/:id/transfer`, called with the new key, moves it.

The script adds `DATABASE_URL`, `WEB_DIST_DIR` and `PORT`. `DATABASE_URL` stays in the deploy env, because `preStart` needs it and doesn't get secrets. The changelog line, if given, goes to the subscribers of the app's channel in Bitrix24; leave it out for fixes nobody will notice.

## Secrets

Tokens are application secrets: `BITRIX_API_KEY`, `BITRIX_WEBHOOK_URL` and `BITRIX_LIST_WEBHOOK_URL`. There is no `RESEND_API_KEY` here: people sign in through the portal, and @mentions reach them through the bot, so the server sends no email. The value is set only in the application card (`https://vibecode.bitrix24.tech/applications?app=<app-id>`, block «Секреты») by the owner; the API and the card never show it back. Saving it restarts the app with the new value, no deploy needed. The app reads secrets as ordinary environment variables.

- A new token: add its name with `POST /v1/applications/<app-id>/secrets` and body `{"name": "…"}` (no value), then set the value in the card.
- The deploy script lists the secrets: those with a value are left out of the deploy env even if `server.env` still has them; a name without a value is reported, and `server.env` still supplies it.
- After changing a value, `GET /v1/applications/<app-id>/secrets` shows `state.status: APPLIED` once the app has it.

Docs: https://vibecode.bitrix24.tech/docs-content/applications/app-secrets.md

## Backups

The platform backs up nothing on a VM. With `DB_BACKUP_ENABLED=true` the server dumps the database once a day (UTC) with `pg_dump`, gzips it and uploads it to Vibe Storage as `reviewdesk/backups/YYYY-MM-DD.sql.gz` (`internal/backup`). It keeps the last 30 (`DB_BACKUP_KEEP`); a failure goes to the owner's chat once a day and is tried again every hour. One upload takes up to 10 MB; the dump was about 4 MB gzipped in November 2026.

To restore one, run on the VM (through `exec`, as root), with the day you need:

```sh
cd /opt/app && set -a && . ./.env && set +a
# The key is a secret; take it from the running app before stopping it.
BITRIX_API_KEY="$(tr '\0' '\n' </proc/"$(systemctl show -p MainPID --value app)"/environ | sed -n 's/^BITRIX_API_KEY=//p')"
curl -sfL -H "X-Api-Key: $BITRIX_API_KEY" -o /tmp/restore.sql.gz \
  "https://vibecode.bitrix24.tech/v1/storage/objects/reviewdesk%2Fbackups%2F2026-11-10.sql.gz"
systemctl stop app
sudo -u postgres psql -X -v ON_ERROR_STOP=1 -c "DROP DATABASE reviewdesk WITH (FORCE)" -c "CREATE DATABASE reviewdesk OWNER reviewdesk"
gunzip -c /tmp/restore.sql.gz | psql -X -q -v ON_ERROR_STOP=1 "$DATABASE_URL"
GOOSE_DRIVER=postgres GOOSE_DBSTRING="$DATABASE_URL" ./bin/goose -dir db/migrations up
systemctl start app && rm /tmp/restore.sql.gz
```

## Looking inside

`POST /v1/infra/servers/:id/exec` runs a command as root on the VM, for example:

- `journalctl -u app -n 50` for the logs;
- `systemctl status app`;
- `sudo -u postgres psql -d reviewdesk` for the database.
