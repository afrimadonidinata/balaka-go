package web

import (
	"bytes"
	_ "embed"
	"fmt"
	"net/http"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/go-pdf/fpdf"
	"github.com/xuri/excelize/v2"
)

//go:embed RegionalDigits.ttf
var regionalDigits []byte

func exportReport(w http.ResponseWriter, r statement, mode string) {
	if err := writeReport(w, r, mode); err != nil {
		http.Error(w, "Export gagal", 500)
	}
}
func writeReport(w http.ResponseWriter, r statement, mode string) error {
	var buf bytes.Buffer
	var err error
	title := r.Title + " · " + r.Start + " - " + r.End
	ext, mime := "xlsx", "application/vnd.openxmlformats-officedocument.spreadsheetml.sheet"
	data := [][]string{{title}, {"Akun", "Nilai (Rp)"}}
	if r.CompareStart != "" {
		data[1] = []string{"Akun", r.Start + " - " + r.End, r.CompareStart + " - " + r.CompareEnd}
	}
	if r.Kind == "trial-balance" {
		data[1] = []string{"Akun", "Debit", "Kredit"}
	}
	for _, row := range r.Rows {
		data = append(data, []string{row.Label, row.First, row.Second})
	}
	for _, warning := range r.Warnings {
		data = append(data, []string{warning})
	}
	if mode == "export/excel" {
		f := excelize.NewFile()
		defer f.Close()
		err = f.SetColWidth("Sheet1", "A", "A", 58)
		if err == nil {
			err = f.SetColWidth("Sheet1", "B", "C", 30)
		}
		if err == nil {
			err = writeExcelRows(f, data, r.format, f.NewStyle)
		}
		if err == nil {
			err = f.Write(&buf)
		}
	} else {
		ext, mime = "pdf", "application/pdf"
		pdf := fpdf.New("P", "mm", "A4", "")
		pdf.SetCompression(false)
		pdf.AddPage()
		pdf.SetFont("Helvetica", "", 10)
		translate := pdf.UnicodeTranslatorFromDescriptor("")
		unicodeNumbers := r.format.Locale == "ar-EG" || strings.ContainsAny(r.format.Group+r.format.Point, "٬٫ ’") || r.format.Zero == "dash"
		if unicodeNumbers {
			pdf.AddUTF8FontFromBytes("Regional", "", regionalDigits)
		}
		for _, row := range data {
			if pdf.GetY() > 270 {
				pdf.AddPage()
			}
			pdf.SetFont("Helvetica", "", 10)
			pdf.SetTextColor(0, 0, 0)
			if len(row) == 1 {
				if unicodeNumbers {
					pdf.SetFont("Regional", "", 10)
					pdf.MultiCell(188, 7, row[0], "B", "L", false)
					continue
				}
				pdf.MultiCell(188, 7, translate(row[0]), "B", "L", false)
				continue
			}
			for i, val := range row {
				width, align := 92.0, "L"
				if i > 0 {
					width, align = 48, "R"
				}
				val = strings.ReplaceAll(val, "\n", " ")
				pdf.SetTextColor(0, 0, 0)
				if i > 0 && r.format.NegativeValue(val) {
					pdf.SetTextColor(180, 35, 24)
				}
				if i > 0 && unicodeNumbers {
					pdf.SetFont("Regional", "", 10)
				} else {
					val = translate(val)
				}
				if i == 0 {
					for len(val) > 1 && pdf.GetStringWidth(val) > width-3 {
						val = val[:len(val)-1]
					}
				} else if size := pdf.GetStringWidth(val); size > width-3 {
					pdf.SetFontSize(10 * (width - 3) / size)
				}
				pdf.CellFormat(width, 7, val, "B", 0, align, false, 0, "")
				pdf.SetFontSize(10)
			}
			pdf.Ln(7)
		}
		err = pdf.Output(&buf)
	}
	if err != nil {
		return fmt.Errorf("generate %s: %w", r.Kind, err)
	}
	w.Header().Set("Content-Type", mime)
	w.Header().Set("Content-Disposition", security.Attachment(r.Kind+"-"+r.End+"."+ext))
	if _, e := w.Write(buf.Bytes()); e != nil {
		return fmt.Errorf("deliver %s: %w", r.Kind, e)
	}
	return nil
}

func writeExcelRows(f *excelize.File, data [][]string, format numberFormat, newStyle func(*excelize.Style) (int, error)) error {
	var err error
	red, styleErr := newStyle(&excelize.Style{Font: &excelize.Font{Color: "B42318"}})
	if styleErr != nil {
		return styleErr
	}
	for i, row := range data {
		if err != nil {
			break
		}
		err = f.SetSheetRow("Sheet1", fmt.Sprintf("A%d", i+1), &row)
		for j, val := range row {
			if j > 0 && err == nil && format.NegativeValue(val) {
				cell, _ := excelize.CoordinatesToCellName(j+1, i+1)
				err = f.SetCellStyle("Sheet1", cell, cell, red)
			}
		}
	}
	return err
}
