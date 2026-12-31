package web

import (
	"context"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

const creditSchema = `
CREATE TABLE IF NOT EXISTS balaka_pph23_credits(
 id uuid PRIMARY KEY DEFAULT gen_random_uuid(),
 journal uuid NOT NULL REFERENCES transactions(id), company uuid NOT NULL REFERENCES company_config(id),
 taxpayer text NOT NULL, proof text NOT NULL, issued date NOT NULL, amount numeric(19,2) NOT NULL CHECK(amount>0),
 actor text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 status text NOT NULL DEFAULT 'PENDING' CHECK(status IN ('PENDING','VERIFIED','REJECTED','REVERSED')),
 reviewer text, reviewed_at timestamptz, reason text, revoked_by text, revoked_at timestamptz, revocation text,
 UNIQUE(journal,proof));
CREATE UNIQUE INDEX IF NOT EXISTS pph23_active_journal ON balaka_pph23_credits(journal) WHERE status IN ('PENDING','VERIFIED');
CREATE UNIQUE INDEX IF NOT EXISTS pph23_active_certificate ON balaka_pph23_credits(company,proof) WHERE status IN ('PENDING','VERIFIED');`

const creditLedger = `SELECT t.id,t.transaction_date booked,coalesce(t.transaction_number,t.id::text) ref,
 sum(j.debit_amount-j.credit_amount) amount ` + postedSQL + `
 AND a.account_code='1.1.26' AND NOT j.is_reversal GROUP BY t.id`

const nativeCredits = `SELECT d.id_transaction journal,upper(trim(d.bupot_number)) proof,d.tax_amount amount,
 t.transaction_date booked,coalesce(t.transaction_number,t.id::text) ref
 FROM tax_transaction_details d JOIN transactions t ON t.id=d.id_transaction
 WHERE t.deleted_at IS NULL AND t.status='POSTED' AND d.tax_type='PPH_23'
 AND (d.id_invoice_payment IS NOT NULL OR EXISTS(SELECT FROM balaka_settlements s WHERE s.kind='invoice' AND d.id_transaction IN (s.journal,s.reversal)))`

const taxpayerSQL = `translate(coalesce(nullif(c.npwp,''),c.tax_id,''),'.- ','')`
const matchingCredit = `g.amount=m.amount AND extract(year FROM g.booked)=extract(year FROM m.issued)
 AND EXISTS(SELECT FROM company_config c WHERE c.id=m.company AND ` + taxpayerSQL + `=m.taxpayer)
 AND NOT EXISTS(SELECT FROM native n WHERE n.journal=m.journal OR n.proof=m.proof)`

var certificateNumber = regexp.MustCompile(`^[A-Z0-9][A-Z0-9./_-]{0,29}$`)
var taxpayerNumber = regexp.MustCompile(`^[0-9]{15,16}$`)

func taxpayerDigits(s string) string {
	return strings.NewReplacer(".", "", "-", "", " ", "").Replace(s)
}

func linkCredit(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	a["proof"] = strings.ToUpper(value(a, "proof"))
	a["npwp"] = taxpayerDigits(value(a, "npwp"))
	if !certificateNumber.MatchString(value(a, "proof")) || !taxpayerNumber.MatchString(value(a, "npwp")) {
		return conflict
	}
	// Serialize first inserts across both partial unique indexes for this journal.
	var journal string
	if err := tx.QueryRow(ctx, "SELECT id::text FROM transactions WHERE id=$1 FOR UPDATE", a["id"]).Scan(&journal); err != nil {
		return err
	}
	// A retry can only reuse identical evidence. Never reset a review decision.
	return execute(`WITH gl AS (`+creditLedger+`), native AS (`+nativeCredits+`)
 INSERT INTO balaka_pph23_credits AS old(journal,company,taxpayer,proof,issued,amount,actor)
 SELECT g.id,c.id,@npwp,@proof,@date::date,g.amount,@actor FROM gl g CROSS JOIN company_config c
 WHERE g.id=@id::uuid AND g.amount=@amount::numeric AND `+taxpayerSQL+`=@npwp
 AND extract(year FROM g.booked)=extract(year FROM @date::date)
 AND NOT EXISTS(SELECT FROM native WHERE journal=g.id OR proof=@proof)
 ON CONFLICT(journal,proof) DO UPDATE SET proof=old.proof
 WHERE (old.company,old.taxpayer,old.issued,old.amount)=(excluded.company,excluded.taxpayer,excluded.issued,excluded.amount)
 AND old.status IN ('PENDING','VERIFIED')`)(ctx, tx, a)
}

func reviewCredit(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	if value(a, "decision") == "REVERSED" {
		return execute(`UPDATE balaka_pph23_credits SET status='REVERSED',revoked_by=@actor,revoked_at=now(),revocation=@reason WHERE id=@id::uuid AND status='VERIFIED'`)(ctx, tx, a)
	}
	return execute(`WITH gl AS (`+creditLedger+`),native AS (`+nativeCredits+`)
 UPDATE balaka_pph23_credits m SET status=@decision,reviewer=@actor,reviewed_at=now(),reason=@reason
 WHERE m.id=@id::uuid AND m.status='PENDING' AND (@decision='REJECTED' OR
 EXISTS(SELECT FROM gl g WHERE g.id=m.journal AND `+matchingCredit+`))`)(ctx, tx, a)
}

// Native payments (including signed reversals) take precedence even if linked later.
// Recheck eligibility at read time so a void, correction or entity change cannot leave stale credit.
const creditReport = `,native AS (` + nativeCredits + `), gl AS (` + creditLedger + `),
 annual AS (SELECT * FROM gl WHERE extract(year FROM booked)=$1),
 eligible AS (SELECT * FROM native WHERE extract(year FROM booked)=$1),
 manual AS (SELECT m.*,g.ref,coalesce((` + matchingCredit + `),false) valid
 FROM balaka_pph23_credits m LEFT JOIN annual g ON g.id=m.journal WHERE extract(year FROM m.issued)=$1),
 credits AS (SELECT amount FROM eligible UNION ALL SELECT amount FROM manual WHERE status='VERIFIED' AND valid),
 notes AS (
 SELECT concat('Pembayaran · ',ref,' · ',proof) label,amount::text amount,'' status FROM eligible
 UNION ALL SELECT concat('Jurnal · ',coalesce(ref,journal::text),' · ',proof,' · ',issued),amount::text,concat(' · ',status,
 CASE WHEN NOT valid AND status IN ('VERIFIED','PENDING') THEN ' · Tidak cocok atau sudah tercatat, dikecualikan' END) FROM manual
 UNION ALL SELECT concat('Belum diverifikasi · ',g.ref,' · ',g.booked),g.amount::text,'' FROM annual g
 WHERE g.amount>0 AND NOT EXISTS(SELECT FROM eligible e WHERE e.journal=g.id)
 AND NOT EXISTS(SELECT FROM manual m WHERE m.journal=g.id AND m.status IN ('PENDING','VERIFIED') AND m.valid)
 )`
