package contests

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/performance"
)

type contest struct {
	ID                  string            `json:"id"`
	EventKey            string            `json:"eventKey"`
	Title               string            `json:"title"`
	Platform            string            `json:"platform"`
	ExternalKey         string            `json:"externalKey"`
	Format              string            `json:"format"`
	Kind                string            `json:"kind"`
	Ruleset             string            `json:"ruleset"`
	StartsAt            time.Time         `json:"startsAt"`
	EndsAt              time.Time         `json:"endsAt"`
	Phase               string            `json:"phase"`
	ProblemListVerified bool              `json:"problemListVerified"`
	Expected            int               `json:"expected"`
	Present             int               `json:"present"`
	Pending             int               `json:"pending"`
	ResultCount         int               `json:"resultCount"`
	MyAttendance        *string           `json:"myAttendance"`
	Discovered          bool              `json:"discovered"`
	Series              string            `json:"series"`
	Collection          *collection       `json:"collection,omitempty"`
	Scoring             *performance.Rule `json:"scoring,omitempty" db:"-"`
	MyResult            *result           `json:"myResult" db:"-"`
}

type collection struct {
	AttemptedAt *time.Time `json:"attemptedAt"`
	FetchedAt   *time.Time `json:"fetchedAt"`
	Matched     int        `json:"matched"`
	Limited     bool       `json:"limited"`
	Notice      string     `json:"notice"`
	Error       string     `json:"error"`
}

type result struct {
	ContestID      string   `json:"-"`
	MemberID       string   `json:"memberId"`
	EntryKey       string   `json:"entryKey"`
	Rank           *int     `json:"rank"`
	TeamRank       *int     `json:"teamRank"`
	Solved         *int     `json:"solved"`
	Score          *float64 `json:"score"`
	PenaltyMinutes *int     `json:"penaltyMinutes"`
	Cells          []cell   `json:"cells"`
}

type cell struct {
	Label          string   `json:"label"`
	Outcome        string   `json:"outcome"`
	Score          *float64 `json:"score"`
	WrongBeforeAC  *int     `json:"wrongBeforeAc"`
	FirstACSeconds *int     `json:"firstAcSeconds"`
}

type problemInfo struct {
	ID          string   `json:"id"`
	Label       string   `json:"label"`
	Name        string   `json:"name"`
	Topics      []string `json:"topics"`
	Band        string   `json:"band"`
	ExternalKey string   `json:"externalKey"`
	Platform    string   `json:"platform"`
}

type attendanceEntry struct {
	MemberID string `json:"memberId"`
	Status   string `json:"status"`
}

type detail struct {
	Contest    contest           `json:"contest"`
	Problems   []problemInfo     `json:"problems"`
	Attendance []attendanceEntry `json:"attendance"`
	Results    []result          `json:"results"`
}

func rowsOf[T any](ctx context.Context, tx pgx.Tx, sql string, args ...any) ([]T, error) {
	rows, err := tx.Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	return pgx.CollectRows(rows, pgx.RowToStructByPos[T])
}

const contestsSQL = `
    SELECT c.id::text,c.event_key,c.title,c.platform,coalesce(c.external_key,''),
           c.format,c.kind,c.ruleset,c.starts_at,c.ends_at,c.phase,c.problem_list_verified,
           a.expected,a.present,a.pending,r.total,a.personal,
           ca.contest_id IS NOT NULL,coalesce(ca.series,''),
           CASE WHEN $1::bigint=0 AND ca.contest_id IS NOT NULL THEN jsonb_build_object(
               'attemptedAt',ca.attempted_at,'fetchedAt',ca.fetched_at,'matched',ca.matched,
               'limited',ca.limited,'notice',ca.notice,'error',ca.last_error
           ) END
    FROM contest c
    LEFT JOIN contest_automation ca ON ca.contest_id=c.id
    CROSS JOIN LATERAL (
        SELECT count(*) FILTER (WHERE status<>'excused') AS expected,
               count(*) FILTER (WHERE status='present') AS present,
               count(*) FILTER (WHERE status='unknown') AS pending,
               max(status) FILTER (WHERE member_id=$1) AS personal
        FROM attendance WHERE contest_id=c.id
    ) a
    CROSS JOIN LATERAL (
        SELECT count(*) AS total, bool_or(member_id=$1) AS participant
        FROM result WHERE contest_id=c.id AND ($1::bigint=0 OR c.phase='final')
    ) r
    WHERE c.format='solo' AND ($2::bigint=0 OR c.id=$2)
      AND ($1::bigint=0 OR ca.contest_id IS NOT NULL OR a.personal IS NOT NULL OR r.participant)
    ORDER BY c.starts_at DESC,c.id DESC`

// Calculate the local rank across participants before restricting the result
// rows to the signed-in member. Missing platform ranks must stay unknown.
const resultsSQL = `
    WITH ranked AS (
        SELECT r.*, CASE WHEN rank_no IS NOT NULL THEN
               rank() OVER (PARTITION BY contest_id ORDER BY rank_no) END AS team_rank
        FROM result r JOIN contest c ON c.id=r.contest_id
        WHERE r.format='solo' AND ($2::bigint=0 OR c.id=$2)
          AND ($1::bigint=0 OR c.phase='final')
    )
    SELECT r.contest_id::text,r.member_id::text,r.entry_key,r.rank_no,r.team_rank,r.solved,
           r.score::float8,r.penalty_minutes,
           coalesce((
               SELECT jsonb_agg(jsonb_build_object(
                   'label',rc.label,'outcome',rc.outcome,'score',rc.score,
                   'wrongBeforeAc',rc.wrong_before_ac,'firstAcSeconds',rc.first_ac_seconds
               ) ORDER BY length(rc.label),rc.label)
               FROM result_cell rc WHERE rc.contest_id=r.contest_id AND rc.entry_key=r.entry_key
           ),'[]'::jsonb)
    FROM ranked r WHERE $1::bigint=0 OR r.member_id=$1
    ORDER BY r.contest_id,r.rank_no,r.entry_key`

const problemsSQL = `
    SELECT cp.problem_id::text,cp.label,p.name,p.topics,coalesce(p.band,''),
           coalesce(ref.external_key,''),coalesce(ref.platform,'')
    FROM contest_problem cp JOIN problem p ON p.id=cp.problem_id
    LEFT JOIN LATERAL (
        SELECT platform,external_key FROM problem_ref WHERE problem_id=cp.problem_id
        ORDER BY (platform=$2) DESC,platform,external_key LIMIT 1
    ) ref ON true
    WHERE cp.contest_id=$1 ORDER BY length(cp.label),cp.label`

// A viewer ID of zero is reserved for the coach view.
func viewerID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	user := httpx.Actor(r)
	switch user.Role {
	case "coach":
		return 0, true
	case "member":
		if user.ID > 0 {
			return user.ID, true
		}
	}
	httpx.Error(w, r, 403, "FORBIDDEN", "无权查看比赛记录")
	return 0, false
}

func (s *service) list(w http.ResponseWriter, r *http.Request) {
	s.get(w, r, 0)
}

func (s *service) detail(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	s.get(w, r, id)
}

func (s *service) get(w http.ResponseWriter, r *http.Request, id int64) {
	viewer, ok := viewerID(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	var response any
	err := pgx.BeginTxFunc(ctx, s.db, pgx.TxOptions{AccessMode: pgx.ReadOnly, IsoLevel: pgx.RepeatableRead}, func(tx pgx.Tx) error {
		list, err := rowsOf[contest](ctx, tx, contestsSQL, viewer, id)
		if err != nil {
			return err
		}
		if id != 0 && len(list) == 0 {
			return missing()
		}
		ids := make([]int64, len(list))
		for i, c := range list {
			ids[i], _ = strconv.ParseInt(c.ID, 10, 64)
		}
		rules, err := performance.Rules(ctx, tx, ids, viewer == 0)
		if err != nil {
			return err
		}
		for i, k := range ids {
			if rule, ok := rules[k]; ok {
				list[i].Scoring = &rule
			}
		}
		if id == 0 && viewer == 0 {
			response = list
			return nil
		}
		results, err := rowsOf[result](ctx, tx, resultsSQL, viewer, id)
		if err != nil {
			return err
		}
		if viewer != 0 {
			personal := make(map[string]*result, len(results))
			for i := range results {
				personal[results[i].ContestID] = &results[i]
			}
			for i := range list {
				list[i].MyResult = personal[list[i].ID]
			}
		}
		if id == 0 {
			response = list
			return nil
		}
		// Problem names and tags can reveal a coach's selection set before
		// the event. Hide them from competitors until the board is released.
		problems := []problemInfo{}
		if viewer == 0 || list[0].Phase == "final" {
			problems, err = rowsOf[problemInfo](ctx, tx, problemsSQL, id, list[0].Platform)
			if err != nil {
				return err
			}
		}
		attendance, err := rowsOf[attendanceEntry](ctx, tx,
			`SELECT member_id::text,status FROM attendance WHERE contest_id=$1 AND ($2::bigint=0 OR member_id=$2) ORDER BY member_id`, id, viewer)
		if err != nil {
			return err
		}
		response = detail{Contest: list[0], Problems: problems, Attendance: attendance, Results: results}
		return nil
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	httpx.JSON(w, 200, response)
}
