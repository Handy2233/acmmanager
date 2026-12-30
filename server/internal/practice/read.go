// Package practice reports account training and reviews coach-supplied
// submission files. Public aggregates never create a synthetic submission.
package practice

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

type service struct{ db *pgxpool.Pool }

func Register(mux *http.ServeMux, db *pgxpool.Pool) {
	s := service{db}
	mux.HandleFunc("GET /api/v1/accounts/{accountId}/practice", s.read)
	mux.HandleFunc("POST /api/v1/practice-imports/preview", httpx.RequireCoach(s.upload(false)))
	mux.HandleFunc("POST /api/v1/practice-imports/confirm", httpx.RequireCoach(s.upload(true)))
}

var beijing = time.FixedZone("Asia/Shanghai", 8*3600)

type overview struct {
	AccountID int64      `json:"accountId,string"`
	Platform  string     `json:"platform"`
	AsOf      time.Time  `json:"asOf"`
	From      string     `json:"from"`
	Through   string     `json:"through"`
	Days      int        `json:"days"`
	Profile   *profile   `json:"profile"`
	Stats     stats      `json:"stats"`
	Daily     []day      `json:"daily"`
	Problems  []activity `json:"problems"`
}
type profile struct {
	ObservedAt        time.Time `json:"observedAt"`
	Origin            string    `json:"origin"`
	Method            string    `json:"method"`
	Sources           int       `json:"sources"`
	Usable            int       `json:"usable"`
	PassedProblems    *int      `json:"passedProblems"`
	SubmittedProblems *int      `json:"submittedProblems"`
}
type stats struct {
	Submissions int `json:"submissions"`
	Problems    int `json:"problems"`
	Accepted    int `json:"accepted"`
	Solved      int `json:"solved"`
	FirstSolved int `json:"firstSolved"`
	ActiveDays  int `json:"activeDays"`
	Pending     int `json:"pending"`
}
type day struct {
	Date          string `json:"date"`
	Submissions   int    `json:"submissions"`
	Solved        int    `json:"solved"`
	FirstSolved   int    `json:"firstSolved"`
	ProfilePassed *int   `json:"profilePassed"`
	MaxDifficulty *int   `json:"maxDifficulty"`
}
type activity struct {
	ProblemKey  string     `json:"problemKey"`
	ProblemName string     `json:"problemName"`
	Attempts    int        `json:"attempts"`
	Accepted    int        `json:"accepted"`
	FirstACAt   *time.Time `json:"firstACAt"`
	LastAt      time.Time  `json:"lastAt"`
	Verdict     string     `json:"verdict"`
	Mode        string     `json:"mode"`
	FirstSolved bool       `json:"firstSolved"`
}

func (s service) read(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	u := httpx.Actor(r)
	if u.ID <= 0 || u.Archived || u.Role != "coach" && u.Role != "member" {
		httpx.Error(w, r, 403, "FORBIDDEN", "仅本人和教练可查看训练详情")
		return
	}
	id, ok := httpx.ID(w, r, "accountId")
	if !ok {
		return
	}
	days := 30
	if val, has := r.URL.Query()["days"]; has {
		days, _ = strconv.Atoi(val[0])
		if len(val) != 1 || days != 7 && days != 30 && days != 90 && days != 180 {
			httpx.Error(w, r, 400, "INVALID_DAYS", "请选择 7、30、90 或 180 天")
			return
		}
	}
	ctx := r.Context()
	v := overview{AccountID: id, Days: days, AsOf: time.Now().UTC(), Problems: []activity{}}
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly}, func(tx pgx.Tx) error {
		if err := tx.QueryRow(ctx, `SELECT a.platform FROM oj_account a JOIN member m ON m.id=a.member_id
    WHERE a.id=$1 AND a.verified_at IS NOT NULL AND a.disabled_at IS NULL AND m.archived_at IS NULL
      AND m.role='member' AND (a.member_id=$2 OR $3)`, id, u.ID, u.Role == "coach").Scan(&v.Platform); err != nil {
			return err
		}
		return v.load(ctx, tx)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		httpx.Error(w, r, 404, "NOT_FOUND", "未找到可查看的已核验账号")
	case err != nil:
		httpx.Internal(w, r, err)
	default:
		httpx.JSON(w, 200, v)
	}
}

func (v *overview) load(ctx context.Context, tx pgx.Tx) error {
	now := v.AsOf.In(beijing)
	start := time.Date(now.Year(), now.Month(), now.Day()-v.Days+1, 0, 0, 0, 0, beijing)
	v.From, v.Through = start.Format(time.DateOnly), now.Format(time.DateOnly)
	dates := map[string]*day{}
	v.Daily = make([]day, v.Days)
	for i := range v.Daily {
		d := &v.Daily[i]
		d.Date = start.AddDate(0, 0, i).Format(time.DateOnly)
		dates[d.Date] = d
	}
	var p profile
	var snapshot platform.PracticeSnapshot
	err := tx.QueryRow(ctx, `SELECT observed_at,origin,method,sources,usable,snapshot FROM account_practice WHERE account_id=$1`, v.AccountID).
		Scan(&p.ObservedAt, &p.Origin, &p.Method, &p.Sources, &p.Usable, &snapshot)
	if err == nil {
		p.PassedProblems, p.SubmittedProblems = snapshot.PassedProblems, snapshot.SubmittedProblems
		v.Profile = &p
		for _, row := range snapshot.Daily {
			if d := dates[row.Date]; d != nil {
				d.ProfilePassed = &row.Passed
				d.MaxDifficulty = row.MaxDifficulty
			}
		}
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return err
	}

	// Find the earliest confirmed AC over the full history before applying
	// the reporting window. Rejudges affect first solves without a rebuild.
	rows, err := tx.Query(ctx, `WITH history AS (
    SELECT s.problem_key,s.submitted_at,s.external_id,s.verdict,s.mode,s.is_final,
      min(s.submitted_at) FILTER(WHERE s.verdict='AC' AND s.is_final) OVER(PARTITION BY s.problem_key) AS first_ac
    FROM submission s JOIN source_batch b ON b.id=s.batch_id AND b.phase='committed'
    WHERE s.account_id=$1 AND s.submitted_at<=$2
  )
  SELECT h.problem_key,p.name,h.submitted_at,h.verdict,h.mode,h.is_final,h.first_ac
  FROM history h JOIN problem_ref ref ON ref.platform=$3 AND ref.external_key=h.problem_key
  JOIN problem p ON p.id=ref.problem_id WHERE h.submitted_at>=$4
  ORDER BY h.submitted_at DESC,length(h.external_id) DESC,h.external_id DESC`, v.AccountID, v.AsOf, v.Platform, start)
	if err != nil {
		return err
	}
	defer rows.Close()
	index := map[string]int{}
	lastDay := map[string]string{}
	for rows.Next() {
		var a activity
		var final bool
		if err := rows.Scan(&a.ProblemKey, &a.ProblemName, &a.LastAt, &a.Verdict, &a.Mode, &final, &a.FirstACAt); err != nil {
			return err
		}
		date := a.LastAt.In(beijing).Format(time.DateOnly)
		d := dates[date]
		if d.Submissions == 0 {
			v.Stats.ActiveDays++
		}
		d.Submissions++
		v.Stats.Submissions++
		i, found := index[a.ProblemKey]
		if !found {
			if a.FirstACAt != nil && !a.FirstACAt.Before(start) {
				a.FirstSolved = true
				dates[a.FirstACAt.In(beijing).Format(time.DateOnly)].FirstSolved++
				v.Stats.FirstSolved++
			}
			i = len(v.Problems)
			index[a.ProblemKey] = i
			v.Problems = append(v.Problems, a)
		}
		item := &v.Problems[i]
		item.Attempts++
		if !final {
			v.Stats.Pending++
			continue
		}
		if a.Verdict == "AC" {
			if item.Accepted == 0 {
				v.Stats.Solved++
			}
			item.Accepted++
			v.Stats.Accepted++
			if lastDay[a.ProblemKey] != date {
				d.Solved++
				lastDay[a.ProblemKey] = date
			}
		}
	}
	v.Stats.Problems = len(index)
	v.Problems = v.Problems[:min(len(v.Problems), 100)]
	return rows.Err()
}
