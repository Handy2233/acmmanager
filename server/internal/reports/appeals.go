package reports

import (
	"net/http"
	"strconv"
	"strings"
	"time"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
)

type appeal struct {
	ID         string     `json:"id"`
	MemberID   string     `json:"memberId"`
	Kind       string     `json:"kind"`
	ObjectID   string     `json:"objectId"`
	Reason     string     `json:"reason"`
	CreatedAt  time.Time  `json:"createdAt"`
	Resolution *string    `json:"resolution"`
	ResolvedAt *time.Time `json:"resolvedAt"`
	ResolvedBy *string    `json:"resolvedBy"`
}

func (s service) appeals(w http.ResponseWriter, r *http.Request) {
	if !canRead(w, r) {
		return
	}
	actor := httpx.Actor(r)
	rows, err := list[appeal](r.Context(), s.db, `SELECT a.id::text,a.member_id::text,a.kind,a.object_id::text,a.reason,a.created_at,
         a.resolution,a.resolved_at,m.display_name
         FROM appeal a LEFT JOIN member m ON a.resolved_by=m.id
         WHERE $1 OR a.member_id=$2 ORDER BY a.resolved_at IS NULL DESC,a.created_at DESC,a.id DESC`, actor.Role == "coach", actor.ID)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, 200, rows)
}

func (s service) requestCorrection(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r)
	if actor.Role != "member" {
		httpx.Error(w, r, 403, "FORBIDDEN", "请由队员本人提出更正申请")
		return
	}
	var in struct{ Kind, ObjectID, Reason string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Reason = strings.TrimSpace(in.Reason)
	objectID, err := httpx.ParseID(in.ObjectID)
	if err != nil || !text(in.Reason) {
		fail(w, r, invalid("请选择记录并填写 1 至 1000 字更正理由"))
		return
	}
	// The object ID alone grants no access. Even a missing score can be
	// disputed by a member listed on the original attendance roster.
	var check string
	switch in.Kind {
	case "contest":
		check = `SELECT 1 FROM attendance a JOIN contest c ON a.contest_id=c.id WHERE c.id=$1 AND a.member_id=$2 AND c.ends_at<=now() AND c.phase<>'cancelled'`
	case "result":
		check = `SELECT 1 FROM contest c WHERE c.id=$1 AND c.phase='final' AND (
          EXISTS(SELECT 1 FROM attendance WHERE contest_id=c.id AND member_id=$2)
          OR EXISTS(SELECT 1 FROM result WHERE contest_id=c.id AND member_id=$2))`
	case "task":
		check = `SELECT 1 FROM task WHERE id=$1 AND member_id=$2`
	case "growth":
		check = `SELECT 1 FROM report_snapshot WHERE id=$1 AND member_id=$2 AND purpose='growth'`
	default:
		fail(w, r, invalid("不支持的更正类型"))
		return
	}
	ctx := r.Context()
	var id int64
	err = pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var one int
		if e := tx.QueryRow(ctx, check, objectID, actor.ID).Scan(&one); e != nil {
			return e
		}
		if e := tx.QueryRow(ctx, `INSERT INTO appeal(member_id,kind,object_id,reason)
          VALUES($1,$2,$3,$4) RETURNING id`, actor.ID, in.Kind, objectID, in.Reason).Scan(&id); e != nil {
			return e
		}
		return httpx.Audit(ctx, tx, actor.ID, "appeal.create", "appeal:"+strconv.FormatInt(id, 10),
			map[string]string{"kind": in.Kind, "objectId": in.ObjectID})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, id, 201)
}

func (s service) resolve(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct{ Resolution string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Resolution = strings.TrimSpace(in.Resolution)
	if !text(in.Resolution) {
		fail(w, r, invalid("请填写 1 至 1000 字处理结论"))
		return
	}
	actor := httpx.Actor(r)
	ctx := r.Context()
	// Closing an appeal never mutates a training fact or published snapshot.
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var target int64
		err := tx.QueryRow(ctx, `UPDATE appeal SET resolution=$1,resolved_at=now(),resolved_by=$2
            WHERE id=$3 AND resolved_at IS NULL RETURNING member_id`, in.Resolution, actor.ID, id).Scan(&target)
		if err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, actor.ID, "appeal.resolve", "appeal:"+strconv.FormatInt(id, 10), map[string]int64{"memberId": target})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	reply(w, id, 200)
}

type auditSummary struct {
	ID         string    `json:"id"`
	RecordedAt time.Time `json:"recordedAt"`
	Actor      string    `json:"actor"`
	Action     string    `json:"action"`
	ObjectKey  string    `json:"objectKey"`
}

func (s service) audit(w http.ResponseWriter, r *http.Request) {
	// Account and session management are isolated from coach-facing logs.
	rows, err := list[auditSummary](r.Context(), s.db, `SELECT a.id::text,a.recorded_at,coalesce(m.display_name,'系统'),a.action,a.object_key
       FROM audit_event a LEFT JOIN member m ON a.actor_id=m.id
       WHERE a.action NOT LIKE 'member.%' AND a.action NOT LIKE 'account.%'
       ORDER BY a.recorded_at DESC,a.id DESC LIMIT 100`)
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, 200, rows)
}
