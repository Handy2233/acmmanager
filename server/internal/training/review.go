package training

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"strings"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
)

type taskState struct {
	decision            string
	opened, due, solved bool
}

// Follow contest import's lock order (event then assignment) to avoid racing
// a rejudge. Read the new result in a fresh statement once locks are held.
func lockTask(ctx context.Context, tx pgx.Tx, id, owner int64) (taskState, error) {
	var st taskState
	var phase string
	err := tx.QueryRow(ctx, `SELECT c.phase FROM contest c JOIN task t ON t.contest_id=c.id
       WHERE t.id=$1 AND ($2::bigint=0 OR t.member_id=$2) FOR SHARE OF c`, id, owner).Scan(&phase)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return st, err
	}
	if phase != "" && phase != "final" {
		return st, conflict("关联比赛已取消或尚未定榜，暂停核验该任务")
	}
	err = tx.QueryRow(ctx, `SELECT t.decision,t.opens_at<=clock_timestamp(),t.due_at<=clock_timestamp()
        FROM task t JOIN member m ON m.id=t.member_id
        WHERE t.id=$1 AND ($2::bigint=0 OR t.member_id=$2) AND m.archived_at IS NULL AND m.role='member'
        FOR UPDATE OF t FOR SHARE OF m`, id, owner).Scan(&st.decision, &st.opened, &st.due)
	if err != nil || phase == "" {
		return st, err
	}
	err = tx.QueryRow(ctx, `SELECT EXISTS(
        SELECT FROM task t
        JOIN contest_problem cp ON cp.contest_id=t.contest_id AND cp.problem_id=t.problem_id
        JOIN result r ON r.contest_id=t.contest_id AND r.member_id=t.member_id
        JOIN result_cell c ON c.contest_id=r.contest_id AND c.entry_key=r.entry_key AND c.label=cp.label
        WHERE t.id=$1 AND c.outcome='solved')`, id).Scan(&st.solved)
	return st, err
}

func (s service) claim(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Claim string `json:"claim"`
	}
	id, ok := httpx.ID(w, r, "id")
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	in.Claim = strings.TrimSpace(in.Claim)
	if in.Claim == "" || !textOK(in.Claim, 1000) {
		failure(w, r, validation("请填写 1 至 1000 字的完成情况或凭证说明"))
		return
	}
	memberID := httpx.Actor(r).ID
	s.write(w, r, 200, func(ctx context.Context, tx pgx.Tx) (int64, error) {
		st, err := lockTask(ctx, tx, id, memberID)
		if err != nil {
			return 0, err
		}
		if st.decision != "unknown" {
			return 0, conflict("任务已经核验，如需更正请联系教练")
		}
		if !st.opened {
			return 0, validation("任务尚未开始")
		}
		if st.solved {
			return 0, conflict("本题赛内已通过，请联系教练核对补题任务")
		}
		// Late claims are allowed. The server timestamp is when the member
		// submitted their explanation, not when the problem was solved.
		_, err = tx.Exec(ctx, "UPDATE task SET claim=$2,claimed_at=clock_timestamp() WHERE id=$1", id, in.Claim)
		if err != nil {
			return 0, err
		}
		return id, httpx.Audit(ctx, tx, memberID, "task.claim", fmt.Sprintf("task:%d", id), map[string]bool{"pastDue": st.due})
	})
}

func (s service) decide(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Decision string `json:"decision"`
		Evidence string `json:"evidence"`
	}
	id, ok := httpx.ID(w, r, "id")
	if !ok || !httpx.Decode(w, r, &in) {
		return
	}
	in.Evidence = strings.TrimSpace(in.Evidence)
	if in.Evidence == "" || !textOK(in.Evidence, 500) {
		failure(w, r, validation("请填写 1 至 500 字的核验依据或重新核验理由"))
		return
	}
	actor := httpx.Actor(r).ID
	s.write(w, r, 200, func(ctx context.Context, tx pgx.Tx) (int64, error) {
		st, err := lockTask(ctx, tx, id, 0)
		if err != nil {
			return 0, err
		}
		if st.decision != "unknown" && in.Decision != "unknown" {
			return 0, conflict("已有核验结论，请先重新打开任务")
		}
		if st.solved && in.Decision != "excused" && in.Decision != "unknown" {
			return 0, conflict("赛内已通过，请豁免该补题任务")
		}
		switch in.Decision {
		case "on_time":
			if !st.opened {
				return 0, validation("任务尚未开始，不能认定已完成")
			}
		case "late", "missed":
			if !st.due {
				return 0, validation("未到截止时间，不能认定迟交或未交")
			}
		case "excused":
		case "unknown":
			if st.decision == "unknown" {
				return 0, conflict("当前任务已处于待核状态")
			}
		default:
			return 0, validation("不支持的核验结论")
		}
		_, err = tx.Exec(ctx, `UPDATE task SET decision=$2,evidence=jsonb_build_object(
            'reviewerId',$3::text,'text',$4::text) WHERE id=$1`, id, in.Decision, strconv.FormatInt(actor, 10), in.Evidence)
		if err != nil {
			return 0, err
		}
		return id, httpx.Audit(ctx, tx, actor, "task.decision", fmt.Sprintf("task:%d", id),
			map[string]string{"before": st.decision, "after": in.Decision, "evidence": in.Evidence})
	})
}
