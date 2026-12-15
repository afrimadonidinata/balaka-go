package web

import (
	"context"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
)

func merchantMatches(kind, pattern, name string) bool {
	if name == "" || pattern == "" {
		return false
	}
	switch kind {
	case "EXACT":
		return strings.EqualFold(name, pattern)
	case "CONTAINS":
		return strings.Contains(strings.ToLower(name), strings.ToLower(pattern))
	case "REGEX":
		ok, err := regexp.MatchString("(?i)"+pattern, name)
		return err == nil && ok
	}
	return false
}

// Suggest only active, current templates. The draft still requires approval.
func suggestMerchant(ctx context.Context, tx pgx.Tx, name string) (string, error) {
	rows, err := tx.Query(ctx, `SELECT m.id::text,m.match_type,m.merchant_pattern FROM merchant_mappings m JOIN journal_templates t ON t.id=m.id_template WHERE t.active AND t.is_current_version AND t.deleted_at IS NULL ORDER BY CASE match_type WHEN 'EXACT' THEN 1 WHEN 'CONTAINS' THEN 2 ELSE 3 END,length(merchant_pattern) DESC,m.id`)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	for rows.Next() {
		var id, kind, pattern string
		if err := rows.Scan(&id, &kind, &pattern); err != nil {
			return "", err
		}
		if merchantMatches(kind, pattern, name) {
			return id, nil
		}
	}
	return "", rows.Err()
}
