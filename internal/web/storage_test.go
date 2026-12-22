package web

import (
	"bytes"
	"net/http/httptest"
	"os"
	"os/exec"
	"testing"

	"github.com/afrimadonidinata/balaka-go/internal/blob"
	"github.com/jackc/pgx/v5/pgxpool"
)

func remoteStorage(t *testing.T, db *pgxpool.Pool, cfg Config, driver string) {
	ctx := t.Context()
	c := blob.Config{Driver: driver, Bucket: "balaka-test", Prefix: "browser"}
	if driver == "s3" {
		c.Region = "us-east-1"
		c.Endpoint = os.Getenv("TEST_MINIO")
		c.Access = os.Getenv("MINIO_ROOT_USER")
		c.Secret = os.Getenv("MINIO_ROOT_PASSWORD")
		c.PathStyle = "true"
	}
	store, e := blob.Open(ctx, c)
	if e != nil {
		t.Fatal(e)
	}
	defer store.Close()
	cfg.Store = store
	cfg.UploadDir = ""

	h, e := New(ctx, db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if submit(h, "it-service") != 303 {
		t.Fatal("setup")
	}
	f := authFixture{t: t, h: h, db: db, csrf: "testcsrf"}
	f.service("transactions:post")
	id := f.scalar(`INSERT INTO transactions(id,transaction_date,id_journal_template,amount,description)
 SELECT gen_random_uuid(),current_date,id,1000,'Storage' FROM journal_templates LIMIT 1 RETURNING id::text`)
	pdf := []byte("%PDF-1.4\n%%EOF")
	f.upload("/api/transactions/"+id+"/documents", "receipt.pdf", pdf, nil, 201)
	f.upload("/api/transactions/00000000-0000-4000-8000-000000000001/documents", "rollback.pdf", pdf, nil, 409)
	f.service("tax-export:read")
	f.upload("/api/transactions/"+id+"/documents", "denied.pdf", pdf, nil, 403)
	srv := httptest.NewServer(h)
	defer srv.Close()
	cmd := exec.CommandContext(ctx, "node", "../../browser/storage.mjs", srv.URL)
	if out, e := cmd.CombinedOutput(); e != nil {
		t.Fatal(e, string(out))
	}
	refs, e := blob.Inventory(ctx, db)
	if e != nil || len(refs) == 0 {
		t.Fatal("inventory", e)
	}
	for key := range refs {
		b, err := store.Read(ctx, key)
		if err != nil || !bytes.HasPrefix(b, []byte("ENCF\x01")) || bytes.Contains(b, []byte("%PDF")) {
			t.Fatal("encrypted upload", err)
		}
	}
	local := blob.Local(t.TempDir())
	r, e := blob.Migrate(ctx, "copy", cfg.Key, store, local, refs)
	if e != nil || r.SourceOrphans != 0 || r.Verified != len(refs) {
		t.Fatal(r, e)
	}
}
