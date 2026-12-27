package nowcoder

import (
	"context"
	"encoding/json"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/platform"
)

var (
	calendarData  = regexp.MustCompile(`\bdata-json\s*=\s*(?:"([^"]*)"|'([^']*)')`)
	calendarPages = regexp.MustCompile(`\bdata-total=["']([0-9]+)["']`)
	seriesName    = regexp.MustCompile(`(?i)^牛客(周赛|小白月赛|月赛|练习赛|挑战赛)(?:\s*(?:round\.?\s*)?[#第]?\s*[0-9]+(?:期|场)?(?:$|[^0-9a-z].*)|$)`)
)

// Series identifies only the four original series. The official listings
// also include holiday camps, regional events and school competitions.
func Series(title string) string {
	parts := seriesName.FindStringSubmatch(strings.TrimSpace(title))
	if parts == nil {
		return ""
	}
	if parts[1] == "月赛" {
		return "牛客小白月赛"
	}
	return "牛客" + parts[1]
}

type calendarItem struct {
	ContestID, ContestStartTime, ContestEndTime int64
	ContestName                                 string
	TopCategoryID, Type                         int
	SettingInfo                                 struct {
		AllowTeamSignUp, NeedPassword bool
	}
}

// The site renders a JSON attribute on each competition card. It currently
// escapes the attribute twice. Never decode more layers than needed.
func parseCalendar(raw []byte) ([]calendarItem, int, error) {
	cards := calendarData.FindAllSubmatch(raw, -1)
	if len(cards) == 0 {
		return nil, 0, invalid
	}
	pages := 1
	if m := calendarPages.FindSubmatch(raw); m != nil {
		n, err := strconv.Atoi(string(m[1]))
		if err != nil || n < 1 {
			return nil, 0, invalid
		}
		pages = n
	}
	out := make([]calendarItem, 0, len(cards))
	for _, m := range cards {
		value := string(m[1])
		if value == "" {
			value = string(m[2])
		}
		for i := 0; i < 2 && !json.Valid([]byte(value)); i++ {
			value = html.UnescapeString(value)
		}
		var item calendarItem
		if json.Unmarshal([]byte(value), &item) != nil || item.TopCategoryID != 13 {
			continue
		}
		if item.ContestID < 1 || !digits.MatchString(strconv.FormatInt(item.ContestID, 10)) ||
			item.ContestStartTime < 1 || item.ContestEndTime <= item.ContestStartTime || item.ContestEndTime > 253402300799999 ||
			strings.TrimSpace(item.ContestName) == "" || utf8.RuneCountInString(item.ContestName) > 160 || strings.IndexFunc(item.ContestName, unicode.IsControl) >= 0 {
			if Series(item.ContestName) != "" {
				return nil, 0, invalid
			}
			continue
		}
		out = append(out, item)
	}
	if len(out) == 0 {
		return nil, 0, invalid
	}
	return out, pages, nil
}

// DiscoverContests reads the public schedule and follows the site's own
// history pagination when the overview does not cover the requested window.
// The first page takes precedence over any repeated historical event.
func (c *Client) DiscoverContests(ctx context.Context, from, until time.Time) ([]platform.ScheduledContest, error) {
	if !from.Before(until) {
		return nil, invalid
	}
	seen := map[int64]bool{}
	events := []platform.ScheduledContest{}
	const maxHistoryPages = 4
	for page := 0; ; page++ {
		path := "/acm/contest/vip-index?topCategoryFilter=13"
		if page > 0 {
			path = "/acm/contest/vip-end-index?topCategoryFilter=13&page=" + strconv.Itoa(page)
		}
		data, err := c.request(ctx, path, 3<<20, false)
		if err != nil {
			return nil, err
		}
		items, pages, err := parseCalendar(data)
		if err != nil {
			return nil, err
		}
		covered := false
		for _, item := range items {
			start := time.UnixMilli(item.ContestStartTime).UTC()
			if start.Before(from) {
				covered = true
				continue
			}
			if !start.Before(until) || seen[item.ContestID] || item.SettingInfo.AllowTeamSignUp || item.SettingInfo.NeedPassword {
				continue
			}
			title := strings.Join(strings.Fields(item.ContestName), " ")
			series := Series(title)
			if series == "" {
				continue
			}
			rules := "other"
			switch item.Type {
			case 4:
				rules = "ioi"
			case 0:
				rules = "icpc"
			}
			key := strconv.FormatInt(item.ContestID, 10)
			events = append(events, platform.ScheduledContest{ExternalKey: key, Title: title, Series: series, Ruleset: rules, StartsAt: start, EndsAt: time.UnixMilli(item.ContestEndTime).UTC()})
			seen[item.ContestID] = true
		}
		if covered || page >= pages || !from.Before(time.Now()) {
			break
		}
		if page >= maxHistoryPages {
			return nil, &failure{"牛客赛历超过本次可读取的历史范围，请缩短同步窗口", false}
		}
	}
	slices.SortFunc(events, func(a, b platform.ScheduledContest) int {
		if d := b.StartsAt.Compare(a.StartsAt); d != 0 {
			return d
		}
		return strings.Compare(a.ExternalKey, b.ExternalKey)
	})
	return events, nil
}
