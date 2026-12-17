package web

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

func projectDate(raw string) string {
	parts := strings.Fields(billDate(raw))
	if len(parts) != 3 {
		return raw
	}
	return parts[0] + " " + parts[1][:3] + " " + parts[2]
}

func (s *Server) milestoneSection(ctx context.Context, d obj, id string, editable bool) error {
	rows, err := list(ctx, s.db, `SELECT id,name,sequence,status,weight_percent,target_date,actual_date,
 CASE WHEN status='COMPLETED' THEN 'Selesai' WHEN target_date<current_date THEN 'Terlambat'
 WHEN status='IN_PROGRESS' THEN 'Proses' ELSE 'Pending' END badge
 FROM project_milestones WHERE id_project=$1 ORDER BY sequence`, id)
	if err != nil {
		return err
	}
	total, done := 0, 0
	for _, row := range rows {
		weight := int(row["weight_percent"].(float64))
		total += weight
		if row["status"] == "COMPLETED" {
			done += weight
		}
		for _, k := range []string{"target_date", "actual_date"} {
			if v, ok := row[k].(string); ok {
				row[k] = projectDate(v)
			}
		}
	}
	progress := 0
	if total > 0 {
		progress = done * 100 / total
	}
	d["Milestones"], d["EditMilestones"], d["Progress"] = rows, editable, progress
	return nil
}

func milestoneInput(r *http.Request, m *milestone, d obj) bool {
	field := func(k string) string { return strings.TrimSpace(r.PostForm.Get(k)) }
	seq, weight, date := field("sequence"), field("weightPercent"), field("targetDate")
	m.Name, m.Description = field("name"), field("description")
	d["Sequence"], d["Weight"], d["Target"] = seq, weight, date
	if seq == "" {
		if m.ID != "" {
			d["SequenceError"] = "Urutan wajib diisi"
		}
	} else if n, err := strconv.ParseInt(seq, 10, 32); err != nil || n < 1 {
		d["SequenceError"] = "Urutan minimal 1"
	} else {
		m.Sequence = int(n)
	}
	if m.Name == "" {
		d["NameError"] = "Nama milestone wajib diisi"
	} else if utf8.RuneCountInString(m.Name) > 255 {
		d["NameError"] = "Nama milestone maksimal 255 karakter"
	}
	if weight == "" {
		d["WeightError"] = "Bobot wajib diisi"
	} else if n, err := strconv.Atoi(weight); err != nil || n < 0 || n > 100 {
		d["WeightError"] = "Bobot harus antara 0 dan 100"
	} else {
		m.Weight = n
	}
	m.Target = nil
	if date != "" {
		if _, err := time.Parse(time.DateOnly, date); err != nil {
			d["DateError"] = "Tanggal tidak valid"
		} else {
			m.Target = &date
		}
	}
	return d["SequenceError"] == nil && d["NameError"] == nil && d["WeightError"] == nil && d["DateError"] == nil
}

func (s *Server) milestonePage(w http.ResponseWriter, r *http.Request, p obj, route string) {
	ctx := r.Context()
	code, project := p["code"].(string), p["id"].(string)
	id, action, _ := strings.Cut(route, "/")
	create := route == "new"
	if p["status"] != "ACTIVE" {
		s.fail(w, 409)
		return
	}
	m := milestone{Project: project}
	title, msg := "Milestone Baru", "Milestone berhasil ditambahkan"
	if !create {
		if !uuid.MatchString(id) || r.Method == "GET" && action != "edit" {
			s.fail(w, 404)
			return
		}
		var err error
		m, err = findMilestone(ctx, s.db, id)
		if errors.Is(err, errMilestoneMissing) || err == nil && m.Project != project {
			s.fail(w, 404)
			return
		}
		if err != nil {
			s.fail(w, 500)
			return
		}
		title, msg = "Edit Milestone", "Milestone berhasil diperbarui"
	}
	d := obj{"MilestoneForm": true, "Project": p, "Key": id, "New": create}
	if !create {
		d["Sequence"], d["Weight"], d["Target"] = m.Sequence, m.Weight, m.Target
	}
	if r.Method == "POST" && (action != "" || milestoneInput(r, &m, d)) {
		err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
			if action == "" {
				_, err := saveMilestone(ctx, tx, m)
				return err
			}
			var status string
			if err := tx.QueryRow(ctx, "SELECT status FROM projects WHERE id=$1 FOR UPDATE", project).Scan(&status); err != nil {
				return err
			}
			if status != "ACTIVE" {
				return conflict
			}
			if err := tx.QueryRow(ctx, "SELECT status FROM project_milestones WHERE id=$1 AND id_project=$2 FOR UPDATE", id, project).Scan(&status); err != nil {
				return err
			}
			switch action {
			case "start":
				if status != "PENDING" {
					return conflict
				}
				msg = "Milestone dimulai"
				return setMilestoneStatus(ctx, tx, id, "IN_PROGRESS")
			case "complete":
				if status != "IN_PROGRESS" {
					return conflict
				}
				msg = "Milestone selesai"
				return completeMilestone(ctx, tx, id, nil)
			case "reset":
				if status != "COMPLETED" {
					return conflict
				}
				msg = "Milestone direset"
				return setMilestoneStatus(ctx, tx, id, "PENDING")
			case "delete":
				msg = "Milestone berhasil dihapus"
				return deleteMilestone(ctx, tx, id)
			default:
				return errMilestoneMissing
			}
		})
		switch {
		case err == nil:
			s.billingRedirect(w, r, "projects", code, "", msg)
			return
		case errors.Is(err, errSequenceTaken):
			d["SequenceError"] = fmt.Sprintf("Milestone with sequence %d already exists", m.Sequence)
		case errors.Is(err, errWeightLimit):
			d["WeightError"] = "Total bobot milestone melebihi 100%"
		case errors.Is(err, errMilestoneMissing), errors.Is(err, pgx.ErrNoRows):
			s.fail(w, 404)
			return
		default:
			s.fail(w, 409)
			return
		}
	}
	d["V"] = m
	s.accountPage(w, r, title, d, 200)
}
