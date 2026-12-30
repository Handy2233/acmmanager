package evaluation

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/performance"
)

type Day struct {
	Date        string `json:"date"`
	FirstSolves int    `json:"firstSolves"`
}

type Solve struct {
	ProblemID string `json:"problemId"`
	Name      string `json:"name"`
	FirstOn   string `json:"firstOn"`
}

type Topic struct {
	Topic    string  `json:"topic"`
	Band     *string `json:"band"`
	Contests int     `json:"contests"`
	Rate     Rate    `json:"rate"`
}

type GrowthReport struct {
	Performance performance.Report `json:"performance"`
	Meta        Meta               `json:"meta"`
	ActiveDays  *int               `json:"activeDays"`
	FirstSolves *int               `json:"firstSolves"`
	Contests    int                `json:"contests"`
	Daily       []Day              `json:"daily"`
	Solves      []Solve            `json:"solves"`
	Topics      []Topic            `json:"topics"`
	Upsolve     Rate               `json:"upsolve"`
	NextActions []string           `json:"nextActions"`
}

func days(from, until time.Time, observed map[string]int) []Day {
	rows := []Day{}
	for d := from.In(shanghai); d.Before(until); d = d.AddDate(0, 0, 1) {
		date := d.Format(time.DateOnly)
		rows = append(rows, Day{date, observed[date]})
	}
	return rows
}

// The topic view yields one opportunity per competitor, contest problem and
// distinct tag. Do not sum opportunities to produce the overall solve count.
func topics(ctx context.Context, tx pgx.Tx, id int64, from, until, asOf time.Time) ([]Topic, error) {
	rows, err := tx.Query(ctx, `
        SELECT o.topic,o.band,count(DISTINCT o.contest_id),
               count(*),count(*) FILTER(WHERE outcome='solved'),count(*) FILTER(WHERE outcome='unknown')
        FROM solo_topic_opportunity o JOIN contest c ON c.id=o.contest_id
        JOIN member m ON m.id=o.member_id
        WHERE ($1::bigint=0 OR o.member_id=$1) AND m.role='member' AND m.archived_at IS NULL
          AND c.ends_at >= $2 AND c.ends_at < $3 AND c.ends_at <= $4
        GROUP BY o.topic,o.band ORDER BY o.topic,o.band`, id, from, until, asOf)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []Topic{}
	for rows.Next() {
		var t Topic
		if err := rows.Scan(&t.Topic, &t.Band, &t.Contests, &t.Rate.Eligible, &t.Rate.Met, &t.Rate.Unknown); err != nil {
			return nil, err
		}
		if t.Rate.Unknown == 0 {
			v := 100 * float64(t.Rate.Met) / float64(t.Rate.Eligible)
			t.Rate.Pct = &v
		}
		items = append(items, t)
	}
	return items, rows.Err()
}

// Growth is shared by the live view and immutable reports. The earliest
// accepted date is computed over all available history before filtering.
func Growth(ctx context.Context, tx pgx.Tx, memberID int64, from, until, asOf time.Time) (GrowthReport, error) {
	if err := activeMember(ctx, tx, memberID); err != nil {
		return GrowthReport{}, err
	}
	out := GrowthReport{Meta: metadata(from, until, asOf)}
	dateLimit := asOf.In(shanghai).Format(time.DateOnly)
	var active int
	err := tx.QueryRow(ctx, `SELECT count(DISTINCT practiced_on) FROM practice_day
        WHERE member_id=$1 AND practiced_on >=$2::date AND practiced_on<$3::date AND practiced_on<=$4::date`,
		memberID, out.Meta.From, out.Meta.Until, dateLimit).Scan(&active)
	if err != nil {
		return GrowthReport{}, err
	}
	out.Solves, err = query[Solve](ctx, tx, `SELECT f.problem_id::text,p.name,to_char(f.first_on,'YYYY-MM-DD')
        FROM first_observed_solve f JOIN problem p ON p.id=f.problem_id
        WHERE f.member_id=$1 AND f.first_on>=$2::date AND f.first_on<$3::date AND f.first_on<=$4::date
        ORDER BY f.first_on DESC,f.problem_id`, memberID, out.Meta.From, out.Meta.Until, dateLimit)
	if err != nil {
		return GrowthReport{}, err
	}
	daily := map[string]int{}
	for _, s := range out.Solves {
		daily[s.FirstOn]++
	}
	out.Daily = days(from, until, daily)
	out.Topics, err = topics(ctx, tx, memberID, from, until, asOf)
	if err != nil {
		return GrowthReport{}, err
	}
	marks, err := counts(ctx, tx, memberID, from, until, asOf)
	if err != nil {
		return GrowthReport{}, err
	}
	out.Upsolve = marks.Upsolve
	covered, err := out.sources(ctx, tx, memberID, from, until, asOf)
	if err != nil {
		return GrowthReport{}, err
	}
	if active > 0 || covered {
		// A zero-solve day with verified attempts is a real observation.
		// With no training data or coverage, omit the period's counts.
		solved := len(out.Solves)
		out.ActiveDays = &active
		out.FirstSolves = &solved
	}
	reports, err := performance.Read(ctx, tx, memberID, from, until, asOf)
	if err != nil {
		return GrowthReport{}, err
	}
	out.Performance = reports[strconv.FormatInt(memberID, 10)]
	out.NextActions = out.actions()
	return out, nil
}

func (g GrowthReport) actions() []string {
	actions := []string{}
	if g.ActiveDays == nil {
		actions = append(actions, "本期缺少已核实的日常训练记录，请核对账号同步和训练小结。")
	}
	switch {
	case g.Upsolve.Unknown > 0:
		actions = append(actions, fmt.Sprintf("还有 %d 项到期补题待核，请核对凭证。", g.Upsolve.Unknown))
	case g.Upsolve.Eligible > g.Upsolve.Met:
		actions = append(actions, fmt.Sprintf("回看本期未按时完成的 %d 项补题，记录主要卡点。", g.Upsolve.Eligible-g.Upsolve.Met))
	}
	// A provisional coaching hint only for enough same-band evidence.
	var focus *Topic
	for i, t := range g.Topics {
		if t.Band == nil || t.Rate.Pct == nil || t.Rate.Met == t.Rate.Eligible || t.Contests < 2 || t.Rate.Eligible < 5 {
			continue
		}
		if focus == nil || *t.Rate.Pct < *focus.Rate.Pct {
			focus = &g.Topics[i]
		}
	}
	if focus != nil {
		actions = append(actions, fmt.Sprintf("%s层的%s题赛内通过 %d/%d，建议复盘未过题后再限时复做。", *focus.Band, focus.Topic, focus.Rate.Met, focus.Rate.Eligible))
	}
	return actions
}
