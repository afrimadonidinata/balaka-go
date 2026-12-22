# Universal Object Storage

## Contract

Balaka stores only encrypted bytes. PostgreSQL 18 retains the same opaque
relative names and document metadata. A deployment selects one driver.
A blank APP_STORAGE_DRIVER or local uses APP_UPLOAD_DIR as before, with
uploads disabled when the directory is empty. Remote drivers require an
explicit bucket and ignore the local directory. Invalid settings fail
startup. An unavailable backend never falls back to another store.

| Workflow | Key | Policy |
|---|---|---|
| Company logo (logo.go) | logo-… .enc | Authorized replacement, remove previous object only after committed update |
| Evidence (exchange.go) | proof-… .enc | Verify original checksum after decryption |
| Web and bearer documents (document_endpoint.go) | proof-… .enc | Keep soft-deleted documents for restore and audit |

Each name has 26 uppercase base32 characters after the hyphen and ends
in .enc. Never use original filenames as keys. The service caps plaintext
at 2 MiB and reads at most that limit plus encryption overhead. Existing
authentication, role checks, CSRF, MIME validation and file encryption
remain in the application. Direct signed download links are disabled
because clients cannot decrypt objects and access must be rechecked.

Normal operations need read, create, metadata and delete within one
private prefix. Listing is reserved for offline migration and reconciliation.
Operations honor cancellation and deadlines, distinguish missing objects
from transport failures, and never overwrite an existing key. Treat
uncertain commits as potentially successful. Retain their objects until
offline reconciliation. A missing or mismatched referenced object blocks
cutover. No automatic garbage collection or session replication.

## Configure a private store

Use an image built from this feature or a subsequent release. v0.2.0 and
earlier ignore the storage variables. Verify the image and keep writes
paused until a disposable upload has been read back from the intended
backend. Set APP_STORAGE_DRIVER to local, s3 or gcs. For remote drivers set
APP_STORAGE_BUCKET to an existing private bucket name and optionally set
APP_STORAGE_PREFIX to a dedicated path such as uat/balaka, without leading
or trailing slashes. Use a different prefix for every environment.

| Provider | Driver | APP_STORAGE_REGION | APP_STORAGE_ENDPOINT | APP_STORAGE_PATH_STYLE |
|---|---|---|---|---|
| AWS S3 | s3 | actual region, e.g. ap-southeast-1 | empty | false |
| Cloudflare R2 | s3 | auto | https://ACCOUNT_ID.r2.cloudflarestorage.com | true |
| MinIO | s3 | configured region, e.g. us-east-1 | https://minio.example.org | true |
| DigitalOcean Spaces | s3 | e.g. sgp1 | https://sgp1.digitaloceanspaces.com | false |
| Wasabi | s3 | e.g. us-east-1 | https://s3.us-east-1.wasabisys.com | false |
| Google Cloud Storage | gcs | empty | empty | false |

Treat these as configuration examples. Verify conditional creates
(If-None-Match for S3, generation zero for GCS), prefix isolation, object
sizes, checksums, negative permissions and recovery before adoption.
MinIO and fake-gcs-server are exercised in CI. See #115 for real cloud
validation. The GCS emulator cannot validate IAM, Workload Identity or
production TLS. Never set STORAGE_EMULATOR_HOST outside isolated tests.

Disable public access, ACL-based sharing and anonymous listing at the
bucket. Grant the app only GetObject, PutObject and DeleteObject on the
dedicated prefix, or corresponding GCS object permissions. S3 may return
403 for a missing key without ListBucket. Grant prefix-scoped ListBucket
or GCS list to the offline migration principal. Limit its source to
read/list and its destination to read/list/create. Never allow an
untrusted endpoint to receive credentials. Use HTTPS with a trusted CA.
Only IPv4 loopback supports plain HTTP for S3 tests.

Prefer AWS SDK default credentials via IAM roles or web identity. For
compatible providers inject APP_STORAGE_ACCESS_KEY and APP_STORAGE_SECRET_KEY
together, plus APP_STORAGE_SESSION_TOKEN for temporary credentials. GCS
uses Application Default Credentials, preferably Workload Identity. Leave
S3 settings empty for GCS. If a mounted credentials file is unavoidable,
mount it read-only and set GOOGLE_APPLICATION_CREDENTIALS inside the app.
Keep secrets in the platform secret manager. Rotate credentials by
introducing new permissions, restarting and checking upload/read/delete,
then retiring old credentials. Preserve APP_ENCRYPTION_KEY separately.
Rotating storage credentials does not re-encrypt objects.

## Deployment

* [Compose](uat.md) — configure the private .env.uat using the example.
  During migration keep the original uploads mount. After verification,
  Compose 2.24.4+ can add `-f compose.storage.yaml` after compose.uat.yaml
  to remove the mount and disable the local directory. Include the same
  files in every operation. Keep compose.https.yaml last if used. Use
  `config --quiet` to avoid printing secrets. Recreate the app and check
  the logo and a test document. Keep the original volume for rollback.
* [Kubernetes](uat-kubernetes.md) — follow the normal dependencies and init
  instructions. Before applying the remote app, edit the image, origin
  and authentication settings in deploy/kubernetes/app.yaml. Create a
  private file outside Git containing only APP_STORAGE_* variables for
  s3 or gcs, including the driver and bucket. With the namespace function
  from the guide, run the following for the remote app instead of applying
  app.yaml directly. The Kustomize overlay omits the uploads claim and
  mount. Keep the database PVC. Use a dedicated annotated service account
  for workload identity and verify the platform projects its identity token.
  Keep local-only setup private as in the cluster guide. For a new install
  first complete private setup, then migrate any initial uploads before
  switching to the overlay. Do not prune the old PVC.

```bash
k create secret generic balaka-storage --from-env-file=/secure/storage.env
k apply -k deploy
k rollout status deployment/balaka
```

## Offline migration and reconciliation

1. Stop application writes and scheduled jobs. Take a consistent database
   dump, uploads backup and a separate secure copy of the encryption key.
   Keep the database running. No schema upgrade occurs in migration mode.
2. Run the new binary with DATABASE_URL, APP_ENCRYPTION_KEY and the
   **source** APP_STORAGE_* settings. For a local source set APP_UPLOAD_DIR.
   Configure the destination with TARGET_STORAGE_* equivalents, or
   TARGET_STORAGE_DRIVER=local and TARGET_UPLOAD_DIR. Create local directories
   beforehand, writable by UID 10001 in the container. Use distinct roots.
3. Run the commands below. In Compose keep the original mounts and use
   `uat run --rm --no-deps --env-from-file /secure/target.env app -storage-migrate plan`
   and the corresponding copy and verify commands. Use Compose with
   --env-from-file support or inject the variables via a private override.
   For Kubernetes run a single offline Job using the same binary and secrets,
   mounting the old PVC for local data after scaling the app to zero.

```bash
balaka -storage-migrate plan
balaka -storage-migrate copy
balaka -storage-migrate verify
```

Plan validates the source and reports pending copies without writing.
Copy resumes after interruption and verifies every existing destination
against source ciphertext length and SHA-256. It also decrypts the source
and checks stored document checksums. Never substitute an ETag for SHA-256.
Require exit code zero on verify, Verified equal to References, and zero
Pending, Missing, Corrupt and Conflicts. Review SourceOrphans and TargetOrphans
separately. These counts cover managed filenames only. Compare the bucket
inventory with company_config.company_logo_path and documents.storage_path,
including soft-deleted rows. Investigate uncertain commits and quarantine
unreferenced objects only after backup and review. No automatic deletion.
Resolve collisions by choosing a fresh prefix. Restore missing objects from
backup. For permission or timeout failures check endpoint, trust chain,
IAM, prefix and network, then rerun the same command.

4. Switch APP_* settings to the verified target, remove migration privileges,
   start a single instance, verify access and compare balances and attachments.
   Resume writes only after acceptance.

## Backup and rollback

Keep a versioned encrypted backup or an independent protected replica in
addition to the live bucket. With writes paused, capture the PostgreSQL dump,
object versions and keys at the same point in time. Record the image digest,
driver, prefix and checksums. Test restore into a clean database and private
prefix with the original encryption key. Verify all referenced files and
sample downloads. Store key recovery material separately from backups.

Before new writes, roll back by restoring the previous app, database and
matching file snapshot. After new writes, stop the app and preserve the new
database and store. Reverse the migration into a clean destination with
the current compatible database, run verify and reconcile changes before
downgrading. v0.2.0 requires local uploads. A storage switch alone does
not restore database changes. Retain both stores until acceptance.

Run `bash scripts/test-storage.sh` after installing the browser dependencies
from README.md. It starts isolated PostgreSQL 18, MinIO and fake-gcs-server
containers on loopback with disposable credentials and data.
