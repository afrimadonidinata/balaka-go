package schema

import (
	"github.com/jackc/pgx/v5"
	"os"
	"testing"
)

func TestRestoredDatabase(t *testing.T) {
	url := os.Getenv("RESTORED_TEST_URL")
	if url == "" {
		t.Skip("use scripts/test-postgres.sh for the disposable restore fixture")
	}
	ctx := t.Context()
	connect := func() *pgx.Conn {
		db, err := pgx.Connect(ctx, url)
		if err != nil {
			t.Fatal(err)
		}
		return db
	}
	db := connect()
	defer db.Close(ctx)
	if db.Config().Database != "balaka_restore_test" {
		t.Fatal("expected disposable restore database")
	}
	read := func(q string) string {
		var v string
		if err := db.QueryRow(ctx, q).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	const history = "SELECT json_agg(h ORDER BY installed_rank)::text FROM flyway_schema_history h WHERE installed_rank<=26"
	const balances = `SELECT string_agg(account_code||'='||net,',' ORDER BY account_code)
 FROM (SELECT account_code,sum(debit_amount-credit_amount) net FROM journal_entries j
 JOIN chart_of_accounts a ON a.id=j.id_account GROUP BY account_code) b`
	before := read(history)
	if read("SELECT count(*)::text FROM flyway_schema_history") != "26" {
		t.Fatal("expected V028")
	}
	original := read(balances)
	if original != "TEST01=1234.57,TEST02=-1234.57" {
		t.Fatal(original)
	}

	// Corrupt the fixture and require rejection before any V029 DDL.
	exec := func(q string) {
		if _, err := db.Exec(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	exec("UPDATE flyway_schema_history SET checksum=checksum+1 WHERE installed_rank=1")
	if UpgradeExisting(ctx, db) == nil {
		t.Fatal("accepted checksum drift")
	}
	exec("UPDATE flyway_schema_history SET checksum=checksum-1 WHERE installed_rank=1")
	if read("SELECT (to_regclass('public.decision_requests') IS NULL)::text") != "true" {
		t.Fatal("unexpected DDL")
	}

	// A conflict after the first CREATE must roll back both DDL and history.
	exec("CREATE TABLE decision_options (id integer)")
	if UpgradeExisting(ctx, db) == nil {
		t.Fatal("expected DDL conflict")
	}
	if read("SELECT (to_regclass('public.decision_requests') IS NULL)::text") != "true" || read("SELECT count(*)::text FROM flyway_schema_history") != "26" {
		t.Fatal("partial upgrade")
	}
	exec("DROP TABLE decision_options")
	var after string
	for i := 0; i < 2; i++ {
		startup := connect()
		err := UpgradeExisting(ctx, startup)
		startup.Close(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if read(history) != before || read(balances) != original {
			t.Fatal("history or balances changed")
		}
		if read("SELECT count(*)::text FROM flyway_schema_history") != "27" || read("SELECT count(*)::text FROM decision_requests") != "0" {
			t.Fatal("V029 not applied")
		}
		current := read("SELECT json_agg(h ORDER BY installed_rank)::text FROM flyway_schema_history h")
		if i == 1 && current != after {
			t.Fatal("second startup modified history")
		}
		after = current
	}
}
