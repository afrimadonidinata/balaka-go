package web

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type templatePreferences struct {
	tx     pgx.Tx
	userID string
}

func preferencesFor(ctx context.Context, tx pgx.Tx, username string) (templatePreferences, error) {
	p := templatePreferences{tx: tx}
	err := tx.QueryRow(ctx, "SELECT id::text FROM users WHERE username=$1 AND deleted_at IS NULL", username).Scan(&p.userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return p, fmt.Errorf("User not found: %s: %w", username, err)
	}
	return p, err
}

type templatePreference struct {
	Favorite bool
	Uses     int
	LastUsed *time.Time
}

func (p templatePreferences) get(ctx context.Context, id string) (*templatePreference, error) {
	var v templatePreference
	err := p.tx.QueryRow(ctx, `SELECT is_favorite,use_count,last_used_at FROM user_template_preferences
 WHERE id_user=$1 AND id_journal_template=$2`, p.userID, id).Scan(&v.Favorite, &v.Uses, &v.LastUsed)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &v, nil
}

// Toggle and increment independently so concurrent requests never overwrite each other's changes.
func (p templatePreferences) toggle(ctx context.Context, id string) (bool, error) {
	var favorite bool
	err := p.tx.QueryRow(ctx, `INSERT INTO user_template_preferences AS p(id,id_user,id_journal_template,is_favorite)
 SELECT gen_random_uuid(),$1,id,true FROM journal_templates WHERE id=$2 AND deleted_at IS NULL
 ON CONFLICT(id_user,id_journal_template) DO UPDATE SET is_favorite=NOT p.is_favorite,updated_at=now()
 RETURNING is_favorite`, p.userID, id).Scan(&favorite)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, fmt.Errorf("Template not found: %s: %w", id, err)
	}
	return favorite, err
}

func (p templatePreferences) recordUsage(ctx context.Context, id string) error {
	result, err := p.tx.Exec(ctx, `INSERT INTO user_template_preferences AS p(id,id_user,id_journal_template,last_used_at,use_count)
 SELECT gen_random_uuid(),$1,id,clock_timestamp(),1 FROM journal_templates WHERE id=$2 AND deleted_at IS NULL
 ON CONFLICT(id_user,id_journal_template) DO UPDATE SET use_count=p.use_count+1,last_used_at=clock_timestamp(),updated_at=now()`, p.userID, id)
	if err == nil && result.RowsAffected() == 0 {
		return fmt.Errorf("Template not found: %s: %w", id, pgx.ErrNoRows)
	}
	return err
}

func (p templatePreferences) favoriteIDs(ctx context.Context) (map[string]bool, error) {
	var ids []string
	err := p.tx.QueryRow(ctx, `SELECT ARRAY(SELECT id_journal_template::text FROM user_template_preferences WHERE id_user=$1 AND is_favorite)`, p.userID).Scan(&ids)
	stars := make(map[string]bool, len(ids))
	for _, id := range ids {
		stars[id] = true
	}
	return stars, err
}

func (p templatePreferences) templates(ctx context.Context, group string, limit int) ([]journalTemplate, error) {
	var order string
	switch group {
	case "favorites":
		order = "p.is_favorite ORDER BY t.template_name"
	case "recent":
		order = "p.last_used_at IS NOT NULL ORDER BY p.last_used_at DESC"
	case "most":
		order = "p.use_count>0 ORDER BY p.use_count DESC"
	default:
		return nil, invalid
	}
	rows, err := p.tx.Query(ctx, templateColumns+` JOIN user_template_preferences p ON t.id=p.id_journal_template
 WHERE t.deleted_at IS NULL AND t.active AND p.id_user=$1 AND `+order+",t.id LIMIT nullif($2::int,0)", p.userID, limit)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[journalTemplate])
}
