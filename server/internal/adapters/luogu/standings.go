package luogu

import (
	"context"
	"encoding/json"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/platform"
)

const (
	maxScoreboardBytes = 32 << 20
	maxContestEntries  = 50000
	maxContestCells    = 500000
)

var (
	eventLabel    = regexp.MustCompile(`^[A-Z0-9][A-Z0-9_.-]{0,19}$`)
	eventPID      = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,99}$`)
	boardToken    = regexp.MustCompile(`^[A-Za-z0-9._~-]{1,256}$`)
	excludedEvent = &failure{msg: "仅支持洛谷公开的单人比赛，不接收组队、邀请和重现赛"}
	// Some contests are filed under the host's public category even though
	// their description explicitly identifies a replay or team competition.
	excludedFormat = regexp.MustCompile(`(?i)(?:本场|本次|本届|此次)(?:比赛|赛事|竞赛|线上赛)?(?:允许|支持|采用|为|是|系)?(?:线上)?(?:多人)?(?:重现赛|复现赛|镜像赛|虚拟赛|组队|团队赛|团体赛)|\b(virtual contest|unofficial mirror|team contest)\b`)
)

type eventPage struct {
	Contest           eventInfo
	CanViewScoreboard *bool
	ContestProblems   []struct {
		No      *string
		Score   *int64
		Problem struct {
			PID, Name string
			FullScore *int64
		}
	}
}

type eventProblem struct {
	pid, label string
	maximum    int64
}
type eventMeta struct {
	schedule platform.ScheduledContest
	visible  bool
	method   int
	problems []eventProblem
}

func (c *Client) event(ctx context.Context, id string, access *platform.Access) (eventMeta, platform.Standings, error) {
	var page eventPage
	var meta eventMeta
	var board platform.Standings
	if !validID(id) {
		return meta, board, invalid
	}
	if err := c.page(ctx, "/contest/"+id, nil, access, "contest.show", &page); err != nil {
		return meta, board, err
	}
	if strconv.FormatInt(page.Contest.ID, 10) != id {
		return meta, board, invalid
	}
	e, err := page.Contest.schedule(true)
	if err != nil {
		return meta, board, err
	}
	if excludedFormat.MatchString(page.Contest.Description) {
		return meta, board, excludedEvent
	}
	meta.schedule = e
	meta.method = page.Contest.Method
	meta.visible = page.CanViewScoreboard != nil && *page.CanViewScoreboard
	board = platform.Standings{Title: e.Title, Ruleset: e.Ruleset, StartsAt: e.StartsAt, EndsAt: e.EndsAt}
	if e.EndsAt.After(time.Now()) {
		board.Notice = "比赛尚未结束，不读取赛中排名。"
		return meta, board, nil
	}
	if len(page.ContestProblems) == 0 {
		board.Notice = "洛谷暂无可核实的赛后题单。"
		return meta, board, nil
	}
	if len(page.ContestProblems) != *page.Contest.ProblemCount {
		return meta, board, invalid
	}
	labels, ids := map[string]bool{}, map[string]bool{}
	trustMaximum := meta.method == oiEvent || meta.method == ioiEvent
	var total int64
	for i, p := range page.ContestProblems {
		// The public UI uses the problem's no when supplied, then A..Z by
		// position. Unknown symbols cannot be safely mapped to a local paper.
		var label string
		if p.No != nil {
			label = strings.ToUpper(strings.TrimSpace(*p.No))
		} else if i < 26 {
			label = string(rune('A' + i))
		}
		pid := p.Problem.PID
		key := strings.ToUpper(pid)
		name := strings.TrimSpace(p.Problem.Name)
		if !eventLabel.MatchString(label) || !eventPID.MatchString(pid) || labels[label] || ids[key] ||
			strings.IndexFunc(name, unicode.IsControl) >= 0 || !utf8.ValidString(name) || utf8.RuneCountInString(name) > 160 {
			return meta, board, invalid
		}
		labels[label], ids[key] = true, true
		q := eventProblem{pid: pid, label: label}
		if meta.method == oiEvent || meta.method == ioiEvent {
			// The contest score is a percentage multiplier on the problem's
			// nominal maximum. Luogu rounds to the nearest integer per task.
			weight := int64(100)
			if p.Score != nil {
				weight = *p.Score
			}
			if weight < 0 || weight > 1e6 || p.Problem.FullScore != nil && (*p.Problem.FullScore < 0 || *p.Problem.FullScore > 1e9) {
				return meta, board, invalid
			}
			if p.Problem.FullScore != nil {
				q.maximum = (*p.Problem.FullScore*weight + 50) / 100
			}
			trustMaximum = trustMaximum && q.maximum > 0
			total += q.maximum
		}
		meta.problems = append(meta.problems, q)
		board.Problems = append(board.Problems, platform.ContestProblem{Label: label, Name: name, ExternalKey: pid})
	}
	if trustMaximum && total > 0 && total <= 1e9 {
		v := float64(total)
		board.FullScore = &v
	}
	if !meta.visible {
		board.Notice = "赛后榜单尚不可见。"
	}
	return meta, board, nil
}

func (c *Client) Describe(ctx context.Context, id string) (platform.Standings, error) {
	return c.readContest(ctx, id, nil, true)
}
func (c *Client) Standings(ctx context.Context, id string) (platform.Standings, error) {
	return c.readContest(ctx, id, nil, false)
}
func (c *Client) StandingsAs(ctx context.Context, id string, access platform.Access) (platform.Standings, error) {
	return c.readContest(ctx, id, &access, false)
}

func (c *Client) readContest(ctx context.Context, id string, access *platform.Access, describe bool) (platform.Standings, error) {
	meta, board, err := c.event(ctx, id, access)
	if err != nil {
		return platform.Standings{}, err
	}
	if board.EndsAt.After(time.Now()) || len(meta.problems) == 0 || !meta.visible {
		if describe || board.EndsAt.After(time.Now()) {
			return board, nil
		}
		if !meta.visible {
			return platform.Standings{}, denied
		}
		return platform.Standings{}, pending
	}
	body, err := c.scoreboard(ctx, id, access)
	if err != nil {
		if describe && err == pending {
			board.Notice = "榜单尚在生成。"
			return board, nil
		}
		return platform.Standings{}, err
	}
	defer clear(body)
	if access != nil {
		// The binary response has no viewer identity. Verify the same
		// authenticated UID and unchanged paper before publishing a result.
		now, _, err := c.event(ctx, id, access)
		if err != nil {
			return platform.Standings{}, err
		}
		if !now.visible || now.schedule != meta.schedule || !slices.Equal(now.problems, meta.problems) {
			return platform.Standings{}, invalid
		}
	}
	entries, err := decodeStandings(ctx, body, meta)
	if err != nil {
		if err == pending && describe {
			board.Notice = "榜单尚未解封或仍在评测。"
			return board, nil
		}
		return platform.Standings{}, err
	}
	board.Final = true
	count := len(entries)
	board.RankCount = &count
	if !describe {
		board.Entries = entries
	}
	board.Notice = "洛谷赛时个人榜按总成绩降序、用时升序、UID 升序排列。排除取消成绩记录，不包含赛后练习。"
	if meta.method == rakutaEvent {
		board.Notice += "乐多赛制的扣分不能证明是否通过，仅记录原始分数。"
	}
	// The header's generation clock is not a version of the judged results.
	// It can advance even if no grade changes, so leave UpdatedAt unset.
	return board, nil
}

func (c *Client) scoreboard(ctx context.Context, id string, access *platform.Access) ([]byte, error) {
	path := "/contest/" + id + "/scoreboard"
	doc, err := c.raw(ctx, path, nil, access, 1<<20)
	if err != nil {
		return nil, err
	}
	defer clear(doc)
	var envelope struct{ ScoreboardURL *string }
	if json.Unmarshal(doc, &envelope) != nil {
		return nil, invalid
	}
	if envelope.ScoreboardURL == nil || *envelope.ScoreboardURL == "" {
		return nil, pending
	}
	// Use only the ephemeral board selector. Never follow a returned URL,
	// forward a credential to a new host, or include the selector in errors.
	raw := *envelope.ScoreboardURL
	selector, ok := strings.CutPrefix(raw, path+"?board=")
	if !ok || !boardToken.MatchString(selector) {
		return nil, invalid
	}
	return c.raw(ctx, path, url.Values{"board": {selector}}, access, maxScoreboardBytes)
}
