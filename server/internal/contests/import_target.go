package contests

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/httpx"
)

// Locked targets are re-read at confirmation. Changes to results, referenced
// accounts, roster membership or the contest invalidate the pending preview.
type target struct {
	Platform        string
	ContestID       int64
	ContestVersion  string
	ExternalKey     string `json:"-"` // Bound to the review token by ContestVersion.
	DurationSeconds int64
	Verified        bool
	Discovered      bool             `json:",omitempty"`
	Roster          map[string]int64 // member code -> ID
	Accounts        map[string]binding
	Bound           map[int64]bool
	Problems        map[string]int64
	ExternalRefs    map[string][]externalRef
	Results         map[string]resultValue
	Cells           map[string]cellValue
	Tasks           map[string]taskState
}

type externalRef struct {
	Label, Platform, Key string
}

type binding struct {
	AccountID int64
	MemberID  int64
	Verified  bool
}

type resultValue struct {
	EntryKey     string
	MemberID     int64
	Rank, Solved *int
	Score        *float64
	Penalty      *int
	BatchID      int64
	FromAPI      bool `json:"-"` // Provenance is already bound by BatchID.
}
type cellValue struct {
	EntryKey                      string
	Label                         string
	Outcome                       string
	Score                         *float64
	WrongBeforeAC, FirstACSeconds *int
	BatchID                       int64
}
type taskState struct {
	Code            string
	Decision        string
	Evidence        string
	Opens, Due      time.Time
	Version         string
	Matches         bool
	Unavailable     bool
	SolvedInContest bool
}

func canonical(platform, key string) string {
	key = strings.TrimSpace(key)
	switch platform {
	case "codeforces":
		return strings.ToLower(key)
	case "nowcoder", "luogu":
		if key != "" && strings.Trim(key, "0123456789") == "" {
			return strings.TrimLeft(key, "0")
		}
	}
	return key
}

func loadTarget(ctx context.Context, tx pgx.Tx, platformCode, scope string, d sourceData) (*target, error) {
	t := &target{Platform: platformCode}
	if d.Kind == "tasks" {
		return t, t.loadTasks(ctx, tx, d.Rows)
	}
	id, _ := httpx.ParseID(scope)
	var phase string
	var ended bool
	err := tx.QueryRow(ctx, `SELECT id,platform,phase,problem_list_verified,xmin::text,coalesce(external_key,''),ends_at<=now(),
               ceil(extract(epoch FROM ends_at-starts_at))::bigint,
               EXISTS(SELECT FROM contest_automation WHERE contest_id=contest.id)
        FROM contest WHERE format='solo' AND
        (($1::bigint>0 AND id=$1) OR ($1=0 AND event_key=$2)) FOR UPDATE`, id, scope).
		Scan(&t.ContestID, &t.Platform, &phase, &t.Verified, &t.ContestVersion, &t.ExternalKey, &ended, &t.DurationSeconds, &t.Discovered)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, missing()
	}
	if err != nil {
		return nil, err
	}
	if platformCode != "" && platformCode != t.Platform {
		return nil, invalid("所选平台与比赛不匹配")
	}
	if phase == "cancelled" {
		return nil, invalid("已取消的比赛不能导入成绩")
	}
	if !ended {
		return nil, invalid("比赛尚未结束，请在赛后导入成绩")
	}
	if err = t.loadRoster(ctx, tx, d); err != nil {
		return nil, err
	}
	if err = t.loadBoard(ctx, tx); err != nil {
		return nil, err
	}
	return t, nil
}

func (t *target) loadRoster(ctx context.Context, tx pgx.Tx, d sourceData) error {
	type member struct {
		ID   int64
		Code string
	}
	// Public series participation does not imply a training obligation.
	// Manually created events retain their original roster boundary.
	roster, err := rowsOf[member](ctx, tx, `SELECT m.id,m.code
        FROM member m WHERE m.archived_at IS NULL AND m.role='member'
          AND ($2::boolean OR EXISTS(SELECT FROM attendance a WHERE a.contest_id=$1 AND a.member_id=m.id))
        ORDER BY m.id FOR SHARE OF m`, t.ContestID, t.Discovered)
	if err != nil {
		return err
	}
	t.Roster = map[string]int64{}
	ids := make([]int64, len(roster))
	for i, m := range roster {
		t.Roster[m.Code] = m.ID
		ids[i] = m.ID
	}
	// Also check for entry keys already bound to someone outside the roster.
	keys := make([]string, len(d.Rows))
	for i, row := range d.Rows {
		keys[i] = canonical(t.Platform, row.Values[0])
	}
	type account struct {
		Key       string
		AccountID int64
		MemberID  int64
		Verified  bool
	}
	bindingRows, err := rowsOf[account](ctx, tx, `SELECT external_key,id,member_id,verified_at IS NOT NULL
        FROM oj_account WHERE platform=$1 AND disabled_at IS NULL
        AND (member_id=ANY($2::bigint[]) OR external_key=ANY($3::text[]))
        ORDER BY id FOR SHARE`, t.Platform, ids, keys)
	if err != nil {
		return err
	}
	t.Accounts = map[string]binding{}
	t.Bound = map[int64]bool{}
	for _, a := range bindingRows {
		k := canonical(t.Platform, a.Key)
		if _, dup := t.Accounts[k]; dup {
			return conflict("存在重名平台账号，请先核实绑定")
		}
		t.Accounts[k] = binding{a.AccountID, a.MemberID, a.Verified}
		t.Bound[a.MemberID] = true
	}
	return nil
}

func cellKey(entry, label string) string { return entry + "\x00" + label }

func (t *target) loadBoard(ctx context.Context, tx pgx.Tx) error {
	type mapping struct {
		Label string
		ID    int64
	}
	labels, err := rowsOf[mapping](ctx, tx, `SELECT label,problem_id FROM contest_problem WHERE contest_id=$1 FOR SHARE`, t.ContestID)
	if err != nil {
		return err
	}
	t.Problems = map[string]int64{}
	for _, p := range labels {
		t.Problems[p.Label] = p.ID
	}
	// Keep all confirmed aliases in deterministic order. The same data is
	// included in the ETag and re-read before a pending preview can commit.
	refs, err := rowsOf[externalRef](ctx, tx, `SELECT cp.label,pr.platform,pr.external_key
        FROM contest_problem cp JOIN problem_ref pr ON pr.problem_id=cp.problem_id
        WHERE cp.contest_id=$1 AND pr.platform<>'local'
        ORDER BY cp.label,pr.platform,pr.external_key FOR SHARE OF pr`, t.ContestID)
	if err != nil {
		return err
	}
	t.ExternalRefs = map[string][]externalRef{}
	for _, ref := range refs {
		t.ExternalRefs[ref.Label] = append(t.ExternalRefs[ref.Label], ref)
	}
	results, err := rowsOf[resultValue](ctx, tx, `SELECT r.entry_key,r.member_id,r.rank_no,r.solved,r.score::float8,r.penalty_minutes,
            r.batch_id,b.channel='api' AND b.phase='committed'
        FROM result r JOIN source_batch b ON b.id=r.batch_id
        WHERE r.contest_id=$1 FOR UPDATE OF r`, t.ContestID)
	if err != nil {
		return err
	}
	t.Results = map[string]resultValue{}
	for _, r := range results {
		t.Results[r.EntryKey] = r
	}
	cells, err := rowsOf[cellValue](ctx, tx, `SELECT entry_key,label,outcome,score::float8,wrong_before_ac,first_ac_seconds,batch_id
        FROM result_cell WHERE contest_id=$1 FOR UPDATE`, t.ContestID)
	if err != nil {
		return err
	}
	t.Cells = map[string]cellValue{}
	for _, cell := range cells {
		t.Cells[cellKey(cell.EntryKey, cell.Label)] = cell
	}
	return nil
}

func (t *target) loadTasks(ctx context.Context, tx pgx.Tx, rows []PreviewRow) error {
	ids := make([]int64, 0, len(rows))
	for _, row := range rows {
		if id, err := httpx.ParseID(row.Values[0]); err == nil {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	// Lock contests before tasks, just as in single-task review. Do not let a
	// concurrent cancellation or rejudge slip between validation and a write.
	if _, err := tx.Exec(ctx, `SELECT id FROM contest WHERE id IN (
		SELECT contest_id FROM task WHERE id=ANY($1::bigint[])
	) ORDER BY id FOR SHARE`, ids); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `SELECT id FROM task WHERE id=ANY($1::bigint[]) ORDER BY id FOR UPDATE`, ids); err != nil {
		return err
	}
	rs, err := tx.Query(ctx, `SELECT t.id::text,m.code,t.decision,coalesce(t.evidence->>'text',''),
        t.opens_at,t.due_at,t.xmin::text,
        ($2::text='local' OR c.platform=$2 OR t.platform=$2 OR (t.platform IS NULL AND EXISTS (
            SELECT FROM problem_ref WHERE problem_id=t.problem_id AND platform=$2
        ))) IS TRUE,coalesce(c.phase<>'final',false),
        EXISTS (
            SELECT FROM result r
            JOIN result_cell rc ON rc.contest_id=r.contest_id AND rc.entry_key=r.entry_key
            JOIN contest_problem cp ON cp.contest_id=rc.contest_id AND cp.label=rc.label
            JOIN source_batch b ON b.id=rc.batch_id AND b.phase='committed'
            WHERE r.contest_id=t.contest_id AND r.member_id=t.member_id
              AND cp.problem_id=t.problem_id AND rc.outcome='solved'
        )
        FROM task t JOIN member m ON m.id=t.member_id LEFT JOIN contest c ON c.id=t.contest_id
        WHERE t.id=ANY($1::bigint[]) AND m.archived_at IS NULL AND m.role='member'
        ORDER BY t.id FOR SHARE OF m`, ids, t.Platform)
	if err != nil {
		return err
	}
	defer rs.Close()
	t.Tasks = map[string]taskState{}
	for rs.Next() {
		var key string
		var s taskState
		if err := rs.Scan(&key, &s.Code, &s.Decision, &s.Evidence, &s.Opens, &s.Due, &s.Version, &s.Matches, &s.Unavailable, &s.SolvedInContest); err != nil {
			return err
		}
		t.Tasks[key] = s
	}
	return rs.Err()
}
