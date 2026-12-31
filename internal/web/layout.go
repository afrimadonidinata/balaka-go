package web

import (
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/afrimadonidinata/balaka-go/internal/security"
)

type layoutKey struct{}
type viewer struct {
	username string
	roles    []string
}
type menuLink struct {
	Path, Label, ID string
	Active          bool
}
type menuGroup struct {
	ID, Label, Icon string
	Links           []menuLink
	Active          bool
}
type layout struct {
	Username, Initial, Section string
	Dashboard, Home            bool
	Groups                     []menuGroup
}

func (v viewer) navigation(path string, oidc bool) layout {
	can := func(permission string) bool { return security.Can(v.roles, permission) }
	initial, _ := utf8.DecodeRuneInString(v.username)
	l := layout{
		Username: v.username, Initial: strings.ToUpper(string(initial)),
		Section: "Balaka", Dashboard: can("DASHBOARD_VIEW"), Home: path == "/dashboard",
	}
	if l.Home {
		l.Section = "Beranda"
	}
	groups := []menuGroup{
		{ID: "akuntansi", Label: "Akuntansi", Icon: "M4 4h16v16H4z M4 9h16 M10 9v11"},
		{ID: "laporan", Label: "Laporan", Icon: "M4 3v17h17 M9 15v-4 M14 15V5 M19 15V8"},
		{ID: "proyek", Label: "Proyek", Icon: "M3 6h6l2 2h10v12H3z M3 12h18"},
		{ID: "pembelian", Label: "Pembelian", Icon: "M2 4h3l3 12h11l3-9H6 M10 20h.1 M18 20h.1"},
		{ID: "inventori", Label: "Inventori", Icon: "M3 7l9-5 9 5v10l-9 5-9-5z M3 7l9 5 9-5 M12 12v10"},
		{ID: "payroll", Label: "Payroll", Icon: "M3 5h18v14H3z M9 12a3 3 0 1 0 6 0 3 3 0 1 0-6 0 M6 12h.1 M18 12h.1"},
		{ID: "master", Label: "Data Master", Icon: "M3 7l9-5 9 5-9 5z M3 12l9 5 9-5 M3 17l9 5 9-5"},
		{ID: "pengaturan", Label: "Pengaturan", Icon: "M4 7h5m4 0h7M4 17h10m4 0h2 M9 5h4v4H9z M14 15h4v4h-4z"},
		{ID: "personal", Label: "Akun Saya", Icon: "M8 7a4 4 0 1 0 8 0 4 4 0 1 0-8 0 M4 21a8 7 0 0 1 16 0"},
	}
	links := map[string][]menuLink{}
	add := func(group, route, label, id, permission string) {
		if permission != "" && !can(permission) {
			return
		}
		links[group] = append(links[group], menuLink{Path: "/" + route, Label: label, ID: id})
	}
	add("akuntansi", "transactions", "Transaksi", "", "TRANSACTION_VIEW")
	add("akuntansi", "drafts", "Draft Transaksi", "", "DRAFT_VIEW")
	add("akuntansi", "recurring", "Transaksi Berulang", "", "RECURRING_VIEW")
	add("akuntansi", "templates", "Template Jurnal", "", "TEMPLATE_VIEW")
	add("akuntansi", "journal-entries", "Jurnal", "", "JOURNAL_VIEW")
	add("akuntansi", "journals", "Buku Besar", "", "JOURNAL_VIEW")
	add("akuntansi", "bank-reconciliation", "Rekonsiliasi", "", "BANK_RECONCILIATION_VIEW")
	add("akuntansi", "fiscal-periods", "Periode", "", "FISCAL_PERIOD_VIEW")
	add("laporan", "reports/period", "Laporan Periode", "", "REPORT_VIEW")
	add("laporan", "reports/aging/receivables", "Umur Piutang", "nav-aging-receivables", "REPORT_VIEW")
	add("laporan", "reports/aging/payables", "Umur Hutang", "nav-aging-payables", "REPORT_VIEW")
	add("laporan", "reports/self-test", "Uji mandiri pajak", "", "TAX_REPORT_VIEW")
	add("laporan", "alerts", "Peringatan", "", "ALERT_VIEW")
	for _, m := range operations {
		group := "akuntansi"
		switch m.Path {
		case "projects", "clients", "invoices", "exchange", "decisions":
			group = "proyek"
		case "vendors", "bills":
			group = "pembelian"
		case "inventory", "production-orders":
			group = "inventori"
		case "employees", "payroll":
			group = "payroll"
		}
		add(group, m.Path, m.Title, "", m.Permission)
	}
	add("payroll", "bpjs-calculator", "Kalkulator BPJS", "", "CALCULATOR_USE")
	add("payroll", "pph21-calculator", "Kalkulator PPh 21", "", "CALCULATOR_USE")
	add("master", "accounts", "Akun", "", "ACCOUNT_VIEW")
	add("master", "tags/types", "Label Transaksi", "nav-tags", "TAG_VIEW")
	add("pengaturan", "settings", "Perusahaan", "", "SETTINGS_VIEW")
	add("pengaturan", "settings/regional", "Regional & Format Angka", "nav-regional", "SETTINGS_VIEW")
	add("pengaturan", "users", "Pengguna", "", "USER_VIEW")
	if slices.Contains(v.roles, "ADMIN") {
		add("pengaturan", "settings/security", "Keamanan Login", "nav-login-security", "")
	}
	if oidc && slices.Contains(v.roles, "ADMIN") {
		add("pengaturan", "settings/identities", "Identitas SSO", "", "")
	}
	add("pengaturan", "settings/api-clients", "Klien API", "", "SETTINGS_EDIT")
	add("pengaturan", "settings/data-subjects", "Hak Subjek Data", "nav-data-subjects", "DATA_SUBJECT_VIEW")
	add("personal", "self-service/payslips", "Slip gaji", "", "OWN_PAYSLIP_VIEW")
	add("personal", "account/password", "Ubah Password", "nav-account-password", "")
	add("personal", "settings/mfa", "MFA", "", "")
	add("pengaturan", "settings/sessions", "Sesi & Perangkat", "nav-sessions", "")
	add("personal", "settings/devices", "Perangkat API", "nav-devices", "")
	add("personal", "about", "Tentang", "", "")
	for _, g := range groups {
		g.Links = links[g.ID]
		if g.ID == "laporan" && (path == "/reports" || strings.HasPrefix(path, "/reports/")) {
			g.Active = true
			l.Section = g.Label
		}
		if len(g.Links) == 0 {
			continue
		}
		for i, a := range g.Links {
			if path == a.Path || (a.Path != "/settings" && strings.HasPrefix(path, a.Path+"/")) {
				g.Active = true
				g.Links[i].Active = true
				l.Section = g.Label
			}
		}
		l.Groups = append(l.Groups, g)
	}
	return l
}
