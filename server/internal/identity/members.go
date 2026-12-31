package identity

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

var (
	codePattern  = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)
	errForbidden = errors.New("forbidden")
	errForm      = errors.New("invalid member fields")
)

func asText(id int64) string  { return strconv.FormatInt(id, 10) }
func validCode(s string) bool { return codePattern.MatchString(s) }
func validName(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= 48 && strings.IndexFunc(s, unicode.IsControl) < 0
}

func failure(w http.ResponseWriter, r *http.Request, err error) {
	var pe *pgconn.PgError
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, 404, "NOT_FOUND", "未找到可操作的记录")
	case errors.Is(err, errForbidden):
		httpx.Error(w, r, 403, "FORBIDDEN", "当前身份无法执行该操作")
	case errors.Is(err, errWeak):
		httpx.Error(w, r, 422, "INVALID_PASSWORD", errWeak.Error())
	case errors.Is(err, errForm):
		httpx.Error(w, r, 422, "INVALID_MEMBER", "请检查角色、姓名和队内编号。编号为 1 至 64 位字母、数字、点、横线或下划线，须以字母或数字开头")
	case errors.As(err, &pe) && pe.Code == "23505":
		httpx.Error(w, r, 409, "ALREADY_EXISTS", "该队内编号或平台账号已被使用")
	default:
		httpx.Internal(w, r, err)
	}
}

func (s *service) members(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r)
	if actor.Role != "coach" && actor.Role != "admin" {
		failure(w, r, errForbidden)
		return
	}
	rows, err := s.pool.Query(r.Context(), `SELECT m.id,code,display_name,role,archived_at IS NOT NULL,must_change_password,is_leader,
        coalesce(q.avatar_version::text,'') FROM member m LEFT JOIN member_qq q ON q.member_id=m.id
        WHERE $1 OR role='member' ORDER BY archived_at IS NOT NULL, code`, actor.Role == "admin")
	if err != nil {
		failure(w, r, err)
		return
	}
	users, err := pgx.CollectRows(rows, pgx.RowToStructByPos[httpx.User])
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 200, users)
}

// CreateMember is also used for creating the initial staff account from the
// operator CLI. Never store passwords in audit data or reset users on startup.
func CreateMember(ctx context.Context, pool *pgxpool.Pool, actor httpx.User, u httpx.User, password string) (httpx.User, error) {
	if !slices.Contains([]string{"admin", "coach", "member"}, u.Role) || !validCode(u.Code) || !validName(u.DisplayName) {
		return httpx.User{}, errForm
	}
	if actor.ID != 0 && actor.Role != "admin" && !(actor.Role == "coach" && u.Role == "member") {
		return httpx.User{}, errForbidden
	}
	hash, err := hashPassword(password)
	if err != nil {
		return httpx.User{}, err
	}
	u.IsLeader = false
	u.MustChangePassword = actor.ID != 0 || u.MustChangePassword
	err = pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO member(code,display_name,role,password_hash,must_change_password)
            VALUES($1,$2,$3,$4,$5) RETURNING id`, u.Code, u.DisplayName, u.Role, hash, u.MustChangePassword).Scan(&u.ID)
		if err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, actor.ID, "member.create", "member:"+asText(u.ID), map[string]string{"role": u.Role})
	})
	return u, err
}

// ResetLocalPassword is an operator action for recovering an active account.
// It never unarchives an account, changes its role, or resets an OJ identity.
func ResetLocalPassword(ctx context.Context, pool *pgxpool.Pool, code, password string) error {
	if !validCode(code) {
		return errForm
	}
	hash, err := hashPassword(password)
	if err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var id int64
		var previous string
		if err := tx.QueryRow(ctx, `SELECT id,coalesce(password_hash,'') FROM member
            WHERE code=$1 AND archived_at IS NULL FOR UPDATE`, code).Scan(&id, &previous); err != nil {
			return err
		}
		if matches(password, previous) {
			return errors.New("new password required")
		}
		if _, err := tx.Exec(ctx, "UPDATE member SET password_hash=$1,must_change_password=true WHERE id=$2", hash, id); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, "DELETE FROM app_session WHERE member_id=$1", id); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, 0, "member.recover", "member:"+asText(id), map[string]bool{"passwordReset": true})
	})
}

func (s *service) create(w http.ResponseWriter, r *http.Request) {
	actor := httpx.Actor(r)
	if actor.ID == 0 || actor.Role != "coach" && actor.Role != "admin" {
		failure(w, r, errForbidden)
		return
	}
	var in struct{ Code, DisplayName, Role, Password string }
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.Role == "" {
		in.Role = "member"
	}
	if !s.reserve(w, r, "") {
		return
	}
	defer s.release()
	u, err := CreateMember(r.Context(), s.pool, actor, httpx.User{Code: strings.TrimSpace(in.Code), DisplayName: strings.TrimSpace(in.DisplayName), Role: in.Role}, in.Password)
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 201, u)
}

func (s *service) update(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	actor := httpx.Actor(r)
	if actor.ID == id || actor.Role != "coach" && actor.Role != "admin" {
		failure(w, r, errForbidden)
		return
	}
	var in struct {
		DisplayName, Password *string
		Archived              *bool
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	if in.DisplayName == nil && in.Password == nil && in.Archived == nil {
		failure(w, r, errForm)
		return
	}
	if in.DisplayName != nil {
		*in.DisplayName = strings.TrimSpace(*in.DisplayName)
		if !validName(*in.DisplayName) {
			failure(w, r, errForm)
			return
		}
	}
	var hash *string
	if in.Password != nil {
		if !s.reserve(w, r, "") {
			return
		}
		defer s.release()
		encoded, err := hashPassword(*in.Password)
		if err != nil {
			failure(w, r, err)
			return
		}
		hash = &encoded
	}
	var u httpx.User
	ctx := r.Context()
	err := pgx.BeginTxFunc(ctx, s.pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		var role string
		if err := tx.QueryRow(ctx, "SELECT role FROM member WHERE id=$1 FOR UPDATE", id).Scan(&role); err != nil {
			return err
		}
		if actor.Role == "coach" && role != "member" {
			return errForbidden
		}
		err := tx.QueryRow(ctx, `UPDATE member SET display_name=COALESCE($2,display_name),
            password_hash=COALESCE($3,password_hash),must_change_password=must_change_password OR $3::text IS NOT NULL,
            is_leader=CASE WHEN $4::boolean THEN false ELSE is_leader END,
            archived_at=CASE WHEN $4::boolean IS NULL THEN archived_at WHEN $4 THEN coalesce(archived_at,now()) ELSE NULL END
            WHERE id=$1 RETURNING id,code,display_name,role,archived_at IS NOT NULL,must_change_password,is_leader,
            coalesce((SELECT avatar_version::text FROM member_qq WHERE member_id=$1),'')`,
			id, in.DisplayName, hash, in.Archived).Scan(&u.ID, &u.Code, &u.DisplayName, &u.Role, &u.Archived, &u.MustChangePassword, &u.IsLeader, &u.AvatarVersion)
		if err != nil {
			return err
		}
		if hash != nil || u.Archived {
			if _, err := tx.Exec(ctx, "DELETE FROM app_session WHERE member_id=$1", id); err != nil {
				return err
			}
		}
		var disabled int64
		if u.Archived {
			// Do not leave hidden active bindings that block future verification.
			// Historical observations remain associated with their original owner.
			cmd, err := tx.Exec(ctx, "UPDATE oj_account SET disabled_at=now() WHERE member_id=$1 AND disabled_at IS NULL", id)
			if err != nil {
				return err
			}
			disabled = cmd.RowsAffected()
		}
		return httpx.Audit(ctx, tx, actor.ID, "member.update", "member:"+asText(id), map[string]any{
			"nameChanged": in.DisplayName != nil, "passwordReset": hash != nil, "archived": u.Archived, "disabledBindings": disabled})
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 200, u)
}
