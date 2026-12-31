// Package httpx holds the request context and JSON conventions shared by the API.
package httpx

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

type User struct {
	ID                 int64  `json:"id,string"`
	Code               string `json:"code"`
	DisplayName        string `json:"displayName"`
	Role               string `json:"role"`
	Archived           bool   `json:"archived"`
	MustChangePassword bool   `json:"mustChangePassword"`
	IsLeader           bool   `json:"isLeader"`
	AvatarVersion      string `json:"avatarVersion,omitempty"`
}

type actorKey struct{}

func WithActor(ctx context.Context, user User) context.Context {
	return context.WithValue(ctx, actorKey{}, user)
}

func Actor(r *http.Request) User {
	user, _ := r.Context().Value(actorKey{}).(User)
	return user
}

func RequireCoach(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if Actor(r).Role != "coach" {
			Error(w, r, 403, "FORBIDDEN", "仅教练可执行此操作")
			return
		}
		next(w, r)
	}
}

// Only the public calendar operations are shared with student leaders.
// Result approval, attendance and reporting still require a coach.
func RequireCalendarManager(next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		u := Actor(r)
		if u.Role != "coach" && !(u.Role == "member" && u.IsLeader && !u.Archived) {
			Error(w, r, 403, "FORBIDDEN", "仅教练或在队组长可刷新赛程")
			return
		}
		next(w, r)
	}
}

func JSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if status == http.StatusNoContent {
		w.WriteHeader(status)
		return
	}
	data, err := json.Marshal(body)
	if err != nil {
		slog.Error("response encoding failed", "type", errorType(err))
		status = http.StatusInternalServerError
		data = []byte(`{"code":"ENCODING_ERROR","message":"结果暂时无法显示"}`)
	}
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

func RequestID(w http.ResponseWriter) string {
	if id := w.Header().Get("X-Request-ID"); id != "" {
		return id
	}
	var buf [12]byte
	rand.Read(buf[:])
	id := hex.EncodeToString(buf[:])
	w.Header().Set("X-Request-ID", id)
	return id
}

func Error(w http.ResponseWriter, r *http.Request, status int, code, message string) {
	JSON(w, status, map[string]string{"code": code, "message": message, "requestId": RequestID(w)})
}

func errorType(err error) string {
	var pg *pgconn.PgError
	if errors.As(err, &pg) {
		return pg.Code
	}
	switch {
	case errors.Is(err, context.Canceled):
		return "cancelled"
	case errors.Is(err, context.DeadlineExceeded):
		return "timeout"
	case errors.Is(err, pgx.ErrNoRows):
		return "no rows"
	}
	return "internal"
}

// Don't log query arguments, user data, or errors containing connection URLs.
func Internal(w http.ResponseWriter, r *http.Request, err error) {
	// A client navigating away or changing filters may abort a pending read.
	// A cancelled downstream operation on a live request is still an error.
	if errors.Is(err, context.Canceled) && r.Context().Err() == context.Canceled {
		slog.Debug("client closed request", "requestId", RequestID(w), "route", r.Pattern)
		return
	}
	slog.Error("request failed", "requestId", RequestID(w), "route", r.Pattern, "type", errorType(err))
	Error(w, r, 500, "INTERNAL", "请求处理失败，请稍后再试")
}

func Decode(w http.ResponseWriter, r *http.Request, dst any) bool {
	return DecodeLimit(w, r, dst, 1<<20)
}

func DecodeLimit(w http.ResponseWriter, r *http.Request, dst any, limit int64) bool {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		Error(w, r, 415, "JSON_REQUIRED", "请使用 JSON 提交数据")
		return false
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, limit))
	dec.DisallowUnknownFields()
	err = dec.Decode(dst)
	if err == nil {
		err = dec.Decode(new(any))
		if err == io.EOF {
			return true
		}
	}
	var size *http.MaxBytesError
	if errors.As(err, &size) {
		Error(w, r, 413, "TOO_LARGE", "请求体超过允许的大小")
	} else {
		Error(w, r, 400, "INVALID_JSON", "请求内容或字段格式不正确")
	}
	return false
}

func ParseID(value string) (int64, error) {
	n, err := strconv.ParseInt(value, 10, 64)
	if err != nil || n <= 0 || strconv.FormatInt(n, 10) != value {
		return 0, errors.New("invalid id")
	}
	return n, nil
}

func ID(w http.ResponseWriter, r *http.Request, name string) (int64, bool) {
	n, err := ParseID(r.PathValue(name))
	if err != nil {
		Error(w, r, 400, "INVALID_ID", "记录编号无效")
		return 0, false
	}
	return n, true
}

func Audit(ctx context.Context, tx pgx.Tx, actorID int64, action, object string, detail any) error {
	if strings.TrimSpace(action) == "" || strings.TrimSpace(object) == "" {
		return errors.New("missing audit target")
	}
	data, err := json.Marshal(detail)
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, "INSERT INTO audit_event(actor_id, action, object_key, detail) VALUES(NULLIF($1::bigint,0),$2,$3,$4::jsonb)", actorID, action, object, data)
	return err
}
