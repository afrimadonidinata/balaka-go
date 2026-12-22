package blob

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/aws/aws-sdk-go-v2/service/s3"
)

func TestConfiguration(t *testing.T) {
	for _, c := range []Config{{Driver: "unknown"}, {Driver: "s3"}, {Driver: "gcs", Bucket: "demo", Prefix: "../escape"}, {Driver: "s3", Bucket: "demo", Region: "auto", Access: "partial"}, {Driver: "s3", Bucket: "demo", Region: "auto", Endpoint: "http://example.org"}, {Driver: "gcs", Bucket: "demo", Token: "invalid"}} {
		if _, err := Open(t.Context(), c); err == nil {
			t.Fatal("accepted invalid settings")
		}
	}
	if s, e := Open(t.Context(), Config{}); s != nil || e != nil {
		t.Fatal("uploads enabled")
	}
}

func TestLocal(t *testing.T) {
	dir := t.TempDir()
	s := Local(dir)
	contract(t, s)
	outside := filepath.Join(t.TempDir(), "outside")
	if err := os.WriteFile(outside, []byte("protected"), 0600); err != nil {
		t.Fatal(err)
	}
	key := "logo-" + rand.Text() + ".enc"
	if err := os.Symlink(outside, filepath.Join(dir, key)); err != nil {
		t.Fatal(err)
	}
	if _, e := s.Read(t.Context(), key); e == nil {
		t.Fatal("followed symlink")
	}
	if err := s.Create(t.Context(), key, []byte("changed")); err == nil {
		t.Fatal("replaced symlink")
	}
	if _, err := s.Read(t.Context(), "../"+key); err == nil {
		t.Fatal("traversal")
	}
}

func contract(t *testing.T, s *Store) {
	t.Helper()
	ctx := t.Context()
	key := "proof-" + rand.Text() + ".enc"
	data := bytes.Repeat([]byte("data"), 300000)
	if _, err := s.Read(ctx, key); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("missing: %v", err)
	}
	if err := s.Create(ctx, key, data); err != nil {
		t.Fatal(err)
	}
	if err := s.Create(ctx, key, []byte("overwrite")); err == nil {
		t.Fatal("overwrite")
	}
	if n, e := s.Size(ctx, key); e != nil || n != int64(len(data)) {
		t.Fatal(n, e)
	}
	if b, e := s.Read(ctx, key); e != nil || !bytes.Equal(data, b) {
		t.Fatal("read", e)
	}
	names, e := s.list(ctx, s.prefix)
	if e != nil || len(names) != 1 || names[0] != s.prefix+key {
		t.Fatal("list", names, e)
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, e := s.Read(canceled, key); e == nil {
		t.Fatal("ignored cancellation")
	}
	for range 2 {
		if e := s.Delete(ctx, key); e != nil {
			t.Fatal(e)
		}
	}
	if _, e := s.Read(ctx, key); !errors.Is(e, fs.ErrNotExist) {
		t.Fatal("delete", e)
	}
}

func TestRemote(t *testing.T) {
	endpoint := os.Getenv("TEST_MINIO")
	if endpoint == "" {
		return
	}
	if !strings.HasPrefix(endpoint, "http://127.0.0.1:") || !strings.HasPrefix(os.Getenv("STORAGE_EMULATOR_HOST"), "http://127.0.0.1:") {
		t.Fatal("only local emulators")
	}
	ctx := t.Context()
	cfg := Config{Driver: "s3", Bucket: "balaka-test", Prefix: "uat/files", Region: "us-east-1", Endpoint: endpoint, Access: os.Getenv("MINIO_ROOT_USER"), Secret: os.Getenv("MINIO_ROOT_PASSWORD"), PathStyle: "true"}
	a, e := Open(ctx, cfg)
	if e != nil {
		t.Fatal(e)
	}
	defer a.Close()
	_, e = a.backend.(*s3Store).client.CreateBucket(ctx, &s3.CreateBucketInput{Bucket: &cfg.Bucket})
	if e != nil {
		t.Fatal(e)
	}
	b, e := Open(ctx, Config{Driver: "gcs", Bucket: cfg.Bucket, Prefix: cfg.Prefix})
	if e != nil {
		t.Fatal(e)
	}
	defer b.Close()
	if e = b.backend.(*gcsStore).bucket.Create(ctx, "test", nil); e != nil {
		t.Fatal(e)
	}
	t.Run("MinIO", func(t *testing.T) { contract(t, a) })
	t.Run("GCS", func(t *testing.T) { contract(t, b) })
	migrationTest(t, a, b, Local(t.TempDir()))
	key := "proof-" + rand.Text() + ".enc"
	if e = a.Create(ctx, key, []byte("private")); e != nil {
		t.Fatal(e)
	}
	res, e := http.Get(endpoint + "/" + cfg.Bucket + "/" + a.prefix + key)
	if e != nil {
		t.Fatal(e)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusForbidden {
		t.Fatal("anonymous access", res.StatusCode)
	}
}
