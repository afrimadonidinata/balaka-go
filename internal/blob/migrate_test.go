package blob

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"testing"

	"github.com/afrimadonidinata/balaka-go/internal/security"
)

func migrationTest(t *testing.T, stores ...*Store) {
	t.Helper()
	ctx := t.Context()
	raw := make([]byte, 32)
	rand.Read(raw)
	key := base64.StdEncoding.EncodeToString(raw)
	src := Local(t.TempDir())
	data := []byte("ledger")
	enc, e := security.EncryptFile(key, data)
	if e != nil {
		t.Fatal(e)
	}
	name := "proof-" + rand.Text() + ".enc"
	refs := map[string]string{name: fmt.Sprintf("%x", sha256.Sum256(data))}
	if e = src.Create(ctx, name, enc); e != nil {
		t.Fatal(e)
	}
	for _, dst := range stores {
		r, e := Migrate(ctx, "plan", key, src, dst, refs)
		if e != nil || r.Pending != 1 {
			t.Fatal("plan", r, e)
		}
		if _, e = Migrate(ctx, "verify", key, src, dst, refs); e == nil {
			t.Fatal("missing destination")
		}
		stopped, cancel := context.WithCancel(ctx)
		cancel()
		if _, e = Migrate(stopped, "copy", key, src, dst, refs); e == nil {
			t.Fatal("ignored cancellation")
		}
		for _, want := range []int{1, 0} {
			r, e = Migrate(ctx, "copy", key, src, dst, refs)
			if e != nil || r.Copied != want || r.Verified != 1 {
				t.Fatal("copy", r, e)
			}
		}
		if _, e = Migrate(ctx, "verify", key, dst, src, refs); e != nil {
			t.Fatal("reverse", e)
		}
		src = dst
	}
	conflict := Local(t.TempDir())
	if e = conflict.Create(ctx, name, []byte("different")); e != nil {
		t.Fatal(e)
	}
	if r, e := Migrate(ctx, "copy", key, src, conflict, refs); e == nil || r.Conflicts != 1 {
		t.Fatal("collision")
	}
	if r, e := Migrate(ctx, "copy", key, conflict, src, refs); e == nil || r.Corrupt != 1 {
		t.Fatal("tamper")
	}
	delete(refs, name)
	refs["proof-"+rand.Text()+".enc"] = ""
	if r, e := Migrate(ctx, "plan", key, src, conflict, refs); e == nil || r.Missing != 1 || r.SourceOrphans < 1 {
		t.Fatal("inventory", r)
	}
}
func TestMigration(t *testing.T) { migrationTest(t, Local(t.TempDir())) }
