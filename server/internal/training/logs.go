package training

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/problem"
	"github.com/jackc/pgx/v5"
)

type practiceInput struct {
	Platform    string `json:"platform"`
	ExternalKey string `json:"externalKey"`
	Name        string `json:"name"`
	PracticedOn string `json:"practicedOn"`
	Outcome     string `json:"outcome"`
	Note        string `json:"note"`
}

func (s service) log(w http.ResponseWriter, r *http.Request) {
	var in practiceInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.ExternalKey = problem.NormalizeKey(in.Platform, in.ExternalKey)
	in.Note = strings.TrimSpace(in.Note)
	in.Name = strings.TrimSpace(in.Name)
	day, err := time.Parse(time.DateOnly, in.PracticedOn)
	if err != nil || day.Year() < 1 || in.PracticedOn > time.Now().In(time.FixedZone("UTC+8", 8*3600)).Format(time.DateOnly) {
		failure(w, r, validation("请填写有效的练习日期，不能晚于北京时间今天"))
		return
	}
	if in.Outcome != "solved" && in.Outcome != "attempted" {
		failure(w, r, validation("练习结果应为 solved 或 attempted"))
		return
	}
	if !textOK(in.Note, 2000) || !textOK(in.Name, 160) || strings.IndexFunc(in.Name, unicode.IsControl) >= 0 {
		failure(w, r, validation("题名最多 160 字，小结最多 2000 字"))
		return
	}
	actor := httpx.Actor(r).ID
	s.write(w, r, 200, func(ctx context.Context, tx pgx.Tx) (int64, error) {
		// Names entered by members belong only to the log. Official problem
		// metadata is maintained by coaches or the platform integration.
		pid, err := problem.Ensure(ctx, tx, problem.Ref{Platform: in.Platform, ExternalKey: in.ExternalKey})
		if err != nil {
			return 0, err
		}
		var id int64
		err = tx.QueryRow(ctx, `INSERT INTO training_log
            (member_id,problem_id,practiced_on,outcome,note,claimed_name,platform,problem_key)
            VALUES ($1,$2,$3,$4,$5,$6,$7,$8)
            ON CONFLICT (member_id,problem_id,practiced_on) DO UPDATE SET
               outcome=excluded.outcome,note=excluded.note,claimed_name=excluded.claimed_name,
               platform=excluded.platform,problem_key=excluded.problem_key
            WHERE training_log.reviewed_by IS NULL RETURNING id`,
			actor, pid, day, in.Outcome, in.Note, in.Name, in.Platform, in.ExternalKey).Scan(&id)
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, conflict("该题当日记录已核验，不能直接修改")
		}
		if err != nil {
			return 0, err
		}
		return id, httpx.Audit(ctx, tx, actor, "log.record", fmt.Sprintf("log:%d", id), map[string]any{"outcome": in.Outcome, "practicedOn": in.PracticedOn, "problemId": pid})
	})
}

var errStaleLog = errors.New("stale training log")

func (s service) review(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	actor := httpx.Actor(r).ID
	s.write(w, r, 200, func(ctx context.Context, tx pgx.Tx) (int64, error) {
		var reviewed bool
		var outcome, current string
		err := tx.QueryRow(ctx, `SELECT l.reviewed_by IS NOT NULL,l.outcome,`+logTagSQL+`
            FROM training_log l JOIN member m ON m.id=l.member_id
            WHERE l.id=$1 AND l.member_id<>$2 AND m.archived_at IS NULL AND m.role='member'
            FOR UPDATE OF l FOR SHARE OF m`, id, actor).Scan(&reviewed, &outcome, &current)
		if err != nil {
			return 0, err
		}
		if reviewed {
			return 0, conflict("记录已核验，不能重复核验")
		}
		if tags := r.Header.Values("If-Match"); len(tags) != 1 || tags[0] != current {
			return 0, errStaleLog
		}
		if _, err = tx.Exec(ctx, "UPDATE training_log SET reviewed_by=$2 WHERE id=$1", id, actor); err != nil {
			return 0, err
		}
		return id, httpx.Audit(ctx, tx, actor, "log.review", fmt.Sprintf("log:%d", id), map[string]string{"outcome": outcome})
	})
}
