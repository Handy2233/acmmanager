package training

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/problem"
	"github.com/jackc/pgx/v5"
)

type assignment struct {
	MemberIDs   []string  `json:"memberIds"`
	Kind        string    `json:"kind"`
	OpensAt     time.Time `json:"opensAt"`
	DueAt       time.Time `json:"dueAt"`
	ContestID   string    `json:"contestId"`
	ProblemID   string    `json:"problemId"`
	Name        string    `json:"name"`
	Topics      []string  `json:"topics"`
	Band        string    `json:"band"`
	Platform    string    `json:"platform"`
	ExternalKey string    `json:"externalKey"`
}

func (s service) assign(w http.ResponseWriter, r *http.Request) {
	var in assignment
	if !httpx.Decode(w, r, &in) {
		return
	}
	if len(in.MemberIDs) == 0 || len(in.MemberIDs) > 2000 {
		failure(w, r, validation("请选择 1 至 2000 名队员"))
		return
	}
	members := make([]int64, len(in.MemberIDs))
	seen := make(map[int64]bool, len(members))
	for i, raw := range in.MemberIDs {
		id, err := httpx.ParseID(raw)
		if err != nil || seen[id] {
			failure(w, r, validation("队员编号无效或重复"))
			return
		}
		members[i] = id
		seen[id] = true
	}
	s.write(w, r, http.StatusCreated, func(ctx context.Context, tx pgx.Tx) (int64, error) {
		return in.create(ctx, tx, members, httpx.Actor(r).ID)
	})
}

func (in assignment) create(ctx context.Context, tx pgx.Tx, members []int64, actor int64) (int64, error) {
	var problemID, contestID int64
	var err error
	in.OpensAt = in.OpensAt.Truncate(time.Microsecond)
	in.DueAt = in.DueAt.Truncate(time.Microsecond)
	switch in.Kind {
	case "practice":
		if in.ContestID != "" || in.ProblemID != "" {
			return 0, validation("日常任务请直接指定题目平台和题号")
		}
		in.ExternalKey = problem.NormalizeKey(in.Platform, in.ExternalKey)
		in.Name = strings.TrimSpace(in.Name)
		if strings.IndexFunc(in.Name+in.Band, unicode.IsControl) >= 0 {
			return 0, problem.ErrInvalid
		}
		problemID, err = problem.Ensure(ctx, tx, problem.Ref{
			Platform: in.Platform, ExternalKey: in.ExternalKey, Name: in.Name,
			Topics: in.Topics, Band: in.Band, Curated: true,
		})
		if err != nil {
			return 0, err
		}
	case "upsolve":
		contestID, err = httpx.ParseID(in.ContestID)
		if err != nil {
			return 0, validation("请选择有效的补题场次")
		}
		problemID, err = httpx.ParseID(in.ProblemID)
		if err != nil {
			return 0, validation("请选择本场比赛的题目")
		}
		if err = in.resolveUpsolve(ctx, tx, members, contestID, problemID); err != nil {
			return 0, err
		}
	default:
		return 0, validation("任务类型应为 practice 或 upsolve")
	}
	if in.OpensAt.IsZero() || in.DueAt.IsZero() || in.OpensAt.Year() < 1 || !in.OpensAt.Before(in.DueAt) {
		return 0, validation("请填写有效的起止时间，截止时间应晚于开始时间")
	}

	rows, err := tx.Query(ctx, `INSERT INTO task
        (member_id,problem_id,kind,contest_id,opens_at,due_at,platform,problem_key)
        SELECT id,$2,$3,nullif($4::bigint,0),$5,$6,$7,$8
        FROM member WHERE id=ANY($1::bigint[]) AND role='member' AND archived_at IS NULL
        ORDER BY id FOR SHARE RETURNING id`,
		members, problemID, in.Kind, contestID, in.OpensAt, in.DueAt, in.Platform, in.ExternalKey)
	if err != nil {
		return 0, err
	}
	ids, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return 0, err
	}
	if len(ids) != len(members) {
		return 0, validation("名单包含不存在、已归档或非队员的账号，未分配任务")
	}
	return ids[0], httpx.Audit(ctx, tx, actor, "task.assign", fmt.Sprintf("problem:%d", problemID),
		map[string]any{"kind": in.Kind, "contestId": contestID, "memberIds": members, "taskIds": ids, "opensAt": in.OpensAt, "dueAt": in.DueAt})
}

// A task is explicitly tied to a published contest problem. Lock the event
// against a concurrent correction, then check eligibility using current facts.
func (in *assignment) resolveUpsolve(ctx context.Context, tx pgx.Tx, members []int64, contestID, problemID int64) error {
	var starts, ends time.Time
	var label string
	err := tx.QueryRow(ctx, `SELECT c.starts_at,c.ends_at,cp.label,ref.platform,ref.external_key
        FROM contest c JOIN contest_problem cp ON cp.contest_id=c.id
        JOIN problem_ref ref ON ref.problem_id=cp.problem_id
        WHERE c.id=$1 AND cp.problem_id=$2 AND c.format='solo' AND c.phase='final' AND c.ends_at<=now()
        ORDER BY (ref.platform=c.platform) DESC,ref.platform,ref.external_key LIMIT 1 FOR SHARE OF c`,
		contestID, problemID).Scan(&starts, &ends, &label, &in.Platform, &in.ExternalKey)
	if errors.Is(err, pgx.ErrNoRows) {
		return validation("补题须关联已结束且已定榜的个人赛和对应场内题目")
	}
	if err != nil {
		return err
	}
	if in.OpensAt.IsZero() {
		in.OpensAt = ends
	}
	if in.DueAt.IsZero() {
		in.DueAt = in.OpensAt.Add(168 * time.Hour)
	}
	if in.OpensAt.Before(ends) {
		return validation("补题窗口不能早于比赛结束时间")
	}

	// A day-only log from the same date is not proof of a pre-contest solve.
	var eligible int
	err = tx.QueryRow(ctx, `WITH participants AS (
            SELECT contest_id,member_id FROM attendance WHERE contest_id=$1
            UNION
            SELECT r.contest_id,r.member_id FROM result r
            JOIN source_batch b ON b.id=r.batch_id AND b.phase='committed'
            WHERE r.contest_id=$1 AND r.format='solo'
        ) SELECT count(*) FROM participants a
        WHERE a.member_id=ANY($2::bigint[]) AND NOT EXISTS (
            SELECT FROM result r JOIN result_cell rc USING(contest_id,entry_key)
            WHERE r.contest_id=a.contest_id AND r.member_id=a.member_id AND rc.label=$3 AND rc.outcome='solved'
        ) AND NOT EXISTS (
            SELECT FROM training_log l WHERE l.member_id=a.member_id AND l.problem_id=$4
            AND l.reviewed_by IS NOT NULL AND l.outcome='solved'
            AND l.practiced_on<($5::timestamptz AT TIME ZONE 'Asia/Shanghai')::date
        ) AND NOT EXISTS (
            SELECT FROM oj_account o JOIN submission s ON s.account_id=o.id
            JOIN problem_ref ref ON ref.platform=s.platform AND ref.external_key=s.problem_key
            JOIN source_batch b ON b.id=s.batch_id AND b.phase='committed'
            WHERE o.member_id=a.member_id AND o.verified_at IS NOT NULL AND s.is_final AND s.verdict='AC'
            AND (o.disabled_at IS NULL OR s.submitted_at<o.disabled_at)
            AND ref.problem_id=$4 AND s.submitted_at<$5
        )`, contestID, members, label, problemID, starts).Scan(&eligible)
	if err != nil {
		return err
	}
	if eligible != len(members) {
		return validation("请只选择有本场成绩或在应到名单内、且赛前及赛内均未确认通过该题的队员")
	}
	return nil
}
