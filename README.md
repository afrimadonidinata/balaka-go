# Balaka Go

Incremental Go port of [Balaka](https://github.com/afrimadonidinata/balaka) at
`f06fd53032ec0b2cbab43089ee973b5fbba15d14`. The Java application remains the behavioral reference.
The current packages implement password validation and fixed-asset disposal tax calculations.
There is no runnable web application yet.

## Migration dashboard

[Milestones](https://github.com/afrimadonidinata/balaka-go/milestones) · [Cycle 01](https://github.com/afrimadonidinata/balaka-go/issues?q=is%3Aissue+label%3A%22cycle+01%22) · [Blocked](https://github.com/afrimadonidinata/balaka-go/issues?q=is%3Aopen+label%3Ablocked) · [Open backlog](https://github.com/afrimadonidinata/balaka-go/issues?q=is%3Aopen+is%3Aissue) · [Go CI](https://github.com/afrimadonidinata/balaka-go/actions/workflows/ci.yml) · [Test inventory](PARITY.md)

Use milestone completion to monitor delivery. Track Java test mappings separately in PARITY.md.
The first cycle targets hosted CI, Playwright browser access and upgrades from existing PostgreSQL databases.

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
```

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
It rejects unknown histories and does not initialize empty databases. This hook is ready
for the future Go server. No production database is touched by these tests.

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

## Attribution

The SQL files are unchanged from Balaka. Go domain logic and tests are adaptations of the
Java originals listed in PARITY.md. See LICENSE for the Apache 2.0 terms.
