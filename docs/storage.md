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
