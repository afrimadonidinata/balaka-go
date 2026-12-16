package web

import (
	"context"
	"github.com/jackc/pgx/v5"
	"strings"
)

func init() {
	for _, v := range []struct{ path, title, perm, key string }{{"clients", "Pelanggan", "CLIENT", "client"}, {"vendors", "Vendor", "VENDOR", "vendor"}} {
		choices[v.key] = "SELECT id,code||' · '||name label FROM " + v.path + " WHERE active ORDER BY code"
		operations = append(operations, operation{v.path, v.title, v.perm + "_VIEW", "SELECT code,name title,code||' · '||coalesce(email,'') detail FROM " + v.path + " ORDER BY code", []action{
			{"new", "Tambah " + v.title, v.perm + "_CREATE", "code:Kode name:Nama email:Email:email?", execute("INSERT INTO " + v.path + "(code,name,email) VALUES(@code,@name,nullif(@email,''))")},
		}})
	}
	choices["project"] = "SELECT id,code||' · '||name label FROM projects ORDER BY code"
	choices["milestone"] = "SELECT id,name label FROM project_milestones WHERE status='PENDING'"
	operations = append(operations, operation{"projects", "Proyek", "PROJECT_VIEW", `SELECT p.code,p.name title,c.name||' · Rp '||p.contract_value||' · '||coalesce(string_agg(m.name||' '||m.status||' '||m.weight_percent||'%',', ' ORDER BY m.sequence),'') detail,p.status state FROM projects p JOIN clients c ON c.id=p.id_client LEFT JOIN project_milestones m ON m.id_project=p.id GROUP BY p.id,c.name ORDER BY p.code`, []action{
		{"new", "Buat proyek", "PROJECT_CREATE", "code:Kode name:Nama client:Pelanggan:client amount:Kontrak:positive", execute("INSERT INTO projects(code,name,id_client,contract_value) VALUES(@code,@name,@client::uuid,@amount::numeric)")},
		{"milestone", "Tambah tahapan", "PROJECT_EDIT", "project:Proyek:project name:Tahapan weight:Bobot_persen:positive date:Target:date", func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			if _, e := tx.Exec(ctx, "SELECT id FROM projects WHERE id=$1 FOR UPDATE", a["project"]); e != nil {
				return e
			}
			return execute(`INSERT INTO project_milestones(id_project,sequence,name,weight_percent,target_date) SELECT @project::uuid,coalesce(max(sequence),0)+1,@name,@weight::int,@date::date FROM project_milestones WHERE id_project=@project::uuid HAVING coalesce(sum(weight_percent),0)+@weight::int<=100`)(ctx, tx, a)
		}},
		{"complete", "Selesaikan tahapan", "PROJECT_EDIT", "milestone:Tahapan:milestone date:Tanggal:date", execute("UPDATE project_milestones SET actual_date=@date::date,status='COMPLETED' WHERE id=@milestone::uuid AND status='PENDING'")},
	}})
	choices["invoiceProduct"] = "SELECT id,code||' · '||name label FROM products WHERE active AND id_sales_account IS NOT NULL ORDER BY code"
	choices["billExpense"] = "SELECT id,account_code||' · '||account_name label FROM chart_of_accounts WHERE active AND NOT is_header AND deleted_at IS NULL AND account_type='EXPENSE' ORDER BY account_code"
	billing(true)
	billing(false)
}
func billing(invoice bool) {
	doc, party, perm, title, status, approve, stamp, project := "bill", "vendor", "BILL", "Tagihan vendor", "APPROVED", "BILL_APPROVE", "approved_at=now(),approved_by=@actor", ""
	if invoice {
		doc, party, perm, title, status, approve, stamp, project = "invoice", "client", "INVOICE", "Faktur", "SENT", "INVOICE_SEND", "sent_at=now()", " project:Proyek:project?"
	}
	// Only fixed identifiers from the two document definitions enter SQL.
	sql := strings.NewReplacer("DOC", doc, "PARTY", party, "READY", status, "STAMP", stamp).Replace
	choices[doc] = sql("SELECT id,DOC_number label FROM DOCs ORDER BY DOC_number")
	mapping, column := " mapping:Akun_beban:billExpense?", "id_expense_account"
	if invoice {
		mapping, column = " mapping:Produk:invoiceProduct?", "id_product"
	}
	insert := "INSERT INTO DOCs(DOC_number,id_PARTY,DOC_date,due_date,amount,tax_amount) VALUES(@number,@party::uuid,@date::date,@due::date,@amount::numeric,round(@amount::numeric*@rate::numeric/100,2)) RETURNING id::text"
	if invoice {
		insert = "INSERT INTO invoices(invoice_number,id_client,invoice_date,due_date,amount,tax_amount,id_project) SELECT @number,@party::uuid,@date::date,@due::date,@amount::numeric,round(@amount::numeric*@rate::numeric/100,2),nullif(@project,'')::uuid WHERE @project='' OR EXISTS(SELECT FROM projects WHERE id::text=@project AND id_client=@party::uuid) RETURNING id::text"
	}
	operations = append(operations, operation{doc + "s", title, perm + "_VIEW", sql(`SELECT d.id,d.DOC_number title,p.name||' · Total Rp '||(d.amount+d.tax_amount)||' · Sisa Rp '||(d.amount+d.tax_amount-coalesce(sum(x.amount),0)) detail,d.status state FROM DOCs d JOIN PARTYs p ON p.id=d.id_PARTY LEFT JOIN DOC_payments x ON x.id_DOC=d.id GROUP BY d.id,p.name ORDER BY d.DOC_date DESC`), []action{
		{"new", "Buat draf", perm + "_CREATE", "number:Nomor party:Nama:" + party + project + mapping + " date:Tanggal:date due:Jatuh_tempo:date description:Keterangan amount:Nilai:positive rate:Pajak_persen:money", func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			if value(a, "date") > value(a, "due") {
				return invalid
			}
			var id string
			if e := tx.QueryRow(ctx, sql(insert), pgx.QueryExecModeExec, a).Scan(&id); e != nil {
				return e
			}
			a["id"] = id
			return execute(sql("INSERT INTO DOC_lines(id_DOC,"+column+",description,quantity,unit_price,amount,tax_rate,tax_amount) SELECT id,nullif(@mapping,'')::uuid,@description,1,amount,amount,@rate::numeric,tax_amount FROM DOCs WHERE id=@id::uuid AND @rate::numeric<=100"))(ctx, tx, a)
		}},
		{"approve", map[bool]string{true: "Tandai terkirim", false: "Setujui tagihan"}[invoice], approve, "id:Nomor:" + doc, func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			if err := execute(sql("UPDATE DOCs SET status='READY',STAMP WHERE id=@id::uuid AND status='DRAFT'"))(ctx, tx, a); err != nil {
				return err
			}
			return billingDrafts(ctx, tx, doc, value(a, "id"), value(a, "actor"))
		}},
		{"pay", "Catat pembayaran", perm + "_MARK_PAID", "id:Nomor:" + doc + " date:Tanggal:date amount:Jumlah:positive method:Metode:CASH,TRANSFER,CHECK ref:Referensi notes:Catatan:text?", func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			if invoice {
				return recordInvoicePayment(ctx, tx, a)
			}
			var id string
			if e := tx.QueryRow(ctx, sql("SELECT id::text FROM DOCs WHERE id=$1 AND status IN ('READY','PARTIAL','OVERDUE') FOR UPDATE"), a["id"]).Scan(&id); e != nil {
				return e
			}
			if e := execute(sql("INSERT INTO DOC_payments(id_DOC,payment_date,amount,payment_method,reference_number,notes) VALUES(@id::uuid,@date::date,@amount::numeric,@method,@ref,@notes)"))(ctx, tx, a); e != nil {
				return e
			}
			return execute(sql(`WITH paid AS (SELECT sum(amount) total FROM DOC_payments WHERE id_DOC=@id::uuid) UPDATE DOCs d SET status=CASE WHEN amount+tax_amount=total THEN 'PAID' ELSE 'PARTIAL' END,paid_at=CASE WHEN amount+tax_amount=total THEN now() END FROM paid WHERE id=@id::uuid AND amount+tax_amount>=total`))(ctx, tx, a)
		}},
	}})
}
