package web

import (
	"bytes"
	"errors"
	"github.com/xuri/excelize/v2"
	"net/http/httptest"
	"strings"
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

func TestRegionalExport(t *testing.T) {
	for _, p := range regionalPresets {
		n := defaultNumbers()
		n.Locale, n.Group, n.Point = p.Code, p.Group, p.Point
		n.Zero = "dash"
		value := n.Number("-12345678901234567.89")
		rpt := statement{format: n, Title: "Laporan", Rows: []reportRow{{"Hasil" + strings.Repeat("W", 200), value, "—", ""}}}
		w := httptest.NewRecorder()
		if err := writeReport(w, rpt, "export/pdf"); err != nil || !bytes.HasPrefix(w.Body.Bytes(), []byte("%PDF")) {
			t.Fatal(p.Code, err)
		}
		if !bytes.Contains(w.Body.Bytes(), []byte("HasilWWW")) || bytes.Contains(w.Body.Bytes(), []byte(strings.Repeat("W", 100))) || !bytes.Contains(w.Body.Bytes(), []byte("/FontFile2")) {
			t.Fatal("expected clipped label and embedded font", p.Code)
		}
		w = httptest.NewRecorder()
		if err := writeReport(w, rpt, "export/excel"); err != nil {
			t.Fatal(err)
		}
		f, err := excelize.OpenReader(w.Body)
		if err != nil {
			t.Fatal(err)
		}
		got, err := f.GetCellValue("Sheet1", "B3")
		style, e := f.GetCellStyle("Sheet1", "B3")
		fontStyle, styleErr := f.GetStyle(style)
		f.Close()
		if styleErr != nil || fontStyle.Font == nil || fontStyle.Font.Color != "B42318" {
			t.Fatal(p.Code, "negative font", styleErr)
		}
		if err != nil || e != nil || got != value || style == 0 {
			t.Fatal(p.Code, got, err, e, style)
		}
	}
}

func TestRegionalExcelStyleFailure(t *testing.T) {
	f := excelize.NewFile()
	defer f.Close()
	failure := errors.New("style unavailable")
	err := writeExcelRows(f, [][]string{{"Akun"}}, defaultNumbers(), func(*excelize.Style) (int, error) { return 0, failure })
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
}
