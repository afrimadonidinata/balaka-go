package web

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"io"
	"net/http"
	"os"
)

type archive []byte

func init() {
	for kind, p := range map[string]string{"transaction": "TRANSACTION_CREATE|TRANSACTION_EDIT", "journal-entry": "JOURNAL_EDIT", "invoice": "INVOICE_EDIT"} {
		registerEndpoint("POST /documents/"+kind+"/{id}", "", p, uploadDocument(kind))
	}
	registerEndpoint("POST /api/transactions/{id}/documents", "transactions:post", "TRANSACTION_CREATE|TRANSACTION_EDIT", uploadDocument("transaction"))
	registerEndpoint("POST /api/tax-filings/{id}/documents", "tax-filings:write", "TAX_CALENDAR_MANAGE", uploadDocument("tax"))
	for path, scope := range map[string]string{"/documents/{id}": "", "/api/documents/{id}": "transactions:post"} {
		registerEndpoint("DELETE "+path, scope, "TRANSACTION_EDIT|JOURNAL_EDIT|INVOICE_EDIT", perform(func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
			roles := a["roles"].([]string)
			a["transaction"], a["journal"], a["invoice"] = security.Can(roles, "TRANSACTION_EDIT"), security.Can(roles, "JOURNAL_EDIT"), security.Can(roles, "INVOICE_EDIT")
			return execute(`UPDATE documents SET deleted_at=now() WHERE id=@id::uuid AND deleted_at IS NULL AND ((@transaction::bool AND id_transaction IS NOT NULL) OR (@journal::bool AND id_journal_entry IS NOT NULL) OR (@invoice::bool AND id_invoice IS NOT NULL))`)(ctx, tx, a)
		}))
	}
	registerEndpoint("POST /settings/export/download", "", "DATA_IMPORT", exportClients)
	registerEndpoint("POST /api/data-import", "data:import", "DATA_IMPORT", perform(importClients))
}
func uploaded(a pgx.NamedArgs) ([]byte, string, error) {
	r := a["request"].(*http.Request)
	f, h, e := r.FormFile("file")
	if e != nil {
		return nil, "", invalid
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, security.MaxLogo+1))
	if e != nil || len(data) > security.MaxLogo || len(data) == 0 {
		return nil, "", invalid
	}
	return data, h.Filename, nil
}
func uploadDocument(kind string) func(context.Context, pgx.Tx, pgx.NamedArgs) (any, error) {
	return func(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) {
		raw, file, e := uploaded(a)
		if e != nil {
			return nil, e
		}
		mime := http.DetectContentType(raw)
		if mime != "application/pdf" && !security.ValidLogo(raw, mime) {
			return nil, invalid
		}
		s := a["server"].(*Server)
		cipher, e := security.EncryptFile(s.cfg.Key, raw)
		if e != nil {
			return nil, e
		}
		root, e := os.OpenRoot(s.cfg.UploadDir)
		if e != nil {
			return nil, e
		}
		defer root.Close()
		name := "proof-" + rand.Text() + ".enc"
		if e = root.WriteFile(name, cipher, 0600); e != nil {
			return nil, e
		}
		a["cleanup"] = func() {
			if dir, err := os.OpenRoot(s.cfg.UploadDir); err == nil {
				defer dir.Close()
				_ = dir.Remove(name)
			}
		}
		var t, j, i any
		switch kind {
		case "transaction":
			t = a["id"]
		case "journal-entry":
			j = a["id"]
		case "invoice":
			i = a["id"]
		}
		var id string
		e = tx.QueryRow(ctx, `INSERT INTO documents(id_transaction,id_journal_entry,id_invoice,filename,original_filename,content_type,file_size,storage_path,checksum_sha256,uploaded_by) VALUES($1,$2,$3,$4,$5,$6,$7,$4,$8,$9) RETURNING id::text`, t, j, i, name, file, mime, len(raw), fmt.Sprintf("%x", sha256.Sum256(raw)), a["actor"]).Scan(&id)
		if e == nil && kind == "tax" {
			e = tx.QueryRow(ctx, "INSERT INTO tax_documents(id_tax_filing,id_document,doc_type) VALUES($1,$2,$3) RETURNING id::text", a["id"], id, a["request"].(*http.Request).PostFormValue("docType")).Scan(&id)
		}
		return createdRow{id}, e
	}
}
func exportClients(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) (any, error) {
	rows, e := tx.Query(ctx, "SELECT code,name,coalesce(email,'') FROM clients ORDER BY code")
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	f, e := z.Create("clients.csv")
	if e != nil {
		return nil, e
	}
	w := csv.NewWriter(f)
	if e = w.Write([]string{"code", "name", "email"}); e != nil {
		return nil, e
	}
	for rows.Next() {
		var code, name, email string
		if e = rows.Scan(&code, &name, &email); e != nil {
			return nil, e
		}
		if e = w.Write([]string{code, name, email}); e != nil {
			return nil, e
		}
	}
	w.Flush()
	if rows.Err() != nil || w.Error() != nil || z.Close() != nil {
		return nil, conflict
	}
	return archive(buf.Bytes()), nil
}
func importClients(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	data, _, e := uploaded(a)
	if e != nil {
		return e
	}
	z, e := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if e != nil || len(z.File) != 1 || z.File[0].Name != "clients.csv" || z.File[0].UncompressedSize64 > security.MaxLogo {
		return invalid
	}
	f, e := z.File[0].Open()
	if e != nil {
		return invalid
	}
	defer f.Close()
	lines, e := csv.NewReader(f).ReadAll()
	if e != nil || len(lines) < 2 || len(lines[0]) != 3 || lines[0][0] != "code" || lines[0][1] != "name" || lines[0][2] != "email" {
		return invalid
	}
	var rows []obj
	for _, line := range lines[1:] {
		rows = append(rows, obj{"code": line[0], "name": line[1], "email": line[2]})
	}
	raw, e := json.Marshal(rows)
	if e != nil {
		return e
	}
	a["data"] = string(raw)
	return importCustomers(ctx, tx, a)
}
