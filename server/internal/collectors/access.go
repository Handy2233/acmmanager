// Package collectors owns consent, source health and reconciliation for
// platforms with account-specific access. It does not own the grading workflow.
package collectors

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/collectorfile"
	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
)

type Service struct {
	db       *pgxpool.Pool
	registry *platform.Registry
	dir      string
	codes    []string
}

func New(db *pgxpool.Pool, registry *platform.Registry, dir string) *Service {
	s := &Service{db: db, registry: registry, dir: dir, codes: []string{}}
	for _, p := range registry.List() {
		if p.CollectorStandings || p.CollectorPractice {
			s.codes = append(s.codes, p.Code)
		}
	}
	return s
}

func (s *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/v1/collectors", s.list)
	mux.HandleFunc("PUT /api/v1/collectors/{accountId}", s.change)
}

type view struct {
	Configured bool         `json:"configured"`
	Platforms  []string     `json:"platforms"`
	Sources    []sourceInfo `json:"sources"`
	Recent     []runInfo    `json:"recent"`
}
type sourceInfo struct {
	AccountID   int64      `json:"accountId,string"`
	MemberID    int64      `json:"memberId,string"`
	MemberCode  string     `json:"memberCode"`
	DisplayName string     `json:"displayName"`
	Platform    string     `json:"platform"`
	ExternalKey string     `json:"externalKey,omitempty"`
	Verified    bool       `json:"verified"`
	GrantID     *string    `json:"grantId"`
	Enabled     bool       `json:"enabled"`
	Ready       bool       `json:"ready"`
	Status      string     `json:"status"`
	CheckedAt   *time.Time `json:"checkedAt"`
	SucceededAt *time.Time `json:"succeededAt"`
}
type runInfo struct {
	ContestID  int64      `json:"contestId,string"`
	Title      string     `json:"title"`
	Platform   string     `json:"platform"`
	ObservedAt time.Time  `json:"observedAt"`
	UpdatedAt  *time.Time `json:"updatedAt"`
	Origin     string     `json:"origin"`
	Total      int        `json:"total"`
	Success    int        `json:"success"`
	Failed     int        `json:"failed"`
	Conflicts  int        `json:"conflicts"`
	Duplicates int        `json:"duplicates"`
	Method     string     `json:"method"`
	Status     string     `json:"status"`
}

func isLeader(u httpx.User) bool {
	return u.Role == "member" && u.IsLeader && !u.MustChangePassword && !u.Archived
}

func (s *Service) list(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r)
	if actor.ID <= 0 || actor.Archived || actor.Role != "admin" && actor.Role != "coach" && !isLeader(actor) {
		httpx.Error(w, r, 403, "FORBIDDEN", "只有组长、教练和管理员可以查看采集授权")
		return
	}
	scope := int64(0)
	if isLeader(actor) {
		scope = actor.ID
	}
	ctx := r.Context()
	rows, err := s.db.Query(ctx, `SELECT a.id,m.id,m.code,m.display_name,a.platform,
        CASE WHEN m.id=$1 THEN a.external_key ELSE '' END,a.verified_at IS NOT NULL,
        g.id::text,g.id IS NOT NULL,false,coalesce(g.status,'off'),g.checked_at,g.succeeded_at
        FROM member m JOIN oj_account a ON a.member_id=m.id AND a.disabled_at IS NULL
        LEFT JOIN collector_grant g ON g.account_id=a.id AND g.revoked_at IS NULL
        WHERE m.is_leader AND m.role='member' AND m.archived_at IS NULL AND ($1::bigint=0 OR m.id=$1)
          AND (a.platform=ANY($2::text[]) OR g.id IS NOT NULL)
        ORDER BY m.code,a.platform,a.id`, scope, s.codes)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	sources, err := pgx.CollectRows(rows, pgx.RowToStructByPos[sourceInfo])
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	for i := range sources {
		s.describe(&sources[i])
	}
	// Pick the most recent receipt per visible contest before applying the
	// limit. Even a failed run supersedes an old success in this status view.
	history, err := s.db.Query(ctx, `WITH latest AS (
        SELECT DISTINCT ON (r.contest_id) r.*
        FROM collector_run r
        WHERE $1::bigint=0 OR EXISTS(SELECT FROM contest_automation a WHERE a.contest_id=r.contest_id)
        ORDER BY r.contest_id,r.observed_at DESC,r.id DESC
    )
    SELECT c.id,c.title,c.platform,r.observed_at,r.updated_at,r.origin,
        r.total,r.success,r.total-r.success,r.conflicts,r.duplicates,r.method,r.status
    FROM latest r JOIN contest c ON c.id=r.contest_id
    ORDER BY r.observed_at DESC,r.id DESC LIMIT 30`, scope)
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	recent, err := pgx.CollectRows(history, pgx.RowToStructByPos[runInfo])
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.JSON(w, 200, view{Configured: collectorfile.Configured(s.dir), Platforms: s.codes, Sources: sources, Recent: recent})
}

func (s *Service) describe(v *sourceInfo) {
	if !v.Verified {
		v.Status = "pending"
		return
	}
	if v.GrantID == nil {
		v.Status = "off"
		return
	}
	id, err := httpx.ParseID(*v.GrantID)
	if err != nil || !s.supports(v.Platform) {
		v.Status = "unconfigured"
		return
	}
	modified, ok := collectorfile.Ready(s.dir, v.Platform, id)
	if !ok {
		v.Status = "unconfigured"
		return
	}
	if v.CheckedAt == nil || modified.After(*v.CheckedAt) {
		v.Status = "ready"
	}
	v.Ready = v.Status != "expired" && v.Status != "mismatch"
}

func (s *Service) supports(code string) bool {
	for _, c := range s.codes {
		if c == code {
			return true
		}
	}
	return false
}

var errIneligible = errors.New("not eligible for delegated access")

func (s *Service) change(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r)
	if actor.ID <= 0 || actor.Archived || actor.Role != "admin" && !isLeader(actor) {
		httpx.Error(w, r, 403, "FORBIDDEN", "组长仅可管理本人授权，管理员可撤销授权")
		return
	}
	id, ok := httpx.ID(w, r, "accountId")
	if !ok {
		return
	}
	var in struct {
		Enabled *bool `json:"enabled"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Enabled == nil {
		httpx.Error(w, r, 422, "INVALID_COLLECTOR", "请指定授权状态")
		return
	}
	if *in.Enabled && !isLeader(actor) {
		httpx.Error(w, r, 403, "FORBIDDEN", "只有组长本人可以启用采集授权")
		return
	}
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{}, func(tx pgx.Tx) error {
		return s.setGrant(ctx, tx, actor, id, *in.Enabled)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, 404, "NOT_FOUND", "未找到可管理的账号")
	case errors.Is(err, errIneligible):
		httpx.Error(w, r, 422, "INVALID_COLLECTOR", "请先核验账号、组长职责和平台采集能力")
	case err != nil:
		httpx.Internal(w, r, err)
	default:
		httpx.JSON(w, 200, map[string]string{"id": strconv.FormatInt(id, 10)})
	}
}

func (s *Service) setGrant(ctx context.Context, tx pgx.Tx, actor httpx.User, id int64, enabled bool) error {
	// The member and binding locks serialize against revocation, archiving
	// and rebinding. A stale browser session cannot restore an old grant.
	var owner int64
	var verified bool
	var code string
	err := tx.QueryRow(ctx, `SELECT m.id,a.platform,a.verified_at IS NOT NULL FROM member m
        JOIN oj_account a ON a.member_id=m.id
        WHERE a.id=$1 AND ($2 OR m.id=$3) AND a.disabled_at IS NULL
          AND m.is_leader AND m.archived_at IS NULL AND NOT m.must_change_password
        FOR SHARE OF m FOR UPDATE OF a`, id, actor.Role == "admin", actor.ID).Scan(&owner, &code, &verified)
	if err != nil {
		return err
	}
	action := "collector.revoke"
	var cmd string
	if enabled {
		if !s.supports(code) || !verified {
			return errIneligible
		}
		action = "collector.enable"
		cmd = `INSERT INTO collector_grant(account_id) VALUES($1) ON CONFLICT DO NOTHING`
	} else {
		cmd = `UPDATE collector_grant SET revoked_at=clock_timestamp() WHERE account_id=$1 AND revoked_at IS NULL`
	}
	changed, err := tx.Exec(ctx, cmd, id)
	if err != nil || changed.RowsAffected() == 0 {
		return err
	}
	return httpx.Audit(ctx, tx, actor.ID, action, "account:"+strconv.FormatInt(id, 10), map[string]any{"platform": code, "memberId": strconv.FormatInt(owner, 10)})
}
