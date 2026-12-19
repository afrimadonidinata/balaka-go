package web

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

const (
	correctionDate = "2007-03-12"
	txAPI          = "/api/transactions"
	draftAPIPath   = "/api/drafts"
)

type correctionFixture struct {
	*authFixture
	electricity, rent, training, asset, bank, other, fixed string
}

func (c correctionFixture) request(method, path string, data obj, status int) obj {
	c.t.Helper()
	body := ""
	if data != nil {
		raw, e := json.Marshal(data)
		if e != nil {
			c.t.Fatal(e)
		}
		body = string(raw)
	}
	return c.json(method, path, body, status)
}
func (c correctionFixture) expect(row obj, want obj) {
	c.t.Helper()
	for k, v := range want {
		got, exists := row[k]
		if !exists || got != v {
			c.t.Errorf("%s got %v want %v", k, got, v)
		}
	}
}
func (c correctionFixture) pending(merchant string, amount int) string {
	return c.request("POST", draftAPIPath+"/from-text", obj{"merchant": merchant, "amount": amount, "transactionDate": correctionDate, "currency": "IDR", "confidence": 0.95, "source": "correction-test"}, 201)["draftId"].(string)
}
func (c correctionFixture) approve(id, desc string, amount int) string {
	row := c.request("POST", draftAPIPath+"/"+id+"/approve", obj{"templateId": c.electricity, "description": desc, "amount": amount}, 200)
	c.expect(row, obj{"status": "APPROVED"})
	return row["transactionId"].(string)
}
func (c correctionFixture) draft() string {
	return c.approve(c.pending("Draft Transaction Merchant", 85000), "Draft transaction for correction test", 85000)
}
func (c correctionFixture) status(id, status string, count int) {
	c.t.Helper()
	got := c.scalar(`SELECT status||'/'||(SELECT count(*) FROM journal_entries WHERE id_transaction=t.id) FROM transactions t WHERE id=$1`, id)
	if got != fmt.Sprintf("%s/%d", status, count) {
		c.t.Fatalf("state and journal count %s", got)
	}
}
func (c correctionFixture) create(post bool, template, desc string, amount int, slots obj) obj {
	path := draftAPIPath
	data := obj{"templateId": template, "description": desc, "amount": amount, "transactionDate": correctionDate}
	if slots != nil {
		data["accountSlots"] = slots
	}
	if post {
		path = txAPI
		data["userApproved"] = true
		data["merchant"] = "Correction Test Merchant"
		data["source"] = "correction-test"
	}
	if template == c.asset {
		data["variables"] = obj{"assetCost": amount}
	}
	row := c.request("POST", path, data, 201)
	status, count := "DRAFT", 0
	if post {
		status, count = "POSTED", 2
	}
	c.expect(row, obj{"status": status, "transactionDate": correctionDate})
	c.status(row["transactionId"].(string), status, count)
	return row
}
func (c correctionFixture) posted(desc string) string {
	return c.create(true, c.electricity, desc, 100000, obj{"BANK": c.bank})["transactionId"].(string)
}
func (c correctionFixture) post(id string) obj {
	row := c.request("POST", txAPI+"/"+id+"/post", nil, 200)
	c.expect(row, obj{"status": "POSTED"})
	c.status(id, "POSTED", 2)
	return row
}
func (c correctionFixture) entries(row obj, key, debit, credit string, amount int) {
	c.t.Helper()
	lines := row[key].([]any)
	if len(lines) != 2 {
		c.t.Fatal(lines)
	}
	expected := map[string]obj{debit: {"debitAmount": float64(amount), "creditAmount": float64(0)}, credit: {"debitAmount": float64(0), "creditAmount": float64(amount)}}
	for _, raw := range lines {
		l := raw.(obj)
		code := l["accountCode"].(string)
		if expected[code] == nil {
			c.t.Fatal(l)
		}
		c.expect(l, expected[code])
		delete(expected, code)
		if key == "entries" {
			c.expect(l, obj{"accountName": map[string]string{"5.1.07": "Beban Listrik", "1.1.02": "Bank BCA"}[code]})
		}
	}
}
func (c correctionFixture) failure(method, path string, data obj, status int, msg string) {
	c.t.Helper()
	before := c.snapshot()
	code := "CONFLICT"
	if status == 400 {
		code = "INVALID_REQUEST"
	}
	c.expect(c.request(method, path, data, status), obj{"error": code, "message": msg})
	if c.snapshot() != before {
		c.t.Fatal("rejected request changed data")
	}
}
func newCorrectionFixture(f *authFixture) correctionFixture {
	f.login("ADMIN")
	f.device()
	tpl := func(name string) string {
		return f.scalar("SELECT id::text FROM journal_templates WHERE template_name=$1 AND is_current_version", name)
	}
	account := func(code string) string {
		return f.scalar("SELECT id::text FROM chart_of_accounts WHERE account_code=$1", code)
	}
	return correctionFixture{f, tpl("Bayar Beban Listrik"), tpl("Bayar Beban Sewa"), tpl("Pendapatan Jasa Training"), tpl("Pembelian Aset Tetap"), account("1.1.02"), account("1.1.03"), account("1.2.01")}
}
func checkCorrections(f *authFixture) {
	base := newCorrectionFixture(f)
	run := func(name string, test func(correctionFixture)) {
		f.t.Run(name, func(t *testing.T) { local := *f; local.t = t; c := base; c.authFixture = &local; test(c) })
	}
	for _, tt := range []struct {
		name, merchant string
		amount         int
		patch          obj
		want           string
	}{
		{"merchant", "Original Merchant", 50000, obj{"merchantName": "Corrected Merchant Name"}, "Corrected Merchant Name"},
		{"amount", "Amount Test Merchant", 50000, obj{"amount": 75000}, "Amount Test Merchant"},
		{"suggestion", "Template Test Merchant", 50000, obj{"suggestedTemplateId": base.rent}, "Template Test Merchant"},
		{"multiple", "Multi Update Merchant", 30000, obj{"merchantName": "Updated Merchant", "amount": 99000, "description": "Updated description"}, "Updated Merchant"},
	} {
		run("patch/"+tt.name, func(c correctionFixture) {
			id := c.pending(tt.merchant, tt.amount)
			row := c.request("PATCH", draftAPIPath+"/"+id, tt.patch, 200)
			amount := tt.amount
			if n, ok := tt.patch["amount"].(int); ok {
				amount = n
			}
			c.expect(row, obj{"merchant": tt.want, "amount": float64(amount), "status": "PENDING"})
			if c.scalar("SELECT merchant_name FROM draft_transactions WHERE id=$1 AND amount=$2", id, amount) != tt.want {
				c.t.Fatal("persisted draft")
			}
			if tt.name == "suggestion" {
				c.expect(row["suggestedTemplate"].(obj), obj{"id": c.rent, "name": "Bayar Beban Sewa"})
				if c.scalar("SELECT id_suggested_template::text FROM draft_transactions WHERE id=$1", id) != c.rent {
					c.t.Fatal("suggestion")
				}
			}
			if tt.name == "multiple" && c.scalar("SELECT raw_ocr_text FROM draft_transactions WHERE id=$1", id) != "Updated description" {
				c.t.Fatal("description")
			}
		})
	}
	run("approvedPatch", func(c correctionFixture) {
		id := c.pending("Approved Draft Merchant", 50000)
		c.approve(id, "Approved via test", 50000)
		c.failure("PATCH", draftAPIPath+"/"+id, obj{"merchantName": "Should Not Work"}, 409, "Only pending drafts can be updated: APPROVED")
		if c.scalar("SELECT merchant_name FROM draft_transactions WHERE id=$1 AND status='APPROVED'", id) != "Approved Draft Merchant" {
			c.t.Fatal("approved draft")
		}
	})
	run("approvalLink", func(c correctionFixture) {
		d := c.pending("TransactionId Test Merchant", 60000)
		id := c.approve(d, "Approve with transactionId test", 60000)
		c.status(id, "DRAFT", 0)
		if c.scalar(`SELECT t.description FROM transactions t JOIN draft_transactions d ON d.id_transaction=t.id WHERE d.id=$1 AND d.status='APPROVED' AND t.id=$2 AND t.id_journal_template=$3 AND t.amount=60000 AND t.transaction_date='2007-03-12'`, d, id, c.electricity) != "Approve with transactionId test" {
			c.t.Fatal("approval")
		}
	})
	for _, tt := range []struct {
		name string
		data obj
	}{
		{"reclassify", obj{"templateId": base.rent}},
		{"description", obj{"description": "Corrected: Bayar listrik Maret"}},
		{"amount", obj{"amount": 150000}},
		{"multiple", obj{"amount": 200000, "description": "Updated remarks", "transactionDate": "2007-02-15"}},
		{"bank", obj{"accountSlots": obj{"BANK": base.other}}},
		{"training", obj{"templateId": base.training, "accountSlots": obj{"BANK": base.bank}}},
		{"repeat", obj{"accountSlots": obj{"BANK": base.other}}},
	} {
		run("edit/"+tt.name, func(c correctionFixture) {
			id := c.draft()
			edit := func() obj { return c.request("PUT", txAPI+"/"+id, tt.data, 200) }
			row := edit()
			if tt.name == "repeat" {
				row = edit()
			}
			want := obj{"amount": float64(85000), "description": "Draft transaction for correction test", "transactionDate": correctionDate, "status": "DRAFT"}
			tpl := c.electricity
			for k, v := range tt.data {
				switch k {
				case "templateId":
					tpl = v.(string)
				case "accountSlots":
				case "amount":
					want[k] = float64(v.(int))
				default:
					want[k] = v
				}
			}
			c.expect(row, want)
			c.status(id, "DRAFT", 0)
			if c.scalar(`SELECT description FROM transactions WHERE id=$1 AND amount=$2 AND transaction_date::text=$3 AND id_journal_template=$4`, id, want["amount"], want["transactionDate"], tpl) != want["description"] {
				c.t.Fatal("edit")
			}
			if slots, ok := tt.data["accountSlots"].(obj); ok {
				if c.scalar("SELECT string_agg(id_account::text,',') FROM transaction_account_mappings WHERE id_transaction=$1", id) != slots["BANK"] {
					c.t.Fatal("slot mapping")
				}
				if tpl == c.training {
					c.entries(c.post(id), "journalEntries", "1.1.02", "4.1.01", 85000)
				} else {
					c.entries(c.post(id), "journalEntries", "5.1.07", "1.1.03", 85000)
				}
			}
		})
	}
	run("manualDescription", func(c correctionFixture) {
		row := c.request("POST", txAPI+"/journal-entry", obj{"description": "Manual", "transactionDate": correctionDate, "lines": []obj{{"accountId": c.bank, "debit": 90000}, {"accountId": c.other, "credit": 90000}}}, 201)
		id := row["transactionId"].(string)
		updated := c.request("PUT", txAPI+"/"+id, obj{"description": "Manual corrected"}, 200)
		c.expect(updated, obj{"description": "Manual corrected"})
		c.entries(updated, "journalEntries", "1.1.02", "1.1.03", 90000)
		c.status(id, "DRAFT", 2)
	})
	checkCorrectionLifecycle(run)
}
func checkCorrectionLifecycle(run func(string, func(correctionFixture))) {
	tomorrow := time.Now().AddDate(0, 0, 1).Format(time.DateOnly)
	const future = "Transaction date cannot be in the future"
	run("futureEdit", func(c correctionFixture) {
		id := c.draft()
		c.failure("PUT", txAPI+"/"+id, obj{"transactionDate": tomorrow}, 400, future)
		if c.scalar("SELECT transaction_date::text FROM transactions WHERE id=$1", id) != correctionDate {
			c.t.Fatal("date")
		}
	})
	run("futureCreate", func(c correctionFixture) {
		c.failure("POST", draftAPIPath, obj{"transactionDate": tomorrow, "templateId": c.electricity, "amount": 50000, "description": "Future date draft"}, 400, future)
	})
	run("postedEdit", func(c correctionFixture) {
		id := c.posted("Posted not editable")
		c.failure("PUT", txAPI+"/"+id, obj{"description": "Should Not Work"}, 409, "Only draft transactions can be updated: POSTED")
		c.status(id, "POSTED", 2)
		if c.scalar("SELECT description FROM transactions WHERE id=$1", id) != "Posted not editable" {
			c.t.Fatal("description")
		}
	})
	run("deleteDraft", func(c correctionFixture) {
		d := c.pending("Delete Merchant", 85000)
		id := c.approve(d, "To be deleted", 85000)
		c.send("DELETE", txAPI+"/"+id, "", 204)
		if c.scalar("SELECT count(*)::text FROM transactions WHERE id=$1", id) != "0" || c.scalar("SELECT (id_transaction IS NULL)::text FROM draft_transactions WHERE id=$1", d) != "true" {
			c.t.Fatal("linked draft not cleared")
		}
	})
	run("postedDelete", func(c correctionFixture) {
		id := c.posted("Posted not deletable")
		c.failure("DELETE", txAPI+"/"+id, nil, 409, "Only draft transactions can be deleted")
		c.status(id, "POSTED", 2)
	})
	run("direct", func(c correctionFixture) {
		c.entries(c.create(true, c.training, "Transaction with account overrides", 75000, obj{"BANK": c.other}), "journalEntries", "1.1.03", "4.1.01", 75000)
	})
	run("draftAndPost", func(c correctionFixture) {
		row := c.create(false, c.electricity, "Direct draft creation test", 120000, obj{"BANK": c.bank})
		c.entries(c.post(row["transactionId"].(string)), "journalEntries", "5.1.07", "1.1.02", 120000)
	})
	run("missingBank", func(c correctionFixture) {
		id := c.create(false, c.electricity, "Missing account slots test", 80000, nil)["transactionId"].(string)
		c.failure("POST", txAPI+"/"+id+"/post", nil, 400, "Account not specified for template line: BANK")
		c.status(id, "DRAFT", 0)
	})
	run("preview", func(c correctionFixture) {
		id := c.create(false, c.electricity, "Journal preview test", 95000, obj{"BANK": c.bank})["transactionId"].(string)
		before := c.snapshot()
		row := c.request("GET", txAPI+"/"+id+"/journal-preview", nil, 200)
		c.expect(row, obj{"valid": true, "totalDebit": float64(95000), "totalCredit": float64(95000)})
		if len(row["errors"].([]any)) != 0 || c.snapshot() != before {
			c.t.Fatal("invalid or mutating preview")
		}
		c.entries(row, "entries", "5.1.07", "1.1.02", 95000)
		c.status(id, "DRAFT", 0)
	})
	run("voidPosted", func(c correctionFixture) {
		id := c.posted("To be voided")
		c.expect(c.request("POST", txAPI+"/"+id+"/void", obj{"reason": "INPUT_ERROR", "notes": "Wrong account used"}, 200), obj{"status": "VOID", "transactionId": id})
		if c.scalar("SELECT void_notes FROM transactions WHERE id=$1 AND status='VOID' AND void_reason='INPUT_ERROR'", id) != "Wrong account used" {
			c.t.Fatal("void")
		}
	})
	run("voidDraft", func(c correctionFixture) {
		id := c.draft()
		c.failure("POST", txAPI+"/"+id+"/void", obj{"reason": "DUPLICATE"}, 409, "Only posted transactions can be voided")
		c.status(id, "DRAFT", 0)
		if c.scalar("SELECT (void_reason IS NULL)::text FROM transactions WHERE id=$1", id) != "true" {
			c.t.Fatal("void reason")
		}
	})
	for _, detail := range []bool{true, false} {
		run(fmt.Sprintf("templates/detail=%t", detail), func(c correctionFixture) {
			var row obj
			name, template, code, hint, formula := "Bayar Beban Listrik", c.electricity, "5.1.07", "", "amount"
			if detail {
				name, template, code, hint, formula = "Pembelian Aset Tetap", c.asset, "", "ASET_TETAP", "assetCost"
				row = c.request("GET", "/api/templates/"+template, nil, 200)
			} else {
				var rows []obj
				if err := json.Unmarshal(c.send("GET", "/api/templates", "", 200).Body.Bytes(), &rows); err != nil {
					c.t.Fatal(err)
				}
				for _, item := range rows {
					if item["name"] == name {
						row = item
						break
					}
				}
			}
			c.expect(row, obj{"id": template, "name": name})
			lines := row["lines"].([]any)
			if len(lines) != 2 {
				c.t.Fatal(lines)
			}
			c.expect(lines[0].(obj), obj{"position": "DEBIT", "lineOrder": float64(1), "accountCode": code, "accountHint": hint, "formula": formula})
			c.expect(lines[1].(obj), obj{"position": "CREDIT", "lineOrder": float64(2), "accountCode": "", "accountHint": "BANK", "formula": formula})
		})
	}
	for _, direct := range []bool{false, true} {
		run(fmt.Sprintf("variables/direct=%t", direct), func(c correctionFixture) {
			amount, desc := 3681200, "Pembelian laptop Lenovo untuk operasional kantor"
			if direct {
				amount, desc = 5500000, "Pembelian monitor Dell 27 inch"
			}
			row := c.create(direct, c.asset, desc, amount, obj{"BANK": c.bank, "ASET_TETAP": c.fixed})
			if !direct {
				row = c.post(row["transactionId"].(string))
			}
			c.entries(row, "journalEntries", "1.2.01", "1.1.02", amount)
		})
	}
}
