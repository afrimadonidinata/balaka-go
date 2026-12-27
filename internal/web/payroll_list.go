package web

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

func payrollAmount(raw string) string {
	v, err := decimal.NewFromString(raw)
	if err != nil {
		return "—"
	}
	_, fraction, _ := strings.Cut(v.Abs().StringFixed(2), ".")
	amount := "Rp " + rupiah(v.Abs().Truncate(0)) + "," + fraction
	if v.IsNegative() {
		return "(" + amount + ")"
	}
	return amount
}

func (s *Server) payrollList(w http.ResponseWriter, r *http.Request, module *operation, forms []obj) {
	q := r.URL.Query()
	states := map[string]string{"DRAFT": "Draf", "CALCULATED": "Dihitung", "APPROVED": "Disetujui", "POSTED": "Diposting", "CANCELLED": "Dibatalkan"}
	period, status := q.Get("period"), q.Get("status")
	rows, err := list(r.Context(), s.db, module.Query, pgx.NamedArgs{"period": period, "status": status})
	if err != nil {
		s.fail(w, 500)
		return
	}
	data := obj{"Rows": rows, "Saved": q.Has("saved"), "States": states, "Period": period, "Status": status}
	allowed := map[string]obj{}
	for _, form := range forms {
		allowed[form["Name"].(string)] = form
	}
	if allowed["schedule"] != nil {
		schedules, err := list(r.Context(), s.db, "SELECT day_of_month AS day,active FROM payroll_schedule ORDER BY created_at LIMIT 1")
		if err != nil {
			s.fail(w, 500)
			return
		}
		if len(schedules) > 0 {
			data["Schedule"] = schedules[0]
		}
	}
	data["Calculate"] = allowed["calculate"]
	data["ScheduleForm"] = allowed["schedule"]
	next := map[string]string{"CALCULATED": "approve", "APPROVED": "post", "POSTED": "pay"}
	for _, row := range rows {
		state := row["status"].(string)
		row["state"] = states[state]
		for _, key := range []string{"gross", "tax", "net", "remaining"} {
			raw, _ := row[key].(string)
			row[key] = payrollAmount(raw)
		}
		if form := allowed[next[state]]; form != nil {
			row["action"] = form["Label"]
			if q.Get("run") == row["id"] && q.Get("action") == form["Name"] {
				row["form"] = form
			}
			params := url.Values{}
			if period != "" {
				params.Set("period", period)
			}
			if status != "" {
				params.Set("status", status)
			}
			params.Set("run", row["id"].(string))
			params.Set("action", form["Name"].(string))

			row["url"] = "/payroll?" + params.Encode() + "#run-" + row["period"].(string)
		}
	}
	s.accountPage(w, r, "payroll", data, 200)
}
