package web

import (
	"context"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"strconv"
)

func init() {
	choices["creditJournal"] = "SELECT id,booked||' · '||ref label,amount::text regional_amount FROM (" + creditLedger + ") g WHERE amount>0 ORDER BY booked DESC"
	choices["creditProof"] = "SELECT m.id,proof||' · '||issued||' · '||status label,amount::text regional_amount FROM balaka_pph23_credits m WHERE status IN ('PENDING','VERIFIED') ORDER BY issued DESC"
	choices["deadline"] = "SELECT id,name label FROM tax_deadlines WHERE active ORDER BY name"
	operations = append(operations, operation{"tax-calendar", "Kalender pajak", "TAX_CALENDAR_VIEW", `SELECT name title,CASE WHEN use_last_day_of_month THEN 'Akhir bulan' ELSE 'Tanggal '||due_day END detail,'' state, 'deadline' kind, CASE WHEN use_last_day_of_month THEN 0 ELSE due_day END due FROM tax_deadlines WHERE active
UNION ALL SELECT name,year||'-'||month||' · '||reference_number,completed_date::text,'done',NULL FROM tax_deadline_completions c JOIN tax_deadlines d ON d.id=c.id_tax_deadline
UNION ALL SELECT tax_type,period_year||' · '||bpe_number,status,'filing',NULL FROM tax_filings ORDER BY due,title`, []action{
		{"complete", "Selesaikan kewajiban", "TAX_CALENDAR_MANAGE", "id:Kewajiban:deadline period:Masa:date date:Selesai:date ref:Referensi", execute(`INSERT INTO tax_deadline_completions(id_tax_deadline,year,month,completed_date,reference_number,completed_by) SELECT id,extract(year FROM @period::date),extract(month FROM @period::date),@date::date,@ref,@actor FROM tax_deadlines WHERE active AND id=@id::uuid`)},
		{"file", "Catat bukti pelaporan", "TAX_CALENDAR_MANAGE", "kind:Jenis:PPN,PPH21,PPH23_UNIFIKASI,PPH_BADAN period:Masa:date date:Tanggal_BPE:date ref:Nomor_BPE status:Status:FILED,LATE", execute(`INSERT INTO tax_filings(tax_type,period_year,period_month,status,filed_date,bpe_number,bpe_date) SELECT @kind::text,extract(year FROM @period::date),CASE WHEN @kind::text<>'PPH_BADAN' THEN extract(month FROM @period::date) END,@status,@date::date,@ref,@date::date WHERE @date::date>=@period::date`)},
	}}, operation{"tax", "Pajak", "TAX_REPORT_VIEW", `SELECT year||' · '||description title,adjustment_direction detail,amount::text first_amount,NULL::text second_amount,NULL::text third_amount,adjustment_category state,'Koreksi fiskal' kind FROM fiscal_adjustments
UNION ALL SELECT invoice_number,'',tax_amount::text,pph23_withheld::text,(p.amount-pph23_withheld)::text,status,'Pelunasan faktur' FROM invoices i JOIN invoice_payments p ON p.id_invoice=i.id WHERE pph23_withheld>0
UNION ALL SELECT reference_number,'',tax_amount::text,net_amount::text,NULL,treatment,'Pemotongan jasa' FROM withholding_payments
 UNION ALL SELECT proof,issued||' · '||actor||coalesce(' · '||reviewer||' · '||reason,'')||coalesce(' · '||revoked_by||' · '||revocation,''),amount::text,NULL,NULL,status,'Bukti PPh 23' FROM balaka_pph23_credits`, []action{
		{"credit", "Tautkan bukti potong PPh 23 ke jurnal", "TAX_AUDIT_MANAGE TRANSACTION_VIEW", "id:Jurnal:creditJournal proof:Nomor_bukti_potong date:Tanggal_bukti:date npwp:NPWP_perusahaan amount:Nilai_kredit:positive", linkCredit},
		{"review-credit", "Verifikasi atau batalkan kredit PPh 23", "TAX_AUDIT_MANAGE TRANSACTION_VIEW", "id:Bukti:creditProof decision:Keputusan:VERIFIED,REJECTED,REVERSED reason:Dasar_keputusan", reviewCredit},
		{"adjust", "Koreksi fiskal", "TAX_AUDIT_MANAGE", "date:Periode:date name:Uraian kind:Jenis:PERMANENT,TEMPORARY direction:Arah:POSITIVE,NEGATIVE amount:Nilai:positive", execute(`INSERT INTO fiscal_adjustments(year,description,adjustment_category,adjustment_direction,status,source,amount) VALUES(extract(year FROM @date::date),@name,@kind,@direction,'CONFIRMED','MANUAL',@amount)`)},
		{"sale", "Pelunasan dengan PPh 23 (2%)", "TRANSACTION_POST TRANSACTION_CREATE INVOICE_MARK_PAID INVOICE_EDIT TAX_EXPORT", "id:Faktur:invoice date:Tanggal:date bank:Bank:bank ref:Nomor_faktur_pajak proof:Bukti_potong revenue:Pendapatan:account", taxSale},
		{"withhold", "Bayar jasa badan dengan PPh 23", "TRANSACTION_POST TRANSACTION_CREATE VENDOR_EDIT", "vendor:Vendor:vendor date:Tanggal:date bank:Bank:bank expense:Beban:account amount:Bruto:positive code:Kode_objek ref:Bukti_potong", taxVendor},
	}})
}
func taxAccount(ctx context.Context, tx pgx.Tx, code string) (string, error) {
	var id string
	e := tx.QueryRow(ctx, "SELECT id::text FROM chart_of_accounts WHERE active AND NOT is_header AND account_code=$1", code).Scan(&id)
	return id, e
}
func taxSale(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var amt, vat, invoiceNumber string
	if e := tx.QueryRow(ctx, `SELECT amount::text,tax_amount::text,invoice_number FROM invoices WHERE id=$1 AND status='SENT' AND id_transaction IS NULL AND NOT EXISTS(SELECT FROM transactions WHERE source_document_type='INVOICE' AND source_document_id=$1 AND deleted_at IS NULL) AND invoice_date<=$2 AND NOT EXISTS(SELECT FROM invoice_payments WHERE id_invoice=$1) AND EXISTS(SELECT FROM chart_of_accounts WHERE id=$3 AND account_type='REVENUE') FOR UPDATE`, a["id"], a["date"], a["revenue"]).Scan(&amt, &vat, &invoiceNumber); e != nil {
		return e
	}
	credit, e := taxAccount(ctx, tx, "1.1.26")
	if e != nil {
		return e
	}
	ppn, e := taxAccount(ctx, tx, "2.1.03")
	if e != nil {
		return e
	}
	tax := dec(amt).Mul(dec("0.02")).Round(2)
	id, e := book(ctx, tx, value(a, "actor"), value(a, "date"), "Pelunasan "+value(a, "ref"), entry(value(a, "bank"), dec(amt).Add(dec(vat)).Sub(tax)), entry(credit, tax), entry(ppn, dec(vat).Neg()), entry(value(a, "revenue"), dec(amt).Neg()))
	if e != nil {
		return e
	}
	if err := changeInvoice(ctx, tx, invoiceNumber, "mark-paid", value(a, "actor"), id); err != nil {
		return err
	}
	a["tax"] = tax.String()
	return execute(`WITH sale AS (SELECT * FROM invoices WHERE id=@id::uuid),
payment AS (INSERT INTO invoice_payments(id_invoice,payment_date,amount,payment_method,reference_number,pph23_withheld) SELECT id,@date::date,amount+tax_amount,'TRANSFER',@ref,@tax::numeric FROM sale RETURNING id),
vat AS (INSERT INTO tax_transaction_details(id_transaction,tax_type,faktur_number,faktur_date,dpp,ppn) SELECT id_transaction,'PPN_KELUARAN',@ref,invoice_date,amount,tax_amount FROM sale)
INSERT INTO tax_transaction_details(id_transaction,tax_type,id_invoice_payment,bupot_number,gross_amount,tax_rate,tax_amount) SELECT id_transaction,'PPH_23',payment.id,@proof,sale.amount,2,@tax::numeric FROM sale,payment`)(ctx, tx, a)
}
func taxVendor(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var has bool
	if e := tx.QueryRow(ctx, `SELECT coalesce(npwp,'')<>'' FROM vendors WHERE id=$1 AND active AND coalesce(payee_type,'BADAN')='BADAN' AND EXISTS(SELECT FROM chart_of_accounts WHERE id=$2 AND account_type='EXPENSE')`, a["vendor"], a["expense"]).Scan(&has); e != nil {
		return e
	}
	liability, e := taxAccount(ctx, tx, "2.1.21")
	if e != nil {
		return e
	}
	rate := "4"
	if has {
		rate = "2"
	}
	gross := dec(value(a, "amount"))
	tax := gross.Mul(dec(rate)).Shift(-2).Round(2)
	id, e := book(ctx, tx, value(a, "actor"), value(a, "date"), "Potong "+value(a, "ref"), entry(value(a, "expense"), gross), entry(liability, tax.Neg()), entry(value(a, "bank"), tax.Sub(gross)))
	if e != nil {
		return e
	}
	a["trx"], a["rate"], a["tax"], a["has"] = id, rate, tax.String(), has
	return execute(`WITH d AS (INSERT INTO tax_transaction_details(id_transaction,tax_type,bupot_number,tax_object_code,gross_amount,tax_rate,tax_amount) VALUES(@trx,'PPH_23',@ref,@code,@amount,@rate,@tax) RETURNING *)
INSERT INTO withholding_payments(id_vendor,id_transaction,id_tax_detail,treatment,tax_object_code,payment_date,gross_amount,dpp_amount,tax_rate,tax_amount,settled_amount,net_amount,has_tax_id,rate_basis,payment_method,reference_number)
SELECT @vendor::uuid,id_transaction,id,'PPH_23',tax_object_code,@date::date,gross_amount,gross_amount,tax_rate,tax_amount,gross_amount,gross_amount-tax_amount,@has::boolean,CASE WHEN @has::boolean THEN 'STANDARD' ELSE 'NO_NPWP' END,'TRANSFER',@ref FROM d`)(ctx, tx, a)
}

func (s *Server) spt(w http.ResponseWriter, r *http.Request, roles []string) {
	if !security.Can(roles, "TAX_REPORT_VIEW") || r.URL.Query().Has("xlsx") && !security.Can(roles, "TAX_EXPORT") {
		s.fail(w, 403)
		return
	}
	y := r.URL.Query().Get("year")
	year, e := strconv.Atoi(y)
	if e != nil || year < 1900 || year > 9999 {
		s.fail(w, 400)
		return
	}
	var net, pos, neg, vat, credit, withheld, ledger string
	var sources []struct{ Label, Amount, Status string }
	e = s.db.QueryRow(r.Context(), `WITH b AS (`+earningsSQL+`),d AS (SELECT d.* FROM tax_transaction_details d JOIN transactions t ON t.id=d.id_transaction WHERE t.deleted_at IS NULL AND t.status='POSTED' AND extract(year FROM t.transaction_date)=$1)`+creditReport+`
SELECT (SELECT coalesce(sum(balance),0)::text FROM b),
coalesce(sum(amount) FILTER(WHERE adjustment_direction='POSITIVE'),0)::text,
coalesce(sum(amount) FILTER(WHERE adjustment_direction='NEGATIVE'),0)::text,
(SELECT coalesce(sum(ppn),0)::text FROM d WHERE tax_type='PPN_KELUARAN'),
(SELECT coalesce(sum(amount),0)::text FROM credits),
(SELECT coalesce(sum(amount),0)::text FROM annual),coalesce((SELECT json_agg(n ORDER BY label) FROM notes n),'[]'),
(SELECT coalesce(sum(d.tax_amount),0)::text FROM d WHERE d.tax_type='PPH_23' AND (EXISTS(SELECT FROM withholding_payments p WHERE p.id_tax_detail=d.id) OR EXISTS(SELECT FROM balaka_settlements s WHERE s.kind='bill' AND s.reversal=d.id_transaction)))
FROM fiscal_adjustments WHERE status='CONFIRMED' AND year=$1`, year).Scan(&net, &pos, &neg, &vat, &credit, &ledger, &sources, &withheld)
	if e != nil {
		s.fail(w, 500)
		return
	}
	fiscal := dec(net).Add(dec(pos)).Sub(dec(neg))
	pkp := fiscal.RoundFloor(-3)
	if pkp.IsNegative() {
		pkp = dec("0")
	}
	report := statement{format: numbers(r.Context()), Title: "Kertas kerja SPT", Kind: "spt", Start: y + "-01-01", End: y + "-12-31"}
	for i, v := range []string{net, pos, neg, fiscal.String(), pkp.String(), vat, credit, withheld} {
		label := []string{"Laba komersial", "Koreksi positif", "Koreksi negatif", "Laba fiskal", "PKP sebelum kompensasi", "PPN keluaran", "Kredit PPh 23", "Potongan PPh 23"}[i]
		report.Rows = append(report.Rows, reportRow{Label: label, First: numbers(r.Context()).amount(dec(v))})
	}
	report.Warnings = []string{"Mutasi neto 1.1.26 · " + numbers(r.Context()).amount(dec(ledger)), "Selisih buku besar − kredit SPT · " + numbers(r.Context()).amount(dec(ledger).Sub(dec(credit)))}
	for _, src := range sources {
		report.Warnings = append(report.Warnings, src.Label+" · "+report.format.Number(src.Amount)+src.Status)
	}
	if r.URL.Query().Has("xlsx") {
		exportReport(w, report, "export/excel")
		return
	}
	s.accountPage(w, r, "worksheet", obj{"Notes": report.Warnings, "Rows": report.Rows, "Year": y, "Export": security.Can(roles, "TAX_EXPORT")}, 200)
}
