//go:build staging

package web

import (
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Only the disposable database created by scripts/rehearse.sh is eligible.
func TestStagingFixture(t *testing.T) {
	ctx := t.Context()
	cfg, err := pgxpool.ParseConfig(os.Getenv("STAGING_FIXTURE_URL"))
	if err != nil || cfg.ConnConfig.Host != "127.0.0.1" || cfg.ConnConfig.Database != "balaka_staging" {
		t.Fatal("expected a local staging database")
	}
	db, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	var empty bool
	if err := db.QueryRow(ctx, "SELECT NOT EXISTS(SELECT FROM users) AND NOT EXISTS(SELECT FROM company_config)").Scan(&empty); err != nil || !empty {
		t.Fatal("expected initialized, unused staging schema")
	}
	seedAnnual(t, db, Config{Setup: true, Profile: "staging", Key: os.Getenv("APP_ENCRYPTION_KEY")}, "it-service")
}
