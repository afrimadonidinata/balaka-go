# Balaka Go UAT

Use a dedicated Linux amd64 host with Docker Engine 25+, Compose 2.24+,
Bash, OpenSSL and a reverse proxy (see [Caddy](#https-with-caddy)). Use sanitized test
data and a separate database. Keep one app instance because sessions are
local. A restart clears sessions. Remembered browsers can authenticate again. This procedure does not authorize production
cutover. See the [release checklist](release.md).

## Automatic setup

Since 0.3.1, the Compose and Kubernetes examples use `APP_SETUP_ENABLED=auto`.
Running the binary without this setting still defaults to disabled.
Run `-init` once on a new, empty database to create the schema. This command
creates no administrator. Start in local authentication mode on a private
network. The first visitor can claim the administrator account.

Auto mode sends the first visitor to /setup. The administrator, industry
data and a completion record in `public.balaka_setup` commit together.
A failed transaction can be retried. After success, /setup returns 404
without restarting or changing the environment. Keep auto configured
through restarts. The server stops checking setup on normal requests.
Hybrid and SSO modes require setup to have finished first.

On first use with an older database, auto records completion if users,
company configuration or transactions already exist. Allow the application
database role to create the metadata table on first use. Include it in
full backups. Existing Java Flyway history is unchanged. If no users
remain on a completed installation, startup stops. Verify DATABASE_URL,
the database name and the restore source. Recover from a verified backup.
Do not clear the marker or rerun initialization. The lock belongs to the
database, so switching to a different fresh database or restoring a
pre-setup backup can open the wizard. Keep these operations private.
For sites that must never offer setup, set `APP_SETUP_ENABLED=false`
after provisioning.

## Deploy 0.5.0

Use the [v0.5.0 UAT prerelease](https://github.com/afrimadonidinata/balaka-go/releases/tag/v0.5.0)
image `ghcr.io/afrimadonidinata/balaka-go:0.5.0`. Compose defaults to this tag. Set `BALAKA_VERSION=0.5.0` explicitly in `.env.uat` so backups record the version.

Use the updated examples on main. The files bundled with the v0.5.0 tag still default to 0.4.0. Check the resolved image before starting the app.

Copy [compose.uat.yaml](../compose.uat.yaml) and [.env.uat.example](../.env.uat.example)
into a private directory. Run all commands there. In each new Bash session
define the following function. Avoid shell variables that override the env file.

```bash
uat() { docker compose --env-file .env.uat -f compose.uat.yaml "$@"; }
```

Generate secrets once on a fresh host. Keep the directory .uat private
(mode 700). Its two files need to be readable inside non-root containers.
Only the certificate is mounted in the app. Renew the MailDev certificate
before its one-year expiry by repeating the OpenSSL and chmod commands
and recreating both app and maildev.

```bash
(
set -eu
umask 077
mkdir -m 700 .uat
test ! -e .env.uat
sed -e "s/^POSTGRES_PASSWORD=$/POSTGRES_PASSWORD=$(openssl rand -hex 32)/" \
    -e "s|^APP_ENCRYPTION_KEY=$|APP_ENCRYPTION_KEY=$(openssl rand -base64 32)|" \
    .env.uat.example > .env.uat
openssl req -x509 -newkey rsa:2048 -nodes -days 365 -subj /CN=maildev \
  -addext subjectAltName=DNS:maildev -keyout .uat/mail.key -out .uat/mail.crt
chmod 444 .uat/mail.key .uat/mail.crt
)
```

Set APP_BASE_URL in .env.uat to the actual HTTPS origin without a path.
Keep the password hexadecimal for the database URI. Save the env file
securely in a secret manager, especially the original APP_ENCRYPTION_KEY.
Changing POSTGRES_PASSWORD alone cannot rotate an existing database password.
Do not print resolved Compose configuration in logs.

For Kubernetes use the [cluster guide](uat-kubernetes.md) instead of Compose.
Keep the proxy disabled during setup. Run -init only for an empty database.

```bash
uat config --quiet
uat pull
uat up -d --wait db maildev
uat run --rm --no-deps app -init
uat up -d --wait app
```

Use an SSH tunnel from your workstation, replacing operator@host.

```bash
ssh -L 10000:127.0.0.1:10000 -L 1080:127.0.0.1:1080 operator@host
```

Open http://127.0.0.1:10000/setup and create the administrator immediately.
Leave auto in place. Check the running app without recreating it.

```bash
uat ps
curl -fsS http://127.0.0.1:10000/login >/dev/null
curl -s -o /dev/null -w '%{http_code}\n' http://127.0.0.1:10000/setup
```

Expect three healthy services and HTTP 404 for setup. Adjust the tunnel,
checks and proxy if you changed UAT_PORT or MAILDEV_WEB_PORT. Forward
the HTTPS origin to 127.0.0.1:10000, preserve Host and restrict access
to testers. Rate limits use the direct peer, so users behind a proxy share
limits. Verify sign-in, MFA enrollment and a sample transaction.

Request a password reset with a registered test email and check
http://127.0.0.1:1080 through the tunnel. MailDev receives STARTTLS mail
on the private network. Its temporary inbox contains live reset links.
Restrict it to trusted operators. Keep SMTP and PostgreSQL unpublished.

## Consistent backup

Schedule downtime and stop external writes. Run in Bash. On any error,
investigate before continuing. The app stays stopped during the snapshot.

```bash
(
set -eu
umask 077
backup=".uat/$(date -u +%Y%m%dT%H%M%SZ)"
mkdir "$backup"
uat stop app
uat exec -T db pg_dump -U postgres -d balaka -Fc > "$backup/db.dump"
uat run --rm -T --no-deps --entrypoint tar app -C /uploads -czf - . > "$backup/uploads.tgz"
uat images -q app > "$backup/image-id"
cp compose.uat.yaml "$backup/"
grep '^BALAKA_VERSION=' .env.uat > "$backup/version"
(cd "$backup" && sha256sum db.dump uploads.tgz compose.uat.yaml image-id version > SHA256SUMS)
echo "$backup"
)
```

Record the printed directory. Store an encrypted copy off-host and the
matching secrets separately. Rehearse restore before upgrading. For a
routine backup restart with `uat up -d --wait app`.

## Upgrade

Review release notes and migrations. Take the backup above with the old
version still configured. Edit the existing `.env.uat` and set `BALAKA_VERSION=0.5.0`.
Keep existing credentials and the encryption key. Updating the example file alone
does not change an existing installation. With Remember Me enabled, the database
role needs permission to create the `balaka_remember` table and its indexes.
Before starting 0.5.0, allow the database role to create `public.balaka_login_security`. If Turnstile is enabled, retain both existing keys for the [one-time import](#cloudflare-turnstile). After startup, verify **Pengaturan → Keamanan Login** and test sign-in in a private window before closing the administrator session.

For 0.3.1 and later, set APP_SETUP_ENABLED=auto in older env files to opt in, or keep false on provisioned sites. Keep the project name and volumes unchanged.

```bash
uat config --images | grep -Fx ghcr.io/afrimadonidinata/balaka-go:0.5.0
uat pull app
uat up -d --wait --no-deps --force-recreate app
uat ps
uat logs --tail 50 app
```

Startup upgrades the existing schema. Never rerun -init. Before reopening
access, verify the version, login, MFA, attachments, journal totals and
statements against the backup baseline. Keep PostgreSQL major upgrades separate.

## Rollback or disaster recovery

Block traffic and preserve any new writes for reconciliation. Restoring
the snapshot loses later changes. On the old host run `uat down` with
the current project name. Never use `down -v` on UAT.

Use a fresh private directory with the saved compose.uat.yaml, original
.env.uat and .uat/mail.crt and .uat/mail.key (or renew the pair).
Set BALAKA_VERSION from the saved version file and APP_SETUP_ENABLED=false.
Add a unique unused COMPOSE_PROJECT_NAME to .env.uat, for example
`COMPOSE_PROJECT_NAME=balaka-uat-restore-01`. Keep this name after recovery.
This creates clean volumes and retains the previous ones for investigation.
Define the uat function again and set backup to the absolute snapshot path.
Pull with `uat pull` and compare `uat config --images` and the local
app image ID from `docker image inspect --format '{{.Id}}' IMAGE` with
the saved version and image-id (ignore the sha256 prefix).

```bash
(
set -eu
(cd "$backup" && sha256sum -c SHA256SUMS)
uat up -d --wait db maildev
uat exec -T db pg_restore -U postgres -d balaka --exit-on-error --single-transaction < "$backup/db.dump"
uat run --rm -T --no-deps --entrypoint tar app -C /uploads -xzf - < "$backup/uploads.tgz"
uat up -d --wait app
)
```

Repeat the deployment and accounting checks before enabling the proxy.
If restore fails, keep traffic blocked and retry in a new empty project.

## HTTPS with Caddy

Use this optional overlay on a dedicated host after private setup. Copy
[compose.https.yaml](../compose.https.yaml) and [Caddyfile](../Caddyfile)
beside compose.uat.yaml. Point the domain A record and any AAAA record at
the host. Set APP_BASE_URL in .env.uat to the exact origin, for example
`https://uat.example.org`, with your own domain and no trailing slash.
Allow inbound TCP 80 and 443 for ACME and HTTPS and outbound HTTPS for
certificate renewal. Keep 10000 and 1080 on loopback. Caddy serves the
login page publicly by default. For restricted UAT use an edge access
policy or VPN and allow ACME validation through. For private DNS use an
existing proxy with a trusted certificate instead of this public ACME setup.

After checking setup returns 404, redefine uat in each shell for all
operations including shutdown and recovery.

```bash
uat() { docker compose --env-file .env.uat -f compose.uat.yaml -f compose.https.yaml "$@"; }
uat config --quiet
uat up -d --wait
uat logs --tail 50 proxy
curl -I http://uat.example.org/login
curl -fsS https://uat.example.org/login >/dev/null
curl -sS -o /dev/null -w '%{http_code}\n' https://uat.example.org/setup
```

Replace the sample domain above. Expect a redirect to HTTPS, a working
login page with a trusted certificate, and 404. Verify the reset link
uses the same origin. Caddy blocks setup and renews certificates in
caddy_data. Keep that volume private. Check DNS, firewall and proxy logs
if issuance fails. If Caddyfile changes, recreate the proxy.

Before maintenance stop the proxy with `uat stop proxy`. Keep it stopped
until the local checks pass, then run `uat up -d --wait proxy`. Archive
both overlay files alongside the base backup. On recovery in a new project
Caddy obtains fresh certificates. Use the base command alone for initial
private setup. Start the proxy only after /setup returns 404.

## Cloudflare Turnstile

In 0.5.0, register a dedicated widget for the public login hostname and set `APP_BASE_URL` to the public HTTPS origin. Use an admin session at `/settings/security` to enter the keys and toggle protection for the whole installation. Changes apply on the next login request. A blank secret retains the saved value. Changing the site key requires a new secret.

The database role needs permission to create `public.balaka_login_security` on first startup. The table is separate from Flyway history. With neither legacy variable set, protection starts disabled. A complete pair of `APP_TURNSTILE_SITE_KEY` and `APP_TURNSTILE_SECRET_KEY` is imported and enabled once when creating the table. A partial pair blocks this initial import. Later starts ignore both variables. After verification remove the old keys from the environment and recreate the container. Older images including v0.4.0 still require both variables for protection, so provision them again before a binary rollback.

Back up the database and retain the original `APP_ENCRYPTION_KEY` separately in a secret manager. The site key is public. The secret is encrypted with AES-256-GCM. Changing the encryption key without re-encryption breaks decryption. Verify the settings after restoring a database.

Allow browsers to load scripts and frames from `https://challenges.cloudflare.com` and the application to POST to its Siteverify API over HTTPS. Check any additional reverse proxy CSP. Login requires JavaScript and a fresh token matching the login action and public hostname. If Cloudflare is unavailable both password and SSO sign-in are blocked. Direct SSO bookmarks should point to `/login`. The OIDC callback, setup, MFA and API tokens do not use the widget.

Check the widget on the real domain, sign in and confirm MFA still runs for enrolled users. Verify a blocked widget prevents sign-in. Keep the original admin session open during testing. To disable protection, uncheck the option and save. Removing environment variables does not disable it. If all admins are locked out, restrict access at the proxy, then have an authorized database operator run the following against the affected database.

```sql
UPDATE public.balaka_login_security
SET enabled = false, revision = revision + 1
WHERE singleton AND enabled;
```

Record this emergency change separately. Correct the credentials and retest protection before reopening access. Normal UI changes record the actor and flags in `security_audit_logs` without the keys.

## Remember Me

[Remember Me](remember-me.md) is available from 0.4.0. Set APP_REMEMBER_ME_ENABLED, APP_REMEMBER_ME_DURATION and APP_REMEMBER_ME_REQUIRE_MFA in the protected Compose environment file. Defaults are true, 168h and true. Recreate the app service and verify recovery on HTTPS. Keep one instance. Review the token cleanup procedure before restoring backups.
