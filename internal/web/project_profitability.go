package web

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// Explicit line allocations take precedence over the transaction's project.
const projectBalances = `WITH balances AS (
 SELECT p.id project,p.id_client client,p.code,a.account_code,a.account_name,a.account_type,
 sum(CASE a.normal_balance WHEN 'CREDIT' THEN j.credit_amount-j.debit_amount
 ELSE j.debit_amount-j.credit_amount END) amount
 FROM journal_entries j JOIN transactions t ON t.id=j.id_transaction
 JOIN projects p ON p.id=coalesce(j.id_project,t.id_project)
 JOIN chart_of_accounts a ON a.id=j.id_account
 WHERE t.status='POSTED' AND t.transaction_date BETWEEN $1::text::date AND $2::text::date
 AND t.deleted_at IS NULL AND j.deleted_at IS NULL AND j.voided_at IS NULL
 AND a.active AND NOT a.is_header AND a.deleted_at IS NULL AND a.account_type IN ('REVENUE','EXPENSE')
 GROUP BY p.id,a.id
) `

const projectTotals = projectBalances + `, totals AS (
 SELECT project,client,code,
 coalesce(sum(amount) FILTER(WHERE account_type='REVENUE'),0) revenue,
 coalesce(sum(amount) FILTER(WHERE account_type='EXPENSE'),0) expense
 FROM balances GROUP BY project,client,code
), activity AS (
 SELECT *,revenue-expense profit FROM totals WHERE revenue>0 OR expense>0
) `

type profitLine struct {
	Code, Name string
	Amount     decimal.Decimal
}
type projectProfitReport struct {
	Project                          obj
	Start, End                       string
	Revenues, Expenses               []profitLine
	Revenue, Expense, Profit, Margin decimal.Decimal
}

func profitPercent(value, base decimal.Decimal) decimal.Decimal {
	if !base.IsPositive() {
		return decimal.Zero
	}
	return value.Mul(decimal.NewFromInt(100)).DivRound(base, 2)
}

func projectProfitability(ctx context.Context, tx pgx.Tx, id, start, end string) (projectProfitReport, error) {
	r := projectProfitReport{Start: start, End: end}
	p, err := findProject(ctx, tx, projectKey{id: id})
	if err != nil {
		return r, err
	}
	r.Project = p
	rows, err := tx.Query(ctx, projectBalances+`SELECT account_type,account_code,account_name,amount
 FROM balances WHERE project=$3 AND amount<>0 ORDER BY account_code`, start, end, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var kind string
		var line profitLine
		if err := rows.Scan(&kind, &line.Code, &line.Name, &line.Amount); err != nil {
			return r, err
		}
		if kind == "REVENUE" {
			r.Revenues = append(r.Revenues, line)
			r.Revenue = r.Revenue.Add(line.Amount)
		} else {
			r.Expenses = append(r.Expenses, line)
			r.Expense = r.Expense.Add(line.Amount)
		}
	}
	r.Profit = r.Revenue.Sub(r.Expense)
	r.Margin = profitPercent(r.Profit, r.Revenue)
	return r, rows.Err()
}

type profitSummary struct {
	ID, Code, Name          string
	Revenue, Profit, Margin decimal.Decimal
}
type clientProfitReport struct {
	Client                  obj
	Start, End              string
	Projects                []profitSummary
	Revenue, Profit, Margin decimal.Decimal
}

func clientProfitability(ctx context.Context, tx pgx.Tx, id, start, end string) (clientProfitReport, error) {
	r := clientProfitReport{Start: start, End: end, Projects: []profitSummary{}}
	c, err := findClient(ctx, tx, clientKey{id: id})
	if err != nil {
		return r, err
	}
	r.Client = c
	rows, err := tx.Query(ctx, projectTotals+`SELECT a.project::text,a.code,p.name,a.revenue,a.profit
 FROM activity a JOIN projects p ON p.id=a.project WHERE a.client=$3 ORDER BY a.code`, start, end, id)
	if err != nil {
		return r, err
	}
	defer rows.Close()
	for rows.Next() {
		var s profitSummary
		if err := rows.Scan(&s.ID, &s.Code, &s.Name, &s.Revenue, &s.Profit); err != nil {
			return r, err
		}
		s.Margin = profitPercent(s.Profit, s.Revenue)
		r.Projects = append(r.Projects, s)
		r.Revenue = r.Revenue.Add(s.Revenue)
		r.Profit = r.Profit.Add(s.Profit)
	}
	r.Margin = profitPercent(r.Profit, r.Revenue)
	return r, rows.Err()
}

type clientRank struct {
	profitSummary
	Share decimal.Decimal
}

func clientRanking(ctx context.Context, tx pgx.Tx, start, end string, limit int) ([]clientRank, error) {
	// Compute the denominator across all eligible clients before applying the limit.
	rows, err := tx.Query(ctx, projectTotals+`SELECT c.id::text,c.code,c.name,sum(a.revenue),sum(a.profit),sum(sum(a.revenue)) OVER ()
 FROM activity a JOIN clients c ON c.id=a.client WHERE c.active
 GROUP BY c.id HAVING sum(a.revenue)>0 ORDER BY sum(a.revenue) DESC,c.code
 LIMIT nullif($3::int,0)`, start, end, max(0, limit))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []clientRank{}
	for rows.Next() {
		var r clientRank
		var grand decimal.Decimal
		if err := rows.Scan(&r.ID, &r.Code, &r.Name, &r.Revenue, &r.Profit, &grand); err != nil {
			return nil, err
		}
		r.Margin = profitPercent(r.Profit, r.Revenue)
		r.Share = profitPercent(r.Revenue, grand)
		result = append(result, r)
	}
	return result, rows.Err()
}

type overrunReport struct {
	Project                                               obj
	Budget, Spent, SpentPercent, FinalCost, Overrun, Loss decimal.Decimal
	Progress                                              int
	Risk                                                  string
}

func costOverrun(ctx context.Context, tx pgx.Tx, id string) (overrunReport, error) {
	var r overrunReport
	report, err := projectProfitability(ctx, tx, id, "1900-01-01", time.Now().Format(time.DateOnly))
	if err != nil {
		return r, err
	}
	r.Project = report.Project
	for _, line := range report.Expenses {
		if line.Amount.IsPositive() {
			r.Spent = r.Spent.Add(line.Amount)
		}
	}
	var contract decimal.Decimal
	err = tx.QueryRow(ctx, `SELECT coalesce(p.budget_amount,0),coalesce(p.contract_value,0),
 coalesce(100*sum(m.weight_percent) FILTER(WHERE m.status='COMPLETED')/nullif(sum(m.weight_percent),0),0)
 FROM projects p LEFT JOIN project_milestones m ON m.id_project=p.id WHERE p.id=$1 GROUP BY p.id`, id).Scan(&r.Budget, &contract, &r.Progress)
	if err != nil {
		return r, err
	}
	r.SpentPercent = profitPercent(r.Spent, r.Budget)
	r.FinalCost = r.Spent
	if r.Progress > 0 {
		r.FinalCost = profitPercent(r.Spent, decimal.NewFromInt(int64(r.Progress)))
	}
	r.Overrun = r.FinalCost.Sub(r.Budget)
	r.Loss = r.FinalCost.Sub(contract)
	switch {
	case r.Budget.IsZero():
		r.Risk = "UNKNOWN"
	case r.SpentPercent.LessThanOrEqual(decimal.NewFromInt(int64(r.Progress + 5))):
		r.Risk = "LOW"
	case r.SpentPercent.LessThanOrEqual(decimal.NewFromInt(int64(r.Progress + 15))):
		r.Risk = "MEDIUM"
	default:
		r.Risk = "HIGH"
	}
	return r, nil
}
