package evaluation

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
)

type submissionSource struct {
	MemberID, Platform, Channel string
	Start, End                  *time.Time
	Accounts, Pending, Observed int
}

// A completed sync can establish a true zero even if there were no events.
// A reviewed training log is evidence of activity, not continuous coverage.
type practiceEvidence struct {
	sources []Source
	covered bool
}

// Read the same evidence for one member or the entire active roster. Use two
// grouped queries regardless of team size. Require a common covered interval
// when a member has more than one account on a platform.
func practiceSources(ctx context.Context, tx pgx.Tx, id int64, from, until, asOf time.Time) (map[string]practiceEvidence, error) {
	accounts, err := query[submissionSource](ctx, tx, `
        SELECT a.member_id::text,a.platform,coalesce(b.channel,'api'),
               CASE WHEN bool_and(a.covered_from IS NOT NULL) THEN max(a.covered_from) END,
               CASE WHEN bool_and(a.covered_until IS NOT NULL) THEN min(least(a.covered_until,a.disabled_at)) END,
               count(DISTINCT a.id),count(s.external_id) FILTER (WHERE NOT s.is_final AND b.id IS NOT NULL),
               count(s.external_id) FILTER (WHERE s.is_final AND b.id IS NOT NULL)
        FROM oj_account a JOIN member m ON m.id=a.member_id AND m.role='member' AND m.archived_at IS NULL
        LEFT JOIN submission s ON s.account_id=a.id AND s.submitted_at>=$2 AND s.submitted_at<$3
            AND s.submitted_at<=$4 AND (a.disabled_at IS NULL OR s.submitted_at<a.disabled_at)
        LEFT JOIN source_batch b ON b.id=s.batch_id AND b.phase='committed'
        WHERE ($1::bigint=0 OR a.member_id=$1) AND a.verified_at IS NOT NULL AND (a.disabled_at IS NULL OR a.disabled_at>$2)
        GROUP BY a.member_id,a.platform,coalesce(b.channel,'api')
        HAVING count(s.external_id)>0 OR count(a.covered_until)>0
        ORDER BY a.platform,coalesce(b.channel,'api')`, id, from, until, asOf)
	if err != nil {
		return nil, err
	}
	byMember := make(map[string]practiceEvidence)
	for _, a := range accounts {
		e := byMember[a.MemberID]
		s := Source{Platform: a.Platform, Channel: a.Channel, CoveredFrom: a.Start, CoveredUntil: a.End,
			Note: fmt.Sprintf("已核验账号 %d 个，本期已记录终判提交 %d 次，待判 %d 次。", a.Accounts, a.Observed, a.Pending)}
		switch {
		case a.Channel == "file" || a.Start == nil || a.End == nil || a.Start.After(*a.End):
			s.Status = "partial"
			s.CoveredFrom, s.CoveredUntil = nil, nil
		case !a.End.After(from) || !a.Start.Before(until):
			s.Status = "unavailable"
		case a.Start.After(from) || a.Pending > 0:
			s.Status = "partial"
		case a.End.Before(until):
			s.Status = "delayed"
		default:
			s.Status = "complete"
			e.covered = true
		}
		e.sources = append(e.sources, s)
		byMember[a.MemberID] = e
	}

	type logCounts struct {
		MemberID          string
		Reviewed, Waiting int
	}
	logs, err := query[logCounts](ctx, tx, `
        SELECT l.member_id::text,count(l.reviewed_by),count(*) FILTER(WHERE l.reviewed_by IS NULL)
        FROM training_log l JOIN member m ON m.id=l.member_id AND m.role='member' AND m.archived_at IS NULL
        WHERE ($1::bigint=0 OR l.member_id=$1) AND l.practiced_on >= $2::date AND l.practiced_on < $3::date
        AND l.practiced_on <= $4::date GROUP BY l.member_id`, id, from.In(shanghai).Format(time.DateOnly),
		until.In(shanghai).Format(time.DateOnly), asOf.In(shanghai).Format(time.DateOnly))
	if err != nil {
		return nil, err
	}
	for _, l := range logs {
		e := byMember[l.MemberID]
		status := "complete"
		if l.Waiting > 0 {
			status = "partial"
		}
		e.sources = append(e.sources, Source{Platform: "local", Channel: "manual", Status: status,
			Note: fmt.Sprintf("训练小结已复核 %d 条，待复核 %d 条。仅已复核的小结计入训练。", l.Reviewed, l.Waiting)})
		byMember[l.MemberID] = e
	}
	return byMember, nil
}

func (g *GrowthReport) sources(ctx context.Context, tx pgx.Tx, id int64, from, until, asOf time.Time) (bool, error) {
	evidence, err := practiceSources(ctx, tx, id, from, until, asOf)
	if err != nil {
		return false, err
	}
	practice := evidence[strconv.FormatInt(id, 10)]
	g.Meta.Sources = append(g.Meta.Sources, practice.sources...)
	if len(g.Meta.Sources) == 0 {
		g.Meta.Sources = append(g.Meta.Sources, Source{Platform: "local", Channel: "manual", Status: "unavailable", Note: "本期暂无可核实的个人提交或训练小结。"})
	}

	type boards struct {
		Platform, Channel          string
		Total, Unverified, Unknown int
	}
	bySource, err := query[boards](ctx, tx, `
        SELECT c.platform,b.channel,count(DISTINCT c.id),
               count(DISTINCT c.id) FILTER(WHERE NOT c.problem_list_verified OR cp.label IS NULL),
               count(*) FILTER(WHERE c.problem_list_verified AND cp.label IS NOT NULL AND
                   (cb.id IS NULL OR rc.outcome='unknown'))
        FROM result r JOIN contest c ON c.id=r.contest_id
        JOIN source_batch b ON b.id=r.batch_id AND b.phase='committed'
        LEFT JOIN contest_problem cp ON cp.contest_id=c.id
        LEFT JOIN result_cell rc ON rc.contest_id=c.id AND rc.entry_key=r.entry_key AND rc.label=cp.label
        LEFT JOIN source_batch cb ON cb.id=rc.batch_id AND cb.phase='committed'
        WHERE r.member_id=$1 AND c.format='solo' AND c.kind<>'virtual' AND c.phase='final'
          AND c.ends_at>=$2 AND c.ends_at<$3 AND c.ends_at<=$4
        GROUP BY c.platform,b.channel ORDER BY c.platform,b.channel`, id, from, until, asOf)
	if err != nil {
		return false, err
	}
	for _, r := range bySource {
		g.Contests += r.Total
		status := "complete"
		if r.Unverified > 0 || r.Unknown > 0 {
			status = "partial"
		}
		g.Meta.Sources = append(g.Meta.Sources, Source{Platform: r.Platform, Channel: r.Channel, Status: status,
			Note: fmt.Sprintf("已核实个人终榜 %d 场，其中 %d 场未核对题单，已核对题单中 %d 道题缺成绩。", r.Total, r.Unverified, r.Unknown)})
	}
	return practice.covered, nil
}
