// Package identity owns user accounts, sessions, and external account bindings.
package identity

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"errors"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"

	"acmmanager/server/internal/adapters/qqavatar"
	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

const DefaultCookieName = "acm_session"
const lifetime = 12 * time.Hour

type service struct {
	pool       *pgxpool.Pool
	registry   *platform.Registry
	secure     bool
	cookieName string
	hashSlots  chan struct{}
	mu         sync.Mutex
	attempts   map[string]counter
	avatars    *qqavatar.Client
}

type counter struct {
	until time.Time
	n     int
}

type session struct {
	User httpx.User `json:"user"`
	CSRF string     `json:"csrfToken"`
}

// Routes adds identity handlers and wraps all authenticated routes in one
// session boundary. The caller mounts the result under /api/v1/.
func Routes(pool *pgxpool.Pool, registry *platform.Registry, secure bool, cookieName string, api *http.ServeMux) http.Handler {
	if cookieName == "" {
		cookieName = DefaultCookieName
	}
	s := &service{pool: pool, registry: registry, secure: secure, cookieName: cookieName, hashSlots: make(chan struct{}, 3), attempts: make(map[string]counter), avatars: qqavatar.New()}
	api.HandleFunc("GET /api/v1/session", s.session)
	api.HandleFunc("POST /api/v1/logout", s.logout)
	api.HandleFunc("POST /api/v1/password", s.password)
	api.HandleFunc("GET /api/v1/me/qq", s.myQQ)
	api.HandleFunc("PUT /api/v1/me/qq", s.setQQ)
	api.HandleFunc("DELETE /api/v1/me/qq", s.removeQQ)
	api.HandleFunc("GET /api/v1/members/{id}/avatar", s.avatar)
	api.HandleFunc("GET /api/v1/members", s.members)
	api.HandleFunc("POST /api/v1/members", s.create)
	api.HandleFunc("PUT /api/v1/members/{id}/leader", s.leader)
	api.HandleFunc("POST /api/v1/members/batch/preview", s.batchMembers(false))
	api.HandleFunc("POST /api/v1/members/batch/confirm", s.batchMembers(true))
	api.HandleFunc("PATCH /api/v1/members/{id}", s.update)
	api.HandleFunc("GET /api/v1/accounts", s.accounts)
	api.HandleFunc("POST /api/v1/members/{id}/accounts", s.bind)
	api.HandleFunc("DELETE /api/v1/accounts/{id}", s.disable)
	api.HandleFunc("POST /api/v1/accounts/{id}/verify", httpx.RequireCoach(s.verify))
	root := http.NewServeMux()
	root.HandleFunc("POST /api/v1/login", s.login)
	root.Handle("/api/v1/", s.authenticated(api))
	origin := http.NewCrossOriginProtection()
	origin.SetDenyHandler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		httpx.Error(w, r, 403, "CROSS_ORIGIN", "请从校队工作台提交请求")
	}))
	return origin.Handler(root)
}

type sessionKey struct{}

func token() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}

func tokenHash(raw string) []byte {
	digest := sha256.Sum256([]byte(raw))
	return digest[:]
}

func (s *service) cookie(w http.ResponseWriter, raw string) {
	c := http.Cookie{Name: s.cookieName, Value: raw, Path: "/", HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.secure, MaxAge: int(lifetime.Seconds())}
	if raw == "" {
		c.MaxAge = -1
	}
	http.SetCookie(w, &c)
}

func (s *service) authenticated(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		cookie, err := r.Cookie(s.cookieName)
		if err != nil || len(cookie.Value) != 43 {
			httpx.Error(w, r, 401, "LOGIN_REQUIRED", "请先登录")
			return
		}
		var v session
		u := &v.User
		err = s.pool.QueryRow(r.Context(), `SELECT m.id,m.code,m.display_name,m.role,m.must_change_password,m.is_leader,s.csrf_token,
           coalesce(q.avatar_version::text,'')
           FROM app_session s JOIN member m ON m.id=s.member_id
           LEFT JOIN member_qq q ON q.member_id=m.id
           WHERE s.token_hash=$1 AND s.expires_at>now() AND m.archived_at IS NULL`, tokenHash(cookie.Value)).
			Scan(&u.ID, &u.Code, &u.DisplayName, &u.Role, &u.MustChangePassword, &u.IsLeader, &v.CSRF, &u.AvatarVersion)
		if errors.Is(err, pgx.ErrNoRows) {
			s.cookie(w, "")
			httpx.Error(w, r, 401, "SESSION_EXPIRED", "登录已过期，请重新登录")
			return
		}
		if err != nil {
			httpx.Internal(w, r, err)
			return
		}
		if r.Method != "GET" && r.Method != "HEAD" {
			if subtle.ConstantTimeCompare([]byte(v.CSRF), []byte(r.Header.Get("X-CSRF-Token"))) != 1 {
				httpx.Error(w, r, 403, "CSRF_INVALID", "请求校验失败，请刷新后再试")
				return
			}
		}
		if u.MustChangePassword && r.URL.Path != "/api/v1/session" && r.URL.Path != "/api/v1/logout" && r.URL.Path != "/api/v1/password" {
			httpx.Error(w, r, 403, "PASSWORD_CHANGE_REQUIRED", "请先修改初始密码")
			return
		}
		ctx := httpx.WithActor(r.Context(), *u)
		next.ServeHTTP(w, r.WithContext(context.WithValue(ctx, sessionKey{}, v)))
	})
}

func (s *service) session(w http.ResponseWriter, r *http.Request) {
	httpx.JSON(w, 200, r.Context().Value(sessionKey{}).(session))
}

// The team may share a proxy or campus IP. Charge only failed credentials
// to this budget, independently of the concurrency limit on hashing.
func (s *service) limited(r *http.Request, key string, failed bool) bool {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	now := time.Now()
	if len(s.attempts) >= 2000 {
		for k, v := range s.attempts {
			if !v.until.After(now) {
				delete(s.attempts, k)
			}
		}
	}
	if len(s.attempts) >= 5000 {
		return true
	}
	for _, c := range []struct {
		key   string
		limit int
	}{{host, 160}, {host + "|" + key, 12}} {
		v := s.attempts[c.key]
		if !v.until.After(now) {
			v = counter{until: now.Add(5 * time.Minute)}
		}
		if v.n >= c.limit {
			return true
		}
		if failed {
			v.n++
			s.attempts[c.key] = v
		}
	}
	return false
}

func (s *service) reserve(w http.ResponseWriter, r *http.Request, key string) bool {
	timer := time.NewTimer(2 * time.Second)
	defer timer.Stop()
	select {
	case s.hashSlots <- struct{}{}:
		if key != "" && s.limited(r, key, false) {
			s.release()
			w.Header().Set("Retry-After", "300")
			httpx.Error(w, r, 429, "SLOW_DOWN", "尝试次数过多，请稍后再试")
			return false
		}
		return true
	case <-r.Context().Done():
		return false
	case <-timer.C:
		w.Header().Set("Retry-After", "2")
		httpx.Error(w, r, 429, "BUSY", "当前登录请求较多，请稍后重试")
		return false
	}
}
func (s *service) release() { <-s.hashSlots }

func (s *service) login(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code, Password string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Code = strings.TrimSpace(in.Code)
	deny := func() { httpx.Error(w, r, 401, "INVALID_LOGIN", "队内编号或密码错误") }
	if !validCode(in.Code) || !acceptableSecret(in.Password, 9) {
		deny()
		return
	}
	if !s.reserve(w, r, in.Code) {
		return
	}
	defer s.release()
	ctx := r.Context()
	var u httpx.User
	var hash string
	err := s.pool.QueryRow(ctx, `SELECT id, code, display_name,role,must_change_password,is_leader,COALESCE(password_hash,'')
       FROM member WHERE code=$1 AND archived_at IS NULL`, in.Code).Scan(&u.ID, &u.Code, &u.DisplayName, &u.Role, &u.MustChangePassword, &u.IsLeader, &hash)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		httpx.Internal(w, r, err)
		return
	}
	if !matches(in.Password, hash) || u.ID == 0 || !validCurrentSecret(u.Code, u.Role, u.MustChangePassword, in.Password) {
		s.limited(r, in.Code, true)
		deny()
		return
	}
	raw, csrf := token(), token()
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		// Serialize login with password reset/archive so an old password
		// cannot mint a new session after revocation.
		if err := tx.QueryRow(ctx, `SELECT display_name,role,must_change_password,is_leader,coalesce(q.avatar_version::text,'')
            FROM member m LEFT JOIN member_qq q ON q.member_id=m.id
            WHERE m.id=$1 AND password_hash=$2 AND archived_at IS NULL FOR UPDATE OF m`, u.ID, hash).
			Scan(&u.DisplayName, &u.Role, &u.MustChangePassword, &u.IsLeader, &u.AvatarVersion); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM app_session WHERE expires_at<=now()"); err != nil {
			return err
		}
		if old, e := r.Cookie(s.cookieName); e == nil {
			if _, err := tx.Exec(ctx, "DELETE FROM app_session WHERE token_hash=$1", tokenHash(old.Value)); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `INSERT INTO app_session(token_hash,member_id,csrf_token,expires_at) VALUES($1,$2,$3,now()+$4*interval '1 second')`, tokenHash(raw), u.ID, csrf, lifetime.Seconds())
		return err
	})
	if errors.Is(err, pgx.ErrNoRows) {
		deny()
		return
	}
	if err != nil {
		httpx.Internal(w, r, err)
		return
	}
	s.cookie(w, raw)
	httpx.JSON(w, 200, session{u, csrf})
}

func (s *service) logout(w http.ResponseWriter, r *http.Request) {
	c, _ := r.Cookie(s.cookieName)
	if _, err := s.pool.Exec(r.Context(), "DELETE FROM app_session WHERE token_hash=$1", tokenHash(c.Value)); err != nil {
		httpx.Internal(w, r, err)
		return
	}
	s.cookie(w, "")
	w.WriteHeader(204)
}

func (s *service) password(w http.ResponseWriter, r *http.Request) {
	var in struct{ CurrentPassword, NewPassword string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	if !validPassword(in.NewPassword) || in.CurrentPassword == in.NewPassword {
		httpx.Error(w, r, 422, "INVALID_PASSWORD", "请设置不同于原密码的 10 至 72 字节新密码")
		return
	}
	u := httpx.Actor(r)
	if !s.reserve(w, r, "password:"+u.Code) {
		return
	}
	defer s.release()
	ctx := r.Context()
	var old string
	if err := s.pool.QueryRow(ctx, "SELECT password_hash FROM member WHERE id=$1 AND archived_at IS NULL", u.ID).Scan(&old); err != nil {
		failure(w, r, err)
		return
	}
	if !validCurrentSecret(u.Code, u.Role, u.MustChangePassword, in.CurrentPassword) || !matches(in.CurrentPassword, old) {
		s.limited(r, "password:"+u.Code, true)
		httpx.Error(w, r, 422, "INVALID_PASSWORD", "原密码不正确")
		return
	}
	encoded, err := hashPassword(in.NewPassword)
	if err != nil {
		failure(w, r, err)
		return
	}
	err = pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		cmd, err := tx.Exec(ctx, `UPDATE member SET password_hash=$1, must_change_password=false WHERE id=$2 AND password_hash=$3 AND archived_at IS NULL`, encoded, u.ID, old)
		if err != nil {
			return err
		}
		if cmd.RowsAffected() != 1 {
			return pgx.ErrNoRows
		}
		if _, err = tx.Exec(ctx, "DELETE FROM app_session WHERE member_id=$1", u.ID); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, u.ID, "member.password", "member:"+asText(u.ID), map[string]bool{"sessionsRevoked": true})
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	s.cookie(w, "")
	w.WriteHeader(204)
}
