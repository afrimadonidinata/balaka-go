package web

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

var (
	errProjectCodeTaken     = errors.New("project code already exists")
	errProjectClientMissing = errors.New("client not found")
)

// Keep monetary fields exact when decoding JSON into web view models.
const projectColumns = "id,code,name,id_client,description,status,contract_value::text,budget_amount::text,start_date,end_date"

type projectKey struct{ id, code string }

func findProject(ctx context.Context, q queryer, key projectKey) (obj, error) {
	field, value := "code", key.code
	if key.id != "" {
		field, value = "id", key.id
	}
	var p obj
	err := q.QueryRow(ctx, "SELECT row_to_json(p) FROM (SELECT "+projectColumns+" FROM projects WHERE "+field+"=$1) p", value).Scan(&p)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, fmt.Errorf("%w with %s: %s", errProjectMissing, field, value)
	}
	return p, err
}

type projectFilter struct {
	status, client, search string
	limit, offset          int
}

const projectWhere = ` FROM projects WHERE ($1='' OR status=$1)
 AND ($2='' OR id_client=nullif($2,'')::uuid)
 AND ($3='' OR code ILIKE '%'||$3||'%' OR name ILIKE '%'||$3||'%')`

func filteredProjects(ctx context.Context, q queryer, f projectFilter) ([]obj, error) {
	return list(ctx, q, "SELECT "+projectColumns+projectWhere+" ORDER BY code LIMIT nullif($4::int,0) OFFSET $5", f.status, f.client, strings.TrimSpace(f.search), f.limit, f.offset)
}

func countProjects(ctx context.Context, q queryer, f projectFilter) (int, error) {
	var n int
	err := q.QueryRow(ctx, "SELECT count(*)"+projectWhere, f.status, f.client, strings.TrimSpace(f.search)).Scan(&n)
	return n, err
}

func saveProject(ctx context.Context, tx pgx.Tx, id string, p obj) (obj, error) {
	args := []any{p["code"], p["name"], p["id_client"], p["description"], p["contract_value"], p["budget_amount"], p["start_date"], p["end_date"]}
	sql := `INSERT INTO projects(code,name,id_client,description,contract_value,budget_amount,start_date,end_date,status)
 VALUES($1,$2,$3,$4,$5::text::numeric,$6::text::numeric,$7::text::date,$8::text::date,'ACTIVE')`
	if id != "" {
		sql = `UPDATE projects SET code=$1,name=$2,id_client=$3,description=$4,contract_value=$5::text::numeric,
 budget_amount=$6::text::numeric,start_date=$7::text::date,end_date=$8::text::date,updated_at=now() WHERE id=$9`
		args = append(args, id)
	}
	var result obj
	err := tx.QueryRow(ctx, "WITH saved AS ("+sql+" RETURNING "+projectColumns+") SELECT row_to_json(saved) FROM saved", args...).Scan(&result)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, errProjectMissing
	}
	var e *pgconn.PgError
	if errors.As(err, &e) {
		switch e.ConstraintName {
		case "projects_code_key":
			return nil, errProjectCodeTaken
		case "projects_id_client_fkey":
			return nil, errProjectClientMissing
		}
	}
	return result, err
}

func setProjectStatus(ctx context.Context, tx pgx.Tx, id, status string) error {
	switch status {
	case "ACTIVE", "ARCHIVED", "COMPLETED":
	default:
		return errors.New("invalid project status")
	}
	tag, err := tx.Exec(ctx, "UPDATE projects SET status=$2,updated_at=now() WHERE id=$1", id, status)
	if err == nil && tag.RowsAffected() == 0 {
		return errProjectMissing
	}
	return err
}
