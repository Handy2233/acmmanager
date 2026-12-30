package passive

import (
	"errors"
	"net/http"
	"regexp"
	"time"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
)

var (
	errEvent    = errors.New("invalid observation")
	errConflict = errors.New("observation conflicts with an existing record")
	problem     = regexp.MustCompile(`^[A-Z][A-Z0-9_]{1,99}$`)
)

type event struct {
	UID     string   `json:"uid"`
	ID      string   `json:"submissionId"`
	Problem string   `json:"problemKey"`
	At      int64    `json:"submittedAt"`
	Mode    string   `json:"mode"`
	Verdict string   `json:"verdict"`
	Score   *float64 `json:"score"`
}

func (e event) valid() bool {
	if _, err := httpx.ParseID(e.ID); err != nil || !problem.MatchString(e.Problem) || e.At <= 0 || e.At > time.Now().Unix()+120 {
		return false
	}
	if e.Score != nil && (*e.Score < 0 || *e.Score > 1e9 || e.Verdict == "PENDING") {
		return false
	}
	switch e.Mode {
	case "contest", "practice", "virtual", "unofficial":
	default:
		return false
	}
	switch e.Verdict {
	case "PENDING", "AC", "WA", "TLE", "MLE", "RE", "CE", "OLE", "PE", "PARTIAL", "UKE", "UNACCEPTED", "INVALID":
		return true
	}
	return false
}

// A retry can add a missing score or promote a pending observation. A
// replay can never erase a terminal verdict or modify a coach's evidence.
func (s service) receive(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	raw := r.Header.Get("Authorization")
	if len(raw) != 50 || raw[:7] != "Bearer " {
		fail(w, r, errDevice)
		return
	}
	var e event
	if !httpx.DecodeLimit(w, r, &e, 2048) {
		return
	}
	ctx := r.Context()
	tx, err := s.db.Begin(ctx)
	if err != nil {
		fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	o, err := identify(ctx, tx, raw[7:], true)
	if err != nil {
		fail(w, r, err)
		return
	}
	if !e.valid() || e.UID != o.UID || o.PairedAt == nil || e.At < o.PairedAt.Unix()-120 {
		fail(w, r, errEvent)
		return
	}
	var status string
	var score *float64
	err = tx.QueryRow(ctx, `INSERT INTO luogu_observation AS prev
    (account_id,external_id,problem_key,submitted_at,mode,verdict,score)
    VALUES ($1,$2,$3,$4,$5,$6,$7)
    ON CONFLICT (account_id,external_id) DO UPDATE SET
       verdict=CASE WHEN prev.verdict='PENDING' THEN excluded.verdict ELSE prev.verdict END,
       score=coalesce(prev.score,excluded.score),
       observed_at=CASE WHEN (prev.verdict='PENDING' AND excluded.verdict<>'PENDING') OR
          (prev.score IS NULL AND excluded.score IS NOT NULL) THEN clock_timestamp() ELSE prev.observed_at END
    WHERE prev.problem_key=excluded.problem_key AND prev.submitted_at=excluded.submitted_at
      AND prev.mode=excluded.mode AND (prev.verdict=excluded.verdict OR prev.verdict='PENDING' OR excluded.verdict='PENDING')
      AND (prev.score IS NULL OR excluded.score IS NULL OR prev.score=excluded.score)
    RETURNING verdict,score`, o.Account, e.ID, e.Problem, time.Unix(e.At, 0), e.Mode, e.Verdict, e.Score).Scan(&status, &score)
	if errors.Is(err, pgx.ErrNoRows) {
		fail(w, r, errConflict)
		return
	}
	if err == nil {
		_, err = tx.Exec(ctx, "UPDATE luogu_device SET last_upload_at=clock_timestamp() WHERE account_id=$1", o.Account)
	}
	if err == nil {
		err = tx.Commit(ctx)
	}
	if err != nil {
		fail(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type observation struct {
	ID         int64     `json:"id,string"`
	Submission string    `json:"submissionId"`
	Problem    string    `json:"problemKey"`
	At         time.Time `json:"submittedAt"`
	Mode       string    `json:"mode"`
	Verdict    string    `json:"verdict"`
	Score      *float64  `json:"score"`
	Reviewed   bool      `json:"reviewed"`
}
type overview struct {
	State   string        `json:"state"`
	Expires *time.Time    `json:"expiresAt"`
	Last    *time.Time    `json:"lastUploadAt"`
	Items   []observation `json:"items"`
	More    bool          `json:"more"`
}

func (s service) list(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u := httpx.Actor(r)
	if u.ID <= 0 || u.Archived || u.Role != "member" && u.Role != "coach" {
		httpx.Error(w, r, 403, "FORBIDDEN", "仅本人或教练可查看上报记录")
		return
	}
	id, ok := httpx.ID(w, r, "accountId")
	if !ok {
		return
	}
	var before int64
	if r.URL.Query().Has("before") {
		var err error
		before, err = httpx.ParseID(r.URL.Query().Get("before"))
		if err != nil {
			httpx.Error(w, r, 400, "INVALID_CURSOR", "分页位置无效")
			return
		}
	}
	ctx := r.Context()
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		fail(w, r, err)
		return
	}
	defer tx.Rollback(ctx)
	var v overview
	err = tx.QueryRow(ctx, `SELECT CASE WHEN d.expires_at IS NULL THEN 'off' WHEN d.expires_at<=now() THEN 'expired'
   WHEN d.paired_at IS NULL THEN 'pending' ELSE 'paired' END,d.expires_at,d.last_upload_at
   FROM (SELECT a.id `+eligible+`AND a.id=$1 AND (m.id=$2 OR $3)) a LEFT JOIN luogu_device d ON d.account_id=a.id`, id, u.ID, u.Role == "coach").Scan(&v.State, &v.Expires, &v.Last)
	if err != nil {
		fail(w, r, err)
		return
	}
	rows, err := tx.Query(ctx, `SELECT o.id,o.external_id,o.problem_key,o.submitted_at,o.mode,o.verdict,o.score,s.external_id IS NOT NULL
    FROM luogu_observation o LEFT JOIN submission s ON s.platform='luogu' AND s.account_id=o.account_id AND s.external_id=o.external_id
    WHERE o.account_id=$1 AND ($2::bigint=0 OR o.id<$2) ORDER BY o.id DESC LIMIT 101`, id, before)
	if err != nil {
		fail(w, r, err)
		return
	}
	v.Items, err = pgx.CollectRows(rows, pgx.RowToStructByPos[observation])
	if err != nil {
		fail(w, r, err)
		return
	}
	if len(v.Items) > 100 {
		v.More = true
		v.Items = v.Items[:100]
	}
	httpx.JSON(w, 200, v)
}
