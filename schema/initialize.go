package schema

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
)

// Initialize is an explicit, one-shot command for a new database.
// Remove the reference default admin inside the same transaction as V001.
func Initialize(ctx context.Context, db *pgx.Conn) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		var occupied bool
		if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT FROM pg_class WHERE relnamespace='public'::regnamespace)").Scan(&occupied); err != nil {
			return err
		}
		if occupied {
			return fmt.Errorf("initialization requires an empty public schema")
		}
		if err := createHistory(ctx, tx); err != nil {
			return err
		}
		files, err := scripts.ReadDir("migration")
		if err != nil {
			return err
		}
		for i, f := range files {
			name := f.Name()
			sql, err := scripts.ReadFile("migration/" + name)
			if err != nil {
				return err
			}
			if err := applyMigration(ctx, tx, i+1, name, sql); err != nil {
				return err
			}
			if i == 0 {
				result, err := tx.Exec(ctx, "DELETE FROM users WHERE id='a0eebc99-9c0b-4ef8-bb6d-6bb9bd380a11' AND username='admin'")
				if err != nil || result.RowsAffected() != 1 {
					return fmt.Errorf("unexpected initial user seed")
				}
			}
		}
		return nil
	})
}

func createHistory(ctx context.Context, tx pgx.Tx) error {
	if _, err := tx.Exec(ctx, `SET LOCAL search_path = public;
 CREATE TABLE flyway_schema_history (
 installed_rank integer PRIMARY KEY,version varchar(50),description varchar(200) NOT NULL,
 type varchar(20) NOT NULL,script varchar(1000) NOT NULL,checksum integer,
 installed_by varchar(100) NOT NULL,installed_on timestamp NOT NULL DEFAULT now(),
 execution_time integer NOT NULL,success boolean NOT NULL);
 CREATE INDEX flyway_schema_history_s_idx ON flyway_schema_history(success)`); err != nil {
		return err
	}
	return nil
}

func applyMigration(ctx context.Context, tx pgx.Tx, rank int, name string, sql []byte) error {
	if _, err := tx.Exec(ctx, string(sql)); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	desc := strings.ReplaceAll(strings.TrimSuffix(name[6:], ".sql"), "_", " ")
	if _, err := tx.Exec(ctx, `INSERT INTO flyway_schema_history(installed_rank,version,description,type,script,checksum,installed_by,execution_time,success)
 VALUES ($1,$2,$3,'SQL',$4,$5,current_user,0,true)`, rank, name[1:4], desc, name, checksum(sql)); err != nil {
		return err
	}
	return nil
}
