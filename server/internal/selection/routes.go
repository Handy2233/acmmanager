// Package selection manages immutable comparisons of a fixed set of
// contestants over shared, individual rounds. Only coaches may inspect them.
package selection

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/httpx"
)

type service struct{ db *pgxpool.Pool }

func Register(mux *http.ServeMux, db *pgxpool.Pool) {
	s := service{db}
	mux.HandleFunc("GET /api/v1/selections", httpx.RequireCoach(s.list))
	mux.HandleFunc("POST /api/v1/selections", httpx.RequireCoach(s.create))
	mux.HandleFunc("GET /api/v1/selections/{selectionId}", httpx.RequireCoach(s.get))
	mux.HandleFunc("GET /api/v1/selections/{selectionId}/lineup", httpx.RequireCoach(s.lineup))
}

type Definition struct {
	ID         string     `json:"id"`
	Title      string     `json:"title"`
	MinRounds  int        `json:"minRounds"`
	MemberIDs  []string   `json:"memberIds"`
	ContestIDs []string   `json:"contestIds"`
	LockedAt   *time.Time `json:"lockedAt"`
}

type validation string

func (v validation) Error() string { return string(v) }

func fail(w http.ResponseWriter, r *http.Request, err error) {
	var v validation
	switch {
	case errors.As(err, &v):
		httpx.Error(w, r, 422, "INVALID_SELECTION", v.Error())
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, 404, "NOT_FOUND", "找不到选拔批次")
	default:
		httpx.Internal(w, r, err)
	}
}

func ids(values []string) ([]int64, bool) {
	result := make([]int64, len(values))
	seen := make(map[int64]bool, len(values))
	for i, value := range values {
		id, err := httpx.ParseID(value)
		if err != nil || seen[id] {
			return nil, false
		}
		result[i] = id
		seen[id] = true
	}
	return result, true
}

type createRequest struct {
	Title      string   `json:"title"`
	MinRounds  int      `json:"minRounds"`
	MemberIDs  []string `json:"memberIds"`
	ContestIDs []string `json:"contestIds"`
}

func (s service) create(w http.ResponseWriter, r *http.Request) {
	var in createRequest
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	if in.Title == "" || utf8.RuneCountInString(in.Title) > 160 || strings.IndexFunc(in.Title, unicode.IsControl) >= 0 {
		fail(w, r, validation("选拔名称应为 1 至 160 个可见字符"))
		return
	}
	members, ok := ids(in.MemberIDs)
	if !ok || len(members) < 2 || len(members) > 2000 {
		fail(w, r, validation("请选择 2 至 2000 名不同的候选人"))
		return
	}
	rounds, ok := ids(in.ContestIDs)
	if !ok || len(rounds) == 0 || len(rounds) > 100 || in.MinRounds < 1 || in.MinRounds > 100 {
		fail(w, r, validation("场次和最少场数须在 1 至 100 之间，比赛不可重复"))
		return
	}
	ctx := r.Context()
	var selectionID int64
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if err := validateScope(ctx, tx, members, rounds); err != nil {
			return err
		}
		if err := tx.QueryRow(ctx, `INSERT INTO selection(title,min_rounds,locked_at) VALUES($1,$2,now()) RETURNING id`, in.Title, in.MinRounds).Scan(&selectionID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO selection_member(selection_id,member_id) SELECT $1,unnest($2::bigint[])`, selectionID, members); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `INSERT INTO selection_round(selection_id,contest_id) SELECT $1,unnest($2::bigint[])`, selectionID, rounds); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, httpx.Actor(r).ID, "selection.lock", "selection:"+strconv.FormatInt(selectionID, 10), in)
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, 201, map[string]string{"id": strconv.FormatInt(selectionID, 10)})
}

// A contest name is not an identity. Reject multiple copies of one provider
// event and identical fully mapped problem sets even if the order differs.
func validateScope(ctx context.Context, tx pgx.Tx, members, rounds []int64) error {
	var n int
	if err := tx.QueryRow(ctx, `SELECT count(*) FROM (
        SELECT id FROM member WHERE id=ANY($1::bigint[]) AND role='member' AND archived_at IS NULL
        ORDER BY id FOR SHARE) active`, members).Scan(&n); err != nil {
		return err
	}
	if n != len(members) {
		return validation("候选人必须是有效的在队队员")
	}
	rows, err := tx.Query(ctx, `SELECT c.platform,coalesce(c.external_key,''),c.problem_list_verified,
        ARRAY(SELECT problem_id FROM contest_problem WHERE contest_id=c.id ORDER BY problem_id)::text,
        (SELECT count(*) FROM unnest($2::bigint[]) candidate(id)
         WHERE EXISTS(SELECT FROM attendance a WHERE a.contest_id=c.id AND a.member_id=candidate.id)
            OR EXISTS(SELECT FROM result r JOIN source_batch b ON b.id=r.batch_id AND b.phase='committed'
                      WHERE r.contest_id=c.id AND r.member_id=candidate.id AND r.format='solo'))
      FROM contest c WHERE c.id=ANY($1::bigint[]) AND c.format='solo' AND c.kind<>'virtual' AND c.phase<>'cancelled'
      ORDER BY c.id FOR SHARE OF c`, rounds, members)
	if err != nil {
		return err
	}
	defer rows.Close()
	seen := map[[2]string]bool{}
	papers := map[string]bool{}
	count := 0
	for rows.Next() {
		var platform, key, paper string
		var verified bool
		var participants int
		if err := rows.Scan(&platform, &key, &verified, &paper, &participants); err != nil {
			return err
		}
		if participants != len(members) {
			return validation("每位候选人都应有本场已确认成绩，或列入本场应到名单")
		}
		if key != "" {
			if strings.Trim(key, "0123456789") == "" {
				key = strings.TrimLeft(key, "0")
			}
			external := [2]string{platform, key}
			if seen[external] {
				return validation("同一平台比赛不能重复用于同一选拔批次")
			}
			seen[external] = true
		}
		if verified && paper != "{}" {
			if papers[paper] {
				return validation("两场比赛使用了相同的已核验题单，请勿重复计入")
			}
			papers[paper] = true
		}
		count++
	}
	if err := rows.Err(); err != nil {
		return err
	}
	if count != len(rounds) {
		return validation("选拔仅开放未取消的个人正式赛或个人训练赛")
	}
	return nil
}

const definitionSQL = `SELECT s.id::text,s.title,s.min_rounds,
    ARRAY(SELECT member_id::text FROM selection_member sm WHERE sm.selection_id=s.id ORDER BY sm.member_id),
    ARRAY(SELECT sr.contest_id::text FROM selection_round sr
          JOIN contest c ON c.id=sr.contest_id WHERE sr.selection_id=s.id ORDER BY c.starts_at,sr.contest_id),
    s.locked_at
    FROM selection s`

func (s service) list(w http.ResponseWriter, r *http.Request) {
	rows, err := s.db.Query(r.Context(), definitionSQL+" ORDER BY s.id DESC")
	if err != nil {
		fail(w, r, err)
		return
	}
	defs, err := pgx.CollectRows(rows, pgx.RowToStructByPos[Definition])
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, 200, defs)
}

func (s service) read(w http.ResponseWriter, r *http.Request, query func(context.Context, pgx.Tx, int64) (any, error)) {
	id, ok := httpx.ID(w, r, "selectionId")
	if !ok {
		return
	}
	ctx := r.Context()
	var result any
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		var err error
		result, err = query(ctx, tx, id)
		return err
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, 200, result)
}
