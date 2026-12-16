package web

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"regexp"
	"strings"

	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
)

const postedChoices = "SELECT id,transaction_number||' · '||description label FROM transactions WHERE status='POSTED' AND deleted_at IS NULL ORDER BY transaction_number DESC"

func init() {
	choices["posted"] = postedChoices
	choices["question"] = "SELECT id,title label FROM decision_requests WHERE status='OPEN' AND visibility='CONSULTANT' AND request_type='FREE_TEXT' AND subject_type='TRANSACTION' AND deleted_at IS NULL"
	operations = append(operations, operation{"exchange", "Pertukaran pelanggan", "CLIENT_VIEW", "SELECT code title,name detail FROM clients ORDER BY code", []action{
		{"import", "Impor pelanggan", "DATA_IMPORT CLIENT_CREATE", "data:JSON:memo", importCustomers},
	}}, operation{"evidence", "Dokumen bukti", "EVIDENCE_VIEW", `SELECT d.id,original_filename title,transaction_number detail,evidence_type state FROM documents d JOIN transactions t ON t.id=d.id_transaction WHERE d.deleted_at IS NULL AND t.deleted_at IS NULL AND storage_path LIKE 'proof-%' ORDER BY uploaded_at DESC`, nil},
		operation{"decisions", "Keputusan konsultan", "DECISION_VIEW", `SELECT title,subject_label||' · '||context||coalesce(' · '||answer_text,'') detail,status state FROM decision_requests WHERE visibility='CONSULTANT' AND deleted_at IS NULL AND request_type='FREE_TEXT' AND subject_type='TRANSACTION' ORDER BY created_at DESC`, []action{
			{"ask", "Minta keputusan", "DECISION_MANAGE", "id:Transaksi:posted title:Judul context:Pertanyaan:memo", execute(`WITH q AS (INSERT INTO decision_requests(id,request_type,subject_type,subject_id,subject_label,subject_fingerprint,title,context,context_links,visibility,allow_typed_value,status,created_at,updated_at,created_by)
SELECT gen_random_uuid(),'FREE_TEXT','TRANSACTION',id,transaction_number,row_version::text,@title,@context,'[]','CONSULTANT',false,'OPEN',now(),now(),@actor FROM transactions WHERE id=@id::uuid AND status='POSTED' AND deleted_at IS NULL RETURNING id)
INSERT INTO decision_request_events(id,id_request,event_type,created_by,created_at) SELECT gen_random_uuid(),id,'CREATED',@actor,now() FROM q`)},
			{"answer", "Jawab", "DECISION_ANSWER", "id:Permintaan:question text:Jawaban:memo", execute(`WITH q AS (UPDATE decision_requests d SET answer_kind='TEXT',answer_text=@text,answered_by=@actor,answered_at=now(),updated_at=now(),status='ANSWERED',row_version=d.row_version+1 FROM transactions t WHERE d.id=@id::uuid AND d.status='OPEN' AND d.visibility='CONSULTANT' AND d.request_type='FREE_TEXT' AND d.subject_type='TRANSACTION' AND d.deleted_at IS NULL AND t.id=d.subject_id AND t.row_version::text=d.subject_fingerprint AND t.deleted_at IS NULL AND t.status='POSTED' RETURNING d.id)
INSERT INTO decision_request_events(id,id_request,event_type,content,created_by,created_at) SELECT gen_random_uuid(),id,'ANSWERED',@text,@actor,now() FROM q`)},
		}})
}

func importCustomers(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	var rows []struct{ Code, Name, Email string }
	d := json.NewDecoder(strings.NewReader(value(a, "data")))
	d.DisallowUnknownFields()
	if d.Decode(&rows) != nil || len(rows) == 0 || d.Decode(new(any)) != io.EOF {
		return conflict
	}
	for _, c := range rows {
		if strings.TrimSpace(c.Code) == "" || strings.TrimSpace(c.Name) == "" {
			return conflict
		}
		tag, e := tx.Exec(ctx, `INSERT INTO clients(code,name,email) VALUES($1,$2,nullif($3,'')) ON CONFLICT(code) DO UPDATE SET name=excluded.name WHERE clients.name=excluded.name AND coalesce(clients.email,'')=coalesce(excluded.email,'')`, c.Code, c.Name, c.Email)
		if e != nil || tag.RowsAffected() != 1 {
			return conflict
		}
	}
	return nil
}

var proofName = regexp.MustCompile(`^proof-[A-Z2-7]{26}[.]enc$`)

func (s *Server) exchangeFiles(w http.ResponseWriter, r *http.Request, user string, roles []string) {
	ctx := r.Context()
	if r.URL.Path == "/exchange/customers.json" {
		if !security.Can(roles, "CLIENT_VIEW") || !security.Can(roles, "REPORT_EXPORT") {
			s.fail(w, 403)
			return
		}
		rows, e := list(ctx, s.db, "SELECT code,name,coalesce(email,'') email FROM clients ORDER BY code")
		if e != nil {
			s.fail(w, 500)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Content-Disposition", security.Attachment("customers.json"))
		_ = json.NewEncoder(w).Encode(rows)
		return
	}
	if !security.Can(roles, "EVIDENCE_VIEW") || r.Method == "POST" && !security.Can(roles, "EVIDENCE_MANAGE") {
		s.fail(w, 403)
		return
	}
	root, e := os.OpenRoot(s.cfg.UploadDir)
	if e != nil {
		s.fail(w, 404)
		return
	}
	defer root.Close()
	if r.Method == "GET" {
		var path, hash string
		if s.db.QueryRow(ctx, `SELECT storage_path,checksum_sha256 FROM documents d JOIN transactions t ON t.id=d.id_transaction WHERE d.id=$1 AND d.deleted_at IS NULL AND t.deleted_at IS NULL`, r.URL.Query().Get("id")).Scan(&path, &hash) != nil || !proofName.MatchString(path) {
			s.fail(w, 404)
			return
		}
		raw, e := root.ReadFile(path)
		if e != nil {
			s.fail(w, 404)
			return
		}
		data, e := security.DecryptFile(s.cfg.Key, raw)
		if e != nil || fmt.Sprintf("%x", sha256.Sum256(data)) != hash {
			s.fail(w, 500)
			return
		}
		mime := http.DetectContentType(data)
		w.Header().Set("Content-Type", mime)
		filename := "proof.png"
		if mime == "image/jpeg" {
			filename = "proof.jpg"
		}
		w.Header().Set("Content-Disposition", security.Attachment(filename))
		_, _ = w.Write(data)
		return
	}
	f, h, e := r.FormFile("proof")
	if e != nil {
		s.fail(w, 400)
		return
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, security.MaxLogo+1))
	if e != nil || !security.ValidLogo(data, h.Header.Get("Content-Type")) {
		s.fail(w, 400)
		return
	}
	cipher, e := security.EncryptFile(s.cfg.Key, data)
	name := "proof-" + rand.Text() + ".enc"
	if e != nil || root.WriteFile(name, cipher, 0600) != nil {
		s.fail(w, 500)
		return
	}
	tag, e := s.db.Exec(ctx, `INSERT INTO documents(id_transaction,filename,original_filename,content_type,file_size,storage_path,checksum_sha256,uploaded_by,evidence_type)
SELECT id,$2,$3,$4,$5,$2,$6,$7,$8::text FROM transactions WHERE id=$1 AND status='POSTED' AND deleted_at IS NULL AND $8::text IN ('PROOF_OF_PAYMENT','INVOICE','BUPOT','CONTRACT')`, r.PostForm.Get("id"), name, h.Filename, http.DetectContentType(data), len(data), fmt.Sprintf("%x", sha256.Sum256(data)), user, r.PostForm.Get("kind"))
	if e != nil || tag.RowsAffected() != 1 {
		_ = root.Remove(name)
		s.fail(w, 409)
		return
	}
	redirect(w, r, "/evidence?saved=1")
}
