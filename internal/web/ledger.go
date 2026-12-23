package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

const journalFields = `SELECT j.id,j.id_transaction "transactionId",j.journal_number "journalNumber",a.account_code "accountCode",j.debit_amount "debitAmount",j.credit_amount "creditAmount",t.transaction_date "transactionDate",t.description`

func journalLines(ctx context.Context, db queryer, transaction, id, num string) ([]obj, error) {
	lines, err := list(ctx, db, journalFields+` FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction JOIN chart_of_accounts a ON a.id=j.id_account
 WHERE j.deleted_at IS NULL AND t.deleted_at IS NULL
 AND (j.id_transaction=nullif($1,'')::uuid OR j.id=nullif($2,'')::uuid OR j.journal_number=nullif($3,''))
 ORDER BY j.line_order,j.id`, transaction, id, num)
	if err == nil && len(lines) == 0 && transaction == "" {
		return nil, pgx.ErrNoRows
	}
	return lines, err
}

func (s *Server) journals(w http.ResponseWriter, r *http.Request, roles []string) {
	path := r.URL.Path
	create := path == "/transactions/journal-entry/new"
	canCreate := security.Can(roles, "TRANSACTION_CREATE")
	if create && !canCreate || !create && !security.Can(roles, "JOURNAL_VIEW") {
		s.fail(w, 403)
		return
	}
	if r.Method != "GET" {
		s.fail(w, 405)
		return
	}
	ctx := r.Context()
	if id, ok := strings.CutPrefix(path, "/journals/api/by-transaction/"); ok {
		if !uuid.MatchString(id) {
			s.fail(w, 400)
			return
		}
		rows, err := journalLines(ctx, s.db, id, "", "")
		if err != nil {
			s.fail(w, 500)
			return
		}
		respond(w, 200, rows)
		return
	}
	q := r.URL.Query()
	id, start, end := q.Get("accountId"), q.Get("startDate"), q.Get("endDate")
	apiID, api := strings.CutPrefix(path, "/journals/api/ledger/")
	if api {
		id = apiID
		if !uuid.MatchString(id) {
			s.fail(w, 400)
			return
		}
	} else if path != "/journals/api" && path != "/journals" && !create {
		s.fail(w, 404)
		return
	}
	now := time.Now()
	if !api && path != "/journals/api" {
		if start == "" {
			start = now.Format("2006-01") + "-01"
		}
		if end == "" {
			end = now.Format(time.DateOnly)
		}
	}
	_, a := time.Parse(time.DateOnly, start)
	_, b := time.Parse(time.DateOnly, end)
	page, size := 0, 20
	var e, f error
	if q.Has("page") {
		page, e = strconv.Atoi(q.Get("page"))
	}
	if q.Has("size") {
		size, f = strconv.Atoi(q.Get("size"))
	}
	maxSize := 200
	if path == "/journals/api" {
		maxSize = 500
	}
	if a != nil || b != nil || start > end || id != "" && !uuid.MatchString(id) || e != nil || f != nil || page < 0 || page > 2147483647 || size < 1 || size > maxSize {
		s.fail(w, 400)
		return
	}
	if path == "/journals/api" {
		s.journalRange(w, r, start, end, page, size)
		return
	}
	d := obj{"TransactionUI": true, "Manual": create, "CanPost": security.Can(roles, "TRANSACTION_POST"), "CanCreate": canCreate, "Start": start, "End": end, "Selected": id, "Search": q.Get("search"), "Size": size}
	if id != "" {
		data, err := s.ledgerData(ctx, id, start, end, true)
		if errors.Is(err, pgx.ErrNoRows) {
			s.fail(w, 404)
			return
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		if api {
			entries := data["entries"].([]obj)
			for i, line := range entries {
				entries[i] = obj{"entry": line, "runningBalance": line["runningBalance"]}
			}
			respond(w, 200, data)
			return
		}
		ledgerPage(r, d, data, page, size)
	}
	accounts, err := list(ctx, s.db, `SELECT id,account_code||' - '||account_name label FROM chart_of_accounts WHERE active AND NOT is_header AND deleted_at IS NULL ORDER BY account_code`)
	if err != nil {
		s.fail(w, 500)
		return
	}
	d["Accounts"], d["Today"] = accounts, now.Format(time.DateOnly)
	s.accountPage(w, r, "ledger", d, 200)
}

func (s *Server) journalRange(w http.ResponseWriter, r *http.Request, start, end string, page, size int) {
	const filter = postedSQL + ` AND t.transaction_date BETWEEN $1 AND $2`
	var n int64
	if err := s.db.QueryRow(r.Context(), "SELECT count(*)"+filter, start, end).Scan(&n); err != nil {
		s.fail(w, 500)
		return
	}
	rows, err := list(r.Context(), s.db, journalFields+filter+` ORDER BY t.transaction_date,t.transaction_number,j.line_order,j.id LIMIT $3 OFFSET $4`, start, end, size, int64(page)*int64(size))
	if err != nil {
		s.fail(w, 500)
		return
	}
	respond(w, 200, obj{"content": rows, "totalElements": n, "totalPages": (n + int64(size) - 1) / int64(size), "number": page, "size": size})
}

func ledgerPage(r *http.Request, d, data obj, page, size int) {
	q := r.URL.Query()
	search := strings.ToLower(strings.TrimSpace(q.Get("search")))
	format := func(n any) string {
		amount := dec(fmt.Sprint(n))
		v := strings.ReplaceAll(rupiah(amount.Abs()), ".", ",")
		if amount.IsNegative() {
			return "-" + v
		}
		return v
	}
	rows := []obj{}
	count := 0
	// Filter and paginate only after the full period balances have been calculated.
	for _, line := range data["entries"].([]obj) {
		if !strings.Contains(strings.ToLower(fmt.Sprint(line["description"], " ", line["journalNumber"], " ", line["transactionNumber"])), search) {
			continue
		}
		if count/size == page {
			for _, key := range []string{"debitAmount", "creditAmount", "runningBalance"} {
				line[key] = format(line[key])
			}
			rows = append(rows, line)
		}
		count++
	}
	for _, key := range []string{"openingBalance", "closingBalance", "totalDebit", "totalCredit"} {
		data[key] = format(data[key])
	}
	d["Ledger"], d["Rows"], d["Count"], d["Pages"], d["Current"] = data, rows, count, (count+size-1)/size, page+1
	if page > 0 {
		q.Set("page", strconv.Itoa(page-1))
		d["Prev"] = "/journals?" + q.Encode()
	}
	if page+1 < (count+size-1)/size {
		q.Set("page", strconv.Itoa(page+1))
		d["Next"] = "/journals?" + q.Encode()
	}
}

// journalImpacts compares each posted line with the account balance through
// that date excluding this transaction. Go numbers each line separately.
func journalImpacts(ctx context.Context, db queryer, transaction string) ([]obj, error) {
	return list(ctx, db, `WITH target AS (
 SELECT j.id_account,j.line_order,a.account_code,j.debit_amount,j.credit_amount,t.transaction_date,
 CASE WHEN a.normal_balance='CREDIT' THEN -1 ELSE 1 END AS sign`+postedSQL+` AND t.id=$1
 ), movements AS (
 SELECT target.*,
 coalesce((SELECT sum(j.debit_amount-j.credit_amount)`+postedSQL+`
 AND j.id_account=target.id_account AND t.id<>$1 AND t.transaction_date<=target.transaction_date),0) AS prior
 FROM target)
 SELECT account_code "accountCode",debit_amount::text "debitMovement",credit_amount::text "creditMovement",
 (prior*sign)::text "beforeBalance",((prior+debit_amount-credit_amount)*sign)::text "afterBalance"
 FROM movements ORDER BY line_order`, transaction)
}
