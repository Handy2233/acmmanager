package training

import (
	"net/http"
	"time"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
)

type task struct {
	ID           string     `json:"id"`
	MemberID     string     `json:"memberId"`
	ProblemID    string     `json:"problemId"`
	Name         string     `json:"name"`
	Topics       []string   `json:"topics"`
	Band         string     `json:"band"`
	Platform     string     `json:"platform"`
	ExternalKey  string     `json:"externalKey"`
	Kind         string     `json:"kind"`
	ContestID    *string    `json:"contestId"`
	OpensAt      time.Time  `json:"opensAt"`
	DueAt        time.Time  `json:"dueAt"`
	Decision     string     `json:"decision"`
	Evidence     string     `json:"evidence"`
	Claim        string     `json:"claim"`
	ClaimedAt    *time.Time `json:"claimedAt"`
	VerifiedACAt *time.Time `json:"verifiedACAt"`
}

type trainingLog struct {
	ID          string `json:"id"`
	MemberID    string `json:"memberId"`
	ProblemID   string `json:"problemId"`
	Name        string `json:"name"`
	Platform    string `json:"platform"`
	ExternalKey string `json:"externalKey"`
	PracticedOn string `json:"practicedOn"`
	Outcome     string `json:"outcome"`
	Note        string `json:"note"`
	Reviewed    bool   `json:"reviewed"`
	ETag        string `json:"etag"`
}

// Include the row identity and all editable evidence. Use the same expression
// in the list and in the locked review so another log's tag cannot be reused.
const logTagSQL = `'"' || encode(sha256(convert_to(to_jsonb(l)::text, 'UTF8')), 'hex') || '"'`

func list[T any](s service, w http.ResponseWriter, r *http.Request, sql string) {
	actor := httpx.Actor(r)
	if actor.ID <= 0 || (actor.Role != "member" && actor.Role != "coach") {
		httpx.Error(w, r, 403, "FORBIDDEN", "无权查看训练记录")
		return
	}
	memberID := actor.ID
	if actor.Role == "coach" {
		memberID = 0
	}
	rows, err := s.db.Query(r.Context(), sql, memberID)
	if err != nil {
		failure(w, r, err)
		return
	}
	records, err := pgx.CollectRows(rows, pgx.RowToStructByPos[T])
	if err != nil {
		failure(w, r, err)
		return
	}
	if records == nil {
		records = []T{}
	}
	httpx.JSON(w, 200, records)
}

// Match receipts by canonical problem, verified owner and exact task window.
// Course logs without an actual submission timestamp never produce verifiedACAt.
func (s service) tasks(w http.ResponseWriter, r *http.Request) {
	list[task](s, w, r, `SELECT t.id::text,t.member_id::text,t.problem_id::text,p.name,p.topics,coalesce(p.band,''),
      coalesce(t.platform,ref.platform,''),coalesce(t.problem_key,ref.external_key,''),t.kind,t.contest_id::text,
      t.opens_at,t.due_at,t.decision,coalesce(t.evidence->>'text',''),t.claim,t.claimed_at,
      (SELECT min(sub.submitted_at)
       FROM oj_account a
       JOIN submission sub ON sub.account_id=a.id AND sub.platform=a.platform
       JOIN problem_ref pr ON pr.platform=sub.platform AND pr.external_key=sub.problem_key
       JOIN source_batch b ON b.id=sub.batch_id AND b.phase='committed'
       WHERE a.member_id=t.member_id AND a.verified_at IS NOT NULL AND pr.problem_id=t.problem_id
         AND (a.disabled_at IS NULL OR sub.submitted_at<a.disabled_at)
         AND sub.is_final AND sub.verdict='AC' AND sub.submitted_at>=t.opens_at
         AND sub.submitted_at<t.due_at AND sub.submitted_at<=now())
    FROM task t JOIN problem p ON p.id=t.problem_id
    LEFT JOIN contest c ON c.id=t.contest_id
    LEFT JOIN LATERAL (
        SELECT platform,external_key FROM problem_ref WHERE problem_id=t.problem_id
        ORDER BY platform,external_key LIMIT 1
    ) ref ON t.platform IS NULL
    WHERE ($1::bigint=0 OR t.member_id=$1) AND c.phase IS DISTINCT FROM 'cancelled'
    ORDER BY t.due_at DESC,t.id DESC`)
}

func (s service) logs(w http.ResponseWriter, r *http.Request) {
	list[trainingLog](s, w, r, `SELECT l.id::text,l.member_id::text,l.problem_id::text,
        coalesce(nullif(l.claimed_name,''),p.name),coalesce(l.platform,ref.platform,''),
        coalesce(l.problem_key,ref.external_key,''),to_char(l.practiced_on,'YYYY-MM-DD'),
        l.outcome,l.note,l.reviewed_by IS NOT NULL,`+logTagSQL+`
    FROM training_log l JOIN problem p ON p.id=l.problem_id
    LEFT JOIN LATERAL (
        SELECT platform,external_key FROM problem_ref WHERE problem_id=l.problem_id
        ORDER BY platform,external_key LIMIT 1
    ) ref ON l.platform IS NULL
    WHERE $1::bigint=0 OR l.member_id=$1
    ORDER BY l.practiced_on DESC,l.id DESC`)
}
