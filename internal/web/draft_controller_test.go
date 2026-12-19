package web

import (
	"encoding/json"
	"fmt"
	"testing"
	"time"
)

// Exercise the controller through the actual bearer-token and PostgreSQL paths.
func checkDraftController(base *authFixture) {
	base.login("ADMIN")
	base.device()
	now := time.Now()
	today := now.Format(time.DateOnly)
	const root = "/api/drafts/"
	run := func(name string, test func(*authFixture)) {
		base.t.Run(name, func(t *testing.T) { f := *base; f.t = t; test(&f) })
	}
	text := func(f *authFixture) string {
		row := f.json("POST", root+"from-text", fmt.Sprintf(`{"merchant":"Test Merchant","amount":100000,"transactionDate":%q,"currency":"IDR","category":"Test","description":"Test transaction","confidence":0.95,"source":"test"}`, today), 201)
		return row["draftId"].(string)
	}
	check := func(f *authFixture, got, want obj) {
		f.t.Helper()
		for k, v := range want {
			if got[k] != v {
				f.t.Errorf("%s got %v want %v", k, got[k], v)
			}
		}
	}
	run("receipt", func(f *authFixture) {
		row := f.json("POST", root+"from-receipt", fmt.Sprintf(`{"merchant":"Starbucks Grand Indonesia","amount":75000,"transactionDate":%q,"currency":"IDR","items":["Caffe Latte","Croissant"],"category":"Food & Beverage","confidence":0.92,"source":"claude-code","rawText":"STARBUCKS\nTotal: 75000"}`, today), 201)
		check(f, row, obj{"status": "PENDING", "merchant": "Starbucks Grand Indonesia", "amount": float64(75000), "confidence": 0.92, "needsClarification": false})
		if f.scalar(`SELECT raw_ocr_text||'/'||(metadata->'items'->>1) FROM draft_transactions WHERE id=$1`, row["draftId"]) != "STARBUCKS\nTotal: 75000/Croissant" {
			f.t.Fatal("receipt metadata")
		}
	})
	for name, body := range map[string]string{
		"missingMerchant": `{"amount":75000,"transactionDate":"2026-02-11","currency":"IDR","confidence":0.92,"source":"test"}`,
		"negativeAmount":  `{"merchant":"Test","amount":-100,"transactionDate":"2026-02-11","currency":"IDR","confidence":0.92,"source":"test"}`,
		"future":          fmt.Sprintf(`{"merchant":"Test Merchant","amount":100000,"transactionDate":%q,"currency":"IDR","confidence":0.90,"source":"test"}`, now.AddDate(0, 0, 10).Format(time.DateOnly)),
	} {
		run(name, func(f *authFixture) {
			before := f.snapshot()
			row := f.json("POST", root+"from-receipt", body, 400)
			if row["error"] == nil || name == "future" && row["message"] == nil || f.snapshot() != before {
				f.t.Fatal("invalid receipt", row)
			}
		})
	}
	run("text", func(f *authFixture) {
		row := f.json("POST", root+"from-text", fmt.Sprintf(`{"merchant":"PLN","amount":350000,"transactionDate":%q,"currency":"IDR","category":"Utilities","description":"Bayar listrik bulan Januari 2026","confidence":0.88,"source":"claude-code"}`, today), 201)
		check(f, row, obj{"status": "PENDING", "merchant": "PLN", "amount": float64(350000)})
		if row["draftId"] == nil {
			f.t.Fatal("missing draftId")
		}
	})
	run("read", func(f *authFixture) {
		id := text(f)
		check(f, f.json("GET", root+id, "", 200), obj{"draftId": id, "merchant": "Test Merchant"})
	})
	run("unknown", func(f *authFixture) {
		if f.json("GET", root+"aaaaaaaa-aaaa-4aaa-8aaa-aaaaaaaaaaaa", "", 400)["error"] == nil {
			f.t.Fatal("missing error")
		}
	})
	run("approve", func(f *authFixture) {
		id := text(f)
		template := f.scalar("SELECT id::text FROM journal_templates WHERE template_name='Accrual Gaji Bulan Berjalan' AND is_current_version")
		row := f.json("POST", root+id+"/approve", fmt.Sprintf(`{"templateId":%q,"description":"Test approval","amount":100000}`, template), 200)
		check(f, row, obj{"status": "APPROVED"})
		check(f, f.json("GET", root+id, "", 200), obj{"status": "APPROVED", "transactionId": row["transactionId"]})
		if f.scalar("SELECT status FROM transactions WHERE id=$1", row["transactionId"]) != "DRAFT" {
			f.t.Fatal("approval should create an unposted transaction")
		}
	})
	run("reject", func(f *authFixture) {
		id := text(f)
		check(f, f.json("POST", root+id+"/reject", `{"reason":"Invalid merchant"}`, 200), obj{"status": "REJECTED"})
		if f.scalar("SELECT rejection_reason FROM draft_transactions WHERE id=$1 AND status='REJECTED'", id) != "Invalid merchant" {
			f.t.Fatal("rejection reason")
		}
	})
	for path, keys := range map[string][]string{"templates": {"id", "name", "category"}, "accounts": {"id", "code", "name", "type"}} {
		run(path, func(f *authFixture) {
			var rows []obj
			if err := json.Unmarshal(f.send("GET", root+path, "", 200).Body.Bytes(), &rows); err != nil || len(rows) == 0 {
				f.t.Fatal("empty or invalid list", err)
			}
			for _, k := range keys {
				if rows[0][k] == nil {
					f.t.Error("missing", k)
				}
			}
		})
	}
	for _, score := range []string{"0.84", "0.85"} {
		run("confidence-"+score, func(f *authFixture) {
			row := f.json("POST", root+"from-receipt", fmt.Sprintf(`{"merchant":"Test","amount":1000,"confidence":%s,"transactionDate":%q}`, score, today), 201)
			check(f, row, obj{"needsClarification": score == "0.84"})
		})
	}
}
