package evaluation

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
)

type submissionSource struct {
	Platform                    string
	Start, End                  *time.Time
	Accounts, Pending, Observed int
}

// Attribute coverage to verified accounts rather than guessing from a last AC.
// Multiple accounts on a platform only guarantee their common covered interval.
func (g *GrowthReport) sources(ctx context.Context, tx pgx.Tx, id int64, from, until, asOf time.Time) (bool, error) {
	accounts, err := query[submissionSource](ctx, tx, `
        SELECT a.platform,
               CASE WHEN bool_and(a.covered_from IS NOT NULL) THEN max(a.covered_from) END,
               CASE WHEN bool_and(a.covered_until IS NOT NULL) THEN min(least(a.covered_until,a.disabled_at)) END,
               count(DISTINCT a.id),count(s.external_id) FILTER (WHERE NOT s.is_final AND b.id IS NOT NULL),
               count(s.external_id) FILTER (WHERE s.is_final AND b.id IS NOT NULL)
        FROM oj_account a
        LEFT JOIN submission s ON s.account_id=a.id AND s.submitted_at>=$2 AND s.submitted_at<$3
            AND s.submitted_at<=$4 AND (a.disabled_at IS NULL OR s.submitted_at<a.disabled_at)
        LEFT JOIN source_batch b ON b.id=s.batch_id AND b.phase='committed'
        WHERE a.member_id=$1 AND a.verified_at IS NOT NULL AND (a.disabled_at IS NULL OR a.disabled_at>$2)
        GROUP BY a.platform
        HAVING count(s.external_id)>0 OR count(a.covered_until)>0
        ORDER BY a.platform`, id, from, until, asOf)
	if err != nil {
		return false, err
	}
	complete := false
	for _, a := range accounts {
		s := Source{Platform: a.Platform, Channel: "api", CoveredFrom: a.Start, CoveredUntil: a.End,
			Note: fmt.Sprintf("已核验账号 %d 个，本期已记录终判提交 %d 次，待判 %d 次。", a.Accounts, a.Observed, a.Pending)}
		switch {
		case a.Start == nil || a.End == nil || a.Start.After(*a.End):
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
			complete = true
		}
		g.Meta.Sources = append(g.Meta.Sources, s)
	}

	var reviewed, waiting int
	err = tx.QueryRow(ctx, `SELECT count(reviewed_by),count(*) FILTER(WHERE reviewed_by IS NULL)
        FROM training_log WHERE member_id=$1 AND practiced_on >= $2::date AND practiced_on < $3::date AND practiced_on <= $4::date`,
		id, g.Meta.From, g.Meta.Until, asOf.In(shanghai).Format(time.DateOnly)).Scan(&reviewed, &waiting)
	if err != nil {
		return false, err
	}
	if reviewed+waiting > 0 {
		status := "complete"
		if waiting > 0 {
			status = "partial"
		}
		g.Meta.Sources = append(g.Meta.Sources, Source{Platform: "local", Channel: "manual", Status: status,
			Note: fmt.Sprintf("训练小结已复核 %d 条，待复核 %d 条。仅已复核的小结计入训练。", reviewed, waiting)})
	}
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
	return complete, nil
}
