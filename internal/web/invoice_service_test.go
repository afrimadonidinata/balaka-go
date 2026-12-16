package web

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Like the Java @Transactional suite, each scenario gets a fresh client
// and rolls back all of its writes, including journal numbers.
type invoiceFixture struct {
	*testing.T
	ctx             context.Context
	tx              pgx.Tx
	client, project string
}

func (f *invoiceFixture) check(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}
func (f *invoiceFixture) id(query string, args ...any) string {
	f.Helper()
	var id string
	f.check(f.tx.QueryRow(f.ctx, query, args...).Scan(&id))
	return id
}
func (f *invoiceFixture) seed(num, state, amount string) string {
	f.Helper()
	return f.id(`INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount,status)
 VALUES($1,$2,'2092-01-01','2092-01-31',$3::text::numeric,$4) RETURNING id::text`, num, f.client, amount, state)
}
func (f *invoiceFixture) get(num string) invoiceRecord {
	f.Helper()
	inv, err := findInvoice(f.ctx, f.tx, num, true)
	f.check(err)
	return inv
}
func (f *invoiceFixture) form(num, amount string) *invoiceForm {
	return &invoiceForm{Client: f.client, Number: num, Date: "2092-01-01", Due: "2092-01-31", Amount: amount}
}
func (f *invoiceFixture) save(form *invoiceForm, original string) error {
	// Savepoint permits checking persisted values after a uniqueness violation.
	return pgx.BeginFunc(f.ctx, f.tx, func(tx pgx.Tx) error { return saveInvoice(f.ctx, tx, form, original) })
}
func (f *invoiceFixture) change(num, action, link string) error {
	return changeInvoice(f.ctx, f.tx, num, action, "wizard", link)
}

func checkInvoiceService(t *testing.T, db *pgxpool.Pool) {
	run := func(name string, fn func(*invoiceFixture)) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx)
			f := &invoiceFixture{T: t, ctx: ctx, tx: tx}
			f.client = f.id("INSERT INTO clients(code,name) VALUES('CLI-TEST-47','Invoice client') RETURNING id::text")
			f.project = f.id("INSERT INTO projects(code,name,id_client) VALUES('PJ-TEST-47','Invoice project',$1) RETURNING id::text", f.client)
			fn(f)
		})
	}
	today := time.Date(2092, 2, 1, 0, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		name            string
		number, missing bool
	}{
		{"findByIdShouldReturnInvoice", false, false}, {"findByIdShouldThrowForInvalidId", false, true},
		{"findByInvoiceNumberShouldReturnInvoice", true, false}, {"findByInvoiceNumberShouldThrowForInvalid", true, true},
	} {
		run(tc.name, func(f *invoiceFixture) {
			id := f.seed("TEST", "DRAFT", "5000000")
			key := id
			if tc.number {
				key = "TEST"
			}
			if tc.missing {
				key = "00000000-0000-0000-0000-000000000047"
			}
			inv, err := findInvoice(f.ctx, f.tx, key, tc.number)
			if tc.missing {
				want := "Invoice not found"
				if tc.number {
					want += " with number"
				}
				if !errors.Is(err, pgx.ErrNoRows) || !strings.Contains(err.Error(), want) {
					f.Fatal(err)
				}
				return
			}
			f.check(err)
			if inv.ID != id || inv.Number != "TEST" || inv.Client != f.client {
				f.Fatal(inv)
			}
		})
	}
	for _, name := range []string{"findAllShouldReturnPaginatedResults", "findByFiltersShouldFilterByStatus", "findByClientIdShouldReturnClientInvoices", "findByProjectIdShouldReturnInvoices"} {
		run(name, func(f *invoiceFixture) {
			for i := 0; i < 21; i++ {
				f.seed(fmt.Sprintf("TEST-%02d", i), "DRAFT", "5000000")
			}
			f.seed("SENT", "SENT", "5000000")
			_, err := f.tx.Exec(f.ctx, `WITH other AS (INSERT INTO clients(code,name) VALUES('OTHER','Other client') RETURNING id)
 INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount,status)
 SELECT 'OTHER',id,'2092-01-02','2092-02-01',100,'PAID' FROM other`)
			f.check(err)
			form := f.form("PROJECT", "10000000")
			form.Project = f.project
			f.check(f.save(form, ""))
			var status, client, project string
			switch name {
			case "findByFiltersShouldFilterByStatus":
				status = "DRAFT"
			case "findByClientIdShouldReturnClientInvoices":
				client = f.client
			case "findByProjectIdShouldReturnInvoices":
				project = f.project
			}
			rows, err := filteredInvoices(f.ctx, f.tx, status, client, project, 0)
			f.check(err)
			if project != "" {
				if len(rows) != 1 || rows[0]["id_project"] != project || rows[0]["num"] != "PROJECT" {
					f.Fatal(rows)
				}
				return
			}
			expected := map[string]int{"findAllShouldReturnPaginatedResults": 24, "findByFiltersShouldFilterByStatus": 22, "findByClientIdShouldReturnClientInvoices": 23}[name]
			if len(rows) != 20 || rows[0]["matches"].(float64) != float64(expected) {
				f.Fatal(len(rows))
			}
			for _, row := range rows {
				if status != "" && row["status"] != status || client != "" && row["id_client"] != client {
					f.Fatal(row)
				}
			}
			next, err := filteredInvoices(f.ctx, f.tx, status, client, project, 1)
			f.check(err)
			if len(next) != expected-20 || next[0]["id"] == rows[0]["id"] {
				f.Fatal("pagination", next)
			}
		})
	}
	for _, name := range []string{"findOverdueInvoicesShouldReturnOverdueInvoices", "updateOverdueInvoicesShouldMarkOverdue"} {
		run(name, func(f *invoiceFixture) {
			id := f.seed("PAST", "SENT", "1000000")
			f.seed("DUE", "SENT", "1000000")
			f.seed("PART", "PARTIAL", "1000000")
			_, err := f.tx.Exec(f.ctx, "UPDATE invoices SET due_date=$1 WHERE invoice_number='DUE'", today)
			f.check(err)
			rows, err := overdueInvoices(f.ctx, f.tx, today)
			f.check(err)
			if len(rows) != 1 || rows[0]["id"] != id {
				f.Fatal(rows)
			}
			if name == "updateOverdueInvoicesShouldMarkOverdue" {
				n, err := updateOverdueInvoices(f.ctx, f.tx, today)
				f.check(err)
				if n != 1 || f.get("PAST").Status != "OVERDUE" || f.get("DUE").Status != "SENT" || f.get("PART").Status != "PARTIAL" {
					f.Fatal(n)
				}
				n, err = updateOverdueInvoices(f.ctx, f.tx, today)
				f.check(err)
				if n != 0 {
					f.Fatal(n)
				}
			}
		})
	}
	run("createShouldGenerateInvoiceNumber", func(f *invoiceFixture) {
		form := f.form("", "5000000")
		f.check(f.save(form, ""))
		inv := f.get(form.Number)
		if !strings.HasPrefix(inv.Number, "INV-") || inv.ID == "" || inv.Status != "DRAFT" {
			f.Fatal(inv)
		}
	})
	run("createShouldUseProvidedInvoiceNumber", func(f *invoiceFixture) {
		f.check(f.save(f.form("CUSTOM", "7500000"), ""))
		if !f.get("CUSTOM").Amount.Equal(dec("7500000")) {
			f.Fatal("amount")
		}
	})
	run("createShouldAssociateWithProject", func(f *invoiceFixture) {
		form := f.form("", "10000000")
		form.Project = f.project
		f.check(f.save(form, ""))
		if f.get(form.Number).Project != f.project {
			f.Fatal(form)
		}
	})
	run("shouldGenerateUniqueSequentialNumbers", func(f *invoiceFixture) {
		a, b := f.form("", "1000000"), f.form("", "2000000")
		f.check(f.save(a, ""))
		f.check(f.save(b, ""))
		prefix := "INV-" + time.Now().Format("200601") + "-"
		if a.Number != prefix+"0001" || b.Number != prefix+"0002" {
			f.Fatal(a.Number, b.Number)
		}
	})
	for _, name := range []string{"createShouldThrowForDuplicateNumber", "updateShouldThrowForDuplicateNumber"} {
		run(name, func(f *invoiceFixture) {
			f.seed("FIRST", "DRAFT", "1000000")
			original := ""
			if strings.HasPrefix(name, "update") {
				original = "SECOND"
				f.seed(original, "DRAFT", "3000000")
			}
			if err := f.save(f.form("FIRST", "2000000"), original); !errors.Is(err, duplicateInvoice) {
				f.Fatal(err)
			}
			if !f.get("FIRST").Amount.Equal(dec("1000000")) || original != "" && !f.get(original).Amount.Equal(dec("3000000")) {
				f.Fatal("duplicate changed invoice")
			}
		})
	}
	run("updateShouldModifyDraftInvoice", func(f *invoiceFixture) {
		id := f.seed("EDIT", "DRAFT", "5000000")
		form := f.form("EDIT", "8000000")
		form.Notes = "Updated notes"
		form.Due = "2092-02-15"
		f.check(f.save(form, "EDIT"))
		inv := f.get("EDIT")
		if inv.ID != id || inv.Notes != form.Notes || !inv.Amount.Equal(dec(form.Amount)) {
			f.Fatal(inv)
		}
	})
	run("updateShouldThrowForNonDraftInvoice", func(f *invoiceFixture) {
		f.seed("EDIT", "SENT", "5000000")
		if err := f.save(f.form("EDIT", "9000000"), "EDIT"); !errors.Is(err, draftOnly) {
			f.Fatal(err)
		}
		if !f.get("EDIT").Amount.Equal(dec("5000000")) {
			f.Fatal("sent invoice changed")
		}
	})
	for _, tc := range []struct {
		name, state, action, want, problem string
		link                               bool
	}{
		{"deleteShouldRemoveDraftInvoice", "DRAFT", "delete", "", "", false},
		{"deleteShouldRemoveCancelledInvoice", "CANCELLED", "delete", "", "", false},
		{"deleteShouldThrowForSentInvoice", "SENT", "delete", "SENT", "Only draft or cancelled invoices can be deleted", false},
		{"deleteShouldThrowForPaidInvoice", "PAID", "delete", "PAID", "Only draft or cancelled invoices can be deleted", false},
		{"sendShouldChangeDraftToSent", "DRAFT", "send", "SENT", "", false},
		{"sendShouldThrowForNonDraftInvoice", "SENT", "send", "SENT", "Only draft invoices can be sent", false},
		{"markAsPaidShouldChangeSentToPaid", "SENT", "mark-paid", "PAID", "", false},
		{"markAsPaidShouldChangeOverdueToPaid", "OVERDUE", "mark-paid", "PAID", "", false},
		{"markAsPaidShouldThrowForDraftInvoice", "DRAFT", "mark-paid", "DRAFT", string(notPayable), false},
		{"markAsPaidShouldAcceptPartialStatus", "PARTIAL", "mark-paid", "PAID", "", false},
		{"cancelShouldThrowForPaidInvoice", "PAID", "cancel", "PAID", "Paid invoices cannot be cancelled", false},
		{"linkTransactionAndMarkPaidShouldLinkAndChangeStatus", "SENT", "mark-paid", "PAID", "", true},
		{"linkTransactionAndMarkPaidShouldThrowForDraft", "DRAFT", "mark-paid", "DRAFT", string(notPayable), true},
		{"linkTransactionAndMarkPaidShouldAcceptOverdue", "OVERDUE", "mark-paid", "PAID", "", true},
	} {
		run(tc.name, func(f *invoiceFixture) {
			id := f.seed("CHANGE", tc.state, "5000000")
			link := ""
			if tc.link {
				link = f.id(`INSERT INTO transactions(id,transaction_date,id_journal_template,amount,description,status)
 SELECT gen_random_uuid(),current_date,id,5000000,'Payment','POSTED' FROM journal_templates WHERE active LIMIT 1 RETURNING id::text`)
			}
			err := f.change("CHANGE", tc.action, link)
			if tc.problem != "" {
				if err == nil || err.Error() != tc.problem {
					f.Fatal(err)
				}
			} else {
				f.check(err)
			}
			if tc.want == "" {
				if _, err := findInvoice(f.ctx, f.tx, id, false); !errors.Is(err, pgx.ErrNoRows) {
					f.Fatal(err)
				}
				return
			}
			inv := f.get("CHANGE")
			if inv.Status != tc.want || tc.problem == "" && (tc.want == "PAID" && !inv.Paid || tc.want == "SENT" && !inv.Sent || inv.Transaction != link) || tc.problem != "" && inv.Transaction != "" {
				f.Fatal(inv)
			}
		})
	}
	run("cancelShouldChangeStatusToCancelled", func(f *invoiceFixture) {
		for _, status := range []string{"DRAFT", "SENT"} {
			f.seed(status, status, "5000000")
			f.check(f.change(status, "cancel", ""))
			if f.get(status).Status != "CANCELLED" {
				f.Fatal(status)
			}
		}
	})
	run("sendRecognizesRevenueAsDraftTransaction", func(f *invoiceFixture) {
		product := f.id(`INSERT INTO products(code,name,unit,track_inventory,id_sales_account)
 SELECT 'SVC47','Konsultasi','jam',false,id FROM chart_of_accounts WHERE account_code='4.1.01' RETURNING id::text`)
		form := f.form("REVENUE", "0")
		form.Items = []invoiceItem{{Product: product, Description: "Konsultasi Januari", Quantity: "1", Price: "10000000", Rate: "11", Base: dec("10000000"), Tax: dec("1100000")}}
		f.check(f.save(form, ""))
		f.check(f.change(form.Number, "send", ""))
		inv := f.get(form.Number)
		id := f.id(`SELECT t.id::text FROM transactions t JOIN journal_templates j ON j.id=t.id_journal_template
 WHERE t.source_document_type='INVOICE' AND t.source_document_id=$1 AND t.amount=11100000 AND t.status='DRAFT'
 AND j.template_name='Pengakuan Pendapatan Invoice'`, inv.ID)
		f.check(postJournal(f.ctx, f.tx, id, "wizard"))
		var ok bool
		f.check(f.tx.QueryRow(f.ctx, `SELECT count(DISTINCT t.id)=1 AND bool_and(t.status='POSTED')
 AND sum(j.debit_amount)=11100000 AND sum(j.credit_amount)=11100000 FROM transactions t
 LEFT JOIN journal_entries j ON j.id_transaction=t.id WHERE t.source_document_id=$1 AND t.source_document_type='INVOICE'`, inv.ID).Scan(&ok))
		if !ok {
			f.Fatal("unbalanced posted revenue")
		}
	})
	run("countByStatusShouldReturnCorrectCount", func(f *invoiceFixture) {
		f.seed("A", "DRAFT", "5000000")
		f.seed("B", "DRAFT", "5000000")
		f.seed("C", "SENT", "5000000")
		counts, err := invoiceCounts(f.ctx, f.tx)
		f.check(err)
		if counts[0]["draft"] != float64(2) || counts[0]["sent"] != float64(1) {
			f.Fatal(counts)
		}
	})
	run("sumPaidAmountByClientIdShouldSumPaidInvoices", func(f *invoiceFixture) {
		f.seed("A", "PAID", "5000000")
		f.seed("B", "PAID", "3000000")
		f.seed("C", "DRAFT", "2000000")
		total, err := paidInvoiceAmount(f.ctx, f.tx, f.client, "")
		f.check(err)
		if !total.Equal(dec("8000000")) {
			f.Fatal(total)
		}
	})
	run("sumPaidAmountByProjectIdShouldReturnSum", func(f *invoiceFixture) {
		total, err := paidInvoiceAmount(f.ctx, f.tx, "", "00000000-0000-0000-0000-000000000047")
		f.check(err)
		if !total.IsZero() {
			f.Fatal(total)
		}
		form := f.form("PROJECT", "5000000")
		form.Project = f.project
		f.check(f.save(form, ""))
		f.check(f.change("PROJECT", "send", ""))
		f.check(f.change("PROJECT", "mark-paid", ""))
		f.seed("OTHER", "PAID", "9000000")
		total, err = paidInvoiceAmount(f.ctx, f.tx, "", f.project)
		f.check(err)
		if !total.Equal(dec("5000000")) {
			f.Fatal(total)
		}
	})
	for _, tc := range []struct{ name, state, amount, want, problem string }{
		{"recordPaymentShouldSetPartialStatus", "SENT", "2000000", "PARTIAL", ""},
		{"recordPaymentShouldSetPaidStatusWhenFullyPaid", "SENT", "5000000", "PAID", ""},
		{"recordPaymentShouldRejectOverpayment", "SENT", "10000000", "SENT", "melebihi total invoice"},
		{"recordPaymentShouldRejectPaymentOnDraft", "DRAFT", "1000000", "DRAFT", "Pembayaran hanya bisa dicatat"},
		{"recordPaymentShouldAllowOnOverdue", "OVERDUE", "3000000", "PARTIAL", ""},
		{"recordPaymentShouldHandleMultiplePartials", "SENT", "2000000", "PAID", ""},
		{"findPaymentsByInvoiceIdShouldReturnPayments", "SENT", "1000000", "PARTIAL", ""},
		{"findPaymentsByInvoiceIdShouldReturnEmptyForNoPayments", "SENT", "", "SENT", ""},
	} {
		run(tc.name, func(f *invoiceFixture) {
			id := f.seed("PAY", tc.state, "5000000")
			pay := func(value, method string) error {
				return recordInvoicePayment(f.ctx, f.tx, pgx.NamedArgs{"id": id, "amount": value, "date": "2092-02-10", "method": method, "ref": "TRF-" + value})
			}
			count := 0
			if tc.amount != "" {
				err := pay(tc.amount, "TRANSFER")
				if tc.problem != "" {
					if err == nil || !strings.Contains(err.Error(), tc.problem) {
						f.Fatal(err)
					}
				} else {
					f.check(err)
					count++
				}
			}
			if tc.name == "recordPaymentShouldHandleMultiplePartials" {
				if f.get("PAY").Status != "PARTIAL" {
					f.Fatal("missing partial status")
				}
				f.check(pay("3000000", "CASH"))
				count++
			}
			inv := f.get("PAY")
			if inv.Status != tc.want || inv.Paid != (tc.want == "PAID") {
				f.Fatal(inv)
			}
			payments, err := invoicePayments(f.ctx, f.tx, id)
			f.check(err)
			// Same-day payments share a transaction timestamp and may sort in either order.
			want := map[string]string{}
			if count > 0 {
				want["TRANSFER"] = tc.amount + ".00"
			}
			if count == 2 {
				want["CASH"] = "3000000.00"
			}
			for _, payment := range payments {
				method := payment["method"].(string)
				if amount, ok := want[method]; !ok || payment["amount"] != amount {
					f.Fatal(payments)
				}
				delete(want, method)
			}
			if len(want) != 0 {
				f.Fatal(payments)
			}
		})
	}
}
