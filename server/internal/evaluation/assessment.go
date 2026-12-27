package evaluation

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type Rate struct {
	Met      int      `json:"met"`
	Eligible int      `json:"eligible"`
	Unknown  int      `json:"unknown"`
	Excused  int      `json:"excused"`
	Pct      *float64 `json:"pct"`
}

type Pending struct {
	Kind   string `json:"kind"`
	ID     string `json:"id"`
	Reason string `json:"reason"`
}

type AssessmentReport struct {
	Meta       Meta      `json:"meta"`
	Attendance Rate      `json:"attendance"`
	Tasks      Rate      `json:"tasks"`
	Upsolve    Rate      `json:"upsolve"`
	Pending    []Pending `json:"pending"`
}

func (a AssessmentReport) HasPending() bool {
	return len(a.Pending) > 0 || a.Attendance.Unknown > 0 || a.Tasks.Unknown > 0 || a.Upsolve.Unknown > 0
}

// Use a single definition for denominator, exemptions and unknowns. A zero
// rate is a pointer to zero. No sample or pending evidence returns null.
func counts(ctx context.Context, tx pgx.Tx, id int64, from, until, asOf time.Time) (AssessmentReport, error) {
	var a AssessmentReport
	rows, err := tx.Query(ctx, `SELECT metric,met,eligible,unknown_count,excused,pct::float8
        FROM assessment_counts($1,$2,$3,$4)`, id, from, until, asOf)
	if err != nil {
		return a, err
	}
	defer rows.Close()
	for rows.Next() {
		var name string
		var r Rate
		if err = rows.Scan(&name, &r.Met, &r.Eligible, &r.Unknown, &r.Excused, &r.Pct); err != nil {
			return a, err
		}
		switch name {
		case "tasks":
			a.Tasks = r
		case "attendance":
			a.Attendance = r
		case "upsolve":
			a.Upsolve = r
		}
	}
	return a, rows.Err()
}

// Assessment reads the current verified record in the caller's snapshot.
// The upsolve metric is a subset of tasks, so its unknowns are not added twice.
func Assessment(ctx context.Context, tx pgx.Tx, memberID int64, from, until, asOf time.Time) (AssessmentReport, error) {
	if err := activeMember(ctx, tx, memberID); err != nil {
		return AssessmentReport{}, err
	}
	a, err := counts(ctx, tx, memberID, from, until, asOf)
	if err != nil {
		return AssessmentReport{}, err
	}
	a.Pending, err = query[Pending](ctx, tx, `SELECT kind,object_id::text,reason FROM (
        SELECT 'contest' AS kind, c.id AS object_id, '出勤待核 · ' || c.title AS reason, c.ends_at AS due
        FROM attendance a JOIN contest c ON c.id=a.contest_id
        WHERE a.member_id=$1 AND a.status='unknown' AND c.phase<>'cancelled'
          AND c.ends_at>=$2 AND c.ends_at<$3 AND c.ends_at<=$4
        UNION ALL
        SELECT 'task', t.id, '任务待核 · ' || p.name,t.due_at
        FROM task t JOIN problem p ON p.id=t.problem_id LEFT JOIN contest c ON c.id=t.contest_id
        WHERE t.member_id=$1 AND t.decision='unknown' AND (c.id IS NULL OR c.phase<>'cancelled')
          AND t.due_at>=$2 AND t.due_at<$3 AND t.due_at<=$4
    ) unresolved ORDER BY due,kind,object_id`, memberID, from, until, asOf)
	if err != nil {
		return AssessmentReport{}, err
	}
	a.Meta = metadata(from, until, asOf)
	status := "complete"
	if a.HasPending() {
		status = "partial"
	} else if a.Attendance.Eligible+a.Attendance.Excused+a.Tasks.Eligible+a.Tasks.Excused == 0 {
		status = "unavailable"
	}
	a.Meta.Sources = append(a.Meta.Sources, Source{Platform: "local", Channel: "manual", Status: status,
		Note: fmt.Sprintf("队内考核含 %d 场应到、%d 项应交及 %d 项待核记录。已批准的请假与豁免另列。", a.Attendance.Eligible, a.Tasks.Eligible, len(a.Pending))})
	return a, nil
}
