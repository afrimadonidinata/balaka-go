package web

import (
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkTagCRUD(t *testing.T, db *pgxpool.Pool, cfg Config, mode string) {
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
	f := authFixture{db: db, t: t}
	if _, err := db.Exec(ctx, `WITH u AS (INSERT INTO users(id,username,password,full_name,password_change_required)
 SELECT gen_random_uuid(),'staff',password,'Staff',false FROM users WHERE username='wizard' RETURNING id)
 INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,'STAFF' FROM u`); err != nil {
		t.Fatal(err)
	}
	raw := f.scalar(`SELECT json_build_object('templateId',j.id,'line',l.id,
 'bank',(SELECT id FROM chart_of_accounts WHERE account_code='1.1.02'))::text
 FROM journal_templates j JOIN journal_template_lines l ON l.id_journal_template=j.id
 WHERE j.template_name='Bayar Beban Listrik' AND j.is_current_version AND l.account_hint='BANK'`)
	if out, err := exec.CommandContext(ctx, "node", "../../browser/tag_crud.mjs", srv.URL, mode, raw).CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	query := `SELECT string_agg(concat_ws('/',code,name,description,active),',' ORDER BY code) FROM tag_types WHERE deleted_at IS NULL AND code LIKE 'TC47%'`
	want := "TC47A/Daftar Tipe/Deskripsi daftar/t,TC47B/Hanya Lihat//t,TC47EDIT/Sudah Diedit/Baru/f,TC47NEW/Tipe Baru TC47NEW/Tipe label baru untuk test/t"
	if mode == "tags" {
		query = `SELECT string_agg(concat_ws('/',g.code,a.code,a.name,a.description,a.active),',' ORDER BY g.code,a.code) FROM tags a JOIN tag_types g ON g.id=a.id_tag_type WHERE a.deleted_at IS NULL AND g.code LIKE 'LC47%'`
		want = "LC47A/DUPTAG/Duplikat 1//t,LC47A/EDTAG/Sudah Diedit/Baru/f,LC47A/LST/Daftar Label/Deskripsi label/t,LC47A/MKT/Marketing/Departemen Marketing/t,LC47A/USED/Dipakai//t,LC47A/VIEW/Hanya Lihat//t,LC47B/DUPTAG/Duplikat Tipe Lain//t"
		if f.scalar(`SELECT count(*)::text FROM transaction_tags b JOIN tags a ON a.id=b.id_tag JOIN transactions t ON t.id=b.id_transaction WHERE a.code='USED' AND t.status='DRAFT'`) != "1" {
			t.Fatal("missing draft tag")
		}
	}
	if got := f.scalar(query); got != want {
		t.Fatalf("stored %q, want %q", got, want)
	}
}
