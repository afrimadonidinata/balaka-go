package web

import (
	"strings"
	"time"
)

func checkTransactionAPI(c correctionFixture) {
	now := time.Now()
	today, tomorrow := now.Format(time.DateOnly), now.AddDate(0, 0, 1).Format(time.DateOnly)
	capture := func(kind, merchant string, amount int, confidence float64, source, category, desc string) string {
		c.t.Helper()
		in := obj{"merchant": merchant, "amount": amount, "transactionDate": today, "currency": "IDR", "category": category, "description": desc, "confidence": confidence, "source": source}
		if merchant == "Starbucks Grand Indonesia" {
			in["items"] = []string{"Caffe Latte", "Croissant"}
			in["rawText"] = "STARBUCKS\nGrand Indonesia\nTotal: 75000"
		}
		row := c.request("POST", draftAPIPath+"/from-"+kind, in, 201)
		id := row["draftId"].(string)
		want := obj{"status": "PENDING", "merchant": merchant, "amount": float64(amount), "confidence": confidence, "needsClarification": confidence < 0.85}
		c.expect(row, want)
		want["draftId"] = id
		if confidence < 0.85 {
			want["clarificationQuestion"] = "Apakah merchant 'Unknown Merchant' dan jumlah IDR 50,000 sudah benar?"
			c.expect(row, want)
		}
		c.expect(c.request("GET", draftAPIPath+"/"+id, nil, 200), want)
		if c.scalar("SELECT (source='API' AND api_source=$2 AND metadata->>'category'=$3 AND metadata->>'description'=$4)::text FROM draft_transactions WHERE id=$1", id, source, category, desc) != "true" {
			c.t.Fatal("capture metadata", merchant)
		}
		return id
	}
	receipt := capture("receipt", "Starbucks Grand Indonesia", 75000, .92, "claude-code", "Food & Beverage", "")
	if c.scalar("SELECT metadata->'items' FROM draft_transactions WHERE id=$1", receipt) != `["Caffe Latte", "Croissant"]` {
		c.t.Fatal("receipt items")
	}
	capture("receipt", "Unknown Merchant", 50000, .70, "test-client", "", "")
	capture("text", "PLN", 350000, .88, "claude-code", "Utilities", "Bayar listrik bulan Januari 2026")
	for _, kind := range []string{"receipt", "text"} {
		before := c.snapshot()
		row := c.request("POST", draftAPIPath+"/from-"+kind, obj{"merchant": "Merchant", "amount": 100000, "transactionDate": tomorrow, "currency": "IDR", "confidence": .90, "source": "test", "category": "Test"}, 400)
		if !strings.Contains(row["message"].(string), "future") || before != c.snapshot() {
			c.t.Fatal(kind, row)
		}
	}
	c.expect(c.request("GET", draftAPIPath+"/00000000-0000-4000-8000-000000000001", nil, 400), obj{"error": "not_found"})
	pending := func(merchant, desc string) string {
		return capture("text", merchant, 100000, .95, "test", "Test", desc)
	}
	approved := c.approve(pending("Test Merchant", "Test transaction"), "Test transaction approval", 100000)
	c.status(approved, "DRAFT", 0)
	id := pending("Test Merchant", "Test transaction")
	path := draftAPIPath + "/" + id
	c.expect(c.request("POST", path+"/reject", obj{"reason": "Invalid merchant"}, 200), obj{"status": "REJECTED"})
	c.failure("PATCH", path, obj{"merchantName": "New Merchant"}, 409, "Only pending drafts can be updated: REJECTED")
	if c.scalar("SELECT rejection_reason FROM draft_transactions WHERE id=$1 AND status='REJECTED' AND merchant_name='Test Merchant'", id) != "Invalid merchant" {
		c.t.Fatal("rejection")
	}
	id = pending("Original Merchant", "Original description")
	path = draftAPIPath + "/" + id
	c.expect(c.request("PATCH", path, obj{"merchantName": "Updated Merchant", "amount": 200000, "description": "Updated description", "category": "Updated Category"}, 200), obj{"merchant": "Updated Merchant", "amount": float64(200000)})
	suggestion := c.request("PATCH", path, obj{"suggestedTemplateId": c.electricity}, 200)
	c.expect(suggestion["suggestedTemplate"].(obj), obj{"id": c.electricity})
	if c.scalar("SELECT metadata->>'category' FROM draft_transactions WHERE id=$1 AND metadata->>'description'='Updated description' AND id_suggested_template=$2", id, c.electricity) != "Updated Category" {
		c.t.Fatal("updated metadata")
	}
	for _, post := range []bool{false, true} {
		route, desc, status, amount, count := draftAPIPath, "Direct draft test", "DRAFT", 500000, 0
		if post {
			route, desc, status, amount, count = txAPI, "Direct transaction test", "POSTED", 250000, 2
		}
		in := obj{"templateId": c.electricity, "transactionDate": today, "description": desc, "amount": amount, "accountSlots": obj{"BANK": c.bank}}
		if post {
			in["merchant"] = "Test Merchant"
			in["currency"] = "IDR"
			in["source"] = "claude-code"
			in["userApproved"] = true
			in["category"] = "Test"
		}
		row := c.request("POST", route, in, 201)
		c.expect(row, obj{"status": status, "amount": float64(amount)})
		c.status(row["transactionId"].(string), status, count)
		if post {
			if n, _ := row["transactionNumber"].(string); n == "" {
				c.t.Fatal("missing transaction number")
			}
		} else {
			in["description"] = "Draft to delete"
			in["amount"] = 100000
			deleted := c.request("POST", route, in, 201)["transactionId"].(string)
			c.send("DELETE", txAPI+"/"+deleted, "", 204)
			if c.scalar("SELECT count(*)::text FROM transactions WHERE id=$1", deleted) != "0" {
				c.t.Fatal("draft retained")
			}
			in["amount"] = amount
		}
		in["transactionDate"] = tomorrow
		c.failure("POST", route, in, 400, "Transaction date cannot be in the future")
	}
}
