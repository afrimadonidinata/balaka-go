package web

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

//go:embed bill.js
var billJS string

type billLine struct {
	Description, Account, Label, Quantity, Price, Rate string
	Base, Tax                                          decimal.Decimal
}
type billForm struct {
	Number, Vendor, Label, Reference, Date, Due, Notes string
	Lines                                              []billLine
}

func (f *billForm) read(r *http.Request, edit bool) []string {
	v := r.PostForm
	f.Number = strings.TrimSpace(v.Get("billNumber"))
	f.Vendor, f.Label, f.Reference = v.Get("vendor.id"), v.Get("vendorLabel"), v.Get("vendorInvoiceNumber")
	f.Date, f.Due, f.Notes = v.Get("billDate"), v.Get("dueDate"), v.Get("notes")
	var problems []string
	if f.Vendor == "" {
		problems = append(problems, "Vendor wajib diisi")
	}
	if edit && f.Number == "" {
		problems = append(problems, "Nomor tagihan wajib diisi")
	}
	if f.Number != "" && (!invoiceCode.MatchString(f.Number) || f.Number == "new" || f.Number == "approve" || f.Number == "pay") {
		problems = append(problems, "Nomor tagihan tidak valid")
	}
	_, a := time.Parse(time.DateOnly, f.Date)
	_, b := time.Parse(time.DateOnly, f.Due)
	if a != nil {
		problems = append(problems, "Tanggal tagihan wajib diisi")
	}
	if b != nil {
		problems = append(problems, "Tanggal jatuh tempo wajib diisi")
	} else if f.Due < f.Date {
		problems = append(problems, "Jatuh tempo sebelum tanggal tagihan")
	}
	if len(v["lineDescription"]) == 0 {
		problems = append(problems, "Minimal satu item tagihan wajib diisi")
	}
	for _, key := range []string{"account", "accountLabel", "quantity", "price", "rate"} {
		if len(v[key]) != len(v["lineDescription"]) {
			return []string{"Rincian tidak lengkap"}
		}
	}
	for i, d := range v["lineDescription"] {
		l := billLine{Description: strings.TrimSpace(d), Account: v["account"][i], Label: v["accountLabel"][i], Quantity: v["quantity"][i], Price: v["price"][i], Rate: v["rate"][i]}
		if problem := l.calculate(i); problem != "" {
			problems = append(problems, problem)
		}
		f.Lines = append(f.Lines, l)
	}
	return problems
}

func (l *billLine) calculate(i int) string {
	if l.Description == "" || !money.MatchString(l.Quantity) || !money.MatchString(l.Price) || l.Rate != "" && (!money.MatchString(l.Rate) || dec(l.Rate).GreaterThan(dec("100"))) || l.Label != "" && l.Account == "" {
		return fmt.Sprintf("Periksa item %d", i+1)
	}
	l.Base = dec(l.Quantity).Mul(dec(l.Price)).Round(2)
	if !l.Base.IsPositive() {
		return "Nilai item harus positif"
	}
	if l.Rate != "" {
		l.Tax = l.Base.Mul(dec(l.Rate)).Shift(-2).Round(2)
	}
	return ""
}

func saveBill(ctx context.Context, tx pgx.Tx, f *billForm, original string) error {
	if f.Number == "" {
		prefix := "BILL-" + time.Now().Format("200601") + "-"
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", prefix); err != nil {
			return err
		}
		var n int
		if err := tx.QueryRow(ctx, "SELECT coalesce(max(right(bill_number,4)::int),0)+1 FROM bills WHERE bill_number ~ $1", "^"+prefix+"[0-9]{4}$").Scan(&n); err != nil {
			return err
		}
		if n > 9999 {
			return conflict
		}
		f.Number = fmt.Sprintf("%s%04d", prefix, n)
	}
	var base, tax decimal.Decimal
	for _, l := range f.Lines {
		base = base.Add(l.Base)
		tax = tax.Add(l.Tax)
	}
	args := []any{f.Number, f.Vendor, f.Reference, f.Date, f.Due, f.Notes, base, tax}
	sql := `INSERT INTO bills(bill_number,id_vendor,vendor_invoice_number,bill_date,due_date,notes,amount,tax_amount)
 VALUES($1,$2,$3,$4::text::date,$5::text::date,$6,$7,$8) RETURNING id::text`
	if original != "" {
		args = append(args, original)
		sql = `UPDATE bills SET bill_number=$1,id_vendor=$2,vendor_invoice_number=$3,bill_date=$4::text::date,due_date=$5::text::date,notes=$6,amount=$7,tax_amount=$8,updated_at=now()
 WHERE bill_number=$9 AND status='DRAFT' RETURNING id::text`
	}
	var id string
	if err := tx.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
		return err
	}
	if original != "" {
		if _, err := tx.Exec(ctx, "DELETE FROM bill_lines WHERE id_bill=$1", id); err != nil {
			return err
		}
	}
	for i, l := range f.Lines {
		tag, err := tx.Exec(ctx, `INSERT INTO bill_lines(id_bill,description,id_expense_account,quantity,unit_price,tax_rate,amount,tax_amount,line_order)
 SELECT $1,$2,nullif($3::text,'')::uuid,$4::text::numeric,$5::text::numeric,nullif($6::text,'')::numeric,$7,$8,$9
 WHERE $3='' OR EXISTS(SELECT FROM chart_of_accounts WHERE id::text=$3 AND account_type='EXPENSE' AND active AND NOT is_header AND deleted_at IS NULL)`, id, l.Description, l.Account, l.Quantity, l.Price, l.Rate, l.Base, l.Tax, i)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return invalid
		}
	}
	return nil
}

const vendorOptions = "SELECT id,code||' - '||name label FROM vendors ORDER BY code"
const billLinesSQL = `SELECT l.description,coalesce(a.id::text,''),coalesce(a.account_code||' - '||a.account_name,''),l.quantity::text,l.unit_price::text,coalesce(l.tax_rate::text,''),l.amount,l.tax_amount
 FROM bill_lines l LEFT JOIN chart_of_accounts a ON a.id=l.id_expense_account WHERE id_bill=$1 ORDER BY l.line_order,l.id`

func loadBillLines(ctx context.Context, q *pgxpool.Pool, id string) ([]billLine, error) {
	rows, err := q.Query(ctx, billLinesSQL, id)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[billLine])
}

func (s *Server) billEditor(w http.ResponseWriter, r *http.Request, roles []string, num string) {
	edit := num != ""
	perm, title, action, back := "BILL_CREATE", "Tagihan Baru", "/bills/new", "/bills"
	if edit {
		perm, title, action, back = "BILL_EDIT", "Edit Tagihan", "/bills/"+num, "/bills/"+num
	}
	if !security.Can(roles, perm) {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	var f billForm
	var problems []string
	if r.Method == "POST" {
		problems = f.read(r, edit)
		if len(problems) == 0 {
			err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error { return saveBill(ctx, tx, &f, num) })
			if err == nil {
				msg := "Tagihan berhasil dibuat"
				if edit {
					msg = "Tagihan berhasil diperbarui"
				}
				s.billingRedirect(w, r, "bills", f.Number, "", msg)
				return
			}
			var pg *pgconn.PgError
			if errors.As(err, &pg) && pg.Code == "23505" {
				problems = []string{"Nomor tagihan sudah digunakan: " + f.Number}
			} else if errors.Is(err, pgx.ErrNoRows) {
				redirect(w, r, back)
				return
			} else {
				problems = []string{"Tagihan tidak dapat disimpan. Periksa vendor dan akun beban."}
			}
		}
	} else if edit {
		var id, status string
		err := s.db.QueryRow(ctx, `SELECT b.id::text,status,bill_number,v.id::text,v.code||' - '||v.name,coalesce(vendor_invoice_number,''),bill_date::text,due_date::text,coalesce(b.notes,'') FROM bills b JOIN vendors v ON v.id=b.id_vendor WHERE bill_number=$1`, num).Scan(&id, &status, &f.Number, &f.Vendor, &f.Label, &f.Reference, &f.Date, &f.Due, &f.Notes)
		if errors.Is(err, pgx.ErrNoRows) {
			s.fail(w, 404)
			return
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		if status != "DRAFT" {
			redirect(w, r, back)
			return
		}
		f.Lines, err = loadBillLines(ctx, s.db, id)
		if err != nil {
			s.fail(w, 500)
			return
		}
		for i, l := range f.Lines {
			f.Lines[i].Price = dec(l.Price).String()
		}
	} else {
		f.Lines = []billLine{{Quantity: "1", Price: "0"}}
	}
	vendors, err := list(ctx, s.db, "SELECT id,code||' - '||name label FROM vendors WHERE active OR id::text=$1 ORDER BY code", f.Vendor)
	if err != nil {
		s.fail(w, 500)
		return
	}
	accounts, err := list(ctx, s.db, strings.Replace(choices["billExpense"], " · ", " - ", 1))
	if err != nil {
		s.fail(w, 500)
		return
	}
	w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'")
	s.accountPage(w, r, title, obj{"BillForm": f, "Problems": problems, "Action": action, "Back": back, "Vendors": vendors, "Accounts": accounts, "Blank": billLine{Quantity: "1", Price: "0"}}, 200)
}

const markBillPaid = "UPDATE bills SET status='PAID',paid_at=now() WHERE status IN ('APPROVED','PARTIAL','OVERDUE') AND NOT EXISTS(SELECT FROM balaka_accruals WHERE kind='bill' AND document_id=bills.id)"

func (s *Server) billAction(w http.ResponseWriter, r *http.Request, roles []string, task string) {
	num, action, _ := strings.Cut(task, "/")
	if r.Method == "GET" && action == "edit" {
		s.billEditor(w, r, roles, num)
		return
	}
	perm, msg, query := "BILL_EDIT", "", ""
	switch action {
	case "mark-paid":
		perm, msg = "BILL_MARK_PAID", "Tagihan ditandai sudah dibayar"
		query = markBillPaid + " AND bill_number=$1"
	case "cancel":
		msg = "Tagihan dibatalkan"
		query = cancelDocumentSQL(false)
	case "delete":
		msg = "Tagihan berhasil dihapus"
		query = "DELETE FROM bills WHERE bill_number=$1 AND status IN ('DRAFT','CANCELLED')"
	default:
		s.fail(w, 404)
		return
	}
	if r.Method != "POST" || !security.Can(roles, perm) {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if action == "cancel" || action == "mark-paid" {
			// After waiting for a concurrent payment, take a fresh statement snapshot.
			if _, err := tx.Exec(ctx, "SELECT id FROM bills WHERE bill_number=$1 FOR UPDATE", num); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, query, num)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return conflict
		}
		return nil
	})
	if err != nil {
		s.fail(w, 409)
		return
	}
	if action == "delete" {
		num = ""
	}
	s.billingRedirect(w, r, "bills", num, "", msg)
}

var billStatuses = map[string]string{"APPROVED": "Disetujui", "PARTIAL": "Sebagian", "PAID": "Lunas", "DRAFT": "Draf", "CANCELLED": "Dibatalkan", "OVERDUE": "Jatuh Tempo"}

func (s *Server) billList(w http.ResponseWriter, r *http.Request, data obj) {
	q := r.URL.Query()
	status, vendor := q.Get("status"), q.Get("vendorId")
	vendors, err := list(r.Context(), s.db, vendorOptions)
	if err != nil {
		s.fail(w, 500)
		return
	}
	rows, err := list(r.Context(), s.db, `SELECT b.bill_number num,v.name,coalesce(nullif(b.vendor_invoice_number,''),'-') ref,to_char(b.bill_date,'DD Mon YYYY') issued,to_char(b.due_date,'DD Mon YYYY') due,b.amount::text amount,b.status,
 (b.amount+b.tax_amount-coalesce((SELECT sum(amount) FROM bill_payments WHERE id_bill=b.id),0))::text balance
 FROM bills b JOIN vendors v ON v.id=b.id_vendor WHERE ($1='' OR b.status=$1) AND ($2='' OR v.id::text=$2) ORDER BY b.bill_date DESC,b.bill_number`, status, vendor)
	if err != nil {
		s.fail(w, 500)
		return
	}
	labels := billStatuses
	for _, row := range rows {
		row["Amount"] = numbers(r.Context()).money(dec(row["amount"].(string)))
		row["Status"] = labels[row["status"].(string)]
	}
	data["BillList"], data["Rows"], data["Vendors"], data["Vendor"], data["Filter"], data["Labels"] = true, rows, vendors, vendor, status, labels
	s.billingFlash(r, "bills/", data)
	s.accountPage(w, r, "operations", data, 200)
}

func (s *Server) billingFlash(r *http.Request, key string, d obj) {
	sid := cookie(r, "sid")
	s.mu.Lock()
	defer s.mu.Unlock()
	if u, ok := s.sessions[sid]; ok && u.invoiceNum == key {
		d["Problem"], d["Message"] = u.invoiceError, u.invoiceMessage
		u.invoiceNum, u.invoiceError, u.invoiceMessage = "", "", ""
		s.sessions[sid] = u
	}
}

func billDate(raw string) string {
	t, err := time.Parse(time.DateOnly, raw)
	if err != nil {
		return raw
	}
	months := strings.Fields("Januari Februari Maret April Mei Juni Juli Agustus September Oktober November Desember")
	return fmt.Sprintf("%02d %s %d", t.Day(), months[t.Month()-1], t.Year())
}
