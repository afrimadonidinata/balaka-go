// Package schema upgrades existing Balaka databases with verified Flyway history.
package schema

import (
	"bytes"
	"context"
	"embed"
	"fmt"
	"hash/crc32"
	"strings"

	"github.com/jackc/pgx/v5"
)

//go:embed migration/V*.sql
var scripts embed.FS

// Flyway computes a signed CRC32 over UTF-8 lines without line terminators.
func checksum(sql []byte) int32 {
	data := bytes.TrimPrefix(sql, []byte{0xef, 0xbb, 0xbf})
	data = bytes.ReplaceAll(data, []byte("\r"), nil)
	return int32(crc32.ChecksumIEEE(bytes.ReplaceAll(data, []byte("\n"), nil)))
}

// UpgradeExisting accepts only the reference V028 or V029 history in public.
// Never infer a baseline from existing tables or repair history automatically.
func UpgradeExisting(ctx context.Context, db *pgx.Conn) error {
	return pgx.BeginFunc(ctx, db, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SET LOCAL search_path = public; LOCK TABLE public.flyway_schema_history IN EXCLUSIVE MODE"); err != nil {
			return err
		}
		files, err := scripts.ReadDir("migration")
		if err != nil {
			return err
		}
		if len(files) != 27 || files[26].Name() != "V029__decision_requests.sql" {
			return fmt.Errorf("unexpected migration inventory")
		}
		rows, err := tx.Query(ctx, "SELECT installed_rank, version, description, type, script, checksum, success FROM public.flyway_schema_history ORDER BY installed_rank")
		if err != nil {
			return err
		}
		defer rows.Close()
		count := 0
		for rows.Next() {
			var rank int
			var version, description, kind, script string
			var sum int32
			var success bool
			if err := rows.Scan(&rank, &version, &description, &kind, &script, &sum, &success); err != nil {
				return err
			}
			if count >= len(files) || rank != count+1 || files[count].Name() != script || !success || kind != "SQL" {
				return fmt.Errorf("unexpected Flyway history at rank %d", rank)
			}
			data, err := scripts.ReadFile("migration/" + script)
			if err != nil {
				return err
			}
			if version != script[1:4] || description != strings.ReplaceAll(strings.TrimSuffix(script[6:], ".sql"), "_", " ") || sum != checksum(data) {
				return fmt.Errorf("Flyway metadata mismatch for %s", script)
			}
			count++
		}
		if err := rows.Err(); err != nil {
			return err
		}
		if count == len(files) {
			return nil
		}
		if count != 26 {
			return fmt.Errorf("expected V028 or V029, found %d migrations", count)
		}
		name := files[count].Name()
		sql, err := scripts.ReadFile("migration/" + name)
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		_, err = tx.Exec(ctx, `INSERT INTO public.flyway_schema_history
 (installed_rank,version,description,type,script,checksum,installed_by,execution_time,success)
 VALUES (27,'029','decision requests','SQL',$1,$2,current_user,
 (extract(epoch FROM clock_timestamp()-transaction_timestamp())*1000)::integer,true)`, name, checksum(sql))
		return err
	})
}
