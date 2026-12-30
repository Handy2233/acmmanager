package evaluation

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/performance"
)

type teamMember struct {
	Performance     performance.Summary `json:"performance"`
	HasPracticeData bool                `json:"hasPracticeData"`
	MemberID        string              `json:"memberId"`
	FirstSolves     int                 `json:"firstSolves"`
	ActiveDays      int                 `json:"activeDays"`
	Contests        int                 `json:"contests"`
	Attendance      Rate                `json:"attendance"`
	Tasks           Rate                `json:"tasks"`
}
type teamOverview struct {
	Meta          Meta         `json:"meta"`
	FirstSolves   int          `json:"firstSolves"`
	ActiveMembers int          `json:"activeMembers"`
	MemberCount   int          `json:"memberCount"`
	Contests      int          `json:"contests"`
	Unknown       int          `json:"unknown"`
	Daily         []Day        `json:"daily"`
	Members       []teamMember `json:"members"`
	Topics        []Topic      `json:"topics"`
}

// Lead with the active roster, including members with no observations.
// Load all per-member metrics together instead of making one call per member.
func overview(ctx context.Context, tx pgx.Tx, _ int64, from, until, asOf time.Time) (teamOverview, error) {
	var out teamOverview
	out.Members = []teamMember{}
	var err error
	out.Topics, err = topics(ctx, tx, 0, from, until, asOf)
	if err != nil {
		return teamOverview{}, err
	}
	index := map[string]int{}
	rows, err := tx.Query(ctx, `SELECT m.id::text,a.metric,a.met,a.eligible,a.unknown_count,a.excused,a.pct::float8
        FROM member m CROSS JOIN LATERAL assessment_counts(m.id,$1,$2,$3) a
        WHERE m.role='member' AND m.archived_at IS NULL AND a.metric IN ('attendance','tasks')
        ORDER BY m.code,m.id`, from, until, asOf)
	if err != nil {
		return teamOverview{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var id, metric string
		var rate Rate
		if err = rows.Scan(&id, &metric, &rate.Met, &rate.Eligible, &rate.Unknown, &rate.Excused, &rate.Pct); err != nil {
			return teamOverview{}, err
		}
		i, ok := index[id]
		if !ok {
			i = len(out.Members)
			index[id] = i
			out.Members = append(out.Members, teamMember{MemberID: id})
		}
		if metric == "attendance" {
			out.Members[i].Attendance = rate
		} else {
			out.Members[i].Tasks = rate
		}
		out.Unknown += rate.Unknown
	}
	if err = rows.Err(); err != nil {
		return teamOverview{}, err
	}
	out.MemberCount = len(out.Members)
	if err = out.contestCounts(ctx, tx, index, from, until, asOf); err != nil {
		return teamOverview{}, err
	}
	if err = out.practiceCounts(ctx, tx, index, from, until, asOf); err != nil {
		return teamOverview{}, err
	}
	evidence, err := practiceSources(ctx, tx, 0, from, until, asOf)
	if err != nil {
		return teamOverview{}, err
	}
	out.Meta = metadata(from, until, asOf)
	out.practiceCoverage(evidence)
	reports, err := performance.Read(ctx, tx, 0, from, until, asOf)
	if err != nil {
		return teamOverview{}, err
	}
	for i := range out.Members {
		m := &out.Members[i]
		m.Performance = reports[m.MemberID].Summary
	}
	return out, nil
}

// Keep roster-wide totals as observed counts. Only compare two periods
// when every member has matching, complete sources in both periods.
func (o *teamOverview) practiceCoverage(evidence map[string]practiceEvidence) {
	type summary struct {
		platform, channel   string
		available, complete int
	}
	groups := map[string]summary{}
	for i := range o.Members {
		m := &o.Members[i]
		e := evidence[m.MemberID]
		m.HasPracticeData = m.ActiveDays > 0 || e.covered
		for _, src := range e.sources {
			key := src.Platform + "/" + src.Channel
			group := groups[key]
			group.platform, group.channel = src.Platform, src.Channel
			if src.Status != "unavailable" {
				group.available++
			}
			if src.Status == "complete" {
				group.complete++
			}
			groups[key] = group
		}
	}
	for _, key := range slices.Sorted(maps.Keys(groups)) {
		group := groups[key]
		status := "partial"
		if group.available == 0 {
			status = "unavailable"
		} else if group.complete == len(o.Members) {
			status = "complete"
		}
		o.Meta.Sources = append(o.Meta.Sources, Source{Platform: group.platform, Channel: group.channel, Status: status,
			Note: fmt.Sprintf("在队 %d 人，有记录或覆盖信息 %d 人，其中 %d 人的该来源已完成核验。", len(o.Members), group.available, group.complete)})
	}
}

func (o *teamOverview) contestCounts(ctx context.Context, tx pgx.Tx, index map[string]int, from, until, asOf time.Time) error {
	rows, err := tx.Query(ctx, `SELECT coalesce(m.id::text,''), count(DISTINCT c.id)
        FROM contest c JOIN result r ON r.contest_id=c.id
        JOIN source_batch b ON b.id=r.batch_id AND b.phase='committed'
        JOIN member m ON m.id=r.member_id AND m.role='member' AND m.archived_at IS NULL
        WHERE c.phase='final' AND c.format='solo' AND c.kind<>'virtual'
          AND c.ends_at>=$1 AND c.ends_at<$2 AND c.ends_at<=$3
        GROUP BY GROUPING SETS ((m.id),())`, from, until, asOf)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var count int
		if err := rows.Scan(&id, &count); err != nil {
			return err
		}
		if id == "" {
			o.Contests = count
		} else if i, ok := index[id]; ok {
			o.Members[i].Contests = count
		}
	}
	return rows.Err()
}

func (o *teamOverview) practiceCounts(ctx context.Context, tx pgx.Tx, index map[string]int, from, until, asOf time.Time) error {
	rows, err := tx.Query(ctx, `SELECT coalesce(d.member_id::text,''),coalesce(to_char(d.practiced_on,'YYYY-MM-DD'),''),
               count(DISTINCT d.practiced_on),count(f.problem_id)
        FROM practice_day d JOIN member m ON m.id=d.member_id AND m.role='member' AND m.archived_at IS NULL
        LEFT JOIN first_observed_solve f ON f.member_id=d.member_id AND f.problem_id=d.problem_id AND f.first_on=d.practiced_on
        WHERE d.practiced_on>=$1::date AND d.practiced_on<$2::date AND d.practiced_on<=$3::date
        GROUP BY GROUPING SETS ((d.member_id),(d.practiced_on))`,
		from.In(shanghai).Format(time.DateOnly), until.In(shanghai).Format(time.DateOnly), asOf.In(shanghai).Format(time.DateOnly))
	if err != nil {
		return err
	}
	defer rows.Close()
	daily := map[string]int{}
	for rows.Next() {
		var id, date string
		var active, solved int
		if err := rows.Scan(&id, &date, &active, &solved); err != nil {
			return err
		}
		if id == "" {
			daily[date] = solved
		} else if i, ok := index[id]; ok {
			o.Members[i].ActiveDays = active
			o.Members[i].FirstSolves = solved
			o.ActiveMembers++
			o.FirstSolves += solved
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	o.Daily = days(from, until, daily)
	return nil
}
