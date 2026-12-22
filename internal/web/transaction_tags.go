package web

import (
	"context"

	"github.com/jackc/pgx/v5"
)

const availableTags = ` FROM tags a JOIN tag_types g ON g.id=a.id_tag_type
 WHERE g.active AND g.deleted_at IS NULL AND a.active AND a.deleted_at IS NULL`

func tagGroups(ctx context.Context, db queryer, id string) ([]obj, error) {
	return list(ctx, db, `SELECT g.name,json_agg(json_build_object('id',a.id,'name',a.name,
 'selected',EXISTS(SELECT FROM transaction_tags WHERE id_tag=a.id AND id_transaction=nullif($1,'')::uuid))
 ORDER BY a.name,a.id) options`+availableTags+` GROUP BY g.id ORDER BY g.name,g.id`, id)
}

func replaceDraftTags(ctx context.Context, tx pgx.Tx, id string, ids []string) error {
	if ids == nil {
		return nil
	}
	// Keep historical labels that are no longer offered in the editor.
	if _, err := tx.Exec(ctx, `DELETE FROM transaction_tags WHERE id_transaction=$1 AND id_tag IN (SELECT a.id`+availableTags+`)`, id); err != nil {
		return err
	}
	result, err := tx.Exec(ctx, `INSERT INTO transaction_tags(id_transaction,id_tag) SELECT $1,a.id`+availableTags+` AND a.id=ANY($2::text[]::uuid[]) FOR SHARE OF a,g`, id, ids)
	if err != nil {
		return err
	}
	if result.RowsAffected() != int64(len(ids)) {
		return invalid
	}
	return nil
}
