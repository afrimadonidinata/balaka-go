package web

import (
	"encoding/json"
	"net/http/httptest"
	"os/exec"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

func checkTransactionPersistence(t *testing.T, db *pgxpool.Pool, cfg Config) {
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
	if _, e = db.Exec(ctx, `WITH u AS (INSERT INTO users(id,username,password,full_name,password_change_required)
 SELECT gen_random_uuid(),'trx-auditor',password,'Audit',false FROM users WHERE username='wizard' RETURNING id)
 INSERT INTO user_roles(id,id_user,role) SELECT gen_random_uuid(),id,'AUDITOR' FROM u`); e != nil {
		t.Fatal(e)
	}
	f := authFixture{db: db, t: t}
	phase := func(name string) {
		t.Helper()
		raw := f.scalar(`SELECT json_build_object(
 'accounts',(SELECT json_object_agg(account_code,id) FROM chart_of_accounts WHERE account_code IN ('1.1.02','1.1.03','4.1.02')),
 'templates',(SELECT json_object_agg(template_name,json_build_object('id',t.id,'bank',l.id)) FROM journal_templates t JOIN journal_template_lines l ON l.id_journal_template=t.id WHERE t.is_current_version AND l.account_hint='BANK'),
 'ids',(SELECT json_object_agg(description,id) FROM transactions),
 'period',(SELECT id FROM fiscal_periods WHERE year=2058 AND month=6))::text`)
		if out, e := exec.CommandContext(ctx, "node", "../../browser/transaction_persistence.mjs", srv.URL, name, raw).CombinedOutput(); e != nil {
			t.Fatal(name, e, string(out))
		}
	}
	check := func(sql string) {
		t.Helper()
		var ok bool
		if e := db.QueryRow(ctx, sql).Scan(&ok); e != nil || !ok {
			t.Fatalf("%s: %v", sql, e)
		}
	}
	ledger := func(want string, n int) {
		t.Helper()
		report, e := (&Server{db: db}).accountLedger(ctx, f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code='5.1.06'"), "2058-02-01", "2058-02-28")
		if e != nil || report["totalDebit"] != json.Number(want) || len(report["entries"].([]obj)) != n {
			t.Fatal(report, e)
		}
	}
	phase("prepare")
	check(`SELECT status='DRAFT' AND transaction_number IS NULL AND transaction_date='2058-01-10' AND amount=10000000
 AND NOT EXISTS(SELECT FROM journal_entries WHERE id_transaction=t.id)
 AND (SELECT array_agg(a.account_code::text ORDER BY a.account_code) FROM transaction_account_mappings m JOIN chart_of_accounts a ON a.id=m.id_account WHERE m.id_transaction=t.id)=ARRAY['1.1.02','4.1.02']
 FROM transactions t WHERE description='Jasa PPN PPh23'`)
	ledger("750000.00", 1)
	check(`SELECT t.status='DRAFT' AND t.transaction_number IS NULL AND f.status='MONTH_CLOSED' AND NOT EXISTS(SELECT FROM journal_entries WHERE id_transaction=t.id)
 FROM transactions t JOIN fiscal_periods f ON f.year=2058 AND f.month=6 WHERE t.description='Periode tutup'`)
	phase("review")
	check(`SELECT t.status='POSTED' AND posted_by='wizard' AND transaction_number SIMILAR TO 'TRX-2058-[0-9]{4}'
 AND (SELECT count(DISTINCT left(journal_number,-3))=1 AND bool_and(right(journal_number,3)='-0'||line_order)
 AND array_agg(a.account_code||'|'||trim_scale(debit_amount)||'|'||trim_scale(credit_amount) ORDER BY line_order)=
 ARRAY['1.1.02|10900000|0','1.1.26|200000|0','4.1.02|0|10000000','2.1.03|0|1100000'] FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account WHERE j.id_transaction=t.id)
 FROM transactions t WHERE description='Jasa PPN PPh23'`)
	check(`SELECT status='VOID' AND void_notes='Salah input nominal' AND void_reason='INPUT_ERROR' AND voided_by='wizard' AND
 (SELECT array_agg(a.account_code||'|'||trim_scale(j.debit_amount)||'|'||trim_scale(j.credit_amount)||'|'||coalesce(o.line_order,0) ORDER BY j.line_order)=
 ARRAY['5.1.06|750000|0|0','1.1.02|0|750000|0','5.1.06|0|750000|1','1.1.02|750000|0|2'] AND bool_and(j.is_reversal=(j.line_order>2))
 FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account LEFT JOIN journal_entries o ON o.id=j.id_reversed_entry WHERE j.id_transaction=t.id)
 FROM transactions t WHERE description='Internet Feb'`)
	ledger("0.00", 0)
	check(`SELECT t.status='POSTED' AND f.status='OPEN' FROM transactions t JOIN fiscal_periods f ON f.year=2058 AND f.month=6 WHERE description='Periode tutup'`)
	check(`SELECT status='DRAFT' AND amount=650000 AND (SELECT array_agg(a.account_code::text) FROM transaction_account_mappings m JOIN chart_of_accounts a ON a.id=m.id_account WHERE m.id_transaction=t.id)=ARRAY['1.1.03'] FROM transactions t WHERE description='Telepon Jan revisi'`)
	check(`SELECT NOT EXISTS(SELECT FROM transactions WHERE description='Hapus draft' AND deleted_at IS NULL)`)
	check(`SELECT split_part(b.transaction_number,'-',3)::int=split_part(a.transaction_number,'-',3)::int+1 AND split_part(y.journal_number,'-',3)::int=split_part(x.journal_number,'-',3)::int+1
 FROM transactions a JOIN journal_entries x ON x.id_transaction=a.id AND x.line_order=1 CROSS JOIN transactions b JOIN journal_entries y ON y.id_transaction=b.id AND y.line_order=1 WHERE a.description='Telepon A' AND b.description='Telepon B'`)
	check(`SELECT status='VOID' AND amount=95000 AND transaction_number IS NOT NULL AND (SELECT count(*) FROM journal_entries WHERE id_transaction=t.id)=4 FROM transactions t WHERE description='Status posted'`)
	phase("postEdit")
	check(`SELECT array_agg(a.account_code||'|'||trim_scale(j.debit_amount)||'|'||trim_scale(j.credit_amount) ORDER BY j.line_order)=ARRAY['5.1.06|650000|0','1.1.03|0|650000'] FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account JOIN transactions t ON t.id=j.id_transaction WHERE t.description='Telepon Jan revisi' AND t.status='POSTED'`)
	before := f.snapshot()
	phase("auditor")
	if before != f.snapshot() {
		t.Fatal("auditor changed business data")
	}
}
