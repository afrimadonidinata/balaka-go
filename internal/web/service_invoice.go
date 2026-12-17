package web

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
)

//go:embed service_invoice.js
var serviceInvoiceJS string

type invoiceItem struct {
	Product, Description, Quantity, Price, Rate string
	Base, Tax                                   decimal.Decimal
}
type invoiceForm struct {
	Number, Client, Project, Date, Due, Amount, Notes string
	Items                                             []invoiceItem
}

var invoiceCode = regexp.MustCompile("^[A-Za-z0-9][A-Za-z0-9._-]{0,49}$")

func (f *invoiceForm) read(r *http.Request, original string) string {
	v := r.PostForm
	f.Number = strings.TrimSpace(v.Get("invoiceNumber"))
	if original != "" {
		f.Number = original
	}
	f.Client, f.Project = v.Get("client.id"), v.Get("project")
	f.Date, f.Due, f.Amount, f.Notes = v.Get("invoiceDate"), v.Get("dueDate"), v.Get("amount"), v.Get("notes")
	for _, key := range []string{"product", "quantity", "price", "rate"} {
		if len(v[key]) != len(v["description"]) {
			return "Rincian tidak lengkap"
		}
	}
	for i, d := range v["description"] {
		f.Items = append(f.Items, invoiceItem{Product: v["product"][i], Description: strings.TrimSpace(d), Quantity: v["quantity"][i], Price: v["price"][i], Rate: v["rate"][i]})
	}
	if f.Client == "" {
		return "Klien wajib diisi"
	}
	if f.Number != "" && (!invoiceCode.MatchString(f.Number) || f.Number == "new" || f.Number == "print" || f.Number == "approve" || f.Number == "pay") {
		return "Nomor invoice tidak valid"
	}
	_, a := time.Parse(time.DateOnly, f.Date)
	_, b := time.Parse(time.DateOnly, f.Due)
	if a != nil || b != nil || f.Due < f.Date {
		return "Tanggal invoice atau jatuh tempo tidak valid"
	}
	if len(f.Items) == 0 {
		if f.Amount == "" {
			return "Jumlah wajib diisi"
		}
		if !money.MatchString(f.Amount) || !dec(f.Amount).IsPositive() {
			return "Jumlah harus positif"
		}
		return ""
	}
	for i := range f.Items {
		l := &f.Items[i]
		if l.Description == "" || !money.MatchString(l.Quantity) || !money.MatchString(l.Price) || !money.MatchString(l.Rate) || dec(l.Rate).GreaterThan(dec("100")) {
			return "Periksa uraian, jumlah, harga, dan pajak setiap item"
		}
		l.Base = dec(l.Quantity).Mul(dec(l.Price)).Round(2)
		if !l.Base.IsPositive() {
			return "Nilai item harus positif"
		}
		l.Tax = l.Base.Mul(dec(l.Rate)).Shift(-2).Round(2)
	}
	return ""
}

func saveInvoice(ctx context.Context, tx pgx.Tx, f *invoiceForm, original string) error {
	edit := original != ""
	base, tax := decimal.Zero, decimal.Zero
	if len(f.Items) == 0 {
		base = dec(f.Amount)
	}
	for _, l := range f.Items {
		base = base.Add(l.Base)
		tax = tax.Add(l.Tax)
	}

	var valid bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM clients c WHERE c.id::text=$1 AND
 ($2::text='' OR EXISTS(SELECT FROM projects p WHERE p.id::text=$2 AND p.id_client=c.id)))`, f.Client, f.Project).Scan(&valid); err != nil {
		return err
	}
	if !valid {
		return invalid
	}
	if f.Number == "" {
		prefix := "INV-" + time.Now().Format("200601") + "-"
		// Serialize automatic allocation through commit, even for an empty month.
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", prefix); err != nil {
			return err
		}
		var seq int
		if err := tx.QueryRow(ctx, "SELECT coalesce(max(right(invoice_number,4)::int),0)+1 FROM invoices WHERE invoice_number ~ $1", "^"+prefix+"[0-9]{4}$").Scan(&seq); err != nil {
			return err
		}
		if seq > 9999 {
			return conflict
		}
		f.Number = fmt.Sprintf("%s%04d", prefix, seq)
	}
	query := `INSERT INTO invoices(invoice_number,id_client,id_project,invoice_date,due_date,amount,tax_amount,notes)
 VALUES($1,$2,nullif($3::text,'')::uuid,$4::text::date,$5::text::date,$6,$7,$8) RETURNING id::text`
	args := []any{f.Number, f.Client, f.Project, f.Date, f.Due, base, tax, f.Notes}
	if edit {
		args = append(args, original)
		query = `UPDATE invoices SET invoice_number=$1,id_client=$2,id_project=nullif($3::text,'')::uuid,invoice_date=$4::text::date,due_date=$5::text::date,
 amount=$6,tax_amount=$7,notes=$8,updated_at=now() WHERE invoice_number=$9 AND status='DRAFT' RETURNING id::text`
	}
	var id string
	if err := tx.QueryRow(ctx, query, args...).Scan(&id); err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "23505" {
			return duplicateInvoice
		}
		if edit && errors.Is(err, pgx.ErrNoRows) {
			return draftOnly
		}
		return err
	}
	if edit {
		if _, err := tx.Exec(ctx, "DELETE FROM invoice_lines WHERE id_invoice=$1", id); err != nil {
			return err
		}
	}
	for i, l := range f.Items {
		tag, err := tx.Exec(ctx, `INSERT INTO invoice_lines(id_invoice,id_product,description,quantity,unit_price,tax_rate,amount,tax_amount,line_order)
 SELECT $1,nullif($2::text,'')::uuid,$3,$4::text::numeric,$5::text::numeric,$6::text::numeric,$7,$8,$9
 WHERE $2='' OR EXISTS(SELECT FROM products WHERE id::text=$2 AND active AND id_sales_account IS NOT NULL)`, id, l.Product, l.Description, l.Quantity, l.Price, l.Rate, l.Base, l.Tax, i)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return invalid
		}
	}
	return nil
}

func (s *Server) serviceInvoice(w http.ResponseWriter, r *http.Request, roles []string, num string) {
	edit := num != ""
	perm, title := "INVOICE_CREATE", "Invoice Baru"
	if edit {
		perm, title = "INVOICE_EDIT", "Edit Invoice"
	}
	if !security.Can(roles, perm) {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	now := time.Now()
	f := invoiceForm{Client: r.URL.Query().Get("clientId"), Project: r.URL.Query().Get("projectId"), Date: now.Format(time.DateOnly), Due: now.AddDate(0, 0, 30).Format(time.DateOnly)}
	var problem string
	if r.Method == "POST" {
		problem = f.read(r, num)
		if problem == "" {
			err := pgx.BeginFunc(r.Context(), s.db, func(tx pgx.Tx) error { return saveInvoice(r.Context(), tx, &f, num) })
			switch {
			case err == nil:
				msg := "Invoice berhasil dibuat"
				if edit {
					msg = "Invoice berhasil diperbarui"
				}
				s.invoiceRedirect(w, r, f.Number, "", msg)
				return
			case errors.Is(err, duplicateInvoice):
				problem = "Invoice number already exists: " + f.Number
			case errors.Is(err, invalid):
				problem = "Periksa klien, proyek, dan produk"
			default:
				s.fail(w, 409)
				return
			}
		}
	} else if edit {
		var id, status string
		err := s.db.QueryRow(ctx, `SELECT id::text,status,id_client::text,coalesce(id_project::text,''),invoice_date::text,due_date::text,amount::text,coalesce(notes,'') FROM invoices WHERE invoice_number=$1`, num).Scan(&id, &status, &f.Client, &f.Project, &f.Date, &f.Due, &f.Amount, &f.Notes)
		if errors.Is(err, pgx.ErrNoRows) {
			s.fail(w, 404)
			return
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		if status != "DRAFT" {
			s.invoiceRedirect(w, r, num, "", "")
			return
		}
		f.Number = num
		rows, err := s.db.Query(ctx, `SELECT coalesce(id_product::text,''),description,quantity::text,unit_price::text,coalesce(tax_rate,0)::text FROM invoice_lines WHERE id_invoice=$1 ORDER BY line_order,id`, id)
		if err != nil {
			s.fail(w, 500)
			return
		}
		defer rows.Close()
		for rows.Next() {
			var l invoiceItem
			if err := rows.Scan(&l.Product, &l.Description, &l.Quantity, &l.Price, &l.Rate); err != nil {
				s.fail(w, 500)
				return
			}
			f.Items = append(f.Items, l)
		}
		if rows.Err() != nil {
			s.fail(w, 500)
			return
		}
	}
	data := obj{"InvoiceForm": f, "Editing": edit, "Problem": problem}
	clients, err := activeClients(ctx, s.db)
	if err != nil {
		s.fail(w, 500)
		return
	}
	data["Clients"] = clients
	for key, sql := range map[string]string{"Projects": "SELECT id,code||' - '||name label FROM projects ORDER BY code", "Products": choices["invoiceProduct"]} {
		rows, err := list(ctx, s.db, sql)
		if err != nil {
			s.fail(w, 500)
			return
		}
		data[key] = rows
	}
	w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'")
	s.accountPage(w, r, title, data, 200)
}
