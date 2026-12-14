# Running KaNtemba360 on a VPS

Everything runs on one server with Docker: Postgres, the API, the worker
and Caddy. Caddy serves the dashboard, gets the HTTPS certificate and sends
`/api`, `/webhooks`, `/files` and `/controlhub` to the API. Only ports 80
and 443 are open to the internet.

## 1. Server

- Ubuntu 24.04 (or similar), 2 vCPU, 4 GB RAM and 40 GB disk is plenty to start.
- Install Docker Engine and the compose plugin (docs.docker.com/engine/install/ubuntu).
- Firewall: allow SSH, 80 and 443 only, for example
  `ufw allow OpenSSH && ufw allow 80 && ufw allow 443/tcp && ufw allow 443/udp && ufw enable`.
- DNS: an A record for your domain (for example `app.kantemba360.com`)
  pointing at the server's IP.

## 2. First start

```sh
sudo mkdir -p /opt/kantemba360 && sudo chown "$USER" /opt/kantemba360
git clone https://github.com/ChisomoM/kantemba360.git /opt/kantemba360
cd /opt/kantemba360
cp deploy/.env.example deploy/.env
chmod 600 deploy/.env
# Fill in deploy/.env: DOMAIN, ACME_EMAIL, DB_PASSWORD, JWT_SECRET,
# SECRETS_KEY, MOCK_PAYMENT_SECRET, WhatsApp and SMTP settings.
make prod-up
```

`make prod-up` builds the images, runs the migrations and starts
everything. Caddy gets the certificate on the first request, so open
`https://DOMAIN` after a minute. `make prod-logs` follows the logs.

Keep a copy of `deploy/.env` somewhere safe outside the server.
`SECRETS_KEY` encrypts saved WhatsApp tokens: a backup can't bring them
back without it.

The API refuses to start in production while `PAYMENT_PROVIDER=mock`,
because the mock marks orders paid with no money moving. On a test server,
set `ALLOW_MOCK_PAYMENTS=true` to run it anyway.

## 3. Meta webhook

In the Meta app, set the WhatsApp webhook to
`https://DOMAIN/webhooks/whatsapp` with the same `WHATSAPP_VERIFY_TOKEN`
as in `deploy/.env`. Product photos are served from `https://DOMAIN/files/...`,
which WhatsApp fetches when it sends a photo.

## 4. Updates

On the server: `make prod-deploy` (pulls main, rebuilds, migrates, restarts
and waits for the API to be healthy).

From GitHub: the **Deploy** workflow does the same over SSH.

1. On the server, create a deploy key and allow it:
   `ssh-keygen -t ed25519 -f ~/kantemba360-deploy -N ""` then add
   `~/kantemba360-deploy.pub` to `~/.ssh/authorized_keys` of a user in the
   `docker` group that owns `/opt/kantemba360`.
2. In GitHub, Settings > Secrets and variables > Actions, add `VPS_HOST`,
   `VPS_USER`, `VPS_SSH_KEY` (the private key) and `VPS_KNOWN_HOSTS`
   (`ssh-keyscan -t ed25519 <host>`; check the fingerprint against the
   server's `ssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub`).
   Add `VPS_APP_DIR` if the code isn't in `/opt/kantemba360`.
3. Run it from Actions > Deploy > Run workflow. To deploy every time CI
   passes on main, add the repository variable `AUTO_DEPLOY` = `true`.

## 5. Backups

`deploy/backup.sh` saves the database (`pg_dump`) and the product photos
into `deploy/backups/`, checks the dump can be read, and deletes backups
older than `BACKUP_KEEP_DAYS` (14 by default). Run it nightly with cron:

```sh
crontab -e
30 2 * * * /opt/kantemba360/deploy/backup.sh >> /var/log/kantemba360-backup.log 2>&1
```

A backup on the same disk is lost with the disk, so copy `deploy/backups/`
somewhere else too, for example with rclone or restic to object storage,
or your VPS provider's snapshot feature.

### Restoring

```sh
deploy/restore.sh deploy/backups/db-YYYYMMDD-HHMMSS.dump deploy/backups/media-YYYYMMDD-HHMMSS.tar.gz
```

It asks you to type `restore`, stops the site, replaces the database (and
photos, if given), then starts everything again. Try a restore on a spare
server now and then, so you know the backups work.

## 6. Day to day

| Command | What it does |
| --- | --- |
| `make prod-up` | Build and start everything |
| `make prod-deploy` | Pull main and redeploy |
| `make prod-logs` | Follow Caddy, API and worker logs |
| `make prod-ps` | What's running and its health |
| `make prod-backup` | Back up now |
| `make prod-psql` | Open psql on the live database |

Failed background jobs, usage per shop and retries are on the ControlHub
API (`/api/v1/controlhub/...`, see the main README). Set `ALERT_EMAIL` and
SMTP to get an email when jobs fail.
