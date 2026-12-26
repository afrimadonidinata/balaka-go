package web

import (
	_ "embed"
	"net/http"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
)

//go:embed chart.js
var chartJS []byte

func (s *Server) chartForm(w http.ResponseWriter, r *http.Request, id string, a obj, problem string) {
	ctx := r.Context()
	parents, err := list(ctx, s.db, chartSQL+" AND a.active AND NOT a.is_cash_bank AND a.id::text<>$1 ORDER BY a.account_code", id)
	if err != nil {
		s.fail(w, 500)
		return
	}
	children := false
	if id != "" {
		rel, err := chartRelations(ctx, s.db, id)
		if err != nil {
			s.fail(w, 500)
			return
		}
		children = rel.children
	}
	if problem != "" {
		f := r.PostForm
		a = obj{"id": id, "version": f.Get("version")}
		for _, key := range strings.Fields("accountCode accountName description accountType normalBalance parentId selfTestRole") {
			a[key] = f.Get(key)
		}
		for _, parent := range parents {
			if parent["id"] == a["parentId"] {
				a["accountType"], a["normalBalance"] = parent["accountType"], parent["normalBalance"]
				break
			}
		}
		for _, key := range strings.Fields("isHeader permanent isCashBank") {
			a[key] = f.Has(key)
		}
	}
	s.accountPage(w, r, "chart", obj{"Form": true, "A": a, "Editing": id != "", "Children": children, "Parents": parents, "Validation": problem, "TaxRoles": strings.Fields("SERVICE_PPH23 RENT_PPH42 OTHER_EXPENSE NON_OPERATING_ASSET PREPAID_PPH25 PREPAID_RENT_PPH42")}, 200)
}

func (s *Server) chartList(w http.ResponseWriter, r *http.Request, roles []string, rows []obj) {
	labels := map[string]string{"ASSET": "Aset", "LIABILITY": "Liabilitas", "EQUITY": "Ekuitas", "REVENUE": "Pendapatan", "EXPENSE": "Beban"}
	for _, row := range rows {
		row["typeLabel"] = labels[row["accountType"].(string)]
	}
	q := r.URL.Query()
	d := obj{
		"Rows": rows, "Types": labels, "Type": q.Get("type"), "Search": q.Get("search"),
		"Filtered": q.Get("search") != "" || q.Get("type") != "",
		"Create":   security.Can(roles, "ACCOUNT_CREATE"), "Edit": security.Can(roles, "ACCOUNT_EDIT"), "Delete": security.Can(roles, "ACCOUNT_DELETE"),
	}
	s.billingFlash(r, "accounts/", d)
	s.accountPage(w, r, "chart", d, 200)
}
