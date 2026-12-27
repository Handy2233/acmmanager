// Package evaluation provides reproducible reads of accepted training facts.
// The live HTTP endpoints and publication path share the same calculations.
package evaluation

import (
	"context"
	"errors"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/httpx"
)

var shanghai = time.FixedZone("Asia/Shanghai", 8*3600)

type Source struct {
	Platform     string     `json:"platform"`
	Channel      string     `json:"channel"`
	Status       string     `json:"status"`
	CoveredFrom  *time.Time `json:"coveredFrom,omitempty"`
	CoveredUntil *time.Time `json:"coveredUntil,omitempty"`
	Note         string     `json:"note"`
}

type Meta struct {
	From        string    `json:"from"`
	Until       string    `json:"until"`
	AsOf        time.Time `json:"asOf"`
	RuleVersion string    `json:"ruleVersion"`
	Sources     []Source  `json:"sources"`
}

func metadata(from, until, asOf time.Time) Meta {
	return Meta{
		From: from.In(shanghai).Format(time.DateOnly), Until: until.In(shanghai).Format(time.DateOnly),
		AsOf: asOf, RuleVersion: "v1", Sources: []Source{},
	}
}

func Register(mux *http.ServeMux, db *pgxpool.Pool) {
	mux.HandleFunc("GET /api/v1/members/{memberId}/growth", reportHandler(db, true, Growth))
	mux.HandleFunc("GET /api/v1/members/{memberId}/assessment", reportHandler(db, true, Assessment))
	mux.HandleFunc("GET /api/v1/overview", httpx.RequireCoach(reportHandler(db, false, overview)))
}

// Period is shared by live and published reports. Today can be included,
// but an unobserved future day must not appear as a day of zero training.
func Period(start, end string, asOf time.Time) (time.Time, time.Time, error) {
	from, e1 := time.ParseInLocation(time.DateOnly, start, shanghai)
	until, e2 := time.ParseInLocation(time.DateOnly, end, shanghai)
	if e1 != nil || e2 != nil || from.Year() < 1 || !from.Before(until) || until.After(from.AddDate(0, 0, 366)) {
		return from, until, errors.New("请用 YYYY-MM-DD 指定起止日期，结束日不计入，跨度为 1 至 366 天")
	}
	if until.AddDate(0, 0, -1).After(asOf) {
		return from, until, errors.New("统计范围不能包含未来日期")
	}
	return from, until, nil
}

// Report windows are calendar days in Shanghai, start inclusive and end
// exclusive. asOf gates ended contests and matured tasks within that window.
func reportHandler[T any](db *pgxpool.Pool, personal bool, read func(context.Context, pgx.Tx, int64, time.Time, time.Time, time.Time) (T, error)) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var memberID int64
		if personal {
			id, ok := httpx.ID(w, r, "memberId")
			if !ok {
				return
			}
			actor := httpx.Actor(r)
			if actor.Role != "coach" && !(actor.Role == "member" && actor.ID == id) {
				httpx.Error(w, r, 403, "FORBIDDEN", "只能查阅本人的训练记录")
				return
			}
			memberID = id
		}
		q := r.URL.Query()
		asOf := time.Now().UTC()
		from, until, err := Period(q.Get("from"), q.Get("until"), asOf)
		if err != nil {
			httpx.Error(w, r, 400, "INVALID_PERIOD", err.Error())
			return
		}
		ctx := r.Context()
		var out T
		err = pgx.BeginTxFunc(ctx, db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
			var err error
			out, err = read(ctx, tx, memberID, from, until, asOf)
			return err
		})
		if errors.Is(err, pgx.ErrNoRows) {
			httpx.Error(w, r, 404, "NOT_FOUND", "未找到在队队员")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		httpx.JSON(w, 200, out)
	}
}

func activeMember(ctx context.Context, tx pgx.Tx, id int64) error {
	var exists int
	return tx.QueryRow(ctx, `SELECT 1 FROM member WHERE id=$1 AND role='member' AND archived_at IS NULL`, id).Scan(&exists)
}

func query[T any](ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}
