package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"math/big"
	"net/http"
	"strings"
	"time"
)

type line struct {
	AccountID     string
	Debit, Credit json.Number
}
type posting struct {
	TransactionDate, Description, Category, TemplateID string
	Amount                                             json.Number
	UserApproved                                       bool
	AccountSlots                                       map[string]string
	Variables                                          map[string]json.Number
	Lines                                              []line
}

var invalid = errors.New("invalid journal")
var conflict = errors.New("accounting conflict")

func openPeriod(ctx context.Context, tx pgx.Tx, date string) error {
	return checkPeriod(ctx, tx, date, false)
}

// A web draft has no ledger entries. Only posting requires the month to be open.
func checkPeriod(ctx context.Context, tx pgx.Tx, date string, webDraft bool) error {
	d, e := time.Parse(time.DateOnly, date)
	if e != nil || d.Year() < 2000 || d.Year() > 2100 {
		return invalid
	}
	if ctx.Value(closingYear{}) == d.Year() {
		return nil
	}
	if err := lockYear(ctx, tx, d.Year(), false); err != nil {
		return err
	}
	if closed, err := yearClosed(ctx, tx, d.Year()); err != nil || closed {
		return conflict
	}
	_, e = tx.Exec(ctx, "INSERT INTO fiscal_periods(year,month) VALUES($1,$2) ON CONFLICT DO NOTHING", d.Year(), int(d.Month()))
	if e != nil {
		return e
	}
	var status string
	if e = tx.QueryRow(ctx, "SELECT status FROM fiscal_periods WHERE year=$1 AND month=$2 FOR SHARE", d.Year(), int(d.Month())).Scan(&status); e != nil || status != "OPEN" && !(webDraft && status == "MONTH_CLOSED") {
		return conflict
	}
	return nil
}
func expand(ctx context.Context, tx pgx.Tx, in *posting) error {
	if !money.MatchString(in.Amount.String()) || strings.Trim(in.Amount.String(), "0.") == "" {
		return invalid
	}
	vars := map[string]string{}
	for k, v := range in.Variables {
		if !money.MatchString(v.String()) {
			return invalid
		}
		vars[k] = v.String()
	}
	vars["amount"] = in.Amount.String()
	rows, err := tx.Query(ctx, `SELECT coalesce(l.id_account::text,''),coalesce(l.account_hint,''),l.position,l.formula FROM journal_template_lines l JOIN journal_templates t ON t.id=l.id_journal_template WHERE t.id=$1 AND t.active AND t.is_current_version AND l.deleted_at IS NULL AND t.deleted_at IS NULL ORDER BY l.line_order,l.id FOR SHARE`, in.TemplateID)
	if err != nil {
		return err
	}
	defer rows.Close()
	in.Lines = nil
	for rows.Next() {
		var id, hint, side, expr string
		if err = rows.Scan(&id, &hint, &side, &expr); err != nil {
			return err
		}
		if id == "" {
			id = in.AccountSlots[hint]
		}
		value, err := formula(expr, vars)
		if err != nil {
			return err
		}
		if value == "0" {
			continue
		}
		if id == "" {
			return &correctionError{400, "INVALID_REQUEST", "Account not specified for template line: " + hint}
		}
		l := line{AccountID: id}
		if side == "DEBIT" {
			l.Debit = json.Number(value)
		} else {
			l.Credit = json.Number(value)
		}
		in.Lines = append(in.Lines, l)
	}
	return rows.Err()
}
func totals(lines []line) (string, error) {
	debit, credit := new(big.Rat), new(big.Rat)
	for _, l := range lines {
		count := 0
		for i, v := range []json.Number{l.Debit, l.Credit} {
			if v == "" {
				continue
			}
			if !money.MatchString(v.String()) {
				return "", invalid
			}
			amount, _ := new(big.Rat).SetString(v.String())
			if amount.Sign() > 0 {
				count++
			}
			if i == 0 {
				debit.Add(debit, amount)
			} else {
				credit.Add(credit, amount)
			}
		}
		if count != 1 || l.AccountID == "" {
			return "", invalid
		}
	}
	if debit.Sign() == 0 || credit.Cmp(debit) != 0 {
		return "", invalid
	}
	return debit.FloatString(2), nil
}
func createJournal(ctx context.Context, tx pgx.Tx, in posting, user, key string, manual bool) (string, error) {
	if strings.TrimSpace(in.Description) == "" {
		return "", invalid
	}
	if err := openPeriod(ctx, tx, in.TransactionDate); err != nil {
		return "", err
	}
	if manual {
		if err := tx.QueryRow(ctx, "SELECT id::text FROM journal_templates WHERE template_name='Jurnal Manual' AND active AND is_current_version LIMIT 1").Scan(&in.TemplateID); err != nil {
			return "", err
		}
	} else {
		// Lock before expanding lines so concurrent journal writers do not
		// both have to upgrade a shared template lock to record usage.
		var locked string
		if err := tx.QueryRow(ctx, "SELECT id::text FROM journal_templates WHERE id=$1 AND active AND is_current_version AND deleted_at IS NULL FOR NO KEY UPDATE", in.TemplateID).Scan(&locked); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return "", invalid
			}
			return "", err
		}
		if err := expand(ctx, tx, &in); err != nil {
			return "", err
		}
	}
	amount, err := totals(in.Lines)
	if err != nil {
		return "", err
	}
	if !manual {
		amount = in.Amount.String()
	}
	var id string
	err = tx.QueryRow(ctx, `INSERT INTO transactions(id,transaction_date,id_journal_template,amount,description,created_by,closing_entry,notes,idempotency_key) VALUES(gen_random_uuid(),$1::text::date,$2,$3::text::numeric,$4,$5,$6,$7,nullif($8,'')) RETURNING id::text`, in.TransactionDate, in.TemplateID, amount, in.Description, user, in.Category == "CLOSING", in.Category, key).Scan(&id)
	if err != nil {
		return "", err
	}
	id, err = saveLines(ctx, tx, id, user, in)
	if err == nil && !manual {
		err = recordTemplateUsage(ctx, tx, in.TemplateID)
	}
	return id, err
}
func saveLines(ctx context.Context, tx pgx.Tx, id, user string, in posting) (string, error) {
	for key, val := range in.AccountSlots {
		if _, err := tx.Exec(ctx, `INSERT INTO transaction_account_mappings(id,id_transaction,id_template_line,id_account) SELECT gen_random_uuid(),$1,id,$2 FROM journal_template_lines WHERE id_journal_template=$3 AND account_hint=$4 AND id_account IS NULL AND deleted_at IS NULL`, id, val, in.TemplateID, key); err != nil {
			return "", err
		}
	}
	for key, val := range in.Variables {
		if _, err := tx.Exec(ctx, "INSERT INTO transaction_variables(id_transaction,variable_name,variable_value) VALUES($1,$2,$3::text::numeric)", id, key, val.String()); err != nil {
			return "", err
		}
	}
	for i, l := range in.Lines {
		tag, err := tx.Exec(ctx, `INSERT INTO journal_entries(id,id_transaction,id_account,line_order,debit_amount,credit_amount,created_by) SELECT gen_random_uuid(),$1,id,$2,coalesce(nullif($3,'')::numeric,0),coalesce(nullif($4,'')::numeric,0),$5 FROM chart_of_accounts WHERE id=$6 AND active AND NOT is_header AND deleted_at IS NULL FOR SHARE`, id, i+1, l.Debit.String(), l.Credit.String(), user, l.AccountID)
		if err != nil {
			return "", err
		}
		if tag.RowsAffected() != 1 {
			return "", invalid
		}
	}
	return id, nil
}
func postJournal(ctx context.Context, tx pgx.Tx, id, user string) error {
	var date string
	if err := tx.QueryRow(ctx, "SELECT transaction_date::text FROM transactions WHERE id=$1 AND status='DRAFT' AND deleted_at IS NULL FOR UPDATE", id).Scan(&date); err != nil {
		return conflict
	}
	if err := openPeriod(ctx, tx, date); err != nil {
		return err
	}
	var existing bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM journal_entries WHERE id_transaction=$1)", id).Scan(&existing); err != nil {
		return err
	}
	if !existing {
		lines, err := draftLines(ctx, tx, id)
		if err != nil {
			return err
		}
		if _, err = totals(lines); err != nil {
			return err
		}
		if _, err = saveLines(ctx, tx, id, user, posting{Lines: lines}); err != nil {
			return err
		}
	}
	var balanced bool
	if err := tx.QueryRow(ctx, `SELECT coalesce(sum(debit_amount)=sum(credit_amount) AND sum(debit_amount)>0 AND bool_and(active AND NOT is_header),false) FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account WHERE id_transaction=$1 AND j.deleted_at IS NULL AND j.voided_at IS NULL`, id).Scan(&balanced); err != nil || !balanced {
		return invalid
	}
	year := date[:4]
	prefix, err := nextJournalPrefix(ctx, tx, year)
	if err != nil {
		return err
	}
	var seq int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(split_part(transaction_number,'-',3)::int),0)+1 FROM transactions WHERE transaction_number ~ $1`, "^TRX-"+year+"-[0-9]+$").Scan(&seq); err != nil {
		return err
	}
	suffix := fmt.Sprintf("%s-%04d", year, seq)
	if _, err := tx.Exec(ctx, "UPDATE transactions SET status='POSTED',posted_at=now(),posted_by=$1,transaction_number=$2,row_version=row_version+1 WHERE id=$3", user, "TRX-"+suffix, id); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `WITH ord AS (SELECT id,row_number() OVER(ORDER BY line_order,id) n FROM journal_entries WHERE id_transaction=$1 AND deleted_at IS NULL AND voided_at IS NULL) UPDATE journal_entries j SET id_project=coalesce((SELECT id_project FROM transactions WHERE id=$1),j.id_project),posted_at=now(),journal_number=$2::text||'-'||CASE WHEN n<10 THEN '0' ELSE '' END||n FROM ord WHERE ord.id=j.id`, id, prefix)
	return err
}

// Both posting and reversal allocate numbers under the same yearly lock.
func nextJournalPrefix(ctx context.Context, tx pgx.Tx, year string) (string, error) {
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtext($1))", "journal:"+year); err != nil {
		return "", err
	}
	var seq int
	if err := tx.QueryRow(ctx, `SELECT coalesce(max(split_part(journal_number,'-',3)::int),0)+1 FROM journal_entries WHERE journal_number ~ $1`, "^JE-"+year+"-[0-9]+(-[0-9]+)?$").Scan(&seq); err != nil {
		return "", err
	}
	return fmt.Sprintf("JE-%s-%04d", year, seq), nil
}
func journalView(ctx context.Context, tx pgx.Tx, id string) (obj, error) {
	var result obj
	err := tx.QueryRow(ctx, `SELECT json_build_object('transactionId',id,'status',status,'transactionNumber',transaction_number,'amount',amount,'description',description,'transactionDate',transaction_date) FROM transactions WHERE id=$1 AND deleted_at IS NULL`, id).Scan(&result)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("Transaction not found: %s: %w", id, err)
	}
	if err != nil {
		return nil, err
	}
	lines, err := list(ctx, tx, `SELECT a.account_code AS "accountCode",a.account_name AS "accountName",j.journal_number AS "journalNumber",j.is_reversal AS "isReversal",j.debit_amount AS "debitAmount",j.credit_amount AS "creditAmount" FROM journal_entries j JOIN chart_of_accounts a ON a.id=j.id_account WHERE id_transaction=$1 AND j.deleted_at IS NULL ORDER BY j.line_order,j.id`, id)
	result["entries"] = lines
	result["journalEntries"] = lines
	return result, err
}
func isJournalAPI(path string) bool {
	return path == "/api/transactions" || strings.HasPrefix(path, "/api/transactions/")
}
func (s *Server) journalAPI(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	ctx := r.Context()
	id, action, _ := strings.Cut(strings.TrimPrefix(strings.TrimPrefix(r.URL.Path, "/api/transactions"), "/"), "/")
	manual := id == "journal-entry"
	create := id == "" || manual
	if create {
		id = ""
		action = "create"
	}
	if action == "" && r.Method == "PUT" {
		action = "edit"
	} else if action == "" && r.Method == "DELETE" {
		action = "delete"
	}
	perm := map[string]string{"create": "CREATE", "post": "POST", "journal-preview": "VIEW", "edit": "EDIT", "delete": "DELETE", "void": "VOID"}[action]
	if perm == "" || r.Method != map[string]string{"create": "POST", "post": "POST", "journal-preview": "GET", "edit": "PUT", "delete": "DELETE", "void": "POST"}[action] {
		problem(w, 404, "not_found")
		return
	}
	if !security.Can(roles, "TRANSACTION_"+perm) || create && !manual && !security.Can(roles, "TRANSACTION_POST") {
		problem(w, 403, "forbidden")
		return
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		problem(w, 500, "database")
		return
	}
	defer tx.Rollback(ctx)
	status := 200
	if create {
		var in posting
		if !decode(r, &in) || !manual && !in.UserApproved {
			problem(w, 400, "invalid_request")
			return
		}
		if !manual {
			err = checkDraftDate(in.TransactionDate)
		}
		if err == nil {
			id, status, err = createOnce(ctx, tx, in, user, r.Header.Get("Idempotency-Key"), manual)
		}
	} else if action == "post" {
		err = postJournal(ctx, tx, id, user)
	} else if action != "journal-preview" {
		err = changeJournal(ctx, tx, id, user, action, r)
		if action == "delete" && err == nil {
			if tx.Commit(ctx) != nil {
				problem(w, 409, "conflict")
				return
			}
			w.WriteHeader(204)
			return
		}
	}
	var result obj
	if err == nil && action == "journal-preview" {
		result, err = journalPreview(ctx, tx, id)
	} else if err == nil {
		result, err = journalView(ctx, tx, id)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if detail, ok := err.(*correctionError); ok {
		detail.write(w)
		return
	}
	if err == conflict {
		problem(w, 409, "conflict")
		return
	}
	if err != nil {
		problem(w, 400, "invalid_journal")
		return
	}
	respond(w, status, result)
}
