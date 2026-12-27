package selection

import (
	"context"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
)

type Round struct {
	ContestID string   `json:"contestId"`
	Rank      *int     `json:"rank"`
	Pct       *float64 `json:"pct"`
	BatchID   string   `json:"batchId,omitempty"`
	Reason    string   `json:"reason,omitempty"`
}

type Candidate struct {
	MemberID    string   `json:"memberId"`
	Code        string   `json:"code"`
	DisplayName string   `json:"displayName"`
	Status      string   `json:"status"`
	ValidRounds int      `json:"validRounds"`
	MedianPct   *float64 `json:"medianPct"`
	Q1Pct       *float64 `json:"q1Pct"`
	Rounds      []Round  `json:"rounds"`
}

type Result struct {
	Definition
	AsOf        time.Time   `json:"asOf"`
	RuleVersion string      `json:"ruleVersion"`
	Provisional bool        `json:"provisional"`
	Warning     string      `json:"warning,omitempty"`
	CohortSize  int         `json:"cohortSize"`
	Candidates  []Candidate `json:"candidates"`
}

// The database views are the single source of truth for ties, percentiles
// and the complete-case comparison set. Keep the original rank and its source
// even if a different missing round makes this participant non-comparable.
const scoresSQL = `SELECT s.member_id::text,m.code,m.display_name,s.status,
        s.valid_rounds,s.median_pct,s.q1_pct,
        jsonb_agg(jsonb_build_object(
            'contestId',c.id::text,
            'rank',CASE WHEN c.phase='final' AND c.kind<>'virtual' AND b.phase='committed' THEN r.rank_no END,
            'pct',rs.pct,
            'batchId',CASE WHEN b.phase='committed' THEN b.id::text END,
            'reason',CASE
                WHEN c.phase='cancelled' THEN '比赛已取消'
                WHEN c.kind='virtual' THEN '虚拟赛不参与选拔'
                WHEN c.phase<>'final' THEN '等待终榜确认'
                WHEN b.phase IS DISTINCT FROM 'committed' THEN '缺少已核实的参赛记录'
                WHEN r.rank_no IS NULL THEN '终榜缺少原始名次'
            END
        ) ORDER BY c.starts_at,c.id)
    FROM selection_summary s
    JOIN member m ON m.id=s.member_id
    JOIN selection_round sr ON sr.selection_id=s.selection_id
    JOIN contest c ON c.id=sr.contest_id
    LEFT JOIN result r ON r.contest_id=c.id AND r.member_id=s.member_id
    LEFT JOIN source_batch b ON b.id=r.batch_id
    LEFT JOIN selection_round_score rs ON rs.selection_id=s.selection_id AND rs.contest_id=c.id AND rs.member_id=s.member_id
    WHERE s.selection_id=$1
    GROUP BY s.member_id,m.code,m.display_name,s.status,s.valid_rounds,s.median_pct,s.q1_pct
    ORDER BY s.median_pct DESC NULLS LAST,s.member_id`

// Summary reads the live comparison in the caller's transaction so the
// publishing path can save exactly the evidence shown in a preview.
func Summary(ctx context.Context, tx pgx.Tx, id int64) (*Result, error) {
	out := &Result{RuleVersion: "v1"}
	err := tx.QueryRow(ctx, definitionSQL+" WHERE s.id=$1", id).Scan(
		&out.ID, &out.Title, &out.MinRounds, &out.MemberIDs, &out.ContestIDs, &out.LockedAt)
	if err != nil {
		return nil, err
	}
	// A paper may have been verified after selection creation.
	var repeated bool
	err = tx.QueryRow(ctx, `SELECT now(),EXISTS(
      SELECT 1 FROM (
        SELECT c.id,array_agg(cp.problem_id ORDER BY cp.problem_id) AS paper
        FROM selection_round sr JOIN contest c ON c.id=sr.contest_id
        JOIN contest_problem cp ON cp.contest_id=c.id
        WHERE sr.selection_id=$1 AND c.problem_list_verified GROUP BY c.id
      ) sets GROUP BY sets.paper HAVING count(*)>1)`, id).Scan(&out.AsOf, &repeated)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, scoresSQL, id)
	if err != nil {
		return nil, err
	}
	out.Candidates, err = pgx.CollectRows(rows, pgx.RowToStructByPos[Candidate])
	if err != nil {
		return nil, err
	}
	for _, c := range out.Candidates {
		if c.Status == "comparable" || c.Status == "insufficient_peers" {
			out.CohortSize++
		}
	}
	switch {
	case repeated:
		out.Warning = "核验后发现重复题单，请重新选择不同比赛"
	case out.LockedAt == nil:
		out.Warning = "本批次的参赛范围尚未锁定"
	case len(out.ContestIDs) < out.MinRounds:
		out.Warning = "已选场次数量不足，暂不计算选拔分"
	case out.CohortSize < 2:
		out.Warning = "完整参赛的候选人不足两名，请检查终榜及缺场记录"
	case out.CohortSize < len(out.MemberIDs):
		out.Warning = "部分候选人缺少有效名次，当前结果仅供试算"
	}
	out.Provisional = out.Warning != ""
	return out, nil
}

func (s service) get(w http.ResponseWriter, r *http.Request) {
	s.read(w, r, func(ctx context.Context, tx pgx.Tx, id int64) (any, error) {
		return Summary(ctx, tx, id)
	})
}
