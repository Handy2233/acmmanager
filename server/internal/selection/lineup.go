package selection

import (
	"context"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"
)

type coverage struct {
	ProblemID  string   `json:"problemId"`
	Name       string   `json:"name"`
	Topics     []string `json:"topics"`
	SolvedBy   []string `json:"solvedBy"`
	UnknownFor []string `json:"unknownFor"`
	Category   string   `json:"category"`
}

type lineup struct {
	Covered            int        `json:"covered"`
	Total              int        `json:"total"`
	Unknown            int        `json:"unknown"`
	ExcludedContestIDs []string   `json:"excludedContestIds"`
	Problems           []coverage `json:"problems"`
}

func (s service) lineup(w http.ResponseWriter, r *http.Request) {
	args := r.URL.Query()["memberIds"]
	if len(args) != 1 {
		fail(w, r, validation("请以逗号分隔三个队员编号"))
		return
	}
	trio, ok := ids(strings.Split(args[0], ","))
	if !ok || len(trio) != 3 {
		fail(w, r, validation("必须选择三名不同的候选人"))
		return
	}
	s.read(w, r, func(ctx context.Context, tx pgx.Tx, id int64) (any, error) {
		return coverageFor(ctx, tx, id, trio)
	})
}

func coverageFor(ctx context.Context, tx pgx.Tx, id int64, trio []int64) (*lineup, error) {
	var count int
	err := tx.QueryRow(ctx, `SELECT (
        SELECT count(*) FROM selection_member WHERE selection_id=s.id AND member_id=ANY($2::bigint[])
    ) FROM selection s WHERE s.id=$1`, id, trio).Scan(&count)
	if err != nil {
		return nil, err
	}
	if count != 3 {
		return nil, validation("三名队员都必须在本批次候选名单内")
	}

	var out lineup
	// Exclude the same rounds ignored by lineup_coverage: the full paper
	// must be available, with a committed individual entry for each member.
	err = tx.QueryRow(ctx, `SELECT ARRAY(
        SELECT sr.contest_id::text FROM selection_round sr
        JOIN contest c ON c.id=sr.contest_id
        WHERE sr.selection_id=$1 AND NOT EXISTS(
            SELECT 1 FROM solo_problem_outcome o
            WHERE o.contest_id=sr.contest_id AND o.member_id=ANY($2::bigint[])
            GROUP BY o.problem_id HAVING count(*)=3
        )
        ORDER BY c.starts_at,c.id
    )`, id, trio).Scan(&out.ExcludedContestIDs)
	if err != nil {
		return nil, err
	}
	rows, err := tx.Query(ctx, `SELECT c.problem_id::text,p.name,p.topics,c.solved_by::text[],c.unknown_for::text[],c.category
        FROM lineup_coverage($1,$2::bigint[]) c JOIN problem p ON p.id=c.problem_id ORDER BY c.problem_id`, id, trio)
	if err != nil {
		return nil, err
	}
	out.Problems, err = pgx.CollectRows(rows, pgx.RowToStructByPos[coverage])
	if err != nil {
		return nil, err
	}
	out.Total = len(out.Problems)
	for _, p := range out.Problems {
		if len(p.SolvedBy) != 0 {
			out.Covered++
		}
		if p.Category == "unknown" {
			out.Unknown++
		}
	}
	return &out, nil
}
