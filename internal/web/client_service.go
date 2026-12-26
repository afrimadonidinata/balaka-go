package web

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type clientKey struct{ id, code string }

func (k clientKey) columnValue() (string, string) {
	if k.id != "" {
		return "id", k.id
	}
	return "code", k.code
}

var duplicateClient = errors.New("Client code already exists")

const clientColumns = `id,code,name,contact_person "contactPerson",email,phone,address,notes,coalesce(id_type,'TIN') "idType",npwp,nitku,nik,active`

func clientResult(ctx context.Context, q queryer, key clientKey, sql string, args ...any) (obj, error) {
	var client obj
	err := q.QueryRow(ctx, sql, args...).Scan(&client)
	if errors.Is(err, pgx.ErrNoRows) {
		column, value := key.columnValue()
		return nil, fmt.Errorf("Client not found with %s: %s: %w", column, value, err)
	}
	return client, err
}

func findClient(ctx context.Context, q queryer, key clientKey) (obj, error) {
	column, value := key.columnValue()
	return clientResult(ctx, q, key, "SELECT row_to_json(c) FROM (SELECT "+clientColumns+" FROM clients WHERE "+column+"=$1) c", value)
}

// An empty key creates a client. Edits use the original identity even when the code changes.
func saveClient(ctx context.Context, q queryer, key clientKey, v obj) (obj, error) {
	const columns = `(code,name,contact_person,email,phone,address,notes,id_type,npwp,nitku,nik)`
	const values = `(@code,@name,nullif(@contactPerson,''),nullif(@email,''),nullif(@phone,''),nullif(@address,''),nullif(@notes,''),@idType,nullif(@npwp,''),nullif(@nitku,''),nullif(@nik,''))`
	args := pgx.NamedArgs{}
	for _, group := range clientGroups {
		for _, field := range group.Fields {
			args[field.Key], _ = v[field.Key].(string)
		}
	}
	if args["idType"] == "" {
		args["idType"] = "TIN"
	}
	sql := "INSERT INTO clients " + columns + " VALUES " + values
	if column, value := key.columnValue(); value != "" {
		args["original"] = value
		sql = "UPDATE clients SET " + columns + "=" + values + ",updated_at=now() WHERE " + column + "=@original"
	}
	row, err := clientResult(ctx, q, key, "WITH saved AS ("+sql+" RETURNING "+clientColumns+") SELECT row_to_json(saved) FROM saved", args)
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23505" {
		return nil, fmt.Errorf("%w: %s", duplicateClient, args["code"])
	}
	return row, err
}

func setClientActive(ctx context.Context, q queryer, key clientKey, active bool) error {
	column, value := key.columnValue()
	var id string
	err := q.QueryRow(ctx, "UPDATE clients SET active=$1,updated_at=now() WHERE "+column+"=$2 RETURNING id::text", active, value).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("Client not found with %s: %s: %w", column, value, err)
	}
	return err
}

const partyFilter = ` WHERE ($1='' OR active::text=$1) AND
 ($2='' OR strpos(lower(code),lower($2))>0 OR strpos(lower(name),lower($2))>0 OR strpos(lower(contact_person),lower($2))>0)`

func clientPage(ctx context.Context, q queryer, active, search string, offset, size int) ([]obj, int, error) {
	var rows []obj
	var count int
	err := q.QueryRow(ctx, `WITH matches AS (SELECT id,code,name,contact_person,email,active FROM clients`+partyFilter+`)
 SELECT (SELECT count(*) FROM matches),coalesce(json_agg(c),'[]') FROM
 (SELECT * FROM matches ORDER BY name,code LIMIT $3 OFFSET $4) c`, active, strings.TrimSpace(search), size, offset).Scan(&count, &rows)
	return rows, count, err
}

func activeClients(ctx context.Context, q queryer) ([]obj, error) {
	return list(ctx, q, "SELECT id,code,name,active,code||' - '||name label FROM clients WHERE active ORDER BY code")
}

func countActiveClients(ctx context.Context, q queryer) (int, error) {
	var n int
	err := q.QueryRow(ctx, "SELECT count(*) FROM clients WHERE active").Scan(&n)
	return n, err
}
