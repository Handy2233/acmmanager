// Package training manages assignments, evidence and reviewed personal logs.
// An assignment decision and a solved-problem observation are separate facts.
package training

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/problem"
)

type service struct{ db *pgxpool.Pool }

func Register(mux *http.ServeMux, db *pgxpool.Pool) {
	s := service{db: db}
	mux.HandleFunc("GET /api/v1/tasks", s.tasks)
	mux.HandleFunc("POST /api/v1/tasks", httpx.RequireCoach(s.assign))
	mux.HandleFunc("POST /api/v1/tasks/{id}/claim", requireMember(s.claim))
	mux.HandleFunc("PUT /api/v1/tasks/{id}/decision", httpx.RequireCoach(s.decide))
	mux.HandleFunc("GET /api/v1/logs", s.logs)
	mux.HandleFunc("POST /api/v1/logs", requireMember(s.log))
	mux.HandleFunc("POST /api/v1/logs/{id}/review", httpx.RequireCoach(s.review))
}

func requireMember(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := httpx.Actor(r)
		if actor.Role != "member" || actor.ID <= 0 {
			httpx.Error(w, r, 403, "FORBIDDEN", "仅队员可以登记个人训练记录")
			return
		}
		next(w, r)
	}
}

type validation string

func (e validation) Error() string { return string(e) }

type conflict string

func (e conflict) Error() string { return string(e) }

func failure(w http.ResponseWriter, r *http.Request, err error) {
	var invalid validation
	var stale conflict
	var pg *pgconn.PgError
	switch {
	case errors.Is(err, errStaleLog):
		httpx.Error(w, r, http.StatusPreconditionFailed, "STALE_PREVIEW", "小结已变更或缺少版本，请刷新后重新核对")
	case errors.As(err, &invalid):
		httpx.Error(w, r, 422, "INVALID_INPUT", string(invalid))
	case errors.As(err, &stale):
		httpx.Error(w, r, 409, "REVIEW_CONFLICT", string(stale))
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, 404, "NOT_FOUND", "未找到可访问的训练记录")
	case errors.Is(err, problem.ErrInvalid):
		httpx.Error(w, r, 422, "INVALID_PROBLEM", "请检查题目平台、题号、名称或标签")
	case errors.As(err, &pg) && pg.Code == "23505":
		httpx.Error(w, r, 409, "DUPLICATE", "已有相同任务，请核对题目、成员和开始时间")
	case errors.As(err, &pg) && (pg.Code == "40001" || pg.Code == "40P01"):
		httpx.Error(w, r, 409, "RETRY", "记录正在更新，请刷新后重试")
	default:
		httpx.Internal(w, r, err)
	}
}

func (s service) write(w http.ResponseWriter, r *http.Request, status int, fn func(context.Context, pgx.Tx) (int64, error)) {
	var id int64
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var err error
		id, err = fn(ctx, tx)
		return err
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, status, map[string]string{"id": strconv.FormatInt(id, 10)})
}

func textOK(s string, max int) bool {
	return utf8.RuneCountInString(s) <= max && !strings.ContainsRune(s, 0)
}
