// Package contests manages the team's individual contests, attendance and
// reviewed imports. A remote standing never changes a published result directly.
package contests

import (
	"context"
	"errors"
	"net/http"
	"strconv"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
)

type service struct {
	db       *pgxpool.Pool
	registry *platform.Registry
}

// Register adds these endpoints to an authenticated, CSRF-protected mux.
func Register(mux *http.ServeMux, db *pgxpool.Pool, registry *platform.Registry) {
	s := &service{db: db, registry: registry}
	mux.HandleFunc("GET /api/v1/contests", s.list)
	mux.HandleFunc("GET /api/v1/contests/{id}", s.detail)
	mux.HandleFunc("POST /api/v1/contests", httpx.RequireCoach(s.create))
	mux.HandleFunc("PATCH /api/v1/contests/{id}", httpx.RequireCoach(s.patch))
	mux.HandleFunc("PUT /api/v1/contests/{id}/attendance", httpx.RequireCoach(s.updateAttendance))
	mux.HandleFunc("PUT /api/v1/contests/{id}/roster", httpx.RequireCoach(s.replaceRoster))
	mux.HandleFunc("POST /api/v1/contests/{id}/collected-preview", httpx.RequireCoach(s.collectedPreview))
	mux.HandleFunc("POST /api/v1/imports/preview", httpx.RequireCoach(s.preview))
	mux.HandleFunc("POST /api/v1/imports/{batchId}/confirm", httpx.RequireCoach(s.confirm))
}

// ValidationError is safe to return to a UI or job. Do not expose raw errors.
type ValidationError struct {
	Status  int
	Code    string
	Message string
}

func (e *ValidationError) Error() string { return e.Message }
func invalid(message string) error       { return &ValidationError{422, "INVALID_INPUT", message} }
func conflict(message string) error      { return &ValidationError{409, "CONFLICT", message} }
func missing() error {
	return &ValidationError{404, "NOT_FOUND", "未找到可访问的比赛或记录"}
}
func idString(id int64) string { return strconv.FormatInt(id, 10) }

func failure(w http.ResponseWriter, r *http.Request, err error) {
	var ve *ValidationError
	var pe *pgconn.PgError
	switch {
	case errors.As(err, &ve):
		httpx.Error(w, r, ve.Status, ve.Code, ve.Message)
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, 404, "NOT_FOUND", "未找到可访问的比赛或记录")
	case errors.As(err, &pe) && pe.Code == "23505":
		httpx.Error(w, r, 409, "DUPLICATE", "记录已存在，请检查比赛编号或重复数据")
	case errors.As(err, &pe) && (pe.Code == "40001" || pe.Code == "40P01"):
		httpx.Error(w, r, 409, "RETRY", "记录已被其他操作修改，请刷新后重试")
	default:
		httpx.Internal(w, r, err)
	}
}

func replyID(w http.ResponseWriter, status int, id int64) {
	httpx.JSON(w, status, map[string]string{"id": idString(id)})
}

// Run a single transaction per operation. Never send a success response until
// COMMIT has succeeded.
func (s *service) write(ctx context.Context, fn func(pgx.Tx) error) error {
	return pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, fn)
}
