package web

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/shopspring/decimal"
)

func checkProfitability(t *testing.T, db *pgxpool.Pool) {
	const start, end = "2025-01-01", "2025-12-31"
	const missing = "00000000-0000-0000-0000-000000000000"
	ctx := t.Context()
	tx, err := db.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(context.Background())
	f := projectFixture{T: t, ctx: ctx, tx: tx}
	exec := func(sql string, args ...any) {
		t.Helper()
		_, err := tx.Exec(ctx, sql, args...)
		f.check(err)
	}
	exec(`INSERT INTO chart_of_accounts(id,account_code,account_name,account_type,normal_balance)
 VALUES(gen_random_uuid(),'PP-R','Sales','REVENUE','CREDIT'),
 (gen_random_uuid(),'PP-E','Services','EXPENSE','DEBIT'),
 (gen_random_uuid(),'PP-A','Cash','ASSET','DEBIT')`)
	// Each transaction has a balancing cash line. An explicit allocation may
	// differ from the project on the transaction.
	journal := func(project, allocation, date, status, account string, amount int) {
		t.Helper()
		exec(`WITH tr AS (
 INSERT INTO transactions(id,id_project,transaction_date,status,id_journal_template,description,amount)
 SELECT gen_random_uuid(),$1,$2::text::date,$3,id,'Profit test',abs($4::int)
 FROM journal_templates LIMIT 1 RETURNING id)
 INSERT INTO journal_entries(id,id_transaction,id_project,id_account,line_order,debit_amount,credit_amount)
 SELECT gen_random_uuid(),tr.id,nullif($5::text,'')::uuid,a.id,CASE WHEN account_code='PP-A' THEN 2 ELSE 1 END,
 greatest(0,v),greatest(0,-v)
 FROM tr CROSS JOIN chart_of_accounts a
 CROSS JOIN LATERAL (SELECT CASE WHEN (a.account_code='PP-A')=($6::text='PP-R') THEN $4::int ELSE -$4::int END v) amounts
 WHERE account_code IN ('PP-A',$6)`, project, date, status, amount, allocation, account)
	}
	client := func(n int) string {
		var id string
		code := fmt.Sprintf("PP-%d", n)
		f.check(tx.QueryRow(ctx, "INSERT INTO clients(code,name,active) VALUES($1,$1,$2) RETURNING id::text", code, n != 7).Scan(&id))
		return id
	}
	c := client(1)
	p := f.create("PP-1", c)
	other := f.create("PP-2", c)
	empty := f.create("PP-3", c)
	journal(p, "", start, "POSTED", "PP-R", 310)
	journal(empty, p, end, "POSTED", "PP-R", -10)
	journal(p, "", end, "POSTED", "PP-E", 100)
	journal(p, "", start, "DRAFT", "PP-E", 900)
	journal(p, "", "2024-12-31", "POSTED", "PP-R", 700)
	journal(p, "", "2026-01-01", "POSTED", "PP-R", 700)
	journal(other, "", start, "POSTED", "PP-E", 50)
	for i := 2; i <= 7; i++ {
		id := f.create(fmt.Sprintf("PP-RANK-%d", i), client(i))
		journal(id, "", start, "POSTED", "PP-R", i*10)
	}
	exec(`UPDATE projects SET budget_amount=200,contract_value=250 WHERE id=$1`, p)
	exec(`INSERT INTO project_milestones(id_project,sequence,name,weight_percent,status)
 VALUES($1,1,'Design',20,'COMPLETED'),($1,2,'Build',60,'PENDING')`, p)
	check := func(t *testing.T, got decimal.Decimal, want string) {
		t.Helper()
		if !got.Equal(decimal.RequireFromString(want)) {
			t.Fatalf("got %s, want %s", got, want)
		}
	}
	t.Run("ProjectProfitabilityTests/shouldThrowExceptionForNonExistentProject", func(t *testing.T) {
		if _, err := projectProfitability(ctx, tx, missing, start, end); !errors.Is(err, errProjectMissing) {
			t.Fatal(err)
		}
	})
	t.Run("ProjectProfitabilityTests/shouldCalculateProjectProfitabilityForExistingProject", func(t *testing.T) {
		r, err := projectProfitability(ctx, tx, p, start, end)
		if err != nil || r.Project["id"] != p || r.Start != start || r.End != end || len(r.Revenues) != 1 || len(r.Expenses) != 1 || r.Revenues[0].Code != "PP-R" || r.Expenses[0].Code != "PP-E" {
			t.Fatal(r, err)
		}
		check(t, r.Revenue, "300")
		check(t, r.Expense, "100")
	})
	t.Run("ProjectProfitabilityTests/shouldReturnEmptyItemsForProjectWithNoTransactions", func(t *testing.T) {
		r, err := projectProfitability(ctx, tx, empty, start, end)
		if err != nil || len(r.Revenues)+len(r.Expenses) != 0 {
			t.Fatal(r, err)
		}
		for _, v := range []decimal.Decimal{r.Revenue, r.Expense, r.Profit, r.Margin} {
			check(t, v, "0")
		}
	})
	t.Run("ProjectProfitabilityTests/shouldCalculateProfitMarginCorrectly", func(t *testing.T) {
		r, err := projectProfitability(ctx, tx, p, start, end)
		if err != nil {
			t.Fatal(err)
		}
		check(t, r.Profit, "200")
		check(t, r.Margin, "66.67")
	})
	t.Run("ClientProfitabilityTests/shouldThrowExceptionForNonExistentClient", func(t *testing.T) {
		if _, err := clientProfitability(ctx, tx, missing, start, end); !errors.Is(err, pgx.ErrNoRows) || !strings.Contains(err.Error(), "Client not found") {
			t.Fatal(err)
		}
	})
	t.Run("ClientProfitabilityTests/shouldCalculateClientProfitabilityForExistingClient", func(t *testing.T) {
		r, err := clientProfitability(ctx, tx, c, start, end)
		if err != nil || r.Client["id"] != c || r.Start != start || r.End != end || len(r.Projects) != 2 || r.Projects[1].ID != other {
			t.Fatal(r, err)
		}
		check(t, r.Projects[1].Profit, "-50")
		check(t, r.Revenue, "300")
		check(t, r.Profit, "150")
		check(t, r.Margin, "50")
	})
	for _, tc := range []struct {
		name        string
		limit, size int
	}{
		{"shouldGetClientRanking", 10, 6}, {"shouldLimitClientRankingResults", 5, 5}, {"shouldGetClientRankingWithNoLimit", 0, 6},
	} {
		t.Run("ClientRankingTests/"+tc.name, func(t *testing.T) {
			rows, err := clientRanking(ctx, tx, start, end, tc.limit)
			if err != nil || len(rows) != tc.size {
				t.Fatal(rows, err)
			}
			for i, r := range rows {
				if r.Code != []string{"PP-1", "PP-6", "PP-5", "PP-4", "PP-3", "PP-2"}[i] {
					t.Fatal(rows)
				}
			}
			check(t, rows[0].Share, "60")
			check(t, rows[0].Profit, "150")
			check(t, rows[0].Margin, "50")
		})
	}
	t.Run("CostOverrunTests/shouldThrowExceptionForNonExistentProject", func(t *testing.T) {
		if _, err := costOverrun(ctx, tx, missing); !errors.Is(err, errProjectMissing) {
			t.Fatal(err)
		}
	})
	t.Run("CostOverrunTests/shouldCalculateCostOverrunForExistingProject", func(t *testing.T) {
		r, err := costOverrun(ctx, tx, p)
		if err != nil || r.Project["id"] != p || r.Progress != 25 || r.Risk != "HIGH" {
			t.Fatal(r, err)
		}
		check(t, r.Budget, "200")
		check(t, r.Spent, "100")
		check(t, r.SpentPercent, "50")
		check(t, r.FinalCost, "400")
		check(t, r.Overrun, "200")
		check(t, r.Loss, "150")
	})
	t.Run("CostOverrunTests/shouldIdentifyRiskLevelsCorrectly", func(t *testing.T) {
		for _, tc := range []struct{ budget, risk string }{
			{"0", "UNKNOWN"}, {"1000", "LOW"}, {"333.33", "LOW"}, {"333", "MEDIUM"}, {"250", "MEDIUM"}, {"249", "HIGH"},
		} {
			if _, err := tx.Exec(ctx, "UPDATE projects SET budget_amount=$2::text::numeric WHERE id=$1", p, tc.budget); err != nil {
				t.Fatal(err)
			}
			r, err := costOverrun(ctx, tx, p)
			if err != nil || r.Risk != tc.risk {
				t.Fatalf("budget %s: %s, %v", tc.budget, r.Risk, err)
			}
		}
	})
}
