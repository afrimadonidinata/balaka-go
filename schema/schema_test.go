package schema

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/jackc/pgx/v5"
)

// Use only a disposable database. Roll back the entire baseline after checking it.
func TestPostgresBaseline(t *testing.T) {
	url := os.Getenv("TEST_DATABASE_URL")
	if url == "" {
		t.Skip("set TEST_DATABASE_URL to an empty PostgreSQL database")
	}
	ctx := t.Context()
	db, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close(ctx)
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)
	files, err := filepath.Glob("migration/V*.sql")
	if err != nil || len(files) < 27 {
		t.Fatalf("migration inventory: %v, %d files", err, len(files))
	}
	for _, file := range files {
		sql, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = tx.Exec(ctx, string(sql)); err != nil {
			t.Fatalf("%s: %v", file, err)
		}
	}
	var users int
	if err := tx.QueryRow(ctx, "SELECT count(*) FROM users").Scan(&users); err != nil || users != 1 {
		t.Fatalf("expected one seeded user, got %d (%v)", users, err)
	}
	if _, err := tx.Exec(ctx, "SELECT book_value FROM fixed_assets LIMIT 0"); err != nil {
		t.Fatal(err)
	}
}
