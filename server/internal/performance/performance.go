package performance

import (
	"context"
	"maps"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// Points measures weighted volume. Average is on a 0..100 scale and is nil
// when no eligible round exists. Do not round a round before aggregating it.
type Metric struct {
	Rounds  int      `json:"rounds"`
	Weight  float64  `json:"weight"`
	Points  *float64 `json:"points"`
	Average *float64 `json:"average"`
	sum     float64
}

type Summary struct {
	Nowcoder   Metric `json:"nowcoder"`
	Codeforces Metric `json:"codeforces"`
	Combined   Metric `json:"combined"`
	Skipped    int    `json:"skipped"`
}

type Report struct {
	Summary
	Version string   `json:"version"`
	Details []Detail `json:"details"`
}

type Detail struct {
	ContestID  string    `json:"contestId"`
	Title      string    `json:"title"`
	Platform   string    `json:"platform"`
	Series     string    `json:"series"`
	EndsAt     time.Time `json:"endsAt"`
	Level      int       `json:"level"`
	Weight     float64   `json:"weight"`
	Overridden bool      `json:"overridden"`
	Rank       *int      `json:"rank"`
	Metric     string    `json:"metric"`
	Obtained   *float64  `json:"obtained"`
	Maximum    *float64  `json:"maximum"`
	Base       *float64  `json:"base"`
	Points     *float64  `json:"points"`
	Note       string    `json:"note"`
}

// A row is present only if the coach assigned attendance or a reviewed result
// exists. Simply appearing on the public calendar is never a missing result.
type observation struct {
	MemberID, ContestID         int64
	Title, Platform, Key, Phase string
	EndsAt                      time.Time
	PaperVerified               bool
	Problems                    int
	Confirmed                   bool
	Rank                        *int
	Solved                      *int
	Score                       *float64
}

const observationsSQL = `
    WITH in_period AS (
        SELECT id,title,platform,coalesce(external_key,'') AS external_key,phase,ends_at,problem_list_verified,
            (SELECT count(*) FROM contest_problem cp WHERE cp.contest_id=c.id) AS problems
        FROM contest c
        WHERE c.format='solo' AND c.kind<>'virtual' AND c.phase<>'cancelled'
            AND c.platform IN ('nowcoder','codeforces')
            AND c.ends_at>=$2 AND c.ends_at<$3 AND c.ends_at<=$4
    ), participants AS (
        SELECT r.member_id,r.contest_id FROM result r JOIN in_period c ON c.id=r.contest_id
        JOIN source_batch b ON b.id=r.batch_id AND b.phase='committed'
        WHERE $1::bigint=0 OR r.member_id=$1
        UNION
        SELECT a.member_id,a.contest_id FROM attendance a JOIN in_period c ON c.id=a.contest_id
        WHERE ($1::bigint=0 OR a.member_id=$1) AND a.status<>'excused'
    )
    SELECT p.member_id,c.id,c.title,c.platform,c.external_key,c.phase,c.ends_at,
        c.problem_list_verified,c.problems,b.id IS NOT NULL,
        CASE WHEN b.id IS NOT NULL THEN r.rank_no END,
        CASE WHEN b.id IS NOT NULL THEN r.solved END,
        CASE WHEN b.id IS NOT NULL THEN r.score::float8 END
    FROM participants p JOIN in_period c ON c.id=p.contest_id
    JOIN member m ON m.id=p.member_id AND m.role='member' AND m.archived_at IS NULL
    LEFT JOIN result r ON r.contest_id=c.id AND r.member_id=p.member_id AND c.phase='final'
    LEFT JOIN source_batch b ON b.id=r.batch_id AND b.phase='committed'
    ORDER BY p.member_id,c.ends_at DESC,c.id`

// Read uses the same transaction as the rest of the report. Pass memberID=0
// for an aggregate read across active members, without per-round payloads.
func Read(ctx context.Context, tx pgx.Tx, memberID int64, from, until, asOf time.Time) (map[string]Report, error) {
	rows, err := tx.Query(ctx, observationsSQL, memberID, from, until, asOf)
	if err != nil {
		return nil, err
	}
	results, err := pgx.CollectRows(rows, pgx.RowToStructByPos[observation])
	if err != nil {
		return nil, err
	}
	ids := make(map[int64]bool)
	for _, o := range results {
		ids[o.ContestID] = true
	}
	rules, err := Rules(ctx, tx, slices.Collect(maps.Keys(ids)), false)
	if err != nil {
		return nil, err
	}

	out := make(map[string]Report)
	if memberID != 0 {
		out[strconv.FormatInt(memberID, 10)] = Report{Version: Version, Details: []Detail{}}
	}
	for len(results) > 0 {
		member := results[0].MemberID
		n := 1
		for n < len(results) && results[n].MemberID == member {
			n++
		}
		out[strconv.FormatInt(member, 10)] = evaluate(results[:n], rules, memberID != 0)
		results = results[n:]
	}
	return out, nil
}

func (o observation) identity() string {
	if o.Key == "" {
		return ""
	}
	key := o.Key
	if strings.Trim(key, "0123456789") == "" {
		key = strings.TrimLeft(key, "0")
	}
	return o.Platform + "/" + key
}

func evaluate(rows []observation, rules map[int64]Rule, includeDetails bool) Report {
	report := Report{Version: Version, Details: []Detail{}}
	// Two manually imported copies of the same final board must not double
	// the score. Let the coach exclude the incorrect copy explicitly.
	duplicates := map[string]int{}
	for _, o := range rows {
		if rule, ok := rules[o.ContestID]; ok && !rule.Excluded && o.Phase == "final" && o.Confirmed && o.Key != "" {
			duplicates[o.identity()]++
		}
	}
	for _, o := range rows {
		rule, ok := rules[o.ContestID]
		if !ok {
			continue
		}
		detail := o.measure(rule, duplicates[o.identity()] > 1)
		if detail.Note == "" {
			base := 100 * (*detail.Obtained / *detail.Maximum)
			points := base * rule.Weight
			detail.Base, detail.Points = rounded(base), rounded(points)
			if o.Platform == "nowcoder" {
				report.Nowcoder.add(rule.Weight, points)
			} else {
				report.Codeforces.add(rule.Weight, points)
			}
			report.Combined.add(rule.Weight, points)
		} else {
			report.Skipped++
		}
		if includeDetails {
			report.Details = append(report.Details, detail)
		}
	}
	report.Nowcoder.finish()
	report.Codeforces.finish()
	report.Combined.finish()
	return report
}

func (o observation) measure(r Rule, duplicate bool) Detail {
	d := Detail{ContestID: strconv.FormatInt(o.ContestID, 10), Title: o.Title, Platform: o.Platform,
		Series: r.Series, EndsAt: o.EndsAt, Level: r.Level, Weight: r.Weight, Overridden: r.Overridden, Metric: "none"}
	if o.Phase == "final" && o.Confirmed {
		d.Rank = o.Rank
	}
	switch {
	case r.Excluded:
		d.Note = "教练已排除本场计分"
	case o.Phase != "final":
		d.Note = "尚未定榜"
	case !o.Confirmed:
		d.Note = "暂无已确认赛果"
	case duplicate:
		d.Note = "平台编号重复，请教练核对并只保留一场"
	case r.FullScore != nil:
		d.Metric, d.Obtained, d.Maximum = "score", o.Score, r.FullScore
		if o.Score == nil {
			d.Note = "缺少原始得分"
		}
	case !o.PaperVerified || o.Problems == 0:
		d.Note = "题单尚未核验"
	case o.Solved == nil:
		d.Note = "缺少通过题数"
	default:
		solved, total := float64(*o.Solved), float64(o.Problems)
		d.Metric, d.Obtained, d.Maximum = "solved", &solved, &total
	}
	if d.Note == "" && (*d.Maximum <= 0 || *d.Obtained < 0 || *d.Obtained > *d.Maximum) {
		d.Note = "赛果超出可计分范围，请核对满分或题单"
	}
	return d
}

func (m *Metric) add(weight, points float64) {
	m.Weight += weight
	m.Rounds++
	m.sum += points
}
func (m *Metric) finish() {
	if m.Weight > 0 {
		m.Points = rounded(m.sum)
		m.Average = rounded(m.sum / m.Weight)
	}
}
func rounded(value float64) *float64 {
	v := math.Round(value*100+1e-9) / 100
	return &v
}
