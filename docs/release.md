# Staging release and rollback

Run **Actions → Staging release rehearsal → Run workflow** on the candidate revision.
Pull requests targeting main and pushes to main also run it. The staging environment
uses an ephemeral GitHub runner and a new PostgreSQL 18 container. It has no
production target, publishes no tag and requires no deployment credentials.
For a local run use a clean full checkout, Docker, Go from go.mod, Node 24,
OpenSSL and a free loopback port 10000.

```sh
npm ci --prefix browser
browser/node_modules/.bin/playwright install --only-shell chromium
bash scripts/rehearse.sh
```

1. Build the pinned previous Go revision (9e43b16) and candidate. Review the
   baseline in scripts/rehearse.sh before each release cycle. Check binary
   hashes on each launch and commit IDs in Chromium. The disposable wizard
   account runs without MFA enforcement. Keep this exception confined to the runner.
2. Load the Java IT-service 2025 fixture before closing. Compare all 18 nonzero
   balances to expected-balances.csv. Check the rendered trial balance, net
   income (Rp793,679,140.04 before rounding), assets (Rp1,365,787,140.04)
   and net cash flow (Rp1,274,812,140). Save the four API responses privately.
3. Stop writes by stopping the server. Save a custom-format pg_dump and the
   upload directory together. Keep the encryption key separately in memory.
   Start the candidate against the original database, verify the statements
   and decrypted logo, then buy a Rp48,000,000 computer and verify both accounts.
4. Stop the candidate, verify backup hashes and restore to an empty database
   and separate upload directory. Check the journal, transaction and migration
   history digest. Restart the previous binary with the original key and repeat
   the checks. The purchase must be absent. The job discards the databases,
   backups and key on exit. Retain the run URL and summary as evidence.

Any failure blocks release. Investigate and repeat from a clean runner.
This measures recovery on synthetic data only. It exercises Go-to-Go rollback,
not migration of a live Java database. Production cutover remains blocked
pending parity review (#47), a representative data rehearsal, verified key
recovery and explicit owner approval. Freeze writes for a real cutover.
If writes have resumed, preserve and reconcile them before switching back
or restoring a snapshot, since a restore alone loses later transactions.

## Docker images on GHCR

Publish a GitHub Release from a reviewed commit with a SemVer tag such as
`v1.2.3` or `v1.2.3-rc.1`. The leading v is optional. Use a unique version
for every release, including prereleases. Build metadata (+...) is unsupported.
The [image workflow](../.github/workflows/image.yml) strips the leading v
and pushes only the exact Linux amd64 version after a PostgreSQL 18 smoke test that creates an administrator and checks that auto setup stays closed across a container restart.
Drafts, tag pushes and pull requests do not publish. No floating tags are updated.
The workflow uses the built-in GITHUB_TOKEN with packages write access.

```sh
docker pull ghcr.io/afrimadonidinata/balaka-go:1.2.3
```

For private packages, authenticate to ghcr.io with read access first.
The image listens on port 10000 on all container interfaces via APP_LISTEN_ADDR.
For local setup publish only to loopback with `-p 127.0.0.1:10000:10000`
on a trusted Docker network. Persist /uploads with write access for UID 10001.
Follow the [startup instructions](../README.md#start-a-local-instance) for
database initialization and secrets. Publishing an image does not deploy it.
