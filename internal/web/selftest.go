package web

import (
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/shopspring/decimal"
)

const threshold = 5000000

var selfChecks = []struct {
	code, role        string
	monthly, movement bool
}{
	{"REVENUE_VS_PPN_DPP", "", true, false},
	{"SALARY_VS_PPH21_DPP", "", true, false},
	{"SERVICE_VS_PPH23_DPP", "SERVICE_PPH23", false, false},
	{"RENT_VS_PPH42_DPP", "RENT_PPH42", false, false},
	{"FIXED_ASSET_ADDITIONS", "", false, false},
	{"FIXED_ASSET_DISPOSALS", "", false, false},
	{"CAPITAL_MOVEMENT", "", false, true},
	{"NON_OPERATING_ASSET_MOVEMENT", "NON_OPERATING_ASSET", false, true},
	{"UNITEMISED_OTHER_EXPENSE", "OTHER_EXPENSE", false, false},
}

// Keep trace amounts as text until they are summed in decimal arithmetic.
const selfSQL = `WITH ledger AS (
 SELECT j.id,t.id transaction_id,t.transaction_number,t.transaction_date dt,a.account_code,a.account_type,a.self_test_role,
 j.debit_amount dr,j.credit_amount cr,
 j.id_account IN (SELECT id_asset_account FROM asset_categories) asset,
 j.id_account IN (SELECT l.id_account FROM journal_template_lines l JOIN journal_templates k ON k.id=l.id_journal_template WHERE k.template_name='Post Gaji Bulanan' AND l.formula IN ('grossSalary','bonus','thr')) salary,
 t.description ` + postedSQL + ` AND NOT t.closing_entry AND t.transaction_date BETWEEN make_date($1,1,1) AND make_date($1,12,31)
), figures AS (
 SELECT code,dt,'JOURNAL_LINE' source,id,transaction_id,transaction_number,account_code,amount,false tax
 FROM ledger CROSS JOIN LATERAL (VALUES
 ('REVENUE_VS_PPN_DPP',CASE WHEN account_type='REVENUE' THEN cr-dr END),
 ('SALARY_VS_PPH21_DPP',CASE WHEN salary THEN dr-cr END),
 ('SERVICE_VS_PPH23_DPP',CASE WHEN self_test_role='SERVICE_PPH23' THEN dr-cr END),
 ('RENT_VS_PPH42_DPP',CASE WHEN self_test_role='RENT_PPH42' THEN dr-cr END),
 ('FIXED_ASSET_ADDITIONS',CASE WHEN asset THEN dr END),
 ('FIXED_ASSET_DISPOSALS',CASE WHEN asset THEN cr END),
 ('CAPITAL_MOVEMENT',CASE WHEN account_type='EQUITY' THEN cr-dr END),
 ('NON_OPERATING_ASSET_MOVEMENT',CASE WHEN self_test_role='NON_OPERATING_ASSET' THEN dr-cr END),
 ('UNITEMISED_OTHER_EXPENSE',CASE WHEN self_test_role='OTHER_EXPENSE' AND dr >= $2 AND (btrim(description)='' OR NOT EXISTS(SELECT FROM documents d WHERE d.id_transaction=ledger.transaction_id AND d.deleted_at IS NULL AND d.evidence_type IS NOT NULL)) THEN dr END)
 ) v(code,amount)
 UNION ALL
 SELECT CASE tax_type WHEN 'PPN_KELUARAN' THEN 'REVENUE_VS_PPN_DPP' WHEN 'PPH_23' THEN 'SERVICE_VS_PPH23_DPP' ELSE 'RENT_VS_PPH42_DPP' END,
 t.transaction_date,'TAX_DETAIL',d.id,t.id,t.transaction_number,NULL,CASE WHEN tax_type='PPN_KELUARAN' THEN dpp ELSE gross_amount END,true
 FROM tax_transaction_details d JOIN transactions t ON t.id=d.id_transaction WHERE t.status='POSTED' AND t.deleted_at IS NULL AND tax_type IN ('PPN_KELUARAN','PPH_23','PPH_42') AND d.id_invoice_payment IS NULL
 UNION ALL
 SELECT 'SALARY_VS_PPH21_DPP',period_end,'PAYROLL',r.id,r.id_transaction,NULL,NULL,sum(gross_salary+coalesce(benefit_in_kind,0)),true FROM payroll_runs r JOIN payroll_details d ON r.id=d.id_payroll_run WHERE r.status='POSTED' GROUP BY r.id
 UNION ALL
 SELECT 'FIXED_ASSET_ADDITIONS',purchase_date,'ASSET',id,NULL,NULL,NULL,purchase_cost,true FROM fixed_assets
 UNION ALL
 SELECT 'FIXED_ASSET_DISPOSALS',disposal_date,'ASSET',id,id_disposal_transaction,NULL,NULL,purchase_cost,true FROM fixed_assets
)
SELECT code,dt::text date,source,id "referenceId",transaction_id "transactionId",transaction_number "transactionNumber",account_code "accountCode",amount::text amount,tax
FROM figures WHERE amount<>0 AND dt BETWEEN make_date($1,1,1) AND make_date($1,12,31) ORDER BY dt,id`

func checkStatus(book, tax decimal.Decimal, movement bool) string {
	if book.IsZero() && tax.IsZero() {
		return "NO_ACTIVITY"
	}
	if movement {
		return "MOVEMENT"
	}
	if book.Equal(tax) {
		return "MATCHED"
	}
	return "DIFFERENCE"
}

func validCheck(code string, m int) bool {
	for _, c := range selfChecks {
		if code == c.code {
			return m == 0 || c.monthly && m >= 1 && m <= 12
		}
	}
	return false
}

func (s *Server) selfTest(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	api := strings.HasPrefix(r.URL.Path, "/api/")
	trace := r.URL.Path == "/api/self-test/trace"
	save := r.URL.Path == "/reports/self-test/explanation"
	if !api && (!security.Can(roles, "TAX_REPORT_VIEW") || save && !security.Can(roles, "FISCAL_PERIOD_MANAGE")) {
		s.fail(w, 403)
		return
	}
	if save != (r.Method == "POST") {
		s.fail(w, 405)
		return
	}
	q := r.URL.Query()
	if save {
		q = r.PostForm
	}
	year, err := strconv.Atoi(q.Get("year"))
	if !api && !save && q.Get("year") == "" {
		year = time.Now().Year()
		err = nil
	}
	code := q.Get("line")
	m, me := strconv.Atoi(q.Get("month"))
	if err != nil || year < 2000 || year > 2100 || (save || trace) && (me != nil || !validCheck(code, m)) {
		problem(w, 400, "invalid_period_or_line")
		return
	}
	ctx := r.Context()
	if save {
		text := strings.TrimSpace(q.Get("explanation"))
		if len(text) > 4000 {
			s.fail(w, 400)
			return
		}
		if text == "" {
			_, err = s.db.Exec(ctx, "DELETE FROM self_test_explanations WHERE report_year=$1 AND line_code=$2 AND period_month=$3", year, code, m)
		} else {
			_, err = s.db.Exec(ctx, `INSERT INTO self_test_explanations(report_year,line_code,period_month,explanation,updated_by,created_at,updated_at) VALUES($1,$2,$3,$4,$5,now(),now()) ON CONFLICT(report_year,line_code,period_month) DO UPDATE SET explanation=excluded.explanation,updated_by=excluded.updated_by,updated_at=now()`, year, code, m, text, user)
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		redirect(w, r, "/reports/self-test?year="+strconv.Itoa(year))
		return
	}
	rows, err := list(ctx, s.db, selfSQL, year, threshold)
	if err != nil {
		problem(w, 500, "report_unavailable")
		return
	}
	var configured []string
	var notes map[string]obj
	err = s.db.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT self_test_role FROM chart_of_accounts WHERE self_test_role IS NOT NULL AND active AND deleted_at IS NULL),coalesce(json_object_agg(line_code||period_month,json_build_object('explanation',explanation,'explainedBy',updated_by)),'{}') FROM self_test_explanations WHERE report_year=$1`, year).Scan(&configured, &notes)
	if err != nil {
		problem(w, 500, "report_unavailable")
		return
	}
	var lines []obj
	for _, c := range selfChecks {
		for month := 0; month <= 12; month++ {
			if month > 0 && !c.monthly || trace && (code != c.code || m != month) {
				continue
			}
			b, t := decimal.Zero, decimal.Zero
			br, tr := []obj{}, []obj{}
			for _, v := range rows {
				if v["code"] != c.code {
					continue
				}
				n, _ := strconv.Atoi(v["date"].(string)[5:7])
				if month != 0 && month != n {
					continue
				}
				amount := dec(v["amount"].(string))
				if trace {
					v["amount"] = json.Number(amount.StringFixed(2))
				}
				if v["tax"] == true {
					t = t.Add(amount)
					if trace {
						tr = append(tr, v)
					}
				} else {
					b = b.Add(amount)
					if trace {
						br = append(br, v)
					}
				}
			}
			line := obj{"line": c.code, "month": month, "bookFigure": number(b), "taxFigure": number(t), "difference": number(b.Sub(t)), "status": checkStatus(b, t, c.movement)}
			if c.movement {
				line["taxFigure"] = nil
			}
			if c.role != "" && !slices.Contains(configured, c.role) {
				line["status"] = "NOT_CONFIGURED"
				line["bookFigure"] = nil
				line["taxFigure"] = nil
				line["difference"] = nil
			}
			for k, v := range notes[c.code+strconv.Itoa(month)] {
				line[k] = v
			}
			if trace {
				line["bookRows"] = br
				line["taxRows"] = tr
				line["year"] = year
				respond(w, 200, line)
				return
			}
			lines = append(lines, line)
		}
	}
	if api {
		respond(w, 200, obj{"year": year, "unitemisedThreshold": threshold, "lines": lines})
		return
	}
	counts := map[string]int{}
	for _, line := range lines {
		counts[line["status"].(string)]++
	}
	s.accountPage(w, r, "selftest", obj{"Counts": counts, "Year": year, "Lines": lines, "Manage": security.Can(roles, "FISCAL_PERIOD_MANAGE")}, 200)
}
