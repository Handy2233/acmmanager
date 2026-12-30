// Package reports publishes versioned read-only results, resolves user
// appeals and exposes audit summaries to coaches.
package reports

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

type service struct{ db *pgxpool.Pool }

func Register(mux *http.ServeMux, pool *pgxpool.Pool) {
	s := service{pool}
	mux.HandleFunc("GET /api/v1/reports", s.reports)
	mux.HandleFunc("GET /api/v1/reports/{id}", s.reports)
	mux.HandleFunc("POST /api/v1/reports", httpx.RequireCoach(s.publish))
	mux.HandleFunc("POST /api/v1/reports/batch/preview", httpx.RequireCoach(s.previewBatch))
	mux.HandleFunc("POST /api/v1/reports/batch/confirm", httpx.RequireCoach(s.confirmBatch))
	mux.HandleFunc("GET /api/v1/appeals", s.appeals)
	mux.HandleFunc("POST /api/v1/appeals", s.requestCorrection)
	mux.HandleFunc("POST /api/v1/appeals/{id}/resolve", httpx.RequireCoach(s.resolve))
	mux.HandleFunc("GET /api/v1/audit", httpx.RequireCoach(s.audit))
}

type invalid string

func (e invalid) Error() string { return string(e) }
func fail(w http.ResponseWriter, r *http.Request, err error) {
	var bad invalid
	var pe *pgconn.PgError
	switch {
	case errors.As(err, &bad):
		httpx.Error(w, r, 422, "REVIEW_REQUIRED", bad.Error())
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, 404, "NOT_FOUND", "未找到可访问的记录")
	case errors.As(err, &pe) && (pe.Code == "23505" || pe.Code == "40001" || pe.Code == "40P01"):
		httpx.Error(w, r, 409, "ALREADY_EXISTS", "该事项已提交或记录发生变更，请刷新后核对")
	default:
		httpx.Internal(w, r, err)
	}
}

func canRead(w http.ResponseWriter, r *http.Request) bool {
	role := httpx.Actor(r).Role
	if role == "coach" || role == "member" {
		return true
	}
	httpx.Error(w, r, 403, "FORBIDDEN", "当前账号无权查看个人训练资料")
	return false
}

func text(value string) bool {
	return value != "" && utf8.RuneCountInString(value) <= 1000 && !strings.ContainsRune(value, 0)
}

func reply(w http.ResponseWriter, id int64, status int) {
	httpx.JSON(w, status, map[string]string{"id": strconv.FormatInt(id, 10)})
}

func list[T any](ctx context.Context, pool *pgxpool.Pool, q string, args ...any) ([]T, error) {
	rows, err := pool.Query(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}
