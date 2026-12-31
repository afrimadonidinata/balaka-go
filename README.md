# Balaka Go

Balaka Go is an independent Go port of [Balaka](https://github.com/artivisi/balaka),
the Java accounting application for Indonesian small businesses developed by
[ArtiVisi](https://github.com/artivisi) and its contributors. Both applications use PostgreSQL.

The port uses [Java revision `f06fd53`](https://github.com/artivisi/balaka/tree/f06fd53032ec0b2cbab43089ee973b5fbba15d14)
as its behavioral reference. See the [test inventory](PARITY.md) for migration progress
and [Go-specific features](docs/fitur-go.md) for changes introduced in this edition.

[License and attribution](#license-and-attribution) · [Codacy coverage](https://app.codacy.com/gh/afrimadonidinata/balaka-go/coverage)

[Indonesian user guide](docs/manual.md) · [Test and security review](docs/review.md) · [Staging release and rollback](docs/release.md) · [Docker images](docs/release.md#docker-images-on-ghcr) · [UAT deployment](docs/uat.md) · [HTTPS](docs/uat.md#https-with-caddy) · [Kubernetes](docs/uat-kubernetes.md) · [SSO](docs/sso.md) · [Object storage](docs/storage.md)

## Start a local instance

Use a disposable database for local testing and keep first-run setup private.

In the cloud shell, run `. /workspace/.balaka/activate-go`. Set `DATABASE_URL` to a PostgreSQL 18
connection URI for an empty database. Use a stable, privately stored base64-encoded 32-byte
`APP_ENCRYPTION_KEY` (generate once with `openssl rand -base64 32`).

```bash
go run ./cmd/balaka -init
APP_SETUP_ENABLED=auto go run ./cmd/balaka
```

Initialization exits without opening a port or retaining the default Java administrator.
Open http://127.0.0.1:10000/setup on a trusted machine. Keep access private
until the administrator exists. With `APP_SETUP_ENABLED=auto` the first
successful submission closes the wizard immediately. No restart is needed.
Verify that /login works and /setup returns 404 before publishing the site.
See [first-run security and recovery](docs/uat.md#automatic-setup).

| APP_SETUP_ENABLED | Behavior |
|---|---|
| `auto` | Open only on a fresh installation. Persist completion in PostgreSQL. |
| `false` or unset | Disable the wizard. Normal deployments require existing users. |
| `true` | Legacy manual setup. After registration /setup redirects to login. Switch to false before SSO. |

The server rejects invalid setup values, a missing key or a default administrator.
Only explicit local profiles (`dev`, `test`, `functional`) bypass the key and
administrator checks. Sessions are process-local.

The four embedded COPY datasets under internal/web/packs come from the Java f06fd53 wizard
running on fresh, isolated databases. They contain industry data including sample inventory,
not user accounts or credentials. Refresh them from the reference wizard when its packs change.

## Account security

[Remember Me and browser session management](docs/remember-me.md) covers MFA, device revocation and the optional seven-day login cookie.

Administrators manage users at `/users`. New users must set a personal password at first login.
Password changes rotate the current session and revoke older sessions, password links and device tokens.
Only the current process stores sessions and request counters. The server uses the direct peer IP.
The Java role grants are exported by scripts/reference/ExportPermissions.java.

MFA is required for ADMIN and OWNER by default. Keep the same encryption key across
restarts. Scan the QR code or enter the secret in a TOTP app, then store the ten
single-use recovery codes offline. Previously enrolled users always need a second factor.
Use APP_MFA_REQUIRED_ROLES to override the comma-separated enrollment policy. An explicitly
empty list makes enrollment optional. Changing the key requires migrating encrypted data.

After password authentication, a pending MFA session can read the company logo.
Uploads, deletion and account management still require verification. HTMX requests
to protected pages receive 403 and an `X-Mfa-Required` header. Failed verification
submissions show an error on the form with HTTP 200, including during a lockout.
Use the successful redirect to distinguish a completed challenge.

Email recovery is disabled by default. For a configured TLS deployment set
`APP_PASSWORD_RESET_ENABLED=true`, `APP_BASE_URL` to the public HTTPS origin,
`APP_PASSWORD_RESET_FROM`, `SPRING_MAIL_HOST`, `SPRING_MAIL_PORT` (default 587),
and SMTP credentials via `SPRING_MAIL_USERNAME` and `SPRING_MAIL_PASSWORD`.
STARTTLS is required. Only a trusted relay should use `APP_SMTP_AUTH=false`.

### Test recovery with MailDev

For a local development database with setup complete, run the following from
the repository root with Docker Compose v2 installed.

```bash
docker compose up -d --wait maildev
APP_PROFILE=dev APP_MAILDEV=true APP_PASSWORD_RESET_ENABLED=true \
  APP_BASE_URL=http://127.0.0.1:10000 APP_PASSWORD_RESET_FROM=reset@example.test \
  SPRING_MAIL_HOST=127.0.0.1 SPRING_MAIL_PORT=1025 APP_SMTP_AUTH=false \
  go run ./cmd/balaka
```

Request a reset for a test account at http://127.0.0.1:10000/forgot-password.
Open http://127.0.0.1:1080 and follow the link in the message. Treat this inbox
as sensitive. Run `docker compose down` after testing to discard the messages.
Only profiles `dev` and `test` accept MailDev mode. It requires both the app
and SMTP host to use 127.0.0.1 and explicitly disabled SMTP authentication.
Only this mode skips STARTTLS. No external mail account is needed.

The browser test command below and GitHub Actions create a separate temporary
MailDev instance on random loopback ports. Playwright checks the recipient,
sender, subject, single-use link, new login, old session expiry and admin reset.
The test script removes the temporary inbox on exit.

## Migration dashboard

[Milestones](https://github.com/afrimadonidinata/balaka-go/milestones) · [Cycle 03](https://github.com/afrimadonidinata/balaka-go/milestone/3) · [Cycle 02](https://github.com/afrimadonidinata/balaka-go/issues?q=is%3Aissue+label%3A%22cycle+02%22) · [Cycle 01](https://github.com/afrimadonidinata/balaka-go/issues?q=is%3Aissue+label%3A%22cycle+01%22) · [Blocked](https://github.com/afrimadonidinata/balaka-go/issues?q=is%3Aopen+label%3Ablocked) · [Open backlog](https://github.com/afrimadonidinata/balaka-go/issues?q=is%3Aopen+is%3Aissue) · [Go CI](https://github.com/afrimadonidinata/balaka-go/actions/workflows/ci.yml) · [Test inventory](PARITY.md)

Use milestone completion to monitor delivery. Track Java test mappings separately in PARITY.md.
Cycle 02 covers first-run setup, accounts, MFA, API authorization and data protection.
Cycle 03 covers accounts, journals, transaction retries, schedules, reconciliation, closing and reporting.

Pick a ready issue, assign it and move it through `in progress` and `review`. If blocked, add
`blocked` and record the obstacle and next action. Link the pull request to the issue.
Close after checking the acceptance criteria and attaching test evidence. Split broad issues
into demonstrable tasks before scheduling them. Review open blockers, completed workflows,
new test mappings and CI results weekly.

## Development

Use the Go version in go.mod, Docker, Bash and OpenSSL. In the prepared cloud environment,
run `. /workspace/.balaka/activate-go` in each Bash session. Then run

```sh
go mod download
go mod verify
go vet ./...
bash scripts/test-postgres.sh
npm ci --prefix browser
browser/node_modules/.bin/playwright install --only-shell chromium
BROWSER_TESTS=1 bash scripts/test-postgres.sh
```

Go CI saves the full browser-enabled run as the `go-coverage` artifact.
It publishes Go coverage to Codacy on pushes to main and trusted pull requests.
To reproduce the statement report locally, set `COVERPROFILE=coverage.out` on
the browser test command above, then run `go tool cover -html=coverage.out -o coverage.html`.
Codacy measures line coverage, so its percentage can differ.

The script starts a fresh PostgreSQL 18 container on a random loopback port, runs all Go tests
and stops the container. Plain `go test ./...` skips the database check unless TEST_DATABASE_URL
points to a disposable empty database. Never point it at a live Balaka instance.
The schema test replays the 27 original SQL migrations in filename order in a transaction.
A separate restore test exercises the existing-database upgrade described below.

## PostgreSQL upgrade compatibility

The Go startup hook `schema.UpgradeExisting(ctx, conn)` accepts the exact reference V028
or V029 Flyway SQL history in the public schema. It locks the history table and checks
ranks, scripts, descriptions, versions, success flags and checksums. It applies V029
and appends its history row in one transaction. Already-current databases remain unchanged.
It rejects unknown histories and does not initialize empty databases. The Go server runs this hook at startup. No production database is touched by these tests.

CI builds a synthetic V028 ledger using the reference SQL and a metadata-only Flyway
12.4.0 history export from the Java reference. It dumps and restores to another database,
tests rejection of checksum drift and rollback on DDL conflict, then runs two independent
startup connections and compares account balances and history against the source.

To generate the source schema with Java itself and validate the result with Flyway,
run the following with the sibling Java checkout at f06fd53 in the prepared cloud shell.

```bash
. /workspace/.balaka/activate
cpfile=$(mktemp)
./mvnw -B -ntp dependency:build-classpath -Dmdep.outputFile="$cpfile"
. /workspace/.balaka/activate-go
REFERENCE_CLASSPATH="$cpfile" bash scripts/test-postgres.sh
```

See also [Java browser checks and trace](docs/browser.md).

## Porting order

1. Establish migration history compatibility and port login, sessions, permissions, MFA and account setup.
2. Port chart of accounts, journal posting and reporting with exact decimal amounts and transaction tests.
3. Follow the dependency order for assets, payroll, taxes, projects, invoicing and the remaining workflows.
4. Verify data upgrades, deployment, release automation and the complete test inventory before cutover.

For every feature, consult [the test inventory](PARITY.md) and the original source.
Preserve Indonesian messages, validation rules, rounding, API contracts, database effects and permissions.
Port unit and integration cases alongside the implementation. Reproduce Playwright interactions,
fixtures and assertions against the Go server as each screen is added. Include them in GitHub Actions.
Compare the same inputs on both systems before marking a feature complete.

## License and attribution

[ArtiVisi’s original Balaka repository](https://github.com/artivisi/balaka) and this Go port
use the [Apache License 2.0](LICENSE). Balaka Go reuses historical SQL migrations and
setup data and adapts the Java business logic, permissions and tests to Go.

Section 2 of the [upstream license](https://github.com/artivisi/balaka/blob/f06fd53032ec0b2cbab43089ee973b5fbba15d14/LICENSE#L67-L72)
permits derivative works, including ports to another programming language.
When redistributing source or binaries, including container images, follow section 4.

- Give recipients a copy of the license.
- Mark modified upstream files prominently to indicate that you changed them.
- Retain applicable copyright, patent, trademark and attribution notices in distributed source.
- If the upstream distribution includes a `NOTICE` file, reproduce its applicable attribution notices as specified in section 4(d).

Section 6 allows customary use of the original name to identify the project's origin.
It does not grant general trademark rights. Third-party components retain their own
terms, including the [DejaVu font used in PDF exports](internal/web/RegionalDigits.LICENSE).

The Docker image includes both `LICENSE` and `RegionalDigits.LICENSE` in
`/usr/share/licenses/balaka-go/`.

## API access

Use the local server with an explicit loopback host and port. Sign in and open
`/settings/api-clients` to register a client and copy its secret once.
The authenticated OpenAPI document at `/v3/api-docs` lists implemented routes.
Use HTTP Basic or form credentials with `grant_type=client_credentials` at
`POST /api/oauth/token`. The service token lasts one hour.

Device clients post JSON with `clientId` to `/api/device/code`. Verify the
displayed code at `/device`, then poll `/api/device/token` with `deviceCode`
at the returned interval. Approving a device grants all scopes subject to
current role permissions for 30 days. Revoke access from `/settings/devices`.
Go issues indexed bearer tokens. Existing opaque Java tokens require reauthorization.
Forwarded headers are ignored. This server currently supports local use only.

#### Vendor bills

- `bills:read` allows `GET /api/bills` and `GET /api/bills/{id}`. Filter by
  `vendorId`, `status`, `dateFrom` and `dateTo`. Pages start at zero and
  default to 20 items. Dates use YYYY-MM-DD.
- `bills:create` allows `POST /api/bills` with `vendorName`, `billDate`,
  `dueDate` and a nonempty `lines` array. Each line needs a `description`
  and `unitPrice`. Quantity defaults to one. Supply `taxRate` as a percentage
  and `expenseAccountCode` for approval. Vendor matching ignores case.
- `bills:approve` allows `POST /api/bills/{id}/approve` with `BILL_APPROVE`
  and `POST /api/bills/{id}/mark-paid` with `BILL_MARK_PAID`. Approval creates
  draft journals using the Tagihan Vendor template. Marking a bill paid
  changes its status without recording a payment installment.

### Privacy and logo storage

Use `/settings/data-subjects` to search employee records, inspect payroll retention,
export a masked view or confirm anonymization. Export and anonymization events
record the acting username and employee UUID. Anonymization clears employee
contact and identity fields and deactivates the employee. It preserves payroll
history and does not delete a linked login. Keep personal details out of the reason.

Set `APP_UPLOAD_DIR` to an existing private directory outside the web root and
configure `APP_ENCRYPTION_KEY` with a base64-encoded 32-byte key to enable
company logo storage. Back up the directory and database together, and keep
the key separate. The server accepts PNG and JPEG files up to 2 MiB and
4096 pixels per side. It stores AES-GCM ciphertext with the Java ENCF v1 header.
Only Go-managed logo filenames are served. Other document uploads and legacy
paths are outside this implementation.

### Transactions and schedules

Use the transactions API with a bearer token carrying `transactions:post`.
Send a unique `Idempotency-Key` per operation and reuse it only for retries.
Use /transactions to filter by tag. The /recurring page supports schedules
using a fixed template or a BANK slot. Start dates use days 1–28.
Use the due-run button or set `APP_RECURRING_ENABLED=true` to process one
due occurrence per schedule on startup and hourly thereafter. Leave this
off when inspecting restored data to avoid automatic postings. Failed
postings stay due for retry and are logged separately.

### Accounting workflows

- Manage accounts at `/accounts` or through `/api/accounts`. Company settings
  include the receivable and payable accounts. Journal APIs accept manual
  lines at `POST /api/transactions/journal-entry` and template postings at
  `POST /api/transactions`. The latter requires user approval and all
  unresolved account slots. Review ordered postings at `/journal-entries`.
- Paste a headerless CSV statement at `/bank-reconciliation`. Use ISO date,
  description, debit and credit columns with decimal points. The range spans
  the supplied dates. Matching uses exact day and amount, with bank credit
  corresponding to book debit. Check unmatched counts and both balances.
- Use `/fiscal-periods` for monthly locks and calendar-year closing. Closing
  uses accounts 3.2.02 (current earnings) and 3.2.01 (retained earnings).
  The coffee shop chart reverses these two codes.
  Posting into a locked month or closed year is rejected. Missing months
  are opened automatically. Year-end reversal retains voided entries.
- Use `/reports/period` for date filters, print, PDF and Excel. Income figures
  exclude closing entries. Balance sheets include postings through the end
  date. Reports display whole rupiah. Excel contains formatted text values.
  PPN and PPh 23 summaries assume the reference account codes 1.1.25,
  2.1.03 and 2.1.21. Configure the low cash threshold at `/alerts`.
  Saving evaluates the rule. The dashboard checks it against cash through
  the current month whenever the page loads.

The current scope does not include fuzzy bank matching, custom parser setup,
all indirect tax rules, or all Java alert types. Review PARITY.md before
using restored datasets to compare scenarios.

## Business operations

Open `/operations` after sign-in. The menu follows role permissions.
The browser suite exercises the online seller chart of accounts. Install
Python 3 alongside Playwright to compare the worksheet inside each XLSX.

- Payroll scheduling requires a saved schedule and `APP_PAYROLL_ENABLED=true`.
  The worker checks at startup and hourly. Approval, posting and payment
  are separate. Check statutory rates before running a new tax year.
- The tax worksheet at `/tax/spt?year=2026` includes confirmed corrections.
  The calendar records filing receipts locally. There is no live submission
  to Coretax. The sales settlement assumes 2% PPh 23 and the vendor form
  handles domestic corporate services at 2% or 4% without NPWP.
- Exchange exports customer code, name and email as JSON. Paste a small (2 MiB encoded form limit)
  JSON array into the import form. A conflicting code rolls back the batch.
  This is a customer transfer, not a database backup.
- Evidence uses the private upload directory and encryption key described
  above. Attach PNG or JPEG files up to 2 MiB to posted transactions.
  Consultants can answer free-text questions about posted transactions.
- Set a random `APP_TELEGRAM_WEBHOOK_SECRET` only for an HTTPS deployment
  with existing verified Telegram links. Send Telegram updates to
  `/api/telegram/webhook` with the matching secret token header. Private
  messages and captions with a single line such as `TOTAL Rp 75.000`
  produce pending drafts. Replays reuse the existing draft. Attachments
  are not fetched and no outbound bot calls are made.
