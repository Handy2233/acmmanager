package practice

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/ingestion"
	"acmmanager/server/internal/submission"
	"github.com/jackc/pgx/v5"
)

type changes struct {
	Added     int `json:"added"`
	Updated   int `json:"updated"`
	Unchanged int `json:"unchanged"`
}
type entry struct {
	MemberID  int64  `json:"memberId,string"`
	Code      string `json:"memberCode"`
	Name      string `json:"displayName"`
	AccountID int64  `json:"accountId,string"`
	UID       string `json:"uid"`
	changes
}
type preview struct {
	ETag       string  `json:"etag"`
	Rows       int     `json:"rows"`
	Duplicates int     `json:"duplicates"`
	Accounts   int     `json:"accounts"`
	Items      []entry `json:"items"`
	changes
}
type previous struct {
	Account, Member, Batch  int64
	UID, Key, Mode, Verdict string
	SubmittedAt             time.Time
	Final, Disabled         bool
}
type issue string

func (e issue) Error() string { return string(e) }

type input struct {
	Platform string `json:"platform"`
	CSV      string `json:"csv"`
	Reason   string `json:"reason"`
}

var stale = errors.New("preview changed")

func (s service) upload(confirm bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		actor := httpx.Actor(r)
		if actor.ID <= 0 || actor.Archived || actor.Role != "coach" {
			httpx.Error(w, r, 403, "FORBIDDEN", "仅教练可导入训练提交")
			return
		}
		var in input
		if !httpx.DecodeLimit(w, r, &in, 5<<20) {
			return
		}
		if in.Platform != "luogu" || (!confirm && in.Reason != "") {
			httpx.Error(w, r, 422, "INVALID_INPUT", "请使用洛谷训练提交模板")
			return
		}
		if len(in.CSV) > 2<<20 {
			httpx.Error(w, r, 413, "TOO_LARGE", "训练提交文件不得超过 2 MiB")
			return
		}
		tag := r.Header.Get("If-Match")
		if confirm && tag == "" {
			httpx.Error(w, r, 428, "PREVIEW_REQUIRED", "请先预览并核对本批数据")
			return
		}
		file, err := ingestion.ParsePracticeCSV(in.CSV, time.Now())
		if err != nil {
			httpx.Error(w, r, 422, "INVALID_CSV", err.Error())
			return
		}
		reason := strings.TrimSpace(in.Reason)
		if utf8.RuneCountInString(reason) > 300 || strings.IndexFunc(reason, unicode.IsControl) >= 0 {
			httpx.Error(w, r, 422, "INVALID_REASON", "请使用不超过 300 字的单行原因")
			return
		}
		ctx := r.Context()
		var plan preview
		opts := pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}
		if confirm {
			opts = pgx.TxOptions{}
		}
		err = pgx.BeginTxFunc(ctx, s.db, opts, func(tx pgx.Tx) error {
			if confirm {
				if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(hashtextextended('practice:luogu',0))"); err != nil {
					return err
				}
				var one int
				if err := tx.QueryRow(ctx, `SELECT 1 FROM member WHERE id=$1 AND role='coach' AND archived_at IS NULL AND NOT must_change_password FOR SHARE`, actor.ID).Scan(&one); err != nil {
					return err
				}
			}
			var records []submission.Record
			var err error
			plan, records, err = planFile(ctx, tx, file, actor.ID, confirm)
			if err != nil {
				var bad issue
				if confirm && errors.As(err, &bad) {
					return stale
				}
				return err
			}
			if !confirm {
				return nil
			}
			if plan.ETag != tag {
				return stale
			}
			if plan.Updated > 0 && reason == "" {
				return issue("重判或修改已有提交须填写更新原因")
			}
			if len(records) == 0 {
				return nil
			}
			var batch int64
			err = tx.QueryRow(ctx, `INSERT INTO source_batch(platform,channel,scope_key,fingerprint,phase,created_by,committed_at)
     VALUES('luogu','file','practice', $1,'committed',$2,now()) RETURNING id`, plan.ETag, actor.ID).Scan(&batch)
			if err != nil {
				return err
			}
			if err = submission.Write(ctx, tx, "luogu", batch, records); err != nil {
				return err
			}
			return httpx.Audit(ctx, tx, actor.ID, "practice.import", fmt.Sprintf("batch:%d", batch), map[string]any{
				"platform": "luogu", "accounts": plan.Accounts, "added": plan.Added, "updated": plan.Updated,
				"unchanged": plan.Unchanged, "duplicates": plan.Duplicates, "reason": reason})
		})
		var bad issue
		switch {
		case errors.Is(err, stale) || errors.Is(err, submission.ErrOwnership):
			httpx.Error(w, r, 412, "PREVIEW_CHANGED", "绑定或提交记录已变化，请重新预览")
		case errors.Is(err, pgx.ErrNoRows):
			httpx.Error(w, r, 403, "FORBIDDEN", "教练账号已失效，请重新登录")
		case errors.As(err, &bad):
			httpx.Error(w, r, 422, "INVALID_PRACTICE", string(bad))
		case err != nil:
			httpx.Internal(w, r, err)
		default:
			w.Header().Set("ETag", plan.ETag)
			httpx.JSON(w, 200, plan)
		}
	}
}

// The preview digest binds the operator, normalized rows, verified owners
// and prior batches. Neither a preview nor an unchanged upload writes a file.
func planFile(ctx context.Context, tx pgx.Tx, file ingestion.PracticeFile, actor int64, lock bool) (preview, []submission.Record, error) {
	p := preview{Rows: file.Rows, Duplicates: file.Duplicates}
	uids := make([]string, 0, len(file.Records))
	ids := make([]string, 0, len(file.Records))
	for _, r := range file.Records {
		uids = append(uids, r.UID)
		ids = append(ids, r.Submission.ExternalID)
	}
	q := `SELECT m.id,m.code,m.display_name,a.id,a.external_key FROM oj_account a
  JOIN member m ON m.id=a.member_id
  WHERE a.platform='luogu' AND a.external_key=ANY($1::text[]) AND a.verified_at IS NOT NULL
    AND a.disabled_at IS NULL AND m.role='member' AND m.archived_at IS NULL ORDER BY a.id`
	if lock {
		q += " FOR SHARE OF m,a"
	}
	rows, err := tx.Query(ctx, q, uids)
	if err != nil {
		return p, nil, err
	}
	byUID := make(map[string]int)
	for rows.Next() {
		var v entry
		if err = rows.Scan(&v.MemberID, &v.Code, &v.Name, &v.AccountID, &v.UID); err != nil {
			rows.Close()
			return p, nil, err
		}
		byUID[v.UID] = len(p.Items)
		p.Items = append(p.Items, v)
	}
	if err = rows.Err(); err != nil {
		return p, nil, err
	}
	p.Accounts = len(p.Items)
	q = `SELECT s.external_id,s.account_id,a.member_id,s.batch_id,a.external_key,s.problem_key,s.mode,s.verdict,s.submitted_at,s.is_final,a.disabled_at IS NOT NULL
   FROM submission s JOIN oj_account a ON a.id=s.account_id
   WHERE s.platform='luogu' AND s.external_id=ANY($1::text[]) ORDER BY s.external_id`
	if lock {
		q += " FOR UPDATE OF s"
	}
	rows, err = tx.Query(ctx, q, ids)
	if err != nil {
		return p, nil, err
	}
	old := make(map[string]previous)
	for rows.Next() {
		var id string
		var v previous
		if err = rows.Scan(&id, &v.Account, &v.Member, &v.Batch, &v.UID, &v.Key, &v.Mode, &v.Verdict, &v.SubmittedAt, &v.Final, &v.Disabled); err != nil {
			rows.Close()
			return p, nil, err
		}
		v.SubmittedAt = v.SubmittedAt.UTC()
		old[id] = v
	}
	if err = rows.Err(); err != nil {
		return p, nil, err
	}
	var writes []submission.Record
	for _, r := range file.Records {
		i, ok := byUID[r.UID]
		if !ok {
			return p, nil, issue(fmt.Sprintf("第 %d 行未匹配到已核验的在队洛谷账号", r.Line))
		}
		item := &p.Items[i]
		a := r.Submission
		prev, exists := old[a.ExternalID]
		switch {
		case !exists:
			item.Added++
			p.Added++
		case prev.UID != r.UID || prev.Member != item.MemberID || (prev.Account != item.AccountID && !prev.Disabled) || prev.Key != a.ProblemKey || !prev.SubmittedAt.Equal(a.SubmittedAt):
			return p, nil, issue(fmt.Sprintf("第 %d 行提交编号已对应其他账号、题目或时间，请核对原始数据", r.Line))
		case prev.Account == item.AccountID && prev.Verdict == a.Verdict && prev.Final == a.Final && prev.Mode == a.Mode:
			item.Unchanged++
			p.Unchanged++
			continue
		default:
			item.Updated++
			p.Updated++
		}
		writes = append(writes, submission.Record{AccountID: item.AccountID, MemberID: item.MemberID, Data: a})
	}
	h := sha256.New()
	if err := json.NewEncoder(h).Encode([]any{"luogu-practice-v1", actor, file, p, old}); err != nil {
		return p, nil, err
	}
	p.ETag = fmt.Sprintf(`"%x"`, h.Sum(nil))
	return p, writes, nil
}
