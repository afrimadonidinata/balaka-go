package web

import (
	"context"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/shopspring/decimal"
)

const regionalSchema = `CREATE TABLE IF NOT EXISTS balaka_regional (
 company uuid PRIMARY KEY REFERENCES company_config(id) ON DELETE CASCADE,
 settings jsonb NOT NULL, updated_by text NOT NULL, updated_at timestamptz NOT NULL DEFAULT now())`

type regionalKey struct{}
type numberFormat struct {
	Locale, Group, Point, Negative, Zero, Currency string
	Places                                         int
	Trim, Red, Compact                             bool
}

type regionalPreset struct{ Code, Label, Group, Point string }

var regionalPresets = []regionalPreset{
	{"id-ID", "Indonesia", ".", ","}, {"en-US", "Amerika Serikat", ",", "."},
	{"fr-FR", "Prancis", " ", ","}, {"en-ZA", "Spasi dan titik", " ", "."},
	{"de-CH", "Swiss", "’", "."}, {"en-IN", "India", ",", "."}, {"ar-EG", "Mesir (angka Arab)", "٬", "٫"},
}

func defaultNumbers() numberFormat {
	return numberFormat{Locale: "id-ID", Group: ".", Point: ",", Negative: "brackets", Zero: "number", Currency: "before", Places: 2, Trim: true, Red: true}
}

func numbers(ctx context.Context) numberFormat {
	if n, ok := ctx.Value(regionalKey{}).(numberFormat); ok {
		return n
	}
	return defaultNumbers()
}

func (n numberFormat) valid() bool {
	for _, p := range regionalPresets {
		if p.Code == n.Locale {
			return n.Places >= 0 && n.Places <= 4 && n.Group != n.Point &&
				(n.Group == "" || (len([]rune(n.Group)) == 1 && strings.Contains("., ’ ٬", n.Group))) &&
				(n.Point == "." || n.Point == "," || n.Point == "٫") &&
				(n.Negative == "brackets" || n.Negative == "leading" || n.Negative == "trailing") &&
				(n.Zero == "number" || n.Zero == "dash") && (n.Currency == "before" || n.Currency == "after")
		}
	}
	return false
}

func (n numberFormat) format(v decimal.Decimal, places int, trim bool) string {
	rounded := v.Round(int32(places))
	if rounded.IsZero() && n.Zero == "dash" {
		return "—"
	}
	whole, fraction, _ := strings.Cut(rounded.Abs().StringFixed(int32(places)), ".")
	step := 3
	for i := len(whole) - 3; i > 0; i -= step {
		whole = whole[:i] + n.Group + whole[i:]
		if n.Locale == "en-IN" {
			step = 2
		}
	}
	if fraction != "" && (!trim || strings.Trim(fraction, "0") != "") {
		whole += n.Point + fraction
	}
	if n.Locale == "ar-EG" {
		whole = strings.Map(func(c rune) rune {
			if c >= '0' && c <= '9' {
				return '٠' + c - '0'
			}
			return c
		}, whole)
	}
	if !rounded.IsNegative() {
		return whole
	}
	switch n.Negative {
	case "leading":
		return "-" + whole
	case "trailing":
		return whole + "-"
	}
	return "(" + whole + ")"
}

func (n numberFormat) amount(v decimal.Decimal) string { return n.format(v, n.Places, n.Trim) }
func (n numberFormat) Symbol(s string) string {
	if s == "—" {
		return s
	}
	if n.Currency == "after" {
		return s + " Rp"
	}
	return "Rp " + s
}
func (n numberFormat) money(v decimal.Decimal) string { return n.Symbol(n.amount(v)) }
func (n numberFormat) Number(raw any) string {
	v, err := decimal.NewFromString(fmt.Sprint(raw))
	if err != nil {
		return fmt.Sprint(raw)
	}
	return n.amount(v)
}
func (n numberFormat) Money(raw any) string {
	v, err := decimal.NewFromString(fmt.Sprint(raw))
	if err != nil {
		return fmt.Sprint(raw)
	}
	return n.money(v)
}
func (n numberFormat) KPI(raw string) string {
	if !n.Compact {
		return n.Money(raw)
	}
	text := n.format(dec(raw).Shift(-6), 1, false)
	if text != "—" {
		text += " jt"
	}
	return n.Symbol(text)
}

func (s *Server) regional(w http.ResponseWriter, r *http.Request, roles []string, user string) {
	edit := security.Can(roles, "SETTINGS_EDIT")
	if !security.Can(roles, "SETTINGS_VIEW") || (r.Method == "POST" && !edit) {
		s.fail(w, 403)
		return
	}
	if r.Method == "POST" {
		get := r.PostForm.Get
		places, err := strconv.Atoi(get("places"))
		n := numberFormat{Locale: get("locale"), Group: get("group"), Point: get("point"), Negative: get("negative"), Zero: get("zero"), Currency: get("currency"), Places: places, Red: get("red") == "on", Trim: get("trim") == "on", Compact: get("compact") == "on"}
		if err != nil || !n.valid() {
			s.fail(w, 400)
			return
		}
		tag, err := s.db.Exec(r.Context(), `INSERT INTO balaka_regional(company,settings,updated_by)
 SELECT id,$1::jsonb,$2 FROM company_config LIMIT 1
 ON CONFLICT(company) DO UPDATE SET settings=excluded.settings,updated_by=excluded.updated_by,updated_at=now()`, n, user)
		if err != nil || tag.RowsAffected() != 1 {
			s.fail(w, 500)
			return
		}
		redirect(w, r, "/settings/regional?saved=1")
		return
	}
	s.accountPage(w, r, "regional", obj{"Presets": regionalPresets, "CanEdit": edit, "Saved": r.URL.Query().Has("saved")}, 200)
}

// Negative is used on formatted amounts, after rounding and before adding a symbol.
func (n numberFormat) NegativeValue(text string) bool {
	text = strings.TrimSuffix(strings.TrimPrefix(text, "Rp "), " Rp")
	return n.Red && (strings.HasPrefix(text, "(") || strings.HasPrefix(text, "-") || strings.HasSuffix(text, "-")) && text != "-"
}

// Fixed keeps the declared precision of rates and quantities independent of money rounding.
func (n numberFormat) Fixed(raw any, places int) string {
	v, err := decimal.NewFromString(fmt.Sprint(raw))
	if err != nil {
		return fmt.Sprint(raw)
	}
	n.Zero = "number"
	return n.format(v, places, false)
}
