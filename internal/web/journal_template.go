package web

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

type journalTemplateLine struct {
	Order       int    `json:"lineOrder"`
	Code        string `json:"accountCode"`
	Account     string `json:"accountId"`
	Hint        string `json:"accountHint"`
	Position    string `json:"position"`
	Formula     string `json:"formula"`
	Description string `json:"description"`
}
type journalTemplate struct {
	ID          string                `json:"id"`
	Name        string                `json:"templateName"`
	Category    string                `json:"category"`
	Flow        string                `json:"cashFlowCategory"`
	Kind        string                `json:"templateType"`
	Description string                `json:"description"`
	System      bool                  `json:"isSystem"`
	Active      bool                  `json:"active"`
	Version     int                   `json:"version"`
	Uses        int                   `json:"usageCount"`
	LastUsed    *time.Time            `json:"lastUsedAt"`
	Lines       []journalTemplateLine `json:"lines"`
	Tags        []string              `json:"tagNames"`
}

type templateFilter struct {
	Category, Search, Tag string
	MostUsed, Recent      bool
	Limit, Offset         int
}

const templateColumns = `SELECT t.id::text,t.template_name,t.category,t.cash_flow_category,t.template_type,coalesce(t.description,''),
 t.is_system,t.active,t.version,t.usage_count,t.last_used_at,
 coalesce((SELECT json_agg(json_build_object('lineOrder',l.line_order,'accountCode',(SELECT account_code FROM chart_of_accounts WHERE id=l.id_account),'accountId',l.id_account,'accountHint',l.account_hint,
 'Position',l.position,'Formula',l.formula,'Description',l.description) ORDER BY l.line_order,l.id)
 FROM journal_template_lines l WHERE l.id_journal_template=t.id AND l.deleted_at IS NULL),'[]'),
 ARRAY(SELECT tag FROM journal_template_tags WHERE id_journal_template=t.id ORDER BY tag)::text[]
 FROM journal_templates t`

const templateSelect = templateColumns + ` WHERE t.deleted_at IS NULL`

func findTemplate(ctx context.Context, tx pgx.Tx, id string) (journalTemplate, error) {
	rows, err := tx.Query(ctx, templateSelect+" AND t.id=$1", id)
	if err != nil {
		return journalTemplate{}, err
	}
	item, err := pgx.CollectOneRow(rows, pgx.RowToStructByPos[journalTemplate])
	if errors.Is(err, pgx.ErrNoRows) {
		return item, fmt.Errorf("Template not found: %w", err)
	}
	return item, err
}

func listTemplates(ctx context.Context, tx pgx.Tx, f templateFilter) ([]journalTemplate, error) {
	sql := templateSelect + ` AND t.active AND t.is_current_version AND ($1='' OR t.category=$1)
 AND ($2='' OR t.template_name ILIKE '%'||$2||'%' OR t.description ILIKE '%'||$2||'%')
 AND ($3='' OR EXISTS(SELECT FROM journal_template_tags WHERE id_journal_template=t.id AND tag=$3))`
	switch {
	case f.Recent:
		sql += " AND t.last_used_at IS NOT NULL ORDER BY t.last_used_at DESC,"
	case f.MostUsed:
		sql += " ORDER BY t.usage_count DESC,"
	default:
		sql += " ORDER BY"
	}
	rows, err := tx.Query(ctx, sql+" t.template_name,t.id LIMIT nullif($4::int,0) OFFSET $5", f.Category, f.Search, strings.ToLower(strings.TrimSpace(f.Tag)), f.Limit, f.Offset)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[journalTemplate])
}

func validateTemplateLines(lines []journalTemplateLine) error {
	if len(lines) < 2 {
		return errors.New("Template must have at least 2 lines")
	}
	debit, credit := false, false
	hints := map[string]bool{}
	for i, l := range lines {
		switch l.Position {
		case "DEBIT":
			debit = true
		case "CREDIT":
			credit = true
		default:
			return invalid
		}
		if err := validateFormula(l.Formula); err != nil {
			return fmt.Errorf("Invalid formula on line %d: %w", i+1, err)
		}
		if l.Account == "" && strings.TrimSpace(l.Hint) == "" {
			return fmt.Errorf("Line %d has no account and no accountHint", i+1)
		}
		if l.Hint != "" {
			if hints[l.Hint] {
				return fmt.Errorf("Duplicate accountHint %q on line %d", l.Hint, i+1)
			}
			hints[l.Hint] = true
		}
	}
	if !debit || !credit {
		return errors.New("Template must have at least one debit and one credit line")
	}
	return nil
}

func lockEditableTemplate(ctx context.Context, tx pgx.Tx, id, action string) error {
	var system, current bool
	if err := tx.QueryRow(ctx, "SELECT is_system,is_current_version FROM journal_templates WHERE id=$1 AND deleted_at IS NULL FOR UPDATE", id).Scan(&system, &current); err != nil {
		return err
	}
	if system {
		return fmt.Errorf("Cannot %s system template", action)
	}
	if !current {
		return conflict
	}
	return nil
}

// The caller owns the transaction. Keep historical lines intact once a
// transaction references them, including its account slot mappings.
func saveTemplate(ctx context.Context, tx pgx.Tx, id string, v journalTemplate) (journalTemplate, error) {
	var empty journalTemplate
	if id != "" {
		if err := lockEditableTemplate(ctx, tx, id, "modify"); err != nil {
			return empty, err
		}
	}
	if err := validateTemplateLines(v.Lines); err != nil {
		return empty, err
	}
	args := []any{v.Name, v.Category, v.Flow, v.Kind, v.Description}
	var err error
	if id == "" {
		err = tx.QueryRow(ctx, `INSERT INTO journal_templates(id,template_name,category,cash_flow_category,template_type,description)
 VALUES(gen_random_uuid(),$1,$2,$3,$4,$5) RETURNING id::text`, args...).Scan(&id)
	} else {
		var used bool
		if err = tx.QueryRow(ctx, "SELECT EXISTS(SELECT FROM transactions WHERE id_journal_template=$1)", id).Scan(&used); err != nil {
			return empty, err
		}
		args = append(args, id)
		if used {
			old := id
			if _, err = tx.Exec(ctx, "UPDATE journal_templates SET is_current_version=false,updated_at=now() WHERE id=$1", old); err != nil {
				return empty, err
			}
			err = tx.QueryRow(ctx, `INSERT INTO journal_templates(id,template_name,category,cash_flow_category,template_type,description,
 version,id_original_template,usage_count,last_used_at,semantic_description,keywords,example_merchants,typical_amount_min,typical_amount_max,merchant_patterns)
 SELECT gen_random_uuid(),$1,$2,$3,$4,$5,version+1,coalesce(id_original_template,id),usage_count,last_used_at,
 semantic_description,keywords,example_merchants,typical_amount_min,typical_amount_max,merchant_patterns FROM journal_templates WHERE id=$6 RETURNING id::text`, args...).Scan(&id)
			if err == nil {
				_, err = tx.Exec(ctx, `INSERT INTO journal_template_tags(id,id_journal_template,tag)
 SELECT gen_random_uuid(),$1,tag FROM journal_template_tags WHERE id_journal_template=$2`, id, old)
			}
		} else {
			_, err = tx.Exec(ctx, `UPDATE journal_templates SET template_name=$1,category=$2,cash_flow_category=$3,template_type=$4,
 description=$5,version=version+1,updated_at=now() WHERE id=$6`, args...)
			if err == nil {
				_, err = tx.Exec(ctx, "DELETE FROM journal_template_lines WHERE id_journal_template=$1", id)
			}
		}
	}
	if err != nil {
		return empty, err
	}
	for i, l := range v.Lines {
		_, err = tx.Exec(ctx, `INSERT INTO journal_template_lines(id,id_journal_template,id_account,account_hint,position,formula,line_order,description)
 VALUES(gen_random_uuid(),$1,nullif($2,'')::uuid,nullif($3,''),$4,$5,$6,$7)`, id, l.Account, l.Hint, l.Position, l.Formula, i+1, l.Description)
		if err != nil {
			return empty, err
		}
	}
	return findTemplate(ctx, tx, id)
}

func duplicateTemplate(ctx context.Context, tx pgx.Tx, id, name string) (journalTemplate, error) {
	v, err := findTemplate(ctx, tx, id)
	if err != nil {
		return journalTemplate{}, err
	}
	v.Name = name
	return saveTemplate(ctx, tx, "", v)
}

func recordTemplateUsage(ctx context.Context, tx pgx.Tx, id string) error {
	tag, err := tx.Exec(ctx, "UPDATE journal_templates SET usage_count=usage_count+1,last_used_at=clock_timestamp() WHERE id=$1 AND deleted_at IS NULL", id)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func setTemplateActive(ctx context.Context, tx pgx.Tx, id string, active bool) error {
	if !active {
		if err := lockEditableTemplate(ctx, tx, id, "deactivate"); err != nil {
			return err
		}
	}
	tag, err := tx.Exec(ctx, "UPDATE journal_templates SET active=$2,updated_at=now() WHERE id=$1 AND is_current_version AND deleted_at IS NULL", id, active)
	if err == nil && tag.RowsAffected() == 0 {
		return pgx.ErrNoRows
	}
	return err
}

func deleteTemplate(ctx context.Context, tx pgx.Tx, id string) error {
	if err := lockEditableTemplate(ctx, tx, id, "delete"); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, "DELETE FROM journal_templates WHERE id=$1", id)
	return err
}

func changeTemplateTag(ctx context.Context, tx pgx.Tx, id, tag string, add bool) error {
	tag = strings.ToLower(strings.TrimSpace(tag))
	if tag == "" {
		return invalid
	}
	if !add {
		_, err := tx.Exec(ctx, "DELETE FROM journal_template_tags WHERE id_journal_template=$1 AND tag=$2", id, tag)
		return err
	}
	result, err := tx.Exec(ctx, "INSERT INTO journal_template_tags(id,id_journal_template,tag) VALUES(gen_random_uuid(),$1,$2) ON CONFLICT DO NOTHING", id, tag)
	if err == nil && result.RowsAffected() == 0 {
		return errors.New("Tag already exists on this template")
	}
	return err
}

func templateTags(ctx context.Context, tx pgx.Tx, search string) ([]string, error) {
	var tags []string
	err := tx.QueryRow(ctx, `SELECT ARRAY(SELECT DISTINCT tag FROM journal_template_tags WHERE tag ILIKE '%'||$1::text||'%' ORDER BY tag)::text[]`, search).Scan(&tags)
	return tags, err
}
