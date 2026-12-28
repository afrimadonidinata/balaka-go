package web

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

const settlementSchema = `
CREATE TABLE IF NOT EXISTS balaka_accruals(
 kind text NOT NULL,document_id uuid NOT NULL, recognized date NOT NULL,
 control uuid NOT NULL REFERENCES chart_of_accounts(id), actor text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 PRIMARY KEY(kind,document_id));
CREATE TABLE IF NOT EXISTS balaka_settlements(
 kind text NOT NULL,document_id uuid NOT NULL,reference text NOT NULL,request jsonb NOT NULL,
 payment uuid UNIQUE NOT NULL,journal uuid UNIQUE NOT NULL REFERENCES transactions(id),
 effective date NOT NULL,gross numeric(19,2) NOT NULL CHECK(gross>0),withheld numeric(19,2) NOT NULL,
 actor text NOT NULL, created_at timestamptz NOT NULL DEFAULT now(),
 reversal uuid UNIQUE REFERENCES transactions(id), reversed_on date,reversed_by text,reason text,reversed_at timestamptz,
 PRIMARY KEY(kind,document_id,reference), FOREIGN KEY(kind,document_id) REFERENCES balaka_accruals);
CREATE UNIQUE INDEX IF NOT EXISTS balaka_settlement_movement
 ON balaka_settlements(kind,((request->>'Bank')::uuid),effective,reference);
CREATE UNIQUE INDEX IF NOT EXISTS balaka_settlement_proof ON balaka_settlements(kind,(request->>'Proof')) WHERE withheld>0 AND reversal IS NULL;`

const earlyPayment = invoiceRule("Pembayaran lama mendahului pengakuan. Periksa tanggal jurnal atau rekonsiliasi uang muka sebelum menautkan dokumen.")

type settlementInput struct {
	Action, Date, Reference, Bank, Amount, Journal, Proof, Object, Base, Rate, Reason, Legacy string
}
type accrual struct {
	kind, id, number, status, control, recognized string
	total, paid                                   decimal.Decimal
}

func (d accrual) sql(q string) string { return agingNames(d.kind == "invoice").Replace(q) }
func (d accrual) signed(v decimal.Decimal) decimal.Decimal {
	if d.kind == "bill" {
		return v.Neg()
	}
	return v
}

// Either adopt an unallocated manual journal bearing the document reference,
// or verify all recognition groups created by billingDrafts together.
func (d accrual) link(ctx context.Context, tx pgx.Tx, user, num string) error {
	if d.recognized != "" || d.paid.GreaterThan(d.total) || d.status == "PAID" && !d.paid.Equal(d.total) {
		return conflict
	}
	if num != "" {
		tag, err := tx.Exec(ctx, `UPDATE transactions SET source_document_type=upper($1::text),source_document_id=$2
 WHERE transaction_number=$3 AND reference_number=$4 AND source_document_id IS NULL AND source_document_type IS NULL
 AND status='POSTED' AND NOT closing_entry AND deleted_at IS NULL
 AND NOT EXISTS(SELECT FROM transactions WHERE source_document_type=upper($1::text) AND source_document_id=$2 AND deleted_at IS NULL)
 AND NOT EXISTS(SELECT FROM invoices WHERE id_transaction=transactions.id)
 AND NOT EXISTS(SELECT FROM bills WHERE id_transaction=transactions.id)`, d.kind, d.id, num, d.number)
		if err != nil || tag.RowsAffected() != 1 {
			return conflict
		}
	}
	rows, err := tx.Query(ctx, `SELECT id FROM transactions WHERE source_document_type=upper($1::text) AND source_document_id=$2 AND deleted_at IS NULL ORDER BY id FOR UPDATE`, d.kind, d.id)
	if err != nil {
		return err
	}
	rows.Close()
	if rows.Err() != nil {
		return rows.Err()
	}
	var date string
	err = tx.QueryRow(ctx, `SELECT min(t.transaction_date)::text FROM transactions t
 LEFT JOIN journal_entries j ON j.id_transaction=t.id AND j.deleted_at IS NULL AND j.voided_at IS NULL
 WHERE t.source_document_type=upper($1::text) AND t.source_document_id=$2 AND t.deleted_at IS NULL
 HAVING bool_and(EXISTS(SELECT FROM chart_of_accounts c WHERE c.id=j.id_account AND c.active AND NOT c.is_header AND NOT c.is_cash_bank AND c.deleted_at IS NULL))
 AND bool_or(EXISTS(SELECT FROM chart_of_accounts c WHERE c.id=j.id_account AND c.account_type=CASE WHEN $1='invoice' THEN 'REVENUE' ELSE 'EXPENSE' END))
 AND bool_and(t.status='POSTED' AND j.posted_at IS NOT NULL) AND count(DISTINCT t.transaction_date)=1
 AND sum(j.debit_amount-j.credit_amount) FILTER(WHERE j.id_account=$3)=$4
 AND sum(j.debit_amount)=abs($4::numeric) AND sum(j.credit_amount)=abs($4::numeric)`, d.kind, d.id, d.control, d.signed(d.total)).Scan(&date)
	if err != nil {
		return conflict
	}
	var early bool
	if err = tx.QueryRow(ctx, d.sql("SELECT EXISTS(SELECT FROM DOC_payments WHERE id_DOC=$1 AND payment_date<$2)"), d.id, date).Scan(&early); err != nil {
		return err
	}
	if early {
		return earlyPayment
	}
	_, err = tx.Exec(ctx, "INSERT INTO balaka_accruals(kind,document_id,recognized,control,actor) VALUES($1,$2,$3,$4,$5)", d.kind, d.id, date, d.control, user)
	return err
}

func (d accrual) apply(ctx context.Context, tx pgx.Tx, user string, in settlementInput) (string, error) {
	err := tx.QueryRow(ctx, d.sql(`SELECT DOC_number,status,amount+tax_amount FROM DOCs
 WHERE id=$1 AND status NOT IN ('DRAFT','CANCELLED') AND id_transaction IS NULL FOR UPDATE`), d.id).Scan(&d.number, &d.status, &d.total)
	if err != nil {
		return "", conflict
	}
	err = tx.QueryRow(ctx, d.sql(`SELECT c.id_CONTROL_account::text,coalesce(a.recognized::text,''),
 (SELECT coalesce(sum(amount),0) FROM DOC_payments WHERE id_DOC=$1)
 FROM company_config c LEFT JOIN balaka_accruals a ON a.kind='DOC' AND a.document_id=$1
 WHERE (a.control IS NULL OR a.control=c.id_CONTROL_account)
 AND NOT EXISTS(SELECT FROM balaka_aging_adjustments WHERE kind='DOC' AND document_id=$1)`), d.id).Scan(&d.control, &d.recognized, &d.paid)
	if err != nil {
		return "", conflict
	}
	if in.Action == "link" {
		return "", d.link(ctx, tx, user, in.Journal)
	}
	if d.recognized == "" || in.Reference == "" || len(in.Reference) > 100 || in.Date < d.recognized {
		return "", invalid
	}
	if in.Action == "reverse" {
		return d.reverse(ctx, tx, user, in)
	}
	if in.Action != "pay" || !money.MatchString(in.Amount) {
		return "", invalid
	}
	payload, _ := json.Marshal(in)
	var existing string
	err = tx.QueryRow(ctx, "SELECT journal::text FROM balaka_settlements WHERE kind=$1 AND document_id=$2 AND reference=$3 AND request=$4::jsonb AND reversal IS NULL", d.kind, d.id, in.Reference, payload).Scan(&existing)
	if err == nil {
		return existing, nil
	}
	if err != pgx.ErrNoRows {
		return "", err
	}
	var used bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM balaka_settlements WHERE kind=$1 AND document_id=$2 AND reference=$3)", d.kind, d.id, in.Reference).Scan(&used); err != nil || used {
		return "", conflict
	}
	gross := dec(in.Amount)
	if !gross.IsPositive() {
		return "", invalid
	}
	var payment string
	if in.Legacy != "" {
		if in.Journal == "" || !uuid.MatchString(in.Legacy) {
			return "", invalid
		}
		err = tx.QueryRow(ctx, d.sql(`SELECT p.id::text FROM DOC_payments p WHERE p.id=$1 AND id_DOC=$2 AND payment_date=$3 AND amount=$4 AND reference_number=$5
 AND NOT EXISTS(SELECT FROM balaka_settlements WHERE payment=p.id)
 AND coalesce((to_jsonb(p)->>'pph23_withheld')::numeric,0)=0 FOR UPDATE`), in.Legacy, d.id, in.Date, gross, in.Reference).Scan(&payment)
		if err != nil {
			return "", conflict
		}
	} else {
		var pending bool
		err = tx.QueryRow(ctx, d.sql("SELECT EXISTS(SELECT FROM DOC_payments p WHERE id_DOC=$1 AND NOT EXISTS(SELECT FROM balaka_settlements WHERE payment=p.id))"), d.id).Scan(&pending)
		if err != nil || pending {
			return "", conflict
		}
		if gross.Add(d.paid).GreaterThan(d.total) || d.status == "PAID" {
			return "", conflict
		}
	}
	var afterReversal bool
	if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM balaka_settlements WHERE kind=$1 AND document_id=$2 AND reversed_on>$3)", d.kind, d.id, in.Date).Scan(&afterReversal); err != nil || afterReversal {
		return "", conflict
	}
	if err = openPeriod(ctx, tx, in.Date); err != nil {
		return "", err
	}
	var bank string
	if err = tx.QueryRow(ctx, `SELECT id::text FROM chart_of_accounts WHERE id=$1 AND active AND NOT is_header AND is_cash_bank AND deleted_at IS NULL FOR SHARE`, in.Bank).Scan(&bank); err != nil || bank == d.control {
		return "", invalid
	}
	tax := decimal.Zero
	var taxID string
	if in.Rate != "" || in.Proof != "" || in.Base != "" || in.Object != "" {
		if len(in.Proof) > 30 || len(in.Object) > 20 || in.Proof == "" || in.Object == "" || !money.MatchString(in.Base) || (in.Rate != "2" && (d.kind != "bill" || in.Rate != "4")) {
			return "", invalid
		}
		base := dec(in.Base)
		tax = base.Mul(dec(in.Rate)).Shift(-2).Round(2)
		if base.GreaterThan(gross) || !tax.IsPositive() {
			return "", invalid
		}
		code := "1.1.26"
		if d.kind == "bill" {
			code = "2.1.21"
			var valid bool
			if err = tx.QueryRow(ctx, `SELECT active AND coalesce(payee_type,'BADAN')='BADAN' AND (coalesce(npwp,'')<>'')=$2 FROM vendors WHERE id=(SELECT id_vendor FROM bills WHERE id=$1)`, d.id, in.Rate == "2").Scan(&valid); err != nil || !valid {
				return "", invalid
			}
		}
		taxID, err = taxAccount(ctx, tx, code)
		if err != nil || taxID == bank || taxID == d.control {
			return "", invalid
		}
	}
	lines := []line{entry(bank, d.signed(gross.Sub(tax))), entry(d.control, d.signed(gross).Neg())}
	if tax.IsPositive() {
		lines = append(lines, entry(taxID, d.signed(tax)))
	}
	journal, err := d.post(ctx, tx, user, in, lines)
	if err != nil {
		return "", err
	}
	if payment == "" {
		err = tx.QueryRow(ctx, d.sql(`INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method,reference_number)
 SELECT $1,$2,$3,'TRANSFER',$4::text WHERE NOT EXISTS(SELECT FROM DOC_payments WHERE id_DOC=$1 AND reference_number=$4) RETURNING id::text`), d.id, in.Date, gross, in.Reference).Scan(&payment)
		if err != nil {
			return "", err
		}
	}
	if tax.IsPositive() {
		if err = d.withholding(ctx, tx, in, journal, payment, gross, tax); err != nil {
			return "", err
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO balaka_settlements(kind,document_id,reference,request,payment,journal,effective,gross,withheld,actor)
 VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, d.kind, d.id, in.Reference, payload, payment, journal, in.Date, gross, tax, user)
	if err != nil {
		return "", err
	}
	if in.Legacy != "" {
		return journal, nil
	}
	_, err = tx.Exec(ctx, d.sql("UPDATE DOCs SET status=CASE WHEN $2 THEN 'PAID' ELSE 'PARTIAL' END,paid_at=CASE WHEN $2 THEN $3::date END WHERE id=$1"), d.id, gross.Add(d.paid).Equal(d.total), in.Date)
	return journal, err
}

func (d accrual) post(ctx context.Context, tx pgx.Tx, user string, in settlementInput, lines []line) (string, error) {
	var id string
	var err error
	if in.Journal == "" {
		// An imported bank posting must be explicitly matched, never silently duplicated.
		var imported bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM transactions t JOIN journal_entries j ON j.id_transaction=t.id
 WHERE t.status='POSTED' AND t.deleted_at IS NULL AND t.reference_number=$1
 AND t.transaction_date=$2 AND j.id_account=$3 AND j.posted_at IS NOT NULL
 AND j.deleted_at IS NULL AND j.voided_at IS NULL AND (j.debit_amount>0)=$4)`, in.Reference, in.Date, in.Bank, d.kind == "invoice").Scan(&imported)
		if err != nil || imported {
			return "", conflict
		}
		id, err = book(ctx, tx, user, in.Date, "Pelunasan "+d.number+" · "+in.Reference, lines...)
	} else {
		err = tx.QueryRow(ctx, `SELECT id::text FROM transactions t WHERE transaction_number=$1 AND transaction_date=$2
 AND reference_number=$3 AND status='POSTED' AND deleted_at IS NULL AND NOT closing_entry
 AND source_document_id IS NULL AND source_document_type IS NULL
 AND NOT EXISTS(SELECT FROM invoices WHERE id_transaction=t.id)
 AND NOT EXISTS(SELECT FROM bills WHERE id_transaction=t.id)
 AND NOT EXISTS(SELECT FROM tax_transaction_details WHERE id_transaction=t.id)
 FOR UPDATE`, in.Journal, in.Date, in.Reference).Scan(&id)
		if err != nil {
			return "", conflict
		}
		var count int
		if err = tx.QueryRow(ctx, "SELECT count(*) FROM journal_entries WHERE id_transaction=$1 AND deleted_at IS NULL AND voided_at IS NULL", id).Scan(&count); err != nil || count != len(lines) {
			return "", conflict
		}
		for _, l := range lines {
			var ok bool
			err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account
 WHERE j.id_transaction=$1 AND j.id_account=$2 AND j.posted_at IS NOT NULL AND j.deleted_at IS NULL AND j.voided_at IS NULL
 AND a.active AND NOT a.is_header AND a.deleted_at IS NULL AND debit_amount=coalesce(nullif($3,'')::numeric,0)
 AND credit_amount=coalesce(nullif($4,'')::numeric,0))`, id, l.AccountID, l.Debit.String(), l.Credit.String()).Scan(&ok)
			if err != nil || !ok {
				return "", conflict
			}
		}
	}
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, "UPDATE transactions SET reference_number=$2,source_document_type='SETTLEMENT',source_document_id=$3 WHERE id=$1", id, in.Reference, d.id)
	return id, err
}

func (d accrual) withholding(ctx context.Context, tx pgx.Tx, in settlementInput, journal, payment string, gross, tax decimal.Decimal) error {
	var detail string
	err := tx.QueryRow(ctx, `INSERT INTO tax_transaction_details(id_transaction,tax_type,bupot_number,tax_object_code,gross_amount,tax_rate,tax_amount)
 VALUES($1,'PPH_23',$2,$3,$4,$5,$6) RETURNING id::text`, journal, in.Proof, in.Object, dec(in.Base), dec(in.Rate), tax).Scan(&detail)
	if err != nil {
		return err
	}
	if d.kind == "invoice" {
		_, err = tx.Exec(ctx, "UPDATE invoice_payments SET pph23_withheld=$2 WHERE id=$1", payment, tax)
		if err == nil {
			_, err = tx.Exec(ctx, "UPDATE tax_transaction_details SET id_invoice_payment=$2 WHERE id=$1", detail, payment)
		}
	} else {
		_, err = tx.Exec(ctx, `INSERT INTO withholding_payments(id_vendor,id_transaction,id_tax_detail,id_bill,id_bill_payment,treatment,tax_object_code,payment_date,gross_amount,dpp_amount,tax_rate,tax_amount,settled_amount,net_amount,has_tax_id,rate_basis,payment_method,reference_number)
 SELECT id_vendor,$2,$3,id,$4,'PPH_23',$5,$6,$7,$8,$9,$10,$7,$11,$12,CASE WHEN $12 THEN 'STANDARD' ELSE 'NO_NPWP' END,'TRANSFER',$13 FROM bills WHERE id=$1`, d.id, journal, detail, payment, in.Object, in.Date, gross, dec(in.Base), dec(in.Rate), tax, gross.Sub(tax), in.Rate == "2", in.Reference)
	}
	return err
}

func (d accrual) reverse(ctx context.Context, tx pgx.Tx, user string, in settlementInput) (string, error) {
	if in.Reason == "" || len(in.Reason) > 300 {
		return "", invalid
	}
	var original, payment string
	err := tx.QueryRow(ctx, `SELECT journal::text,payment::text FROM balaka_settlements WHERE kind=$1 AND document_id=$2 AND reference=$3 AND reversal IS NULL AND effective<=$4 FOR UPDATE`, d.kind, d.id, in.Reference, in.Date).Scan(&original, &payment)
	if err != nil {
		return "", conflict
	}
	rows, err := tx.Query(ctx, "SELECT id_account::text,credit_amount-debit_amount FROM journal_entries WHERE id_transaction=$1 AND posted_at IS NOT NULL AND voided_at IS NULL AND deleted_at IS NULL", original)
	if err != nil {
		return "", err
	}
	lines, err := pgx.CollectRows(rows, func(row pgx.CollectableRow) (line, error) {
		var account string
		var amount decimal.Decimal
		e := row.Scan(&account, &amount)
		return entry(account, amount), e
	})
	if err != nil {
		return "", err
	}
	id, err := book(ctx, tx, user, in.Date, "Pembalikan "+d.number+" · "+in.Reference+" · "+in.Reason, lines...)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `UPDATE transactions SET source_document_type='SETTLEMENT_REVERSAL',source_document_id=$2 WHERE id=$1`, id, d.id)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `UPDATE balaka_settlements SET reversal=$1,reversed_on=$2,reversed_by=$3,reason=$4,reversed_at=now() WHERE journal=$5`, id, in.Date, user, in.Reason, original)
	if err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, `INSERT INTO tax_transaction_details(id_transaction,tax_type,bupot_number,tax_object_code,gross_amount,tax_rate,tax_amount)
 SELECT $1,tax_type,bupot_number,tax_object_code,-gross_amount,tax_rate,-tax_amount FROM tax_transaction_details WHERE id_transaction=$2 AND tax_type='PPH_23'`, id, original)
	if err != nil {
		return "", err
	}
	tag, err := tx.Exec(ctx, d.sql("DELETE FROM DOC_payments WHERE id=$1 AND id_DOC=$2"), payment, d.id)
	if err != nil || tag.RowsAffected() != 1 {
		return "", conflict
	}
	ready := "APPROVED"
	if d.kind == "invoice" {
		ready = "SENT"
	}
	_, err = tx.Exec(ctx, d.sql(`UPDATE DOCs SET paid_at=NULL,status=CASE WHEN EXISTS(SELECT FROM DOC_payments WHERE id_DOC=$1) THEN 'PARTIAL' ELSE $2 END WHERE id=$1`), d.id, ready)
	return id, err
}

func (s *Server) settlement(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/settlements/"), "/")
	if len(parts) != 2 || (parts[0] != "invoice" && parts[0] != "bill") || !uuid.MatchString(parts[1]) {
		s.fail(w, 404)
		return
	}
	d := accrual{kind: parts[0], id: parts[1]}
	prefix := strings.ToUpper(d.kind)
	for _, p := range []string{prefix + "_VIEW", prefix + "_MARK_PAID", "TRANSACTION_VIEW", "TRANSACTION_CREATE", "TRANSACTION_POST"} {
		if !security.Can(roles, p) {
			s.fail(w, 403)
			return
		}
	}
	api := r.URL.Query().Get("format") == "json"
	ctx := r.Context()
	if r.Method == "POST" {
		f := func(k string) string { return strings.TrimSpace(r.PostForm.Get(k)) }
		in := settlementInput{
			Action: f("action"), Date: f("date"), Reference: f("reference"), Bank: f("bank"), Amount: f("amount"), Journal: f("journal"),
			Proof: f("proof"), Object: f("object"), Base: f("base"), Rate: f("rate"), Reason: f("reason"), Legacy: f("legacy"),
		}
		if (in.Action == "reverse" && !security.Can(roles, "TRANSACTION_VOID")) || (in.Rate != "" && !security.Can(roles, "TAX_EXPORT")) {
			s.fail(w, 403)
			return
		}
		var id string
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			var e error
			id, e = d.apply(ctx, tx, user, in)
			return e
		})
		if err != nil {
			if err == earlyPayment {
				if api {
					problem(w, 409, "payment_before_recognition")
				} else {
					s.accountPage(w, r, "Pelunasan akrual", map[string]any{"SettlementError": true, "Explanation": string(earlyPayment)}, 409)
				}
				return
			}
			if api {
				problem(w, 409, "settlement_conflict")
				return
			}
			s.accountPage(w, r, "Pelunasan akrual", map[string]any{"SettlementError": true}, 409)
			return
		}
		if api {
			respond(w, 200, obj{"journal": id})
			return
		}
		redirect(w, r, r.URL.Path)
		return
	}
	if r.Method != "GET" {
		s.fail(w, 405)
		return
	}
	docs, err := list(ctx, s.db, d.sql(`SELECT d.DOC_number num,d.DOC_date issued,d.due_date,d.status,(d.amount+d.tax_amount)::text gross,a.recognized
 FROM DOCs d LEFT JOIN balaka_accruals a ON a.kind='DOC' AND a.document_id=d.id WHERE d.id=$1`), d.id)
	if err != nil {
		s.fail(w, 500)
		return
	}
	if len(docs) != 1 {
		s.fail(w, 404)
		return
	}
	history, err := list(ctx, s.db, d.sql(`SELECT s.reference,s.effective,s.gross::text,s.withheld::text,t.transaction_number journal,s.reversed_on,s.actor,s.reason,s.request->>'Proof' proof,NULL::text legacy
 FROM balaka_settlements s JOIN transactions t ON t.id=s.journal WHERE s.kind='DOC' AND s.document_id=$1
 UNION ALL SELECT p.reference_number,p.payment_date,p.amount::text,NULL,NULL,NULL,NULL,NULL,NULL,p.id::text FROM DOC_payments p WHERE id_DOC=$1 AND NOT EXISTS(SELECT FROM balaka_settlements WHERE payment=p.id) ORDER BY effective`), d.id)
	if err != nil {
		s.fail(w, 500)
		return
	}
	data := map[string]any{"Settlement": docs[0], "History": history, "CanReverse": security.Can(roles, "TRANSACTION_VOID")}
	if api {
		respond(w, 200, data)
		return
	}
	banks, err := list(ctx, s.db, choices["bank"])
	if err != nil {
		s.fail(w, 500)
		return
	}
	data["Banks"] = banks
	s.accountPage(w, r, "Pelunasan akrual", data, 200)
}
