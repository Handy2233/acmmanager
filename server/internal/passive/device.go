// Package passive receives a member's voluntary Luogu observations.
// A device has no read, grading or OJ access. It never receives a web session.
package passive

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net/http"
	"strconv"
	"time"

	"acmmanager/server/internal/httpx"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type service struct{ db *pgxpool.Pool }

// Only the two credential-specific operations are independent of the
// same-origin web login. Never grant a device access to other API routes.
func Register(root, api *http.ServeMux, db *pgxpool.Pool) {
	s := service{db}
	api.HandleFunc("GET /api/v1/accounts/{accountId}/luogu-device", s.list)
	api.HandleFunc("POST /api/v1/accounts/{accountId}/luogu-device", s.device)
	api.HandleFunc("DELETE /api/v1/accounts/{accountId}/luogu-device", s.device)
	root.HandleFunc("POST /api/v1/passive/luogu/pair", s.pair)
	root.HandleFunc("POST /api/v1/passive/luogu/events", s.receive)
}

func secret() string {
	var b [32]byte
	rand.Read(b[:])
	return base64.RawURLEncoding.EncodeToString(b[:])
}
func hash(v string) []byte { h := sha256.Sum256([]byte(v)); return h[:] }

func fail(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, 404, "NOT_FOUND", "未找到已核验的洛谷账号")
	case errors.Is(err, errDevice):
		httpx.Error(w, r, 401, "DEVICE_INVALID", "配对已失效，请在校队工作台重新配对")
	case errors.Is(err, errEvent):
		httpx.Error(w, r, 422, "INVALID_EVENT", "记录不符合设备身份、时间或字段要求")
	case errors.Is(err, errConflict):
		httpx.Error(w, r, 409, "EVENT_CONFLICT", "同一提交号的题目、时间或终判不一致，原记录已保留")
	default:
		httpx.Internal(w, r, err)
	}
}

const eligible = ` FROM oj_account a JOIN member m ON m.id=a.member_id
 WHERE a.platform='luogu' AND a.verified_at IS NOT NULL AND a.disabled_at IS NULL
 AND m.role='member' AND NOT m.must_change_password AND m.archived_at IS NULL `

func (s service) device(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u := httpx.Actor(r)
	if u.Role != "member" || u.ID <= 0 || u.Archived || u.MustChangePassword {
		httpx.Error(w, r, 403, "FORBIDDEN", "只有队员本人可以管理设备")
		return
	}
	id, ok := httpx.ID(w, r, "accountId")
	if !ok {
		return
	}
	var expiry time.Time
	code := secret()
	ctx := r.Context()
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var uid string
		if err := tx.QueryRow(ctx, "SELECT a.external_key"+eligible+"AND a.id=$1 AND a.member_id=$2 FOR SHARE OF m FOR UPDATE OF a", id, u.ID).Scan(&uid); err != nil {
			return err
		}
		action := "device.pairing"
		if r.Method == "DELETE" {
			action = "device.revoke"
			if _, err := tx.Exec(ctx, "DELETE FROM luogu_device WHERE account_id=$1", id); err != nil {
				return err
			}
		} else {
			err := tx.QueryRow(ctx, `INSERT INTO luogu_device(account_id,secret_hash,expires_at)
      VALUES($1,$2,clock_timestamp()+interval '10 minutes')
      ON CONFLICT(account_id) DO UPDATE SET secret_hash=excluded.secret_hash,
       paired_at=NULL,expires_at=excluded.expires_at,last_upload_at=NULL RETURNING expires_at`, id, hash(code)).Scan(&expiry)
			if err != nil {
				return err
			}
		}
		return httpx.Audit(ctx, tx, u.ID, action, "account:"+strconv.FormatInt(id, 10), map[string]string{"platform": "luogu"})
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	if r.Method == "DELETE" {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	httpx.JSON(w, 200, map[string]any{"code": code, "expiresAt": expiry})
}

var errDevice = errors.New("inactive device")

type identity struct {
	Account  int64
	UID      string
	PairedAt *time.Time
}

// Lock in member → account → device order, matching the revocation triggers.
// The final recheck fences a concurrent reset, rotation or duplicate exchange.
func identify(ctx context.Context, tx pgx.Tx, raw string, paired bool) (identity, error) {
	var o identity
	if len(raw) != 43 {
		return o, errDevice
	}
	digest := hash(raw)
	var member int64
	err := tx.QueryRow(ctx, `SELECT a.member_id,d.account_id FROM luogu_device d JOIN oj_account a ON a.id=d.account_id
  WHERE d.secret_hash=$1 AND d.expires_at>clock_timestamp() AND (d.paired_at IS NOT NULL)=$2`, digest, paired).Scan(&member, &o.Account)
	if err == nil {
		err = tx.QueryRow(ctx, "SELECT a.external_key"+eligible+"AND a.id=$1 AND m.id=$2 FOR SHARE OF m,a", o.Account, member).Scan(&o.UID)
	}
	if err == nil {
		err = tx.QueryRow(ctx, `SELECT paired_at FROM luogu_device WHERE account_id=$1 AND secret_hash=$2
    AND expires_at>clock_timestamp() AND (paired_at IS NOT NULL)=$3 FOR UPDATE`, o.Account, digest, paired).Scan(&o.PairedAt)
	}
	if errors.Is(err, pgx.ErrNoRows) {
		err = errDevice
	}
	return o, err
}

func (s service) pair(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	var in struct {
		Code string `json:"code"`
	}
	if !httpx.DecodeLimit(w, r, &in, 1024) {
		return
	}
	ctx := r.Context()
	token := secret()
	var expiry time.Time
	var viewer identity
	err := pgx.BeginFunc(ctx, s.db, func(tx pgx.Tx) error {
		var e error
		viewer, e = identify(ctx, tx, in.Code, false)
		if e != nil {
			return e
		}
		return tx.QueryRow(ctx, `UPDATE luogu_device SET paired_at=clock_timestamp(),expires_at=clock_timestamp()+interval '90 days',
    secret_hash=$2 WHERE account_id=$1 RETURNING expires_at`, viewer.Account, hash(token)).Scan(&expiry)
	})
	if err != nil {
		fail(w, r, err)
		return
	}
	httpx.JSON(w, 200, map[string]any{"uid": viewer.UID, "token": token, "expiresAt": expiry})
}
