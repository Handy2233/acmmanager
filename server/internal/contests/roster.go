package contests

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/httpx"
)

func (s *service) replaceRoster(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		MemberIDs []string `json:"memberIds"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.MemberIDs == nil {
		failure(w, r, invalid("请提交应到队员编号列表。空数组表示清空未核验的名单"))
		return
	}
	ids := []int64{}
	if len(in.MemberIDs) > 0 {
		var err error
		ids, err = checkMembers(in.MemberIDs)
		if err != nil {
			failure(w, r, err)
			return
		}
	}
	ctx := r.Context()
	err := s.write(ctx, func(tx pgx.Tx) error {
		return applyRoster(ctx, tx, id, httpx.Actor(r).ID, ids, in.MemberIDs)
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	replyID(w, 200, id)
}

// Keep attendance edits independent of observed participation. A new roster
// must not erase an already reviewed obligation or its supporting records.
func applyRoster(ctx context.Context, tx pgx.Tx, id, actorID int64, ids []int64, codes []string) error {
	var phase string
	var discovered bool
	err := tx.QueryRow(ctx, `SELECT c.phase,EXISTS(SELECT FROM contest_automation WHERE contest_id=c.id)
	    FROM contest c WHERE c.id=$1 AND c.format='solo' FOR UPDATE`, id).Scan(&phase, &discovered)
	if err != nil {
		return err
	}
	if !discovered {
		return conflict("仅自动收录的比赛可以调整应到名单")
	}
	if phase == "cancelled" || phase == "final" {
		return conflict("已取消或已定榜的比赛不能调整应到名单")
	}
	before, err := rowsOf[attendanceEntry](ctx, tx, `SELECT member_id::text,status FROM attendance
	    WHERE contest_id=$1 ORDER BY member_id FOR UPDATE`, id)
	if err != nil {
		return err
	}
	var protected bool
	err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM attendance a
	    WHERE a.contest_id=$1 AND a.member_id<>ALL($2::bigint[]) AND (
	       a.status<>'unknown' OR a.reviewed_by IS NOT NULL
	       OR EXISTS(SELECT FROM result WHERE contest_id=a.contest_id AND member_id=a.member_id)
	       OR EXISTS(SELECT FROM task WHERE contest_id=a.contest_id AND member_id=a.member_id)
	       OR EXISTS(SELECT FROM appeal WHERE kind='contest' AND object_id=a.contest_id
	          AND member_id=a.member_id AND resolved_at IS NULL)))`, id, ids).Scan(&protected)
	if err != nil {
		return err
	}
	if protected {
		return conflict("不能移除已有点名、成绩、补题任务或待处理考勤异议的队员")
	}
	// Existing archived members may stay for historical review. Only active
	// team members may be added to a new obligation.
	tag, err := tx.Exec(ctx, `SELECT m.id FROM member m WHERE m.id=ANY($2::bigint[])
	    AND ((m.role='member' AND m.archived_at IS NULL) OR
	        EXISTS(SELECT FROM attendance WHERE contest_id=$1 AND member_id=m.id))
	    ORDER BY m.id FOR SHARE`, id, ids)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != int64(len(ids)) {
		return invalid("名单包含未找到、已停用或非队员的账号")
	}
	removed, err := tx.Exec(ctx, `DELETE FROM attendance WHERE contest_id=$1 AND member_id<>ALL($2::bigint[])`, id, ids)
	if err != nil {
		return err
	}
	added, err := tx.Exec(ctx, `INSERT INTO attendance(contest_id,member_id)
	    SELECT $1,member_id FROM unnest($2::bigint[]) AS x(member_id)
	    ON CONFLICT(contest_id,member_id) DO NOTHING`, id, ids)
	if err != nil || added.RowsAffected()+removed.RowsAffected() == 0 {
		return err
	}
	return httpx.Audit(ctx, tx, actorID, "contest.roster", "contest:"+idString(id),
		map[string]any{"before": before, "memberIds": codes})
}
