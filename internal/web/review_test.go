package web

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestMerchantSuggestions(t *testing.T) {
	for _, tc := range []struct {
		kind, pattern, name string
		want                bool
	}{
		{"EXACT", "KOPI", "kopi", true}, {"EXACT", "kopi", "kopiku", false},
		{"CONTAINS", "KOPI", "Kedai Kopi", true}, {"REGEX", "kopi[0-9]+", "TOKO KOPI24", true},
		{"REGEX", "[", "Kopi", false}, {"CONTAINS", "", "Kopi", false}, {"EXACT", "kopi", "", false},
	} {
		if merchantMatches(tc.kind, tc.pattern, tc.name) != tc.want {
			t.Error(tc)
		}
	}
}

func TestSelfTestFigures(t *testing.T) {
	for _, tc := range []struct {
		b, tax   string
		movement bool
		want     string
	}{
		{"0", "0", false, "NO_ACTIVITY"}, {"10.01", "10.01", false, "MATCHED"}, {"10", "10.01", false, "DIFFERENCE"}, {"-10", "0", true, "MOVEMENT"},
	} {
		if got := checkStatus(dec(tc.b), dec(tc.tax), tc.movement); got != tc.want {
			t.Error(tc, got)
		}
	}
	for _, check := range selfChecks {
		if !validCheck(check.code, 0) || validCheck(check.code, 12) != check.monthly || validCheck(check.code, 13) || validCheck(check.code, -1) {
			t.Error(check)
		}
	}
}

func TestJournalInput(t *testing.T) {
	for _, data := range []string{`{"amount":10}`, `{"amount":10,"variables":{"tax":11,"discount":5},"accountSlots":{"BANK":"abc"}}`} {
		var in posting
		if !decode(httptest.NewRequest("POST", "/", strings.NewReader(data)), &in) || in.Amount.String() != "10" || in.AccountSlots["absent"] != "" {
			t.Fatal(in)
		}
		if in.Variables != nil && (in.Variables["tax"].String() != "11" || in.Variables["discount"].String() != "5" || in.AccountSlots["BANK"] != "abc") {
			t.Fatal(in)
		}
	}
}

type failedDownload struct {
	*httptest.ResponseRecorder
	cause error
}

func (w failedDownload) Write([]byte) (int, error) { return 0, w.cause }
func TestReportErrors(t *testing.T) {
	cause := errors.New("private failure detail")
	for _, mode := range []string{"export/excel", "export/pdf"} {
		w := failedDownload{httptest.NewRecorder(), cause}
		if err := writeReport(w, statement{Kind: "trial-balance"}, mode); !errors.Is(err, cause) || !strings.Contains(err.Error(), "trial-balance") {
			t.Fatal(err)
		}
	}
	for _, code := range []int{400, 401, 403, 404, 409, 429, 500} {
		w := httptest.NewRecorder()
		problem(w, code, "report_unavailable")
		var body obj
		if w.Code != code || w.Header().Get("Content-Type") != "application/json" || json.Unmarshal(w.Body.Bytes(), &body) != nil || len(body) != 1 || body["error"] != "report_unavailable" {
			t.Fatal(code, w.Body)
		}
	}
}

func TestReviewAuthorization(t *testing.T) {
	s := new(Server)
	for _, path := range []string{"/api/analysis/company", "/api/analysis/snapshot", "/api/self-test", "/api/self-test/trace"} {
		w := httptest.NewRecorder()
		s.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
		if w.Code != 401 || w.Header().Get("WWW-Authenticate") != "Bearer" {
			t.Fatal(path, w.Code)
		}
	}
	for _, path := range []string{"/reports/self-test", "/invoices/print"} {
		w := httptest.NewRecorder()
		req := httptest.NewRequest("GET", path, nil)
		if path == "/invoices/print" {
			s.printInvoice(w, req, nil)
		} else {
			s.selfTest(w, req, "viewer", nil)
		}
		if w.Code != 403 {
			t.Fatal(path, w.Code)
		}
	}
}
