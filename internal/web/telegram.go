package web

import (
	"crypto/subtle"
	"encoding/json"
	"github.com/afrimadonidinata/balaka-go/internal/security"
	"github.com/jackc/pgx/v5"
	"net/http"
	"regexp"
	"strings"
)

var receiptTotal = regexp.MustCompile(`(?im)^[ \t]*(?:total[ \t]*:?[ \t]*)?rp[. ]*([0-9]{1,3}(?:\.[0-9]{3})+|[0-9]+)(?:,([0-9]{2}))?[ \t]*\r?$`)

func receiptAmount(text string) string {
	matches := receiptTotal.FindAllStringSubmatch(text, -1)
	if len(matches) != 1 {
		return ""
	}
	m := matches[0]
	amount := strings.ReplaceAll(m[1], ".", "")
	if m[2] != "" {
		amount += "." + m[2]
	}
	if len(amount) > 17 || !money.MatchString(amount) || dec(amount).IsZero() {
		return ""
	}
	return amount
}

// Telegram messages create pending drafts only. Attachments are never fetched.
func (s *Server) telegram(w http.ResponseWriter, r *http.Request) {
	if s.cfg.TelegramSecret == "" {
		w.WriteHeader(404)
		return
	}
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	if subtle.ConstantTimeCompare([]byte(r.Header.Get("X-Telegram-Bot-Api-Secret-Token")), []byte(s.cfg.TelegramSecret)) != 1 {
		w.WriteHeader(401)
		return
	}
	var update struct {
		Message struct {
			ID            int64 `json:"message_id"`
			Chat, From    struct{ ID int64 }
			Text, Caption string
		}
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 65536)).Decode(&update) != nil {
		w.WriteHeader(400)
		return
	}
	m := update.Message
	if m.ID <= 0 || m.From.ID <= 0 || m.Chat.ID != m.From.ID {
		w.WriteHeader(400)
		return
	}
	ctx := r.Context()
	var user string
	var roles []string
	e := s.db.QueryRow(ctx, `SELECT u.username,ARRAY(SELECT role FROM user_roles WHERE id_user=u.id) FROM telegram_user_links l JOIN users u ON u.id=l.id_user WHERE l.telegram_user_id=$1 AND l.is_active AND l.linked_at IS NOT NULL AND u.active AND u.deleted_at IS NULL AND NOT u.password_change_required`, m.From.ID).Scan(&user, &roles)
	if e != nil || !security.Can(roles, "TRANSACTION_CREATE") {
		w.WriteHeader(403)
		return
	}
	text := strings.TrimSpace(m.Text + "\n" + m.Caption)
	amount := receiptAmount(text)
	if amount == "" {
		w.WriteHeader(200)
		return
	}
	e = pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		if _, e := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1)", m.Chat.ID); e != nil {
			return e
		}
		_, e := tx.Exec(ctx, `INSERT INTO draft_transactions(source,telegram_chat_id,telegram_message_id,amount,transaction_date,created_by,merchant_name) SELECT 'TELEGRAM',$1::bigint,$2::bigint,$3::text::numeric,current_date,$4,left($5,255) WHERE NOT EXISTS(SELECT FROM draft_transactions WHERE telegram_chat_id=$1 AND telegram_message_id=$2)`, m.Chat.ID, m.ID, amount, user, strings.Split(text, "\n")[0])
		return e
	})
	if e != nil {
		w.WriteHeader(500)
		return
	}
	w.WriteHeader(200)
}
