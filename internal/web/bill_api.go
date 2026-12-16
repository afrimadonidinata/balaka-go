package web

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type billRoute struct{ path, method, scope, permission string }

var billRoutes = []billRoute{
	{"/api/bills", "GET", "bills:read", "BILL_VIEW"},
	{"/api/bills", "POST", "bills:create", "BILL_CREATE"},
	{"/api/bills/{id}", "GET", "bills:read", "BILL_VIEW"},
	{"/api/bills/{id}/approve", "POST", "bills:approve", "BILL_APPROVE"},
	{"/api/bills/{id}/mark-paid", "POST", "bills:approve", "BILL_MARK_PAID"},
}
var billID = regexp.MustCompile("^/api/bills/(" + reportUUID + ")(?:/approve|/mark-paid)?$")

func matchBillRoute(path, method string) (*billRoute, string) {
	var id string
	if match := billID.FindStringSubmatch(path); match != nil {
		id = match[1]
		path = strings.Replace(path, id, "{id}", 1)
	}
	var found *billRoute
	for i, r := range billRoutes {
		if r.path == path {
			found = &billRoutes[i]
			if method == r.method {
				break
			}
		}
	}
	return found, id
}

// Let PostgreSQL encode NUMERIC values directly so the JSON response never rounds through float64.
const billJSON = `SELECT b.id,b.bill_number "billNumber",v.name "vendorName",v.code "vendorCode",v.id "vendorId",
 nullif(b.vendor_invoice_number,'') "vendorInvoiceNumber",b.bill_date "billDate",b.due_date "dueDate",
 b.amount,b.tax_amount "taxAmount",b.status,nullif(b.notes,'') notes,b.approved_at "approvedAt",
 b.approved_by "approvedBy",b.paid_at "paidAt",b.created_at "createdAt",
 coalesce((SELECT json_agg(json_build_object('id',l.id,'description',l.description,'quantity',l.quantity,
 'unitPrice',l.unit_price,'taxRate',l.tax_rate,'taxAmount',l.tax_amount,'amount',l.amount,
 'expenseAccountCode',a.account_code,'expenseAccountName',a.account_name) ORDER BY l.line_order,l.id)
 FROM bill_lines l LEFT JOIN chart_of_accounts a ON a.id=l.id_expense_account WHERE l.id_bill=b.id),'[]') lines
 FROM bills b JOIN vendors v ON v.id=b.id_vendor `

func (s *Server) billPage(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, size := 0, 20
	var err error
	if q.Has("page") {
		page, err = strconv.Atoi(q.Get("page"))
	}
	if err == nil && q.Has("size") {
		size, err = strconv.Atoi(q.Get("size"))
	}
	status, vendor := strings.ToUpper(q.Get("status")), strings.ToLower(q.Get("vendorId"))
	from, to := q.Get("dateFrom"), q.Get("dateTo")
	validDate := func(v string) bool { _, e := time.Parse(time.DateOnly, v); return v == "" || e == nil }
	if err != nil || page < 0 || page > 100000000 || size < 1 || size > 2147483647 || vendor != "" && !uuid.MatchString(vendor) || !validDate(from) || !validDate(to) || status != "" && billStatuses[status] == "" {
		problem(w, 400, "VALIDATION_ERROR")
		return
	}
	var result json.RawMessage
	err = s.db.QueryRow(r.Context(), `WITH matching AS (
 SELECT id,bill_date FROM bills WHERE ($1='' OR status=$1) AND ($2='' OR id_vendor=nullif($2,'')::uuid)
 AND ($3='' OR bill_date>=nullif($3,'')::date) AND ($4='' OR bill_date<=nullif($4,'')::date)
 ), totals AS (SELECT count(*) n FROM matching), items AS (`+billJSON+`
 JOIN (SELECT id FROM matching ORDER BY bill_date DESC,id LIMIT $5 OFFSET $6) p ON p.id=b.id ORDER BY b.bill_date DESC,b.id)
 SELECT json_build_object('items',coalesce((SELECT json_agg(items) FROM items),'[]'),'totalElements',n,
 'totalPages',(n+$5-1)/$5,'currentPage',$7::int,'pageSize',$5) FROM totals`, status, vendor, from, to, size, int64(page)*int64(size), page).Scan(&result)
	if err != nil {
		problem(w, 500, "internal_error")
		return
	}
	respond(w, 200, result)
}

type billRequest struct {
	VendorName, BillDate, DueDate, VendorInvoiceNumber, Notes string
	Lines                                                     []struct {
		Description, ExpenseAccountCode string
		Quantity, UnitPrice, TaxRate    json.Number
	}
}

type billAPIError struct {
	status               int
	code, message, field string
}

func (e *billAPIError) Error() string { return e.message }
func badBill(field, message string) error {
	return &billAPIError{400, "VALIDATION_ERROR", message, field}
}

func createAPIBill(ctx context.Context, tx pgx.Tx, in billRequest) (string, error) {
	name := strings.TrimSpace(in.VendorName)
	if name == "" {
		return "", badBill("vendorName", "Nama vendor wajib diisi")
	}
	if _, err := time.Parse(time.DateOnly, in.BillDate); err != nil {
		return "", badBill("billDate", "Tanggal tagihan wajib diisi")
	}
	if _, err := time.Parse(time.DateOnly, in.DueDate); err != nil {
		return "", badBill("dueDate", "Tanggal jatuh tempo wajib diisi")
	}
	if in.DueDate < in.BillDate {
		return "", badBill("dueDate", "Tanggal jatuh tempo wajib diisi dan tidak boleh sebelum tanggal tagihan")
	}
	if len(in.Lines) == 0 {
		return "", badBill("lines", "Minimal satu baris tagihan wajib diisi")
	}
	f := billForm{Date: in.BillDate, Due: in.DueDate, Reference: in.VendorInvoiceNumber, Notes: in.Notes}
	for i, item := range in.Lines {
		l := billLine{Description: strings.TrimSpace(item.Description), Quantity: item.Quantity.String(), Price: item.UnitPrice.String(), Rate: item.TaxRate.String()}
		if l.Description == "" {
			return "", badBill("lines["+strconv.Itoa(i)+"].description", "Deskripsi wajib diisi")
		}
		if l.Price == "" {
			return "", badBill("lines["+strconv.Itoa(i)+"].unitPrice", "Harga satuan wajib diisi")
		}
		if l.Quantity == "" {
			l.Quantity = "1"
		}
		if msg := l.calculate(i); msg != "" {
			return "", badBill("lines", msg)
		}
		if code := strings.TrimSpace(item.ExpenseAccountCode); code != "" {
			err := tx.QueryRow(ctx, "SELECT id::text FROM chart_of_accounts WHERE account_code=$1 AND active AND NOT is_header AND account_type='EXPENSE' AND deleted_at IS NULL", code).Scan(&l.Account)
			if errors.Is(err, pgx.ErrNoRows) {
				return "", &billAPIError{404, "NOT_FOUND", "Akun beban tidak ditemukan: " + code, ""}
			}
			if err != nil {
				return "", err
			}
		}
		f.Lines = append(f.Lines, l)
	}
	// Serialize first use of a name and allocation of the shared VND sequence.
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext('bill-vendor-code'))"); err != nil {
		return "", err
	}
	err := tx.QueryRow(ctx, "SELECT id::text FROM vendors WHERE lower(name)=lower($1) ORDER BY code LIMIT 1", name).Scan(&f.Vendor)
	if errors.Is(err, pgx.ErrNoRows) {
		err = tx.QueryRow(ctx, `WITH next AS (SELECT (coalesce(max(substr(code,5)::numeric),0)+1)::text n FROM vendors WHERE code ~ '^VND-[0-9]+$')
 INSERT INTO vendors(code,name) SELECT 'VND-'||lpad(n,greatest(4,length(n)),'0'),$1 FROM next RETURNING id::text`, name).Scan(&f.Vendor)
	}
	if err != nil {
		return "", err
	}
	if err = saveBill(ctx, tx, &f, ""); err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, "SELECT id::text FROM bills WHERE bill_number=$1", f.Number).Scan(&id)
	return id, err
}

func (s *Server) billAPI(w http.ResponseWriter, r *http.Request, route *billRoute, id, user string) {
	if id == "" && r.Method == "GET" {
		s.billPage(w, r)
		return
	}
	ctx := r.Context()
	var in billRequest
	status := 200
	if id == "" {
		if !decode(r, &in) {
			problem(w, 400, "VALIDATION_ERROR")
			return
		}
		status = 201
	}
	var body json.RawMessage
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if id == "" {
			var err error
			id, err = createAPIBill(ctx, tx, in)
			if err != nil {
				return err
			}
		} else if r.Method == "POST" {
			var state string
			if err := tx.QueryRow(ctx, "SELECT status FROM bills WHERE id=$1 FOR UPDATE", id).Scan(&state); err != nil {
				return err
			}
			if route.permission == "BILL_APPROVE" {
				if state != "DRAFT" {
					return invoiceRule("Hanya tagihan draf yang dapat disetujui")
				}
				// API approval always requires an expense journal, including in packs
				// that allow legacy free-text settlement from the web interface.
				var missing string
				err := tx.QueryRow(ctx, "SELECT description FROM bill_lines WHERE id_bill=$1 AND id_expense_account IS NULL ORDER BY line_order LIMIT 1", id).Scan(&missing)
				if err == nil {
					return invoiceRule("Baris tagihan '" + missing + "' belum memiliki Akun Beban")
				}
				if !errors.Is(err, pgx.ErrNoRows) {
					return err
				}
				if err := approveBill(ctx, tx, id, user); err != nil {
					if errors.Is(err, pgx.ErrNoRows) {
						return invoiceRule("Konfigurasi jurnal Tagihan Vendor tidak ditemukan")
					}
					return err
				}
			} else {
				tag, err := tx.Exec(ctx, markBillPaid+" AND id=$1", id)
				if err != nil {
					return err
				}
				if tag.RowsAffected() != 1 {
					return invoiceRule("Hanya tagihan yang disetujui, jatuh tempo, atau sebagian yang dapat ditandai lunas")
				}
			}
		}
		return tx.QueryRow(ctx, "SELECT row_to_json(item) FROM ("+billJSON+" WHERE b.id=$1) item", id).Scan(&body)
	})
	var apiErr *billAPIError
	var rule invoiceRule
	switch {
	case err == nil:
		respond(w, status, body)
	case errors.As(err, &apiErr):
		data := obj{"error": apiErr.code, "message": apiErr.message}
		if apiErr.field != "" {
			data["fieldErrors"] = obj{apiErr.field: apiErr.message}
		}
		respond(w, apiErr.status, data)
	case errors.As(err, &rule):
		respond(w, 409, obj{"error": "CONFLICT", "message": rule.Error()})
	case errors.Is(err, pgx.ErrNoRows):
		respond(w, 404, obj{"error": "NOT_FOUND", "message": "Tagihan tidak ditemukan: " + id})
	case errors.Is(err, conflict), errors.Is(err, invalid):
		problem(w, 409, "CONFLICT")
	default:
		problem(w, 500, "internal_error")
	}
}
