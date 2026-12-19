package web

import (
	"encoding/json"
	"testing"
)

func checkPurgeVoided(f *authFixture, bank string) {
	f.login("ADMIN")
	f.device()
	template := f.scalar("SELECT id::text FROM journal_templates WHERE template_name='Bayar Beban Listrik' AND is_current_version")
	create := func(date, desc string, post bool) obj {
		path := "/api/drafts"
		req := obj{"transactionDate": date, "description": desc, "templateId": template, "accountSlots": obj{"BANK": bank}, "amount": 100000}
		if post {
			path = "/api/transactions"
			req["userApproved"] = true
			req["merchant"] = "Purge Test Merchant"
			req["source"] = "purge-test"
		}
		data, err := json.Marshal(req)
		if err != nil {
			f.t.Fatal(err)
		}
		return f.json("POST", path, string(data), 201)
	}
	void := func(row obj) {
		f.send("POST", "/api/transactions/"+row["transactionId"].(string)+"/void", `{"reason":"INPUT_ERROR"}`, 200)
	}
	purge := func(before string, expected ...obj) []any {
		f.t.Helper()
		body := f.json("DELETE", "/api/transactions/purge-voided?before="+before, "", 200)
		rows, ok := body["purgedTransactions"].([]any)
		if !ok || len(rows) != len(expected) || body["purgedCount"] != float64(len(rows)) {
			f.t.Fatalf("unexpected purge %v", body)
		}
		for i, want := range expected {
			id := want["transactionId"]
			if rows[i].(map[string]any)["id"] != id || f.scalar("SELECT count(*)::text FROM transactions WHERE id=$1", id) != "0" || f.scalar("SELECT count(*)::text FROM journal_entries WHERE id_transaction=$1", id) != "0" {
				f.t.Fatalf("purge mismatch %v for %v", body, id)
			}
		}
		return rows
	}
	status := func(row obj, want string) {
		f.t.Helper()
		if got := f.scalar("SELECT status FROM transactions WHERE id=$1", row["transactionId"]); got != want {
			f.t.Fatalf("got %s want %s", got, want)
		}
	}
	run := func(name string, test func()) {
		f.t.Run(name, func(t *testing.T) { parent := f.t; f.t = t; defer func() { f.t = parent }(); test() })
	}
	run("empty", func() { purge("2001-01-01") })
	run("details", func() {
		row := create("2001-02-10", "Purge tunggal", true)
		void(row)
		got := purge("2001-03-01", row)[0].(map[string]any)
		for k, v := range (obj{"transactionNumber": row["transactionNumber"], "transactionDate": "2001-02-10", "description": "Purge tunggal", "amount": float64(100000), "voidReason": "INPUT_ERROR", "voidedBy": "auth-ADMIN"}) {
			if got[k] != v {
				f.t.Errorf("%s got %v want %v", k, got[k], v)
			}
		}
	})
	run("exclusiveCutoff", func() {
		early := create("2001-04-10", "Purge awal", true)
		late := create("2001-11-10", "Purge akhir", true)
		void(early)
		void(late)
		purge("2001-04-10")
		purge("2001-05-01", early)
		status(late, "VOID")
	})
	run("preservePostedAndDraft", func() {
		posted := create("2001-08-05", "Purge tetap posted", true)
		cancelled := create("2001-08-06", "Purge dibatalkan", true)
		draft := create("2001-08-07", "Purge tetap draft", false)
		void(cancelled)
		purge("2001-09-01", cancelled)
		status(posted, "POSTED")
		status(draft, "DRAFT")
		if f.scalar("SELECT count(*)::text FROM journal_entries WHERE id_transaction=$1", posted["transactionId"]) != "2" {
			f.t.Fatal("posted journal changed")
		}
	})
}
