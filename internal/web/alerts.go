package web

import (
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"net/http"
	"regexp"
	"strings"
)

const cashEntries = postedSQL + ` AND a.is_cash_bank AND t.transaction_date<date_trunc('month',current_date)+interval '1 month'`

var cashNotice = regexp.MustCompile(`^Saldo kas \+ bank: Rp (-?[0-9.]+) \(ambang batas: Rp ([0-9.]+)\)$`)

const cashQuery = `SELECT coalesce(sum(j.debit_amount-j.credit_amount),0)::text` + cashEntries

// Keep the dashboard total and its breakdown in the same database snapshot.
const dashboardCash = `SELECT coalesce(sum(balance),0)::text,
 coalesce(json_agg(json_build_object('name',account_name,'balance',balance::text) ORDER BY account_code),'[]')
 FROM (SELECT a.account_code,a.account_name,sum(j.debit_amount-j.credit_amount) AS balance` + cashEntries + ` GROUP BY a.id) balances`

func (s *Server) alerts(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	if !security.Can(roles, "ALERT_VIEW") {
		s.fail(w, 403)
		return
	}
	ctx := r.Context()
	if r.Method == "POST" {
		if strings.HasSuffix(r.URL.Path, "/acknowledge") {
			if !security.Can(roles, "ALERT_ACKNOWLEDGE") {
				s.fail(w, 403)
				return
			}
			id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/alerts/"), "/acknowledge")
			if _, err := s.db.Exec(ctx, "UPDATE alert_events SET acknowledged_at=now(),acknowledged_by=$2 WHERE id=$1 AND acknowledged_at IS NULL", id, user); err != nil {
				s.fail(w, 400)
				return
			}
		} else {
			if !security.Can(roles, "ALERT_CONFIG") {
				s.fail(w, 403)
				return
			}
			threshold := r.PostForm.Get("threshold")
			if !money.MatchString(threshold) {
				s.fail(w, 400)
				return
			}
			tx, e := s.db.Begin(ctx)
			if e != nil {
				s.fail(w, 500)
				return
			}
			defer tx.Rollback(ctx)
			_, e = tx.Exec(ctx, `UPDATE alert_rules SET threshold=$1::text::numeric,enabled=$2,row_version=row_version+1,updated_by=$3 WHERE alert_type='CASH_LOW'`, threshold, r.PostForm.Has("enabled"), user)
			if e == nil {
				_, e = tx.Exec(ctx, `WITH cash(v) AS (`+cashQuery+`) INSERT INTO alert_events(id_alert_rule,last_seen_at,severity,message) SELECT id,now(),CASE WHEN v::numeric<=0 THEN 'CRITICAL' ELSE 'WARNING' END,'Saldo kas + bank: Rp '||v||' (ambang batas: Rp '||threshold||')' FROM alert_rules,cash WHERE enabled AND alert_type='CASH_LOW' AND v::numeric<threshold ON CONFLICT(id_alert_rule) WHERE acknowledged_at IS NULL AND resolved_at IS NULL DO UPDATE SET last_seen_at=now(),message=excluded.message,severity=excluded.severity`)
			}

			if e != nil || tx.Commit(ctx) != nil {
				s.fail(w, 500)
				return
			}
		}
		redirect(w, r, "/alerts")
		return
	}
	d := obj{"CanEdit": security.Can(roles, "ALERT_CONFIG")}
	var rule obj
	if s.db.QueryRow(ctx, `SELECT json_build_object('threshold',threshold::text,'enabled',enabled) FROM alert_rules WHERE alert_type='CASH_LOW'`).Scan(&rule) != nil {
		s.fail(w, 500)
		return
	}
	d["Rule"] = rule
	events, e := list(ctx, s.db, "SELECT id,message,severity,acknowledged_at,resolved_at FROM alert_events ORDER BY triggered_at DESC LIMIT 100")
	if e != nil {
		s.fail(w, 500)
		return
	}
	d["CanAcknowledge"] = security.Can(roles, "ALERT_ACKNOWLEDGE")
	for _, event := range events {
		if message, ok := event["message"].(string); ok {
			if parts := cashNotice.FindStringSubmatch(message); parts != nil {
				n := numbers(ctx)
				event["message"] = "Saldo kas + bank: " + n.Money(parts[1]) + " (ambang batas: " + n.Money(parts[2]) + ")"
			}
		}
		group := "Open"
		if event["resolved_at"] != nil || event["acknowledged_at"] != nil {
			group = "History"
		}
		items, _ := d[group].([]obj)
		d[group] = append(items, event)
	}
	s.accountPage(w, r, "alerts", d, 200)
}

func (s *Server) dashboardAlerts(r *http.Request, data obj, cash string) error {
	var low, allowed bool
	s.mu.Lock()
	u := s.sessions[cookie(r, "sid")]
	s.mu.Unlock()
	var roles []string
	if err := s.db.QueryRow(r.Context(), "SELECT ARRAY(SELECT role FROM user_roles WHERE id_user=$1),EXISTS(SELECT FROM alert_rules WHERE alert_type='CASH_LOW' AND enabled AND threshold>$2::text::numeric)", u.id, cash).Scan(&roles, &low); err != nil {
		return err
	}
	allowed = security.Can(roles, "ALERT_VIEW")
	data["Low"] = low && allowed
	return nil
}
