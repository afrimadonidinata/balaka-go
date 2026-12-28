package web

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

type partyStatement struct {
	Kind, Code, Name, Document, Title, PrintTitle string
	From, To                                      time.Time
	Opening, Closing                              decimal.Decimal
	Entries                                       []partyEntry
}

type partyEntry struct {
	Date                          time.Time
	Label, Reference, Description string
	Charge, Payment, Balance      decimal.Decimal
}

func (s partyStatement) OpeningText() string { return calcMoney(s.Opening.RoundBank(0)) }
func (s partyStatement) ClosingText() string { return calcMoney(s.Closing.RoundBank(0)) }
func (e partyEntry) Cells() []string {
	charge, payment := "-", "-"
	if !e.Charge.IsZero() {
		charge = calcMoney(e.Charge.RoundBank(0))
	}
	if !e.Payment.IsZero() {
		payment = calcMoney(e.Payment.RoundBank(0))
	}
	return []string{e.Date.Format("02 Jan 2006"), e.Label, e.Reference, e.Description, charge, payment, calcMoney(e.Balance.RoundBank(0))}
}

// Read the opening balance and the period in one snapshot. Payments follow
// their own dates, including those settling a previous month's document.
const partySQL = `
WITH events AS (
 SELECT coalesce(a.recognized,DOC_date) AS day,false AS paid,DOC_number AS num,DOC_number AS ref,amount+tax_amount AS value
 FROM DOCs LEFT JOIN balaka_accruals a ON a.kind='DOC' AND a.document_id=DOCs.id WHERE id_PARTY=$1 AND coalesce(a.recognized,DOC_date)<=$3 AND status IN ('READY','PARTIAL','OVERDUE','PAID')
 UNION ALL
 SELECT p.payment_date,true,d.DOC_number,coalesce(p.reference_number,'-'),p.amount
 FROM DOC_payments p JOIN DOCs d ON d.id=p.id_DOC
 WHERE d.id_PARTY=$1 AND p.payment_date<=$3
 UNION ALL
 SELECT e.day,e.paid,d.DOC_number,s.reference,s.gross FROM balaka_settlements s JOIN DOCs d ON d.id=s.document_id
 CROSS JOIN LATERAL (VALUES(s.effective,true),(s.reversed_on,false)) e(day,paid)
 WHERE s.kind='DOC' AND s.reversal IS NOT NULL AND d.id_PARTY=$1 AND e.day<=$3
)
SELECT $2::date AS day,0 AS rank,'' AS num,'' AS ref,
 coalesce(sum(CASE WHEN paid THEN -value ELSE value END),0) FROM events WHERE day<$2
UNION ALL
SELECT day,CASE WHEN paid THEN 2 ELSE 1 END,num,ref,value FROM events WHERE day>=$2
ORDER BY day,rank,num,ref`

type statementDB interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

func (s *partyStatement) load(ctx context.Context, db statementDB, id string) error {
	doc, status := "invoice", "SENT"
	s.Title, s.PrintTitle, s.Document = "Laporan Klien", "Laporan Piutang", "Invoice"
	if s.Kind == "vendor" {
		doc, status = "bill", "APPROVED"
		s.Title, s.PrintTitle, s.Document = "Laporan Vendor", "Laporan Hutang", "Tagihan"
	}
	sql := strings.NewReplacer("DOC", doc, "PARTY", s.Kind, "READY", status).Replace(partySQL)
	rows, err := db.Query(ctx, sql, id, s.From, s.To)
	if err != nil {
		return err
	}
	defer rows.Close()
	s.Entries = nil
	for rows.Next() {
		var e partyEntry
		var rank int
		var num string
		var value decimal.Decimal
		if err := rows.Scan(&e.Date, &rank, &num, &e.Reference, &value); err != nil {
			return err
		}
		switch rank {
		case 0:
			s.Opening = value
			s.Closing = value
			continue
		case 1:
			e.Label = s.Document
			e.Charge = value
		case 2:
			e.Label = "Pembayaran"
			e.Payment = value
		}
		e.Description = e.Label + " " + num
		s.Closing = s.Closing.Add(e.Charge).Sub(e.Payment)
		e.Balance = s.Closing
		s.Entries = append(s.Entries, e)
	}
	return rows.Err()
}

func (s *Server) partyReport(w http.ResponseWriter, r *http.Request, roles []string) {
	if !security.Can(roles, "REPORT_VIEW") {
		s.fail(w, 403)
		return
	}
	if r.Method != "GET" {
		s.fail(w, 405)
		return
	}
	path, printView := strings.CutSuffix(strings.TrimPrefix(r.URL.Path, "/statements/"), "/print")
	kind, code, _ := strings.Cut(path, "/")
	if (kind != "client" && kind != "vendor") || code == "" || strings.Contains(code, "/") {
		s.fail(w, 404)
		return
	}
	now := time.Now()
	from, to := r.URL.Query().Get("dateFrom"), r.URL.Query().Get("dateTo")
	if from == "" {
		from = now.Format("2006-01") + "-01"
	}
	if to == "" {
		to = now.Format(time.DateOnly)
	}
	start, a := time.Parse(time.DateOnly, from)
	end, b := time.Parse(time.DateOnly, to)
	if a != nil || b != nil || start.Year() == 0 || start.After(end) {
		s.fail(w, 400)
		return
	}
	report := partyStatement{Kind: kind, Code: code, From: start, To: end}
	var id string
	err := s.db.QueryRow(r.Context(), "SELECT id::text,name FROM "+kind+"s WHERE code=$1", code).Scan(&id, &report.Name)
	if errors.Is(err, pgx.ErrNoRows) {
		s.fail(w, 404)
		return
	}
	if err != nil || report.load(r.Context(), s.db, id) != nil {
		s.fail(w, 500)
		return
	}
	if printView {
		_ = view.ExecuteTemplate(w, "partyPrint", report)
		return
	}
	s.accountPage(w, r, report.Title, obj{"PartyReport": report}, 200)
}
