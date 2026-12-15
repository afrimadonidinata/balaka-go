package schema

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func legacyRows(m migrationCase, pack, file string) [][]string {
	f, err := os.Open(filepath.Join("testdata", "seed-packs-27b8d868", pack, file+".csv"))
	if err != nil {
		m.Fatal(err)
	}
	defer f.Close()
	rows, err := csv.NewReader(f).ReadAll()
	if err != nil || len(rows) < 2 {
		m.Fatalf("%s: %v", file, err)
	}
	return rows[1:]
}

// As in DataImportService, only accounts referenced as parents are headers.
func loadLegacy(m migrationCase, pack, variant string) {
	rows := legacyRows(m, pack, "02_chart_of_accounts")
	switch variant {
	case "mismatch":
		rows = append(rows, []string{"5.8", "Beban Lembur", "EXPENSE", "5", "DEBIT", "true", "false"}, []string{"2.1.40", "Hutang Dividen", "LIABILITY", "2.1", "DEBIT", "true", "true"})
	case "leaf":
		rows = slices.DeleteFunc(rows, func(r []string) bool { return strings.HasPrefix(r[0], "3.2.") })
	case "identical":
		rows = append(rows, []string{"5.8", "Beban Karyawan & Koreksi Fiskal", "EXPENSE", "5", "DEBIT", "true", "false"}, []string{"5.8.01", "beban bonus", "EXPENSE", "5.8", "DEBIT", "true", "false"})
	case "missing-parent":
		for _, r := range rows {
			switch r[0] {
			case "5.2.02":
				r[1] = "Beban Administrasi"
			case "5.2":
				r[1] = "Beban Non Operasional"
			}
		}
	}
	parents := map[string]bool{}
	for _, r := range rows {
		parents[r[3]] = true
	}
	slices.SortStableFunc(rows, func(a, b []string) int { return strings.Count(a[0], ".") - strings.Count(b[0], ".") })
	loaded := map[string]bool{"": true}
	for _, r := range rows {
		if !loaded[r[3]] {
			m.Fatalf("unknown parent %s", r[3])
		}
		m.exec(`INSERT INTO chart_of_accounts(id,account_code,account_name,account_type,normal_balance,id_parent,level,is_header,active,is_permanent)
 VALUES(gen_random_uuid(),$1,$2,$3,$4,(SELECT id FROM chart_of_accounts WHERE account_code=$5),$6,$7,$8,$9)`,
			r[0], r[1], r[2], r[4], r[3], 1+strings.Count(r[0], "."), parents[r[0]], r[5] == "true", r[6] == "true")
		loaded[r[0]] = true
	}
	for _, r := range legacyRows(m, pack, "04_journal_templates") {
		m.exec(`INSERT INTO journal_templates(id,template_name,category,cash_flow_category,template_type,description,is_system,active)
 VALUES(gen_random_uuid(),$1,$2,$3,$4,$5,$6,$7)`, r[0], r[1], r[2], r[3], r[4], r[5] == "true", r[6] == "true")
	}
	for _, r := range legacyRows(m, pack, "05_journal_template_lines") {
		if !loaded[r[2]] {
			m.Fatalf("unknown account %s", r[2])
		}
		m.exec(`INSERT INTO journal_template_lines(id,id_journal_template,line_order,id_account,account_hint,position,formula,description)
 VALUES(gen_random_uuid(),(SELECT id FROM journal_templates WHERE template_name=$1),$2::text::int,
 (SELECT id FROM chart_of_accounts WHERE account_code=$3),nullif($4,''),$5,$6,$7)`, r[0], r[1], r[2], r[3], r[4], r[5], r[6])
	}
}

func checkLegacyPacks(m migrationCase, files []string, start int) {
	for _, tc := range []struct{ pack, variant, gain, loss, failure string }{
		{"it-service", "", "4.2.02", "5.2.02", ""},
		{"online-seller", "", "4.2.04", "5.5.03", ""},
		{"coffee-shop", "", "7.1.02", "8.1.04", ""},
		{"campus", "", "4.2.04", "5.4.04", ""},
		{"it-service", "identical", "", "", ""},
		{"it-service", "mismatch", "", "", `V008: account codes reserved for seed accounts are used by different accounts: 2.1.40 (Hutang Dividen, LIABILITY, leaf, DEBIT; expected Hutang Dividen, LIABILITY, leaf, CREDIT), 5.8 (Beban Lembur, EXPENSE, leaf, DEBIT; expected Beban Karyawan & Koreksi Fiskal, EXPENSE, header, DEBIT)`},
		{"it-service", "leaf", "", "", "V008: leaf accounts would become parents of seed accounts: 3.2 (Laba)"},
		{"it-service", "missing-parent", "", "", `V012: account "Rugi Penjualan Aset" needs one deepest EXPENSE header account named "Beban Lain-lain" as parent, found 0: -`},
	} {
		m.scenario("legacy/"+tc.pack+strings.TrimSuffix("-"+tc.variant, "-"), func(m migrationCase) {
			loadLegacy(m, tc.pack, tc.variant)
			for i := start; i < len(files); i++ {
				sql, err := os.ReadFile(files[i])
				if err != nil {
					m.Fatal(err)
				}
				name := filepath.Base(files[i])
				if tc.failure != "" && strings.HasPrefix(tc.failure, name[:4]+":") {
					m.rejects(string(sql), tc.failure)
					return
				}
				if err := applyMigration(m.Context(), m.tx, i+1, name, sql); err != nil {
					m.Fatal(err)
				}
			}
			if tc.failure != "" {
				m.Fatal("missing migration for", tc.failure)
			}
			var versions []string
			err := m.tx.QueryRow(m.Context(), "SELECT array_agg(script::text ORDER BY installed_rank) FROM flyway_schema_history WHERE success").Scan(&versions)
			if err != nil || len(versions) != len(files) {
				m.Fatalf("history %v (%v)", versions, err)
			}
			for i, v := range versions {
				if v != filepath.Base(files[i]) {
					m.Fatal("unexpected script", v)
				}
			}
			m.verify("(SELECT max(version::int)=" + filepath.Base(files[len(files)-1])[1:4] + " FROM flyway_schema_history WHERE success)")
			if tc.variant == "identical" {
				m.verify("(SELECT account_name='beban bonus' FROM chart_of_accounts WHERE account_code='5.8.01')")
			} else {
				m.disposalCodes(tc.gain, tc.loss)
			}
			m.verify("(SELECT account_code='1.1.26' FROM chart_of_accounts WHERE account_name='Kredit Pajak PPh 23')")
			for formula, want := range map[string]string{"bonus": "5.8.01", "thr": "5.8.02"} {
				m.verify(`(SELECT a.account_code='` + want + `' AND l.position='DEBIT' FROM journal_template_lines l
 JOIN journal_templates t ON t.id=l.id_journal_template JOIN chart_of_accounts a ON a.id=l.id_account
 WHERE t.template_name='Post Gaji Bulanan' AND l.formula='` + formula + `')`)
			}
			m.verify(`(SELECT count(*)=5 AND count(DISTINCT template_name)=5 FROM journal_templates WHERE template_name IN
 ('Pelepasan Aset Tetap','Penghapusan Aset Tetap','Pembayaran dengan Pemotongan PPh','Setor PPh Dipotong','Pemotongan PPh 23 oleh Pelanggan'))`)
		})
	}
}
