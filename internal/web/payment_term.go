package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var termTriggers = []struct{ Code, Label string }{
	{"ON_SIGNING", "Saat Penandatanganan"}, {"ON_MILESTONE", "Saat Milestone Selesai"},
	{"ON_COMPLETION", "Saat Proyek Selesai"}, {"FIXED_DATE", "Tanggal Tetap"},
}

func triggerLabel(code string) string {
	for _, v := range termTriggers {
		if v.Code == code {
			return v.Label
		}
	}
	return ""
}

func (s *Server) paymentTermSection(ctx context.Context, d obj, id string, invoice bool) error {
	rows, err := list(ctx, s.db, `SELECT t.id,t.sequence,t.name,t.percentage::text,t.amount::text,t.due_trigger,t.due_date,m.name milestone
 FROM project_payment_terms t LEFT JOIN project_milestones m ON m.id=t.id_milestone AND m.id_project=t.id_project
 WHERE t.id_project=$1 ORDER BY t.sequence`, id)
	if err != nil {
		return err
	}
	for _, t := range rows {
		t["Trigger"] = triggerLabel(t["due_trigger"].(string))
		if v, ok := t["amount"].(string); ok && dec(v).IsPositive() {
			t["Amount"] = numbers(ctx).money(dec(v))
		}
		if v, ok := t["due_date"].(string); ok {
			t["Date"] = projectDate(v)
		}
	}
	d["Terms"], d["GenerateInvoice"] = rows, invoice
	return nil
}

type paymentForm struct {
	Sequence, Name, Trigger, Milestone, Due, Percentage, Amount string
}

func (f *paymentForm) read(r *http.Request) map[string]string {
	get := func(k string) string { return strings.TrimSpace(r.PostForm.Get(k)) }
	*f = paymentForm{get("sequence"), get("name"), get("dueTrigger"), get("milestone"), get("dueDate"), get("percentage"), get("amount")}
	e := map[string]string{}
	if f.Sequence != "" {
		if n, err := strconv.ParseInt(f.Sequence, 10, 32); err != nil || n < 1 {
			e["sequence"] = "Urutan minimal 1"
		}
	}
	if f.Name == "" {
		e["name"] = "Nama termin wajib diisi"
	} else if utf8.RuneCountInString(f.Name) > 255 {
		e["name"] = "Nama termin maksimal 255 karakter"
	}
	if triggerLabel(f.Trigger) == "" {
		e["trigger"] = "Pemicu pembayaran wajib diisi"
	}
	if f.Milestone != "" && !uuid.MatchString(f.Milestone) {
		e["other"] = "Milestone tidak valid"
	}
	if f.Due != "" {
		if _, err := time.Parse(time.DateOnly, f.Due); err != nil {
			e["other"] = "Tanggal tidak valid"
		}
	}
	if f.Percentage != "" && (!money.MatchString(f.Percentage) || dec(f.Percentage).GreaterThan(dec("100"))) {
		e["other"] = "Persentase tidak valid"
	}
	if f.Amount != "" && !money.MatchString(f.Amount) {
		e["other"] = "Nominal tidak valid"
	}
	return e
}

func saveTerm(ctx context.Context, tx pgx.Tx, project, id string, f paymentForm) error {
	if f.Milestone != "" {
		var valid bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM project_milestones WHERE id=$1 AND id_project=$2)", f.Milestone, project).Scan(&valid); err != nil {
			return err
		}
		if !valid {
			return invalid
		}
	}
	args := []any{project, f.Sequence, f.Name, f.Trigger, f.Milestone, f.Due, f.Percentage, f.Amount}
	sql := `INSERT INTO project_payment_terms(id_project,sequence,name,due_trigger,id_milestone,due_date,percentage,amount)
 SELECT $1,coalesce(nullif($2,'')::int,max(sequence)+1,1),$3,$4,nullif($5,'')::uuid,nullif($6,'')::date,nullif($7,'')::numeric,nullif($8,'')::numeric
 FROM project_payment_terms WHERE id_project=$1`
	if id != "new" {
		sql = `UPDATE project_payment_terms SET sequence=coalesce(nullif($2,'')::int,sequence),name=$3,due_trigger=$4,id_milestone=nullif($5,'')::uuid,
 due_date=nullif($6,'')::date,percentage=nullif($7,'')::numeric,amount=nullif($8,'')::numeric,updated_at=now() WHERE id_project=$1 AND id=$9`
		args = append(args, id)
	}
	tag, err := tx.Exec(ctx, sql, args...)
	if err == nil && tag.RowsAffected() != 1 {
		return pgx.ErrNoRows
	}
	return err
}

var termNoClient = errors.New("Project must have a client to create invoice")

func invoiceFromTerm(ctx context.Context, tx pgx.Tx, project, id string) (string, error) {
	f := invoiceForm{Project: project}
	err := tx.QueryRow(ctx, `SELECT coalesce(p.id_client::text,''),current_date::text,
 (CASE t.due_trigger WHEN 'ON_SIGNING' THEN current_date+7
 WHEN 'ON_MILESTONE' THEN coalesce(m.actual_date+14,current_date+30)
 WHEN 'FIXED_DATE' THEN coalesce(t.due_date,current_date+30) ELSE current_date+30 END)::text,
 (CASE WHEN t.amount>0 THEN t.amount ELSE round(coalesce(p.contract_value*t.percentage/100,0),2) END)::text,
 'Generated from payment term: '||t.name
 FROM project_payment_terms t JOIN projects p ON p.id=t.id_project
 LEFT JOIN project_milestones m ON m.id=t.id_milestone AND m.id_project=p.id
 WHERE p.id=$1 AND t.id=$2 FOR UPDATE OF t`, project, id).Scan(&f.Client, &f.Date, &f.Due, &f.Amount, &f.Notes)
	if err != nil {
		return "", err
	}
	if f.Client == "" {
		return "", termNoClient
	}
	if err = saveInvoice(ctx, tx, &f, ""); err != nil {
		return "", err
	}
	_, err = tx.Exec(ctx, "UPDATE invoices SET id_payment_term=$1 WHERE invoice_number=$2", id, f.Number)
	return f.Number, err
}

func (s *Server) paymentTermPage(w http.ResponseWriter, r *http.Request, p obj, route string) {
	ctx := r.Context()
	project, code := p["id"].(string), p["code"].(string)
	id, action, _ := strings.Cut(route, "/")
	create := route == "new"
	if !create && (!uuid.MatchString(id) || r.Method == "GET" && action != "edit") {
		s.fail(w, 404)
		return
	}
	if p["status"] != "ACTIVE" {
		s.fail(w, 409)
		return
	}
	title, msg := "Termin Pembayaran Baru", "Termin pembayaran berhasil ditambahkan"
	var f paymentForm
	if !create {
		title, msg = "Edit Termin Pembayaran", "Termin pembayaran berhasil diperbarui"
		if r.Method == "GET" {
			err := s.db.QueryRow(ctx, `SELECT sequence::text,name,due_trigger,coalesce(id_milestone::text,''),coalesce(due_date::text,''),coalesce(percentage::text,''),coalesce(amount::text,'')
 FROM project_payment_terms WHERE id_project=$1 AND id=$2`, project, id).Scan(&f.Sequence, &f.Name, &f.Trigger, &f.Milestone, &f.Due, &f.Percentage, &f.Amount)
			if errors.Is(err, pgx.ErrNoRows) {
				s.fail(w, 404)
				return
			}
			if err != nil {
				s.fail(w, 500)
				return
			}
		}
	}
	problems := map[string]string{}
	if r.Method == "POST" && action == "" {
		problems = f.read(r)
	}
	if r.Method == "POST" && len(problems) == 0 {
		var number string
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			// Lock the parent before allocating a sequence or checking project state.
			var status string
			if err := tx.QueryRow(ctx, "SELECT status FROM projects WHERE id=$1 FOR UPDATE", project).Scan(&status); err != nil {
				return err
			}
			if status != "ACTIVE" {
				return conflict
			}
			switch action {
			case "":
				return saveTerm(ctx, tx, project, id, f)
			case "delete":
				msg = "Termin pembayaran berhasil dihapus"
				tag, err := tx.Exec(ctx, "DELETE FROM project_payment_terms WHERE id=$1 AND id_project=$2", id, project)
				if err == nil && tag.RowsAffected() == 0 {
					return pgx.ErrNoRows
				}
				return err
			case "generate-invoice":
				var err error
				number, err = invoiceFromTerm(ctx, tx, project, id)
				return err
			default:
				return pgx.ErrNoRows
			}
		})
		var pg *pgconn.PgError
		switch {
		case err == nil:
			if number != "" {
				s.billingRedirect(w, r, "invoices", number, "", "Invoice berhasil dibuat dari termin pembayaran")
			} else {
				s.billingRedirect(w, r, "projects", code, "", msg)
			}
			return
		case errors.Is(err, termNoClient):
			s.setBillingFlash(r, "projects", code, err.Error(), "")
			http.Redirect(w, r, "/projects/"+url.PathEscape(code), http.StatusFound)
			return
		case errors.Is(err, pgx.ErrNoRows):
			s.fail(w, 404)
			return
		case errors.As(err, &pg) && pg.Code == "23505" && action == "":
			problems["sequence"] = fmt.Sprintf("Payment term with sequence %s already exists", f.Sequence)
		case errors.Is(err, invalid):
			problems["other"] = "Milestone tidak valid"
		default:
			s.fail(w, 409)
			return
		}
	}
	milestones, err := list(ctx, s.db, "SELECT id,sequence,name FROM project_milestones WHERE id_project=$1 ORDER BY sequence", project)
	if err != nil {
		s.fail(w, 500)
		return
	}
	s.accountPage(w, r, title, obj{"PaymentForm": true, "Project": p, "Key": id, "V": f, "Errors": problems, "Triggers": termTriggers, "Milestones": milestones}, 200)
}
