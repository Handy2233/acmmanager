package contests

import (
	"regexp"
	"strconv"
	"strings"
	"time"

	"acmmanager/server/internal/httpx"
)

type taskValue struct {
	TaskID   int64
	Decision string
	Evidence string
}

// The plan contains only rows that would change. Unchanged rows retain the
// exact original batch ID, even when an adjacent participant is corrected.
type plan struct {
	Preview
	results []resultValue
	cells   []cellValue
	tasks   []taskValue
}

func evaluate(t *target, d sourceData, now time.Time) *plan {
	p := &plan{Preview: d.preview()}
	if d.Kind == "tasks" {
		p.checkTasks(t, d.Rows, now)
		return p
	}
	pending := map[string]int64{}
	if d.Kind == "results" {
		pending = p.checkResults(t, d.Rows)
		if len(d.Cells) > 0 {
			p.checkCells(t, d.Cells, pending)
		}
	} else {
		p.checkCells(t, d.Rows, pending)
	}
	return p
}

func (p *plan) issue(row int, field, reason string) {
	if len(p.Issues) < previewLimit {
		p.Issues = append(p.Issues, Issue{row, field, reason})
	}
}

func (p *plan) diff(row int, field string, before, after string) bool {
	if before == after {
		return false
	}
	ch := Change{Row: row, Field: field}
	if before != "" {
		ch.Before = &before
	}
	if after != "" {
		ch.After = &after
	}
	p.Changes = append(p.Changes, ch)
	return true
}

func (p *plan) change(row int, kind string, before, after []string) bool {
	if before == nil {
		p.Added++
		return true
	}
	changed := false
	for i, value := range after {
		if p.diff(row, columns[kind][i], before[i], value) {
			changed = true
		}
	}
	if changed {
		p.Changed++
	} else {
		p.Unchanged++
	}
	return changed
}

var (
	natural = regexp.MustCompile(`^[0-9]{1,10}$`)
	decimal = regexp.MustCompile(`^-?[0-9]{1,10}(\.[0-9]{1,6})?$`)
)

func (p *plan) integer(row int, field, s string, minValue int) *int {
	if s == "" {
		return nil
	}
	n, err := strconv.ParseInt(s, 10, 32)
	if !natural.MatchString(s) || err != nil || int(n) < minValue {
		p.issue(row, field, "请填写有效整数或留空，名次从 1 开始，其他计数从 0 开始")
		return nil
	}
	i := int(n)
	return &i
}
func (p *plan) score(row int, s string) *float64 {
	if s == "" {
		return nil
	}
	n, err := strconv.ParseFloat(s, 64)
	if !decimal.MatchString(s) || err != nil {
		p.issue(row, "score", "分数请填写数值，最多六位小数，未知请留空")
		return nil
	}
	return &n
}

func asInt(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

func asScore(n *float64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatFloat(*n, 'f', -1, 64)
}

func (v resultValue) values(code string) []string {
	return []string{v.EntryKey, code, asInt(v.Rank), asInt(v.Solved), asScore(v.Score), asInt(v.Penalty)}
}

func (v cellValue) values() []string {
	return []string{v.EntryKey, v.Label, v.Outcome, asScore(v.Score), asInt(v.WrongBeforeAC), asInt(v.FirstACSeconds)}
}

func (t *target) canUse(key string, memberID int64) bool {
	b, assigned := t.Accounts[key]
	if assigned {
		return b.MemberID == memberID && b.Verified
	}
	return !t.Bound[memberID]
}

func (p *plan) checkResults(t *target, rows []PreviewRow) map[string]int64 {
	pending := map[string]int64{}
	byMember := map[int64]string{}
	for key, r := range t.Results {
		byMember[r.MemberID] = key
	}
	seen := map[int64]bool{}
	for _, r := range rows {
		row, v := r.Row, r.Values
		key, code := canonical(t.Platform, v[0]), v[1]
		if key == "" || !validText(key, 100) || strings.ContainsAny(key[:1], "=+@") {
			p.issue(row, "entry_key", "请填写有效的平台参赛标识")
			continue
		}
		member := t.Roster[code]
		if member == 0 {
			p.issue(row, "member_code", "队员不存在、已归档或不在该场成绩核对范围")
			continue
		}
		if pending[key] != 0 || seen[member] {
			p.issue(row, "entry_key", "同一份个人榜单中参赛标识或队员重复")
			continue
		}
		prior, exists := t.Results[key]
		if (exists && prior.MemberID != member) || (byMember[member] != "" && byMember[member] != key) {
			p.issue(row, "entry_key", "既有成绩的队员或参赛标识冲突，请核对原榜")
			continue
		}
		if !t.canUse(key, member) {
			p.issue(row, "entry_key", "参赛标识与已核验的账号不一致，或账号仍待核验")
			continue
		}
		seen[member] = true
		pending[key] = member
		item := resultValue{
			EntryKey: key, MemberID: member,
			Rank:    p.integer(row, "rank_no", v[2], 1),
			Solved:  p.integer(row, "solved", v[3], 0),
			Score:   p.score(row, v[4]),
			Penalty: p.integer(row, "penalty_minutes", v[5], 0),
		}
		if v[2] == "" && v[3] == "" && v[4] == "" {
			p.issue(row, "rank_no", "至少填写名次、通过数或分数中的一项")
		}
		if t.Verified && item.Solved != nil && *item.Solved > len(t.Problems) {
			p.issue(row, "solved", "通过数超过该场已核验的题目总数")
		}
		var before []string
		if exists {
			before = prior.values(code)
		}
		if p.change(row, "results", before, item.values(code)) {
			p.results = append(p.results, item)
		}
	}
	return pending
}

func (p *plan) checkCells(t *target, rows []PreviewRow, pending map[string]int64) {
	seen := map[string]bool{}
	roster := map[int64]bool{}
	for _, id := range t.Roster {
		roster[id] = true
	}
	for _, r := range rows {
		row, v := r.Row, r.Values
		key, label := canonical(t.Platform, v[0]), strings.ToUpper(v[1])
		member := pending[key]
		if member == 0 {
			member = t.Results[key].MemberID
		}
		if !roster[member] || !t.canUse(key, member) {
			p.issue(row, "entry_key", "本场没有该成员的有效总榜成绩，请先检查账号并导入总榜")
			continue
		}
		if _, found := t.Problems[label]; !found {
			p.issue(row, "label", "该场题单中没有这个题号")
			continue
		}
		k := cellKey(key, label)
		if seen[k] {
			p.issue(row, "label", "同一队员在同一题上的成绩重复")
			continue
		}
		seen[k] = true
		item := cellValue{
			EntryKey: key, Label: label, Outcome: v[2], Score: p.score(row, v[3]),
			WrongBeforeAC:  p.integer(row, "wrong_before_ac", v[4], 0),
			FirstACSeconds: p.integer(row, "first_ac_seconds", v[5], 0),
		}
		switch item.Outcome {
		case "":
			item.Outcome = "unknown"
		case "solved", "attempted", "untried", "unknown":
		default:
			p.issue(row, "outcome", "逐题结果应为 solved、attempted、untried 或 unknown")
		}
		if item.Outcome != "solved" && item.FirstACSeconds != nil {
			p.issue(row, "first_ac_seconds", "仅通过的题目可以填写首次通过时间")
		}
		if item.FirstACSeconds != nil && int64(*item.FirstACSeconds) >= t.DurationSeconds {
			p.issue(row, "first_ac_seconds", "赛内通过时间须早于比赛结束，未知时请留空")
		}
		var before []string
		if prior, ok := t.Cells[k]; ok {
			before = prior.values()
		}
		if p.change(row, "cells", before, item.values()) {
			p.cells = append(p.cells, item)
		}
	}
}

func (p *plan) checkTasks(t *target, rows []PreviewRow, now time.Time) {
	seen := map[string]bool{}
	for _, r := range rows {
		row, v := r.Row, r.Values
		s, found := t.Tasks[v[0]]
		id, err := httpx.ParseID(v[0])
		if err != nil || !found || s.Code != v[1] || !s.Matches {
			p.issue(row, "task_id", "任务无效或与队员、平台不匹配")
			continue
		}
		if s.Unavailable {
			p.issue(row, "task_id", "关联比赛已取消或未定榜，暂停核验该补题任务")
			continue
		}
		if seen[v[0]] {
			p.issue(row, "task_id", "同一任务重复出现")
			continue
		}
		seen[v[0]] = true
		if s.SolvedInContest && v[2] != "excused" {
			p.issue(row, "decision", "该题已在赛内通过，请复核并豁免原补题任务")
			continue
		}
		switch v[2] {
		case "on_time":
			if now.Before(s.Opens) {
				p.issue(row, "decision", "尚未开始的任务不能认定完成")
			}
		case "late", "missed":
			if now.Before(s.Due) {
				p.issue(row, "decision", "尚未到期的任务不能认定为迟交或未交")
			}
		case "excused":
		default:
			p.issue(row, "decision", "任务结论应为 on_time、late、missed 或 excused")
		}
		if v[3] == "" || !validText(v[3], 500) {
			p.issue(row, "evidence_ref", "请填写 1 至 500 字的复核凭证")
		}
		var before []string
		if s.Decision != "unknown" {
			before = []string{v[0], v[1], s.Decision, s.Evidence}
		}
		if p.change(row, "tasks", before, v) {
			p.tasks = append(p.tasks, taskValue{id, v[2], v[3]})
		}
	}
}
