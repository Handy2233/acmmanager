package contests

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/problem"
)

const maxRoster = 2000

var labelPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.-]{0,19}$`)

type problemInput struct {
	Label       string   `json:"label"`
	Name        string   `json:"name"`
	Topics      []string `json:"topics"`
	Band        string   `json:"band"`
	ExternalKey string   `json:"externalKey"`
	Platform    string   `json:"platform"`
}

type createInput struct {
	Title       string         `json:"title"`
	Platform    string         `json:"platform"`
	ExternalKey string         `json:"externalKey"`
	Kind        string         `json:"kind"`
	Ruleset     string         `json:"ruleset"`
	StartsAt    time.Time      `json:"startsAt"`
	EndsAt      time.Time      `json:"endsAt"`
	MemberIDs   []string       `json:"memberIds"`
	Problems    []problemInput `json:"problems"`
}

func validText(s string, limit int) bool {
	return utf8.RuneCountInString(s) <= limit && strings.IndexFunc(s, unicode.IsControl) < 0
}

func checkMembers(values []string) ([]int64, error) {
	if len(values) == 0 || len(values) > maxRoster {
		return nil, invalid("请选择队员，单场最多 2000 人")
	}
	ids := make([]int64, len(values))
	seen := make(map[int64]bool, len(values))
	for i, value := range values {
		id, err := httpx.ParseID(value)
		if err != nil || seen[id] {
			return nil, invalid("队员编号无效或重复")
		}
		seen[id] = true
		ids[i] = id
	}
	return ids, nil
}

func (s *service) create(w http.ResponseWriter, r *http.Request) {
	var in createInput
	if !httpx.Decode(w, r, &in) {
		return
	}
	in.Title = strings.TrimSpace(in.Title)
	in.ExternalKey = strings.TrimSpace(in.ExternalKey)
	if in.Title == "" || !validText(in.Title, 160) || !validText(in.ExternalKey, 100) {
		failure(w, r, invalid("请输入有效的比赛名称和外部比赛编号"))
		return
	}
	if !slices.Contains([]string{"official", "training", "virtual"}, in.Kind) ||
		!slices.Contains([]string{"icpc", "cf", "oi", "ioi", "other"}, in.Ruleset) {
		failure(w, r, invalid("比赛类型或赛制无效"))
		return
	}
	if in.StartsAt.IsZero() || in.EndsAt.IsZero() || !in.StartsAt.Truncate(time.Microsecond).Before(in.EndsAt.Truncate(time.Microsecond)) {
		failure(w, r, invalid("比赛结束时间须晚于开始时间"))
		return
	}
	if len(in.Problems) > 200 {
		failure(w, r, invalid("单场最多设置 200 道题目"))
		return
	}
	platformOK := false
	for _, p := range s.registry.List() {
		if p.Code == in.Platform {
			platformOK = true
			break
		}
	}
	if !platformOK {
		failure(w, r, invalid("比赛平台未启用"))
		return
	}
	members, err := checkMembers(in.MemberIDs)
	if err != nil {
		failure(w, r, err)
		return
	}
	var key [12]byte
	rand.Read(key[:])
	eventKey := "event-" + hex.EncodeToString(key[:])
	ctx := r.Context()
	var id int64
	err = s.write(ctx, func(tx pgx.Tx) error {
		err := tx.QueryRow(ctx, `INSERT INTO contest
            (event_key,platform,external_key,title,format,kind,ruleset,starts_at,ends_at,phase)
            VALUES ($1,$2,NULLIF($3,''),$4,'solo',$5,$6,$7,$8,
                CASE WHEN $8::timestamptz<=now() THEN 'provisional' ELSE 'scheduled' END)
            RETURNING id`, eventKey, in.Platform, in.ExternalKey, in.Title, in.Kind, in.Ruleset, in.StartsAt, in.EndsAt).Scan(&id)
		if err != nil {
			return err
		}
		inserted, err := tx.Exec(ctx, `INSERT INTO attendance(contest_id,member_id)
            SELECT $1,id FROM member WHERE id=ANY($2::bigint[]) AND role='member' AND archived_at IS NULL
            ORDER BY id FOR SHARE`, id, members)
		if err != nil {
			return err
		}
		if inserted.RowsAffected() != int64(len(members)) {
			return invalid("名单包含未找到、已停用或非队员的账号")
		}
		if err := in.saveProblems(ctx, tx, id, eventKey); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, httpx.Actor(r).ID, "contest.create", "contest:"+idString(id), map[string]any{"memberIds": in.MemberIDs, "problemCount": len(in.Problems), "eventKey": eventKey})
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	replyID(w, 201, id)
}

func (in createInput) saveProblems(ctx context.Context, tx pgx.Tx, id int64, eventKey string) error {
	labels := map[string]bool{}
	problems := map[int64]bool{}
	for _, p := range in.Problems {
		label := strings.ToUpper(strings.TrimSpace(p.Label))
		if !labelPattern.MatchString(label) || labels[label] {
			return invalid("场内题号不能为空或重复，限 20 位英文、数字、点、横线或下划线")
		}
		labels[label] = true
		ref := problem.Ref{
			Name: p.Name, Band: p.Band, Topics: p.Topics, ExternalKey: strings.TrimSpace(p.ExternalKey), Platform: p.Platform, Curated: true,
		}
		if ref.Platform == "" {
			ref.Platform = in.Platform
		}
		if ref.ExternalKey == "" {
			if strings.TrimSpace(ref.Name) == "" {
				ref.Name = label
			}
			ref.Platform = "local"
			ref.ExternalKey = eventKey + "/" + label
		}
		problemID, err := problem.Ensure(ctx, tx, ref)
		if errors.Is(err, problem.ErrInvalid) {
			return invalid("题目 " + label + " 的平台、题号或标签不正确")
		}
		if err != nil {
			return err
		}
		if problems[problemID] {
			return invalid("同一场比赛不能重复添加相同题目")
		}
		problems[problemID] = true
		if _, err = tx.Exec(ctx, "INSERT INTO contest_problem(contest_id,label,problem_id) VALUES($1,$2,$3)", id, label, problemID); err != nil {
			return err
		}
	}
	return nil
}

type patchInput struct {
	Phase               *string `json:"phase"`
	ProblemListVerified *bool   `json:"problemListVerified"`
}

func (s *service) patch(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var changes patchInput
	if !httpx.Decode(w, r, &changes) {
		return
	}
	if changes.Phase == nil && changes.ProblemListVerified == nil {
		failure(w, r, invalid("请选择需要更新的比赛状态或题单核验状态"))
		return
	}
	ctx := r.Context()
	err := s.write(ctx, func(tx pgx.Tx) error {
		var original string
		var verified, ended bool
		err := tx.QueryRow(ctx, `SELECT phase,problem_list_verified,ends_at<=now()
            FROM contest WHERE id=$1 AND format='solo' FOR UPDATE`, id).Scan(&original, &verified, &ended)
		if err != nil {
			return err
		}
		phase, nextVerified := original, verified
		if changes.Phase != nil {
			phase = *changes.Phase
		}
		if changes.ProblemListVerified != nil {
			nextVerified = *changes.ProblemListVerified
		}
		if !slices.Contains([]string{"scheduled", "provisional", "final", "cancelled"}, phase) {
			return invalid("比赛状态无效")
		}
		if original == phase && verified == nextVerified {
			return nil
		}
		if original == "cancelled" {
			return conflict("已取消的比赛不能修改")
		}
		var hasResults, hasProblems bool
		err = tx.QueryRow(ctx, `SELECT EXISTS(SELECT FROM result WHERE contest_id=$1),
            EXISTS(SELECT FROM contest_problem WHERE contest_id=$1)`, id).Scan(&hasResults, &hasProblems)
		if err != nil {
			return err
		}
		if nextVerified && !hasProblems {
			return invalid("空题单无法核验")
		}
		if phase == "final" && (!ended || !hasResults) {
			return conflict("比赛结束并导入成绩后才能确认终榜")
		}
		if phase == "scheduled" && original != "scheduled" && (hasResults || ended) {
			return conflict("已有成绩或已结束的比赛无法回到待赛状态")
		}
		if _, err = tx.Exec(ctx, "UPDATE contest SET phase=$2,problem_list_verified=$3 WHERE id=$1", id, phase, nextVerified); err != nil {
			return err
		}
		return httpx.Audit(ctx, tx, httpx.Actor(r).ID, "contest.update", "contest:"+idString(id), map[string]any{
			"previousPhase": original, "phase": phase, "previousVerified": verified, "verified": nextVerified})
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	replyID(w, 200, id)
}

func (s *service) updateAttendance(w http.ResponseWriter, r *http.Request) {
	id, ok := httpx.ID(w, r, "id")
	if !ok {
		return
	}
	var in struct {
		Entries []attendanceEntry `json:"entries"`
	}
	if !httpx.Decode(w, r, &in) {
		return
	}
	members := make([]string, len(in.Entries))
	statuses := make([]string, len(in.Entries))
	for i, a := range in.Entries {
		if !slices.Contains([]string{"present", "absent", "excused", "unknown"}, a.Status) {
			failure(w, r, invalid(fmt.Sprintf("第 %d 项出勤状态无效", i+1)))
			return
		}
		members[i], statuses[i] = a.MemberID, a.Status
	}
	ids, err := checkMembers(members)
	if err != nil {
		failure(w, r, err)
		return
	}
	ctx := r.Context()
	actor := httpx.Actor(r)
	err = s.write(ctx, func(tx pgx.Tx) error {
		var phase string
		err := tx.QueryRow(ctx, `SELECT phase FROM contest WHERE id=$1 AND format='solo' FOR UPDATE`, id).Scan(&phase)
		if err != nil {
			return err
		}
		if phase == "cancelled" {
			return conflict("已取消的比赛不能点名")
		}
		before, err := rowsOf[attendanceEntry](ctx, tx,
			`SELECT member_id::text,status FROM attendance WHERE contest_id=$1 AND member_id=ANY($2::bigint[]) ORDER BY member_id FOR UPDATE`,
			id, ids)
		if err != nil {
			return err
		}
		if len(before) != len(ids) {
			return invalid("出勤记录必须属于该场比赛的应到名单")
		}
		changed, err := tx.Exec(ctx, `
            UPDATE attendance a SET status=x.status,
              reviewed_by=CASE WHEN x.status='unknown' THEN NULL ELSE $4::bigint END
            FROM unnest($2::bigint[],$3::text[]) AS x(id,status)
            WHERE a.contest_id=$1 AND a.member_id=x.id AND a.status<>x.status`, id, ids, statuses, actor.ID)
		if err != nil || changed.RowsAffected() == 0 {
			return err
		}
		return httpx.Audit(ctx, tx, actor.ID, "contest.attendance", "contest:"+idString(id), map[string]any{"before": before, "after": in.Entries})
	})
	if err != nil {
		failure(w, r, err)
		return
	}
	replyID(w, 200, id)
}
