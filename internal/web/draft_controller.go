package web

import (
	_ "embed"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

//go:embed drafts.js
var draftJS []byte

func (s *Server) draftPage(w http.ResponseWriter, r *http.Request, user string, roles []string) bool {
	parts := strings.Split(strings.TrimPrefix(r.URL.Path, "/"), "/")
	if len(parts) == 3 && parts[0] == "transactions" && uuid.MatchString(parts[1]) && parts[2] == "edit" {
		s.editReviewedDraft(w, r, user, roles, parts[1])
		return true
	}
	if parts[0] != "drafts" {
		return false
	}
	if r.Method == "POST" && len(parts) == 3 && uuid.MatchString(parts[1]) && parts[2] == "approve" {
		if !security.Can(roles, "DRAFT_APPROVE") {
			s.fail(w, 403)
			return true
		}
		s.reviewApproval(w, r, user, parts[1], false)
		return true
	}
	if r.Method != "GET" {
		return false
	}
	if !security.Can(roles, "DRAFT_VIEW") {
		s.fail(w, 403)
		return true
	}
	parts = parts[1:]
	api := len(parts) > 0 && parts[0] == "api"
	if api {
		parts = parts[1:]
	}
	data := obj{"DraftPage": true, "Approve": security.Can(roles, "DRAFT_APPROVE"), "Reject": security.Can(roles, "DRAFT_REJECT")}
	switch {
	case len(parts) == 0:
		s.draftList(w, r, data, api)
	case len(parts) == 1 && uuid.MatchString(parts[0]):
		s.draftDetail(w, r, data, api, parts[0])
	default:
		s.fail(w, 404)
	}
	return true
}

func (s *Server) draftList(w http.ResponseWriter, r *http.Request, data obj, api bool) {
	q := r.URL.Query()
	status := q.Get("status")
	page, size := 0, 20
	var err error
	if q.Has("page") {
		page, err = strconv.Atoi(q.Get("page"))
	}
	if err == nil && q.Has("size") {
		size, err = strconv.Atoi(q.Get("size"))
	}
	if err != nil || page < 0 || page > 2147483647 || size < 1 || size > 100 || status != "" && status != "PENDING" && status != "APPROVED" && status != "REJECTED" {
		s.fail(w, 400)
		return
	}
	ctx := r.Context()
	filter := draftFilter{Status: status}
	rows, err := filter.page(ctx, s.db, page, size)
	if err != nil {
		s.fail(w, 500)
		return
	}
	total, err := filter.count(ctx, s.db)
	if err != nil {
		s.fail(w, 500)
		return
	}
	if api {
		respond(w, 200, obj{"content": rows, "number": page, "size": size, "totalElements": total, "totalPages": (total + int64(size) - 1) / int64(size)})
		return
	}
	pending, err := (draftFilter{Status: "PENDING"}).count(ctx, s.db)
	if err != nil {
		s.fail(w, 500)
		return
	}
	data["DraftList"], data["Rows"], data["Pending"], data["Status"], data["Size"] = true, rows, pending, status, size
	if page > 0 {
		data["Prev"] = strconv.Itoa(page - 1)
	}
	if int64(page+1)*int64(size) < total {
		data["Next"] = page + 1
	}
	w.Header().Set("Content-Security-Policy", w.Header().Get("Content-Security-Policy")+"; script-src 'self'; connect-src 'self'")
	s.accountPage(w, r, "Draft Transaksi", data, 200)
}
func (s *Server) draftDetail(w http.ResponseWriter, r *http.Request, data obj, api bool, id string) {
	rows, err := list(r.Context(), s.db, `SELECT id,status,merchant_name "merchantName",amount,amount::text AS exact,transaction_date "transactionDate",source,source_reference "sourceReference",processed_by "processedBy",rejection_reason reason,id_transaction "transactionId",id_suggested_template suggestion,coalesce(currency,'IDR')||' '||to_char(amount,'FM999,999,999,999,999,999,990') formatted FROM draft_transactions WHERE id=$1`, id)
	if err != nil {
		s.fail(w, 500)
		return
	}
	if len(rows) == 0 {
		if api {
			problem(w, 400, "not_found")
		} else {
			s.fail(w, 404)
		}
		return
	}
	if api {
		respond(w, 200, rows[0])
		return
	}
	if raw, ok := rows[0]["exact"].(string); ok {
		currency, _, _ := strings.Cut(rows[0]["formatted"].(string), " ")
		rows[0]["formatted"] = currency + " " + numbers(r.Context()).Number(raw)
	}
	data["Draft"] = rows[0]
	if rows[0]["status"] == "PENDING" && data["Approve"] == true {
		data["Templates"], err = list(r.Context(), s.db, "SELECT id,template_name name FROM journal_templates WHERE active AND is_current_version AND deleted_at IS NULL ORDER BY template_name")
		if err != nil {
			s.fail(w, 500)
			return
		}
	}
	s.accountPage(w, r, "Detail Draft", data, 200)
}

func (s *Server) reviewApproval(w http.ResponseWriter, r *http.Request, user, id string, api bool) {
	var in posting
	if api {
		if !decode(r, &in) {
			problem(w, 400, "invalid_request")
			return
		}
	} else {
		in.TemplateID = r.PostForm.Get("templateId")
		in.Description = r.PostForm.Get("description")
		in.Amount = json.Number(r.PostForm.Get("amount"))
	}
	ctx := r.Context()
	var transaction string
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var e error
		transaction, e = approveReceipt(ctx, tx, id, user, in, true)
		return e
	})
	if errors.Is(err, errDraftProcessed) || errors.Is(err, pgx.ErrNoRows) {
		problem(w, 409, "conflict")
		return
	}
	if err != nil {
		problem(w, 400, "invalid_draft")
		return
	}
	if api {
		respond(w, 200, obj{"draftId": id, "status": "APPROVED", "transactionId": transaction})
		return
	}
	redirect(w, r, "/transactions/"+transaction+"/edit")
}

func (s *Server) editReviewedDraft(w http.ResponseWriter, r *http.Request, user string, roles []string, id string) {
	if !security.Can(roles, "TRANSACTION_EDIT") {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	if r.Method == "POST" {
		desc := strings.TrimSpace(r.PostForm.Get("description"))
		if desc == "" {
			s.fail(w, 400)
			return
		}
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			var date string
			if e := tx.QueryRow(ctx, "SELECT transaction_date::text FROM transactions WHERE id=$1 AND status='DRAFT' AND deleted_at IS NULL FOR UPDATE", id).Scan(&date); e != nil {
				return e
			}
			if e := openPeriod(ctx, tx, date); e != nil {
				return e
			}
			_, e := tx.Exec(ctx, "UPDATE transactions SET description=$2,updated_by=$3,row_version=row_version+1 WHERE id=$1", id, desc, user)
			return e
		})
		if err != nil {
			s.fail(w, 409)
			return
		}
		redirect(w, r, "/transactions/"+id)
		return
	}
	rows, err := list(ctx, s.db, "SELECT id,status,description,amount::text amount,transaction_date,id_journal_template template FROM transactions WHERE id=$1 AND deleted_at IS NULL", id)
	if err != nil || len(rows) == 0 {
		s.fail(w, 404)
		return
	}
	if rows[0]["status"] != "DRAFT" {
		redirect(w, r, "/transactions/"+id)
		return
	}
	slots, err := list(ctx, s.db, `SELECT l.account_hint hint,m.id_account selected FROM journal_template_lines l LEFT JOIN transaction_account_mappings m ON m.id_template_line=l.id AND m.id_transaction=$1 WHERE l.id_journal_template=$2 AND l.id_account IS NULL AND l.deleted_at IS NULL ORDER BY l.line_order`, id, rows[0]["template"])
	if err != nil {
		s.fail(w, 500)
		return
	}
	accounts, err := list(ctx, s.db, `SELECT id,account_code||' - '||account_name label FROM chart_of_accounts WHERE active AND NOT is_header AND deleted_at IS NULL ORDER BY account_code`)
	if err != nil {
		s.fail(w, 500)
		return
	}
	groups, err := tagGroups(ctx, s.db, id)
	if err != nil {
		s.fail(w, 500)
		return
	}
	style := numbers(ctx)
	style.Zero = "number"
	rows[0]["formatted"] = style.format(dec(rows[0]["amount"].(string)), 2, true)
	s.accountPage(w, r, "Edit Transaksi", obj{"TransactionUI": true, "DraftPage": true, "TagGroups": groups, "Edit": rows[0], "Slots": slots, "Accounts": accounts}, 200)
}
