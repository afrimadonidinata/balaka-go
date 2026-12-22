package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkLayout(t *testing.T, db *pgxpool.Pool, cfg Config) {
	ctx := t.Context()
	h, e := New(ctx, db, cfg)
	if e != nil {
		t.Fatal(e)
	}
	if submit(h, "it-service") != 303 {
		t.Fatal("setup")
	}
	srv := httptest.NewServer(h)
	defer srv.Close()
	_, e = db.Exec(ctx, `WITH u AS (
 INSERT INTO users(id,username,password,full_name,password_change_required)
 SELECT gen_random_uuid(),'employee',password,'Employee',false FROM users WHERE username='wizard' RETURNING id
)
INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,'EMPLOYEE' FROM u`)
	if e != nil {
		t.Fatal(e)
	}
	if out, err := exec.CommandContext(ctx, "node", "../../browser/layout.mjs", srv.URL).CombinedOutput(); err != nil {
		t.Fatalf("%s: %v", out, err)
	}
}
