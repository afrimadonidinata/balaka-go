package web

import (
	"context"
	"errors"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type milestone struct {
	ID, Project, Name, Description, Status string
	Sequence, Weight                       int
	Target, Actual                         *string
}

var (
	errMilestoneMissing = errors.New("milestone not found")
	errProjectMissing   = errors.New("project not found")
	errWeightLimit      = errors.New("invalid milestone weight")
	errSequenceTaken    = errors.New("milestone sequence already exists")
)

const milestoneFields = "id::text, id_project::text, name, coalesce(description,''), status, sequence, weight_percent, target_date::text, actual_date::text"

func readMilestone(row pgx.Row) (milestone, error) {
	var m milestone
	err := row.Scan(&m.ID, &m.Project, &m.Name, &m.Description, &m.Status, &m.Sequence, &m.Weight, &m.Target, &m.Actual)
	if errors.Is(err, pgx.ErrNoRows) {
		return m, errMilestoneMissing
	}
	var e *pgconn.PgError
	if errors.As(err, &e) && e.Code == "23505" && e.ConstraintName == "project_milestones_id_project_sequence_key" {
		return m, errSequenceTaken
	}
	return m, err
}

func findMilestone(ctx context.Context, tx queryer, id string) (milestone, error) {
	return readMilestone(tx.QueryRow(ctx, "SELECT "+milestoneFields+" FROM project_milestones WHERE id=$1", id))
}

func projectMilestones(ctx context.Context, tx pgx.Tx, project, status string) ([]milestone, error) {
	rows, err := tx.Query(ctx, "SELECT "+milestoneFields+" FROM project_milestones WHERE id_project=$1 AND ($2='' OR status=$2) ORDER BY sequence", project, status)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[milestone])
}

func milestoneTotals(ctx context.Context, tx pgx.Tx, project, status string) (count, weight int, err error) {
	err = tx.QueryRow(ctx, "SELECT count(*) FILTER (WHERE status=$2),coalesce(sum(weight_percent),0) FROM project_milestones WHERE id_project=$1", project, status).Scan(&count, &weight)
	return
}

// Serialize weight checks and sequence allocation on the parent project.
func saveMilestone(ctx context.Context, tx pgx.Tx, m milestone) (milestone, error) {
	if m.ID != "" {
		old, err := findMilestone(ctx, tx, m.ID)
		if err != nil {
			return milestone{}, err
		}
		m.Project = old.Project
	}
	var locked string
	err := tx.QueryRow(ctx, "SELECT id::text FROM projects WHERE id=$1 AND status='ACTIVE' FOR UPDATE", m.Project).Scan(&locked)
	if errors.Is(err, pgx.ErrNoRows) {
		return milestone{}, errProjectMissing
	}
	if err != nil {
		return milestone{}, err
	}
	var total, next int
	err = tx.QueryRow(ctx, `SELECT coalesce(sum(weight_percent) FILTER (WHERE id::text<>$2),0),coalesce(max(sequence),0)+1 FROM project_milestones WHERE id_project=$1`, m.Project, m.ID).Scan(&total, &next)
	if err != nil {
		return milestone{}, err
	}
	if m.Weight < 0 || m.Weight > 100-total {
		return milestone{}, errWeightLimit
	}
	if m.ID == "" {
		if m.Sequence == 0 {
			m.Sequence = next
		}
		return readMilestone(tx.QueryRow(ctx, `INSERT INTO project_milestones(id_project,sequence,name,description,weight_percent,target_date)
 VALUES($1,$2,$3,$4,$5,$6::text::date) RETURNING `+milestoneFields, m.Project, m.Sequence, m.Name, m.Description, m.Weight, m.Target))
	}
	return readMilestone(tx.QueryRow(ctx, `UPDATE project_milestones SET sequence=$2,name=$3,description=$4,weight_percent=$5,target_date=$6::text::date,updated_at=now()
 WHERE id=$1 RETURNING `+milestoneFields, m.ID, m.Sequence, m.Name, m.Description, m.Weight, m.Target))
}

func setMilestoneStatus(ctx context.Context, tx pgx.Tx, id, status string) error {
	switch status {
	case "PENDING", "IN_PROGRESS", "COMPLETED":
	default:
		return errors.New("invalid milestone status")
	}
	_, err := readMilestone(tx.QueryRow(ctx, `UPDATE project_milestones SET status=$2::text,actual_date=CASE WHEN $2::text='COMPLETED' THEN current_date END,updated_at=now() WHERE id=$1 RETURNING `+milestoneFields, id, status))
	return err
}

// Form submissions specify a date. Service callers can use today's date.
func completeMilestone(ctx context.Context, tx pgx.Tx, id string, date *string) error {
	_, err := readMilestone(tx.QueryRow(ctx, `UPDATE project_milestones SET status='COMPLETED',actual_date=coalesce($2::text::date,current_date),updated_at=now()
 WHERE id=$1 AND (status='PENDING' OR ($2::text IS NULL AND status='IN_PROGRESS')) RETURNING `+milestoneFields, id, date))
	return err
}

func deleteMilestone(ctx context.Context, tx pgx.Tx, id string) error {
	tag, err := tx.Exec(ctx, "DELETE FROM project_milestones WHERE id=$1", id)
	if err == nil && tag.RowsAffected() == 0 {
		return errMilestoneMissing
	}
	return err
}

func addMilestone(ctx context.Context, tx pgx.Tx, a pgx.NamedArgs) error {
	weight, err := strconv.Atoi(a["weight"].(string))
	if err != nil {
		return err
	}
	date := a["date"].(string)
	_, err = saveMilestone(ctx, tx, milestone{Project: a["project"].(string), Name: a["name"].(string), Weight: weight, Target: &date})
	return err
}
