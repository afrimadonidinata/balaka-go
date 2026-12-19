package web

import (
	"bytes"
	"encoding/json"
	"fmt"
	"mime/multipart"
	"net/http/httptest"
)

func (f *authFixture) upload(path, name string, data []byte, fields map[string]string, status int) string {
	f.t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	for k, v := range fields {
		if e := m.WriteField(k, v); e != nil {
			f.t.Fatal(e)
		}
	}
	file, e := m.CreateFormFile("file", name)
	if e != nil {
		f.t.Fatal(e)
	}
	if _, e = file.Write(data); e != nil {
		f.t.Fatal(e)
	}
	if e = m.Close(); e != nil {
		f.t.Fatal(e)
	}
	r := httptest.NewRequest("POST", "http://localhost:8080"+path, &b)
	r.Header.Set("Content-Type", m.FormDataContentType())
	r.Header.Set("Authorization", "Bearer "+f.token)
	w := httptest.NewRecorder()
	f.h.ServeHTTP(w, r)
	if w.Code != status {
		f.t.Fatalf("%s got %d want %d: %s", path, w.Code, status, w.Body.String())
	}
	var row createdRow
	if e = json.Unmarshal(w.Body.Bytes(), &row); e != nil {
		f.t.Fatal(e)
	}
	return row.ID
}

func (f *authFixture) checkBank() {
	bank := f.scalar(`INSERT INTO company_bank_accounts(bank_name,account_number,account_name,id_account) SELECT 'Auth Bank','AUTH-1','Test',id FROM chart_of_accounts WHERE active AND is_cash_bank LIMIT 1 RETURNING id::text`)
	config := f.scalar(`INSERT INTO bank_statement_parser_configs(id,bank_type,config_name,date_column,description_column,debit_column,credit_column,date_format) VALUES(gen_random_uuid(),'CUSTOM','Auth CSV',0,1,2,3,'yyyy-MM-dd') RETURNING id::text`)
	const prefix = "/api/bank-reconciliation/"
	statement := f.upload(prefix+"statements/import", "statement.csv", []byte("date,description,debit,credit\n2041-03-02,Auth,0,300\n"), map[string]string{"bankAccountId": bank, "parserConfigId": config, "periodStart": "2041-03-01", "periodEnd": "2041-03-31"}, 201)
	item := f.scalar("SELECT id::text FROM bank_statement_items WHERE id_bank_statement=$1", statement)
	id := f.json("POST", prefix+"reconciliations", fmt.Sprintf(`{"bankStatementId":%q}`, statement), 201)["id"].(string)
	path := prefix + "reconciliations/" + id
	body := fmt.Sprintf(`{"statementItemId":%q}`, item)
	f.send("POST", path+"/mark-bank-only", body, 200)
	f.send("POST", path+"/mark-bank-only", body, 409)
	link := f.scalar("SELECT id::text FROM reconciliation_items WHERE id_reconciliation=$1", id)
	f.send("DELETE", path+"/items/"+link, "", 204)
	f.send("POST", path+"/auto-match", "", 200)
	if f.scalar("SELECT match_status FROM bank_statement_items WHERE id=$1", item) != "BANK_ONLY" {
		f.t.Fatal("unmatched bank item")
	}
	f.send("POST", path+"/complete", "", 409)
}

func (f *authFixture) checkAsset() {
	category := f.scalar(`INSERT INTO asset_categories(code,name,id_asset_account,id_accumulated_depreciation_account,id_depreciation_expense_account) SELECT 'AUTH','Auth',id,id,id FROM chart_of_accounts WHERE active AND NOT is_header LIMIT 1 RETURNING id::text`)
	const prefix = "/api/fixed-assets"
	body := fmt.Sprintf(`{"categoryId":%q,"assetCode":"AUTH","name":"Auth","purchaseDate":"2041-03-01","purchaseCost":1200000}`, category)
	id := f.json("POST", prefix, body, 201)["id"].(string)
	f.send("PUT", prefix+"/"+id, body, 200)
	f.send("POST", prefix+"/"+id+"/verification", `{"year":2041,"date":"2041-03-29","result":"NOT_FOUND"}`, 201)
	f.send("POST", prefix+"/depreciation/generate?period=2041-03", "", 200)
	dep := f.scalar("SELECT id::text FROM depreciation_entries WHERE id_fixed_asset=$1", id)
	f.send("POST", prefix+"/depreciation/"+dep+"/skip", "", 200)
	disposal := f.json("POST", prefix+"/"+id+"/disposal", `{"type":"WRITTEN_OFF","date":"2041-03-31","reason":"Rusak"}`, 201)["id"].(string)
	f.send("POST", prefix+"/disposals/"+disposal+"/cancel", "", 200)
}
