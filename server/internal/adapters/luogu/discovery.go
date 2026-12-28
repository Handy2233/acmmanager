package luogu

import (
	"context"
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

// ContestVisibility and ContestMethod are the values used by the public
// contest calendar. Visibility and the event's squad switch are independent.
const (
	officialEvent    = 1
	teamHostedEvent  = 2
	personalEvent    = 4
	oiEvent          = 1
	icpcEvent        = 2
	rakutaEvent      = 3
	ioiEvent         = 4
	maxEventProblems = 200
	maxCalendarPages = 8
)

var replayEvent = regexp.MustCompile(`(?i)重现赛|复现赛|镜像赛|虚拟赛|赛后练习|自测|\b(virtual|replay|mirror|vp)\b`)
var groupedEvent = regexp.MustCompile(`(?i)组队赛|团体赛|团队赛|\b(team contest|teams only)\b`)

type eventInfo struct {
	ID                 int64
	StartTime, EndTime int64
	Name               string
	Description        string
	Method, Visibility int
	Squad              *bool
	ProblemCount       *int
}

func (e eventInfo) ruleset() string {
	switch e.Method {
	case oiEvent:
		return "oi"
	case icpcEvent:
		return "icpc"
	case rakutaEvent:
		return "other"
	case ioiEvent:
		return "ioi"
	}
	return ""
}

func (e eventInfo) schedule(manual bool) (platform.ScheduledContest, error) {
	title := strings.TrimSpace(e.Name)
	public := e.Visibility == officialEvent || e.Visibility == personalEvent || manual && e.Visibility == teamHostedEvent
	if !public || e.Squad != nil && *e.Squad || e.ruleset() == "" || replayEvent.MatchString(title) || groupedEvent.MatchString(title) {
		return platform.ScheduledContest{}, excludedEvent
	}
	if e.Squad == nil || !validID(strconv.FormatInt(e.ID, 10)) || e.StartTime <= 0 || e.EndTime <= e.StartTime || e.EndTime > 253402300799 ||
		e.ProblemCount == nil || *e.ProblemCount < 0 || *e.ProblemCount > maxEventProblems ||
		title == "" || !utf8.ValidString(title) || utf8.RuneCountInString(title) > 160 ||
		strings.IndexFunc(title, unicode.IsControl) >= 0 {
		return platform.ScheduledContest{}, invalid
	}
	series := "洛谷官方比赛"
	if e.Visibility == personalEvent {
		series = "洛谷个人公开赛"
	} else if e.Visibility == teamHostedEvent {
		series = "洛谷团队主办个人赛"
	}
	return platform.ScheduledContest{ExternalKey: strconv.FormatInt(e.ID, 10), Title: title, Series: series, Ruleset: e.ruleset(),
		StartsAt: time.Unix(e.StartTime, 0).UTC(), EndsAt: time.Unix(e.EndTime, 0).UTC()}, nil
}

// DiscoverContests reads only public calendar pages, newest start first.
// If a page repeats or the window exceeds the cap, never report a partial
// history as a successful full refresh.
func (c *Client) DiscoverContests(ctx context.Context, from, until time.Time) ([]platform.ScheduledContest, error) {
	if !from.Before(until) {
		return nil, invalid
	}
	events := []platform.ScheduledContest{}
	seen := map[int64]bool{}
	var count, size int
	var previous int64
	for page := 1; page <= maxCalendarPages; page++ {
		var payload struct {
			Contests struct {
				PerPage int
				Count   *int
				Result  []eventInfo
			}
		}
		var query url.Values
		if page > 1 {
			query = url.Values{"page": {strconv.Itoa(page)}}
		}
		if err := c.page(ctx, "/contest/list", query, nil, "contest.list", &payload); err != nil {
			return nil, err
		}
		data := payload.Contests
		if data.Count == nil || *data.Count < 0 || data.PerPage < 1 || data.PerPage > 500 || data.Result == nil {
			return nil, invalid
		}
		if page == 1 {
			count, size = *data.Count, data.PerPage
		}
		if *data.Count != count || data.PerPage != size || len(data.Result) != min(size, count-(page-1)*size) {
			return nil, invalid
		}
		for _, e := range data.Result {
			if e.ID <= 0 || seen[e.ID] || e.StartTime <= 0 || previous != 0 && e.StartTime > previous {
				return nil, invalid
			}
			seen[e.ID] = true
			previous = e.StartTime
			item, err := e.schedule(false)
			if err == excludedEvent {
				continue
			}
			if err != nil {
				return nil, err
			}
			if !item.StartsAt.Before(from) && item.StartsAt.Before(until) {
				events = append(events, item)
			}
		}
		if page*size >= count || time.Unix(previous, 0).Before(from) {
			slices.SortFunc(events, func(a, b platform.ScheduledContest) int {
				if order := b.StartsAt.Compare(a.StartsAt); order != 0 {
					return order
				}
				return strings.Compare(a.ExternalKey, b.ExternalKey)
			})
			return events, nil
		}
	}
	return nil, limited
}
