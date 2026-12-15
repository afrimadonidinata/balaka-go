package web

import (
	"github.com/jackc/pgx/v5/pgxpool"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestReceiptAmount(t *testing.T) {
	for input, want := range map[string]string{"TOTAL Rp 75.000": "75000", "Rp 1.240,50": "1240.50", "Rp 0": "", "Rp 20.00": "", "Rp 100\nRp 200": "", "Rp -300": ""} {
		if got := receiptAmount(input); got != want {
			t.Errorf("%q got %q want %q", input, got, want)
		}
	}
}
func replayTelegram(t *testing.T, db *pgxpool.Pool) {
	ctx := t.Context()
	s := Server{db: db, cfg: Config{TelegramSecret: "fixture"}}
	send := func(secret, body string, want int) {
		r := httptest.NewRequest("POST", "/api/telegram/webhook", strings.NewReader(body))
		r.Header.Set("X-Telegram-Bot-Api-Secret-Token", secret)
		w := httptest.NewRecorder()
		s.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatalf("webhook received %d expected %d", w.Code, want)
		}
	}
	body := `{"message":{"message_id":41,"chat":{"id":777},"from":{"id":777},"text":"Warung\nTOTAL Rp 75.000"}}`
	send("", body, 401)
	send("invalid", body, 401)
	send("fixture", body, 403)
	if _, e := db.Exec(ctx, "INSERT INTO telegram_user_links(id_user,telegram_user_id,linked_at) SELECT id,777,now() FROM users WHERE username='wizard'"); e != nil {
		t.Fatal(e)
	}
	send("fixture", body, 200)
	send("fixture", body, 200)
	send("fixture", `{"message":{"message_id":42,"chat":{"id":777},"from":{"id":777},"photo":[{}],"caption":"Rp 5.000"}}`, 200)
	send("fixture", `{"message":{"message_id":43,"chat":{"id":777},"from":{"id":777},"document":{},"caption":"Rp 1.000"}}`, 200)
	var valid bool
	if e := db.QueryRow(ctx, "SELECT count(*)=3 AND sum(amount)=81000 FROM draft_transactions WHERE source='TELEGRAM' AND status='PENDING' AND telegram_chat_id=777").Scan(&valid); e != nil || !valid {
		t.Fatal("telegram drafts", e)
	}
}
