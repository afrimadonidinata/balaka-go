package web

import (
	"bytes"
	"github.com/xuri/excelize/v2"
	"net/http/httptest"
	"testing"
)

func TestExportAmounts(t *testing.T) {
	rpt := statement{Title: "Laporan Laba Rugi", Kind: "income-statement", Start: "2063-01-01", End: "2063-12-31", Rows: []reportRow{{"Pendapatan", "50.000.000", "", ""}, {"Beban", "(8.000.000)", "", ""}, {"LABA BERSIH", "42.000.000", "", ""}}}
	w := httptest.NewRecorder()
	exportReport(w, rpt, "export/excel")
	f, err := excelize.OpenReader(w.Body)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for cell, want := range map[string]string{"B3": "50.000.000", "B4": "(8.000.000)", "B5": "42.000.000"} {
		if got, e := f.GetCellValue("Sheet1", cell); e != nil || got != want {
			t.Fatal(cell, got, e)
		}
	}
	w = httptest.NewRecorder()
	exportReport(w, rpt, "export/pdf")
	for _, want := range []string{"50.000.000", "8.000.000", "42.000.000", "LABA BERSIH"} {
		if !bytes.Contains(w.Body.Bytes(), []byte(want)) {
			t.Errorf("missing %q in PDF", want)
		}
	}
}
