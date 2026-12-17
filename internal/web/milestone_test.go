package web

import (
	"context"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"testing"
)

type milestoneFixture struct {
	*testing.T
	ctx            context.Context
	tx             pgx.Tx
	project, today string
}

func (f milestoneFixture) check(err error) {
	f.Helper()
	if err != nil {
		f.Fatal(err)
	}
}
func (f milestoneFixture) create(seq int) milestone {
	f.Helper()
	date := "2027-05-15"
	m, err := saveMilestone(f.ctx, f.tx, milestone{Project: f.project, Name: "Design", Weight: 10, Sequence: seq, Target: &date})
	f.check(err)
	if m.ID == "" || m.Status != "PENDING" || m.Project != f.project || m.Target == nil || *m.Target != date {
		f.Fatalf("created %+v", m)
	}
	return m
}
func (f milestoneFixture) get(id string) milestone {
	f.Helper()
	m, err := findMilestone(f.ctx, f.tx, id)
	f.check(err)
	return m
}

func checkMilestones(t *testing.T, db *pgxpool.Pool) {
	const missing = "00000000-0000-0000-0000-000000000000"
	run := func(name string, test func(milestoneFixture)) {
		t.Run(name, func(t *testing.T) {
			ctx := t.Context()
			tx, err := db.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(context.Background())
			f := milestoneFixture{T: t, ctx: ctx, tx: tx}
			f.check(tx.QueryRow(ctx, "INSERT INTO projects(code,name) VALUES('TEST-MS','Test milestones') RETURNING id::text,current_date::text").Scan(&f.project, &f.today))
			test(f)
		})
	}
	run("shouldThrowExceptionForNonExistentId", func(f milestoneFixture) {
		if _, err := findMilestone(f.ctx, f.tx, missing); err != errMilestoneMissing {
			f.Fatalf("lookup: %v", err)
		}
	})
	for _, tc := range []struct {
		name, status string
		want         []int
	}{
		{"shouldFindMilestonesByProjectId", "", []int{1, 2, 3}},
		{"shouldFindMilestonesByProjectIdAndStatusPending", "PENDING", []int{1}},
		{"shouldFindMilestonesByProjectIdAndStatusInProgress", "IN_PROGRESS", []int{2}},
		{"shouldFindMilestonesByProjectIdAndStatusCompleted", "COMPLETED", []int{3}},
		{"shouldReturnEmptyListForRandomProjectId", "", nil},
	} {
		run(tc.name, func(f milestoneFixture) {
			f.check(setMilestoneStatus(f.ctx, f.tx, f.create(3).ID, "COMPLETED"))
			f.create(1)
			f.check(setMilestoneStatus(f.ctx, f.tx, f.create(2).ID, "IN_PROGRESS"))
			project := f.project
			if tc.want == nil {
				project = missing
			}
			rows, err := projectMilestones(f.ctx, f.tx, project, tc.status)
			f.check(err)
			if len(rows) != len(tc.want) {
				f.Fatalf("rows: %+v", rows)
			}
			for i, m := range rows {
				if m.Sequence != tc.want[i] || m.Project != project || tc.status != "" && m.Status != tc.status {
					f.Fatalf("row: %+v", m)
				}
			}
		})
	}
	run("shouldCountMilestonesByProjectIdAndStatus", func(f milestoneFixture) {
		f.create(1)
		f.check(setMilestoneStatus(f.ctx, f.tx, f.create(2).ID, "IN_PROGRESS"))
		count, _, err := milestoneTotals(f.ctx, f.tx, f.project, "PENDING")
		f.check(err)
		if count != 1 {
			f.Fatal(count)
		}
	})
	run("shouldGetTotalWeightForProject", func(f milestoneFixture) {
		f.create(1)
		m := f.create(2)
		m.Weight = 90
		_, err := saveMilestone(f.ctx, f.tx, m)
		f.check(err)
		m.Weight = 91
		if _, err = saveMilestone(f.ctx, f.tx, m); err == nil {
			f.Fatal("accepted total weight above 100%")
		}
		_, total, err := milestoneTotals(f.ctx, f.tx, f.project, "PENDING")
		f.check(err)
		if total != 100 {
			f.Fatal(total)
		}
	})
	run("shouldThrowExceptionWhenCreatingMilestoneForNonExistentProject", func(f milestoneFixture) {
		if _, err := saveMilestone(f.ctx, f.tx, milestone{Project: missing, Name: "Missing"}); err != errProjectMissing {
			f.Fatalf("create: %v", err)
		}
	})
	run("shouldCreateMilestoneWithAutoAssignedSequence", func(f milestoneFixture) {
		f.create(8)
		if m := f.create(0); m.Sequence != 9 {
			f.Fatal(m)
		}
	})
	run("shouldCreateMilestoneWithSpecifiedSequence", func(f milestoneFixture) {
		if m := f.create(999); m.Sequence != 999 {
			f.Fatal(m)
		}
	})
	run("shouldThrowExceptionForDuplicateSequence", func(f milestoneFixture) {
		m := f.create(888)
		m.ID = ""
		if _, err := saveMilestone(f.ctx, f.tx, m); err != errSequenceTaken {
			f.Fatalf("duplicate insert: %v", err)
		}
	})
	run("shouldSetProjectOnCreatedMilestone", func(f milestoneFixture) {
		if m := f.get(f.create(0).ID); m.Project != f.project {
			f.Fatal(m)
		}
	})
	for _, tc := range []struct{ name, initial, status string }{
		{"shouldStartMilestone", "", "IN_PROGRESS"},
		{"shouldResetMilestone", "IN_PROGRESS", "PENDING"},
		{"shouldUpdateMilestoneStatus", "", "IN_PROGRESS"},
		{"shouldSetActualDateWhenCompleted", "", "COMPLETED"},
		{"shouldClearActualDateWhenStatusNotCompleted", "COMPLETED", "PENDING"},
		{"shouldClearActualDateWithStartMilestone", "COMPLETED", "IN_PROGRESS"},
	} {
		run(tc.name, func(f milestoneFixture) {
			id := f.create(0).ID
			if tc.initial != "" {
				f.check(setMilestoneStatus(f.ctx, f.tx, id, tc.initial))
			}
			f.check(setMilestoneStatus(f.ctx, f.tx, id, tc.status))
			m := f.get(id)
			if m.Status != tc.status {
				f.Fatal(m.Status)
			}
			if m.Status == "COMPLETED" {
				if m.Actual == nil || *m.Actual != f.today {
					f.Fatal("incorrect completion date")
				}
			} else if m.Actual != nil {
				f.Fatal(*m.Actual)
			}
		})
	}
	run("shouldSetActualDateWithCompleteMilestone", func(f milestoneFixture) {
		id := f.create(0).ID
		f.check(completeMilestone(f.ctx, f.tx, id, nil))
		m := f.get(id)
		if m.Status != "COMPLETED" || m.Actual == nil || *m.Actual != f.today {
			f.Fatal(m)
		}
	})
	run("shouldUpdateMilestoneDetails", func(f milestoneFixture) {
		m := f.create(0)
		m.Name, m.Description, m.Weight = "Updated Name", "Updated description", 20
		_, err := saveMilestone(f.ctx, f.tx, m)
		f.check(err)
		if got := f.get(m.ID); got.Name != m.Name || got.Description != m.Description || got.Weight != 20 {
			f.Fatal(got)
		}
	})
	run("shouldThrowExceptionWhenUpdatingToDuplicateSequence", func(f milestoneFixture) {
		f.create(901)
		m := f.create(902)
		m.Sequence = 901
		if _, err := saveMilestone(f.ctx, f.tx, m); err != errSequenceTaken {
			f.Fatalf("duplicate update: %v", err)
		}
	})
	run("shouldUpdateMilestoneTargetDate", func(f milestoneFixture) {
		m := f.create(0)
		date := "2027-08-01"
		m.Target = &date
		_, err := saveMilestone(f.ctx, f.tx, m)
		f.check(err)
		if got := f.get(m.ID); got.Target == nil || *got.Target != date {
			f.Fatal(got)
		}
	})
	run("shouldDeleteMilestone", func(f milestoneFixture) {
		id := f.create(0).ID
		f.check(deleteMilestone(f.ctx, f.tx, id))
		if _, err := findMilestone(f.ctx, f.tx, id); err != errMilestoneMissing {
			f.Fatalf("after delete: %v", err)
		}
	})
	run("shouldThrowExceptionWhenDeletingNonExistentMilestone", func(f milestoneFixture) {
		if err := deleteMilestone(f.ctx, f.tx, missing); err != errMilestoneMissing {
			f.Fatalf("delete: %v", err)
		}
	})
}
