package nowcoder

import (
	"context"
	"fmt"
	"math"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"acmmanager/server/internal/platform"
)

var labelPattern = regexp.MustCompile(`^[A-Z][A-Z0-9]{0,12}$`)

type ranking struct {
	IsContestFinished bool
	BasicInfo         struct {
		ContestID, ContestBeginTime, ContestEndTime                              int64
		RankScope, RankType, SearchUserName                                      string
		PageCount, PageSize, PageCurrent, RankCount                              int
		OnlyContestRank                                                          *bool
		OnlyContestRankApplied, PostContestRankEnabled, PostContestAppendEnabled bool
	}
	ProblemData []problem
	RankData    []row
}
type problem struct {
	ProblemID int64
	Name      string
	Score     float64
}
type row struct {
	UID                    int64
	Ranking, AcceptedCount *int
	TotalScore             *float64
	School                 string
	Team, Violation        bool
	ScoreList              []cell
}
type cell struct {
	ProblemID         int64
	Accepted, Submit  *bool
	WaitingJudgeCount int
	AcceptedTime      int64
	FailedCount       *int
	Score             *float64
}

func (c *Client) Describe(ctx context.Context, id string) (platform.Standings, error) {
	return c.read(ctx, id, true, nil)
}

func (c *Client) Standings(ctx context.Context, id string) (platform.Standings, error) {
	return c.read(ctx, id, false, nil)
}

// StandingsAs never falls back to the deployment session or the public view.
// The contest viewer must match the verified account throughout the read.
func (c *Client) StandingsAs(ctx context.Context, id string, access platform.Access) (platform.Standings, error) {
	return c.read(ctx, id, false, &access)
}

func (c *Client) read(ctx context.Context, id string, metadataOnly bool, access *platform.Access) (platform.Standings, error) {
	var empty platform.Standings
	auth, err := c.session(access)
	if err != nil {
		return empty, err
	}
	event, err := c.event(ctx, id, auth)
	if err != nil {
		return empty, err
	}
	// The public response supplies contest and submission times, but no
	// reliable version of the entire board. Leave UpdatedAt unset.
	board := platform.Standings{Title: event.Name, StartsAt: time.UnixMilli(event.StartTime).UTC(),
		EndsAt: time.UnixMilli(event.EndTime).UTC(), Ruleset: "other"}
	if !event.IsFinished || !event.RankingVisible || board.EndsAt.After(time.Now()) {
		if access != nil {
			return empty, pending
		}
		board.Notice = "赛时榜单尚未公开，仅返回赛程。"
		return board, nil
	}
	first, err := c.page(ctx, id, 1, auth, event)
	if err != nil {
		return empty, err
	}
	info := first.BasicInfo
	if info.ContestBeginTime != event.StartTime || info.ContestEndTime != event.EndTime {
		return empty, invalid
	}
	switch info.RankType {
	case "WEEKLY", "IOI":
		board.Ruleset = "ioi"
	case "ICPC", "ACM":
		board.Ruleset = "icpc"
	case "OI":
		board.Ruleset = "oi"
	}
	byID := make(map[int64]string)
	labels := make(map[string]bool)
	var fullScore float64
	knownMaximum := board.Ruleset == "ioi" || board.Ruleset == "oi"
	for _, p := range first.ProblemData {
		label := strings.ToUpper(strings.TrimSpace(p.Name))
		if p.ProblemID <= 0 || !labelPattern.MatchString(label) || labels[label] || byID[p.ProblemID] != "" {
			return empty, invalid
		}
		labels[label] = true
		knownMaximum = knownMaximum && p.Score > 0
		fullScore += p.Score
		byID[p.ProblemID] = label
		// A contest problem's internal ID is scoped to the contest. Do not
		// alias it with an unrelated public problem bank ID.
		board.Problems = append(board.Problems, platform.ContestProblem{Label: label, Name: event.Name + " " + label, ExternalKey: id + "/" + label})
	}
	if knownMaximum && fullScore > 0 && fullScore <= 1e9 {
		board.FullScore = score(&fullScore)
	}
	board.Final = true
	board.Notice = "按赛时总榜统一计入正式与打星选手，排除赛后练习。"
	if c.school != "" {
		board.Subset = true
		board.Notice += "仅匹配学校为“" + c.school + "”的记录。"
	}
	if event.viewerID == 0 {
		board.Limited = true
		board.Notice += fmt.Sprintf("当前仅有公开范围（返回 %d 行），未匹配者请核对或补录。", info.RankCount)
	} else if event.SettingInfo.RankLimit > 0 {
		board.Limited = true
		board.Notice += "比赛设置了榜单人数上限，未匹配者请核对或补录。"
	} else if info.PageCount > maxPages {
		board.Limited = true
		board.Notice += "榜单过长，请限定学校后再同步。"
	} else {
		board.RankCount = &info.RankCount
	}
	if auth.dedicated {
		board.Notice += "已核验牛客专用账号。"
	}
	if metadataOnly {
		return board, nil
	}
	if info.PageCount > maxPages {
		return empty, &failure{msg: "牛客榜单超过同步上限，请在服务端设置学校范围，或改用终榜文件", status: "limited"}
	}
	seen := make(map[int64]bool)
	for n := 1; n <= info.PageCount; n++ {
		d := first
		if n > 1 {
			d, err = c.page(ctx, id, n, auth, event)
			if err != nil {
				return empty, err
			}
			i := d.BasicInfo
			if i.RankCount != info.RankCount || i.RankType != info.RankType ||
				i.ContestBeginTime != info.ContestBeginTime || i.ContestEndTime != info.ContestEndTime ||
				!slices.Equal(d.ProblemData, first.ProblemData) {
				return empty, invalid
			}
		}
		for _, r := range d.RankData {
			if r.Team || r.Violation || r.Ranking == nil || *r.Ranking <= 0 || r.UID <= 0 {
				continue
			}
			if c.school != "" && strings.TrimSpace(r.School) != c.school {
				continue
			}
			if seen[r.UID] {
				return empty, invalid
			}
			seen[r.UID] = true
			item, err := r.entry(event, byID)
			if err != nil {
				return empty, err
			}
			board.Entries = append(board.Entries, item)
		}
	}
	if len(board.Entries) == 0 && board.Limited {
		return empty, &failure{msg: "公开可见范围内未匹配到赛时成绩，请核对授权、学校范围或用教练终榜文件补录", status: "limited"}
	}
	return board, nil
}

func score(v *float64) *float64 {
	if v == nil {
		return nil
	}
	n := math.Round(*v*1e6) / 1e6
	return &n
}

func (r row) entry(event eventInfo, labels map[int64]string) (platform.Entry, error) {
	var empty platform.Entry
	uid := strconv.FormatInt(r.UID, 10)
	if r.AcceptedCount != nil && (*r.AcceptedCount < 0 || *r.AcceptedCount > len(labels)) {
		return empty, invalid
	}
	if r.AcceptedCount == nil && r.TotalScore == nil {
		return empty, invalid
	}
	out := platform.Entry{Key: uid, Accounts: []string{uid}, Rank: r.Ranking, Solved: r.AcceptedCount, Score: score(r.TotalScore)}
	seen := map[int64]bool{}
	solved := 0
	complete := len(r.ScoreList) == len(labels)
	for _, raw := range r.ScoreList {
		label, ok := labels[raw.ProblemID]
		if !ok || seen[raw.ProblemID] {
			return empty, invalid
		}
		seen[raw.ProblemID] = true
		if raw.WaitingJudgeCount > 0 {
			return empty, pending
		}
		result := platform.Cell{Label: label, Score: score(raw.Score), Outcome: "unknown"}
		switch {
		case raw.Accepted != nil && *raw.Accepted:
			result.Outcome = "solved"
			solved++
			if raw.AcceptedTime > 0 {
				if raw.AcceptedTime < event.StartTime || raw.AcceptedTime >= event.EndTime {
					return empty, invalid
				}
				seconds := int((raw.AcceptedTime - event.StartTime) / 1000)
				result.FirstACSeconds = &seconds
			}
			if raw.FailedCount != nil && *raw.FailedCount >= 0 {
				result.WrongBeforeAC = raw.FailedCount
			}
		case raw.Accepted == nil || raw.Submit == nil:
			complete = false
		case *raw.Submit:
			// A positive IOI subtask score alone does not imply an AC.
			result.Outcome = "attempted"
		default:
			result.Outcome = "untried"
		}
		out.Cells = append(out.Cells, result)
	}
	if complete && out.Solved != nil && *out.Solved != solved {
		return empty, invalid
	}
	return out, nil
}
