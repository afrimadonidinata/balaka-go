# Working on Balaka Go

This guide applies to the whole repository. Port Balaka from Java to Go while preserving accounting behavior, PostgreSQL compatibility, and the scenarios users rely on. Keep user-facing copy in Indonesian and follow the surrounding terminology.

## Start here

- Work in `balaka-go`. Treat the sibling `../balaka` as the Java reference. [PARITY.md](PARITY.md) pins the baseline commit. Check that revision when current Java behavior differs.
- In the cloud shell, run `. /workspace/.balaka/activate-go`. Elsewhere, run commands from the repository root using the Go version in [go.mod](go.mod). Browser tests use Node.js 24, npm, Docker and Docker Compose.
- For a local instance, follow [README.md](README.md). Use an empty development database for `-init`, keep the encryption key stable and private, and expose first-run setup only on a trusted local interface. Use APP_SETUP_ENABLED=auto and verify that /setup returns 404 after creating the administrator.

## Where to make changes

| Area | Starting points |
| --- | --- |
| Startup and database compatibility | `cmd/balaka`, `schema/initialize.go`, `schema/upgrade.go`, `schema/migration` |
| Session routes and HTML | `internal/web/server.go`, `web_endpoint.go`, `pages.html` and feature-specific handlers in that package |
| Bearer API and OpenAPI | `internal/web/api.go`, `resource_api.go`, `endpoint.go` and feature-specific endpoint files |
| Accounting and assets | `internal/web/journal.go`, `transactions.go`, `assets.go`, `internal/asset` |
| Permissions, passwords, MFA and file protection | `internal/security`. The Java-derived `grants.go` and `scopes.go` are generated. Do not edit them by hand. |
| Integration and browser tests | `internal/web/server_test.go`, adjacent `*_test.go` files, `browser/*.mjs`, and `schema/*_test.go` |

## Implementation rules

- Keep PostgreSQL 18 and pgx. Bind input as query parameters. Group related accounting writes in one transaction and reuse existing posting, period-locking and reversal logic. Use exact decimal arithmetic for money. Test debit and credit totals, rounding boundaries and rollback on failure.
- Preserve the checksums of historical Flyway migrations and the original seed fixtures. Fresh initialization and upgrade of an existing ledger follow separate paths. For schema changes exercise both, including restore, history validation and balance preservation.
- Keep session and bearer authentication distinct. Check session, MFA, role and CSRF for protected web writes. Check bearer scope and current role permissions for API writes. A browser cookie cannot substitute for a bearer token. Keep route registration and OpenAPI responses consistent.
- For authorization changes, exercise an allowed request and a denied request with otherwise valid credentials. Check persisted state after denial. Keep expected routes in `internal/web/testdata/*-authorization.txt` independent of the router.
- Keep credentials, database URLs, encryption keys and tokens out of committed files, logs and test fixtures. Use MailDev for SMTP tests.

## Porting a Java test

1. Read the pinned Java test, its setup, data providers and relevant implementation. Locate existing Go coverage before adding another test.
2. Preserve inputs, role combinations, expected errors and database effects. Use Go tests for domain rules, real PostgreSQL for persistence and Playwright for browser behavior. Connect new browser scenarios to the Go test harness so CI runs them.
3. Update [PARITY.md](PARITY.md) with the actual test paths. Leave a partial row unchecked and describe missing scenarios. Check it only when the scenarios are covered. A passing authorization test alone does not establish business parity.
4. Record significant differences and verification evidence in [docs/review.md](docs/review.md). Keep [docs/java-baseline.csv](docs/java-baseline.csv) pinned unless deliberately updating the baseline. Run `python3 scripts/parity.py` and, with the reference checkout, `python3 scripts/parity.py --java ../balaka`. The optional `--require-complete` check fails while any mapping is outstanding.
5. For work tracked by [issue #47](https://github.com/afrimadonidinata/balaka-go/issues/47), report the completed cases, remaining gaps, test results and PR link on GitHub. Use current inventory output for totals. Those counts represent Java source files and are separate from code coverage.

## Verification

Choose checks that exercise the change. For documentation-only changes, verify referenced paths, commands and `git diff --check`. For Go changes, format edited files with `gofmt`, run focused package tests and `go vet ./...`.

- **Database and HTTP integration** — Run `bash scripts/test-postgres.sh`. This creates disposable PostgreSQL databases and rejects skipped tests. Plain `go test ./...` can skip integration checks. Test setup truncates tables, so never point test URLs at persistent data.
- **Browser and SMTP** — Run the following for UI, authentication, email or end-to-end changes. The browser-enabled suite also runs the Go and database tests.

```bash
npm ci --prefix browser
browser/node_modules/.bin/playwright install --only-shell chromium
BROWSER_TESTS=1 COVERPROFILE=coverage.out bash scripts/test-postgres.sh
go tool cover -func=coverage.out | tail -1
go tool cover -html=coverage.out -o coverage.html
```

- **Concurrency and security** — Run `go test -race ./internal/security ./internal/web` for relevant changes. [Go CI](.github/workflows/ci.yml) also runs dependency and vulnerability checks.
- **Coverage and release** — CI archives the native profile and HTML as `go-coverage` and uploads coverage to Codacy using the GitHub secret `CODACY_PROJECT_TOKEN` on eligible runs. Local reporting needs no token. Keep generated reports out of Git. See [docs/release.md](docs/release.md) for the [staging rehearsal](.github/workflows/release.yml).

Before handing off, review the diff, preserve unrelated edits and state which checks ran, which were skipped and any remaining risks. Report CI results only after verifying the relevant commit.
