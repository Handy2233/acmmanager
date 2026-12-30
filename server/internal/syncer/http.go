// Package syncer owns the application's server-side OJ job queue.
package syncer

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/collectors"
	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
)

const (
	accountJob = "sync_account"
	contestJob = "refresh_contest"
)

type Service struct {
	db              *pgxpool.Pool
	registry        *platform.Registry
	collectors      *collectors.Service
	accountInterval time.Duration
	contestInterval time.Duration
	feedWake        map[string]chan struct{}
}

func New(db *pgxpool.Pool, registry *platform.Registry) *Service {
	s := &Service{
		db: db, registry: registry, collectors: collectors.New(db, registry, ""), feedWake: make(map[string]chan struct{}),
		accountInterval: 30 * time.Minute, contestInterval: 30 * time.Minute,
	}
	for _, info := range registry.List() {
		if info.DiscoverContests {
			s.feedWake[info.Code] = make(chan struct{}, 1)
		}
	}
	return s
}

// SetCollectorDir must be called before Register and Run.
func (s *Service) SetCollectorDir(dir string) {
	s.collectors = collectors.New(s.db, s.registry, dir)
}

func (s *Service) Register(mux *http.ServeMux) {
	s.collectors.Register(mux)
	mux.HandleFunc("POST /api/v1/accounts/{accountId}/sync", s.create(accountJob, "accountId"))
	mux.HandleFunc("POST /api/v1/contests/{id}/sync", httpx.RequireCoach(s.create(contestJob, "id")))
	mux.HandleFunc("GET /api/v1/jobs/{jobId}", s.get)
	mux.HandleFunc("GET /api/v1/operations/sync", s.operations)
	mux.HandleFunc("GET /api/v1/contest-feeds", httpx.RequireCalendarManager(s.feeds))
	mux.HandleFunc("POST /api/v1/contest-feeds/{platform}/refresh", httpx.RequireCalendarManager(s.refresh))
}

type inputError struct {
	status        int
	code, message string
}

func (e *inputError) Error() string { return e.message }
func invalid(message string) error  { return &inputError{422, "INVALID_TARGET", message} }

func (s *Service) create(kind, key string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		actor := httpx.Actor(r)
		if actor.ID <= 0 || actor.Role != "member" && actor.Role != "coach" {
			httpx.Error(w, r, 403, "FORBIDDEN", "仅队员本人或教练可发起同步")
			return
		}
		id, ok := httpx.ID(w, r, key)
		if !ok {
			return
		}
		jobID, err := s.enqueue(r.Context(), kind, id, actor, 0)
		if err != nil {
			var input *inputError
			switch {
			case errors.As(err, &input):
				httpx.Error(w, r, input.status, input.code, input.message)
			case errors.Is(err, pgx.ErrNoRows):
				httpx.Error(w, r, 404, "NOT_FOUND", "同步对象不可用")
			default:
				httpx.Internal(w, r, err)
			}
			return
		}
		httpx.JSON(w, http.StatusAccepted, map[string]string{"id": strconv.FormatInt(jobID, 10)})
	}
}

type jobView struct {
	Status   string          `json:"status"`
	Attempts int             `json:"attempts"`
	Message  string          `json:"message,omitempty"`
	Preview  json.RawMessage `json:"preview,omitempty"`
}

func (s *Service) get(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r)
	id, ok := httpx.ID(w, r, "jobId")
	if !ok {
		return
	}
	var view jobView
	var kind string
	var req target
	err := s.db.QueryRow(r.Context(), `SELECT kind,payload,status,attempts,coalesce(last_error,'')
        FROM job WHERE id=$1 AND kind IN ('sync_account','refresh_contest')`, id).
		Scan(&kind, &req, &view.Status, &view.Attempts, &view.Message)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		httpx.Internal(w, r, err)
		return
	}
	// Job IDs are enumerable. A standings preview is private to the requesting
	// coach. An administrator may inspect job health but never training data.
	isOwner := kind == accountJob && (actor.Role == "coach" || (actor.Role == "member" && actor.ID == req.MemberID))
	isRequester := kind == contestJob && actor.Role == "coach" && req.ActorID == actor.ID
	if err != nil || actor.ID <= 0 || !(actor.Role == "admin" || isOwner || isRequester) {
		httpx.Error(w, r, 404, "NOT_FOUND", "未找到该同步任务")
		return
	}
	if view.Status == "done" {
		if actor.Role != "admin" {
			view.Message = req.Message
		}
		if isRequester {
			view.Preview = req.Preview
		}
	}
	// The operational error summaries are sanitized before persistence.
	if actor.Role == "admin" && view.Message != "" {
		view.Message = "任务未完成，请核对来源状态"
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, view)
}

// Periodic work is disabled independently of manual sync.
func (s *Service) enabled(code, kind string) error {
	for _, p := range s.registry.List() {
		if p.Code != code {
			continue
		}
		if (kind == accountJob && (p.SyncSubmissions || p.SyncPractice)) || (kind == contestJob && p.SyncStandings) {
			return nil
		}
		return &inputError{422, "CAPABILITY_UNSUPPORTED", "该平台未启用此同步能力"}
	}
	return &inputError{422, "PLATFORM_UNAVAILABLE", "该平台未注册或已停用"}
}

type target struct {
	ID       int64  `json:"targetId"`
	ActorID  int64  `json:"actorId"`
	MemberID int64  `json:"memberId,omitempty"`
	Platform string `json:"platform"`
	// Never put credentials or remote response bodies in jobs.
	Message string          `json:"message,omitempty"`
	Preview json.RawMessage `json:"preview,omitempty"`
}

type source struct {
	platform, key, checkpoint string
	owner                     int64
	coveredUntil              *time.Time
}
