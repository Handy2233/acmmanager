package codeforces

import (
	"context"
	"encoding/json"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/platform"
	"acmmanager/server/internal/series"
)

type calendarEntry struct {
	ID, StartTimeSeconds, DurationSeconds int64
	Name, Type, Phase                     string
	Gym                                   bool
}

// DiscoverContests requests only regular, public contests. Keep each contest
// ID intact: several independent divisions can share a round number and date.
func (c *Client) DiscoverContests(ctx context.Context, from, until time.Time) ([]platform.ScheduledContest, error) {
	if !from.Before(until) {
		return nil, ErrInvalid
	}
	raw, err := request[[]json.RawMessage](ctx, c, "contest.list", url.Values{"gym": {"false"}}, 8<<20)
	if err != nil {
		return nil, err
	}
	var valid bool
	seen := map[int64]bool{}
	events := make([]platform.ScheduledContest, 0)
	for _, row := range *raw {
		var e calendarEntry
		if json.Unmarshal(row, &e) != nil || !e.usable() {
			continue
		}
		valid = true
		start := time.Unix(e.StartTimeSeconds, 0).UTC()
		if start.Before(from) || !start.Before(until) || seen[e.ID] {
			continue
		}
		title := strings.Join(strings.Fields(e.Name), " ")
		label := series.Codeforces(title)
		if label == "" {
			continue
		}
		seen[e.ID] = true
		events = append(events, platform.ScheduledContest{
			ExternalKey: strconv.FormatInt(e.ID, 10), Title: title, Ruleset: strings.ToLower(e.Type), Series: label,
			StartsAt: start, EndsAt: time.Unix(e.StartTimeSeconds+e.DurationSeconds, 0).UTC(),
		})
	}
	if !valid {
		return nil, ErrInvalid
	}
	slices.SortStableFunc(events, func(a, b platform.ScheduledContest) int {
		if v := b.StartsAt.Compare(a.StartsAt); v != 0 {
			return v
		}
		return strings.Compare(a.ExternalKey, b.ExternalKey)
	})
	return events, nil
}

func (e calendarEntry) usable() bool {
	if e.Gym || e.ID <= 0 || !contestPattern.MatchString(strconv.FormatInt(e.ID, 10)) ||
		e.StartTimeSeconds <= 0 || e.DurationSeconds <= 0 || e.DurationSeconds > 253402300799-e.StartTimeSeconds ||
		strings.TrimSpace(e.Name) == "" || strings.IndexFunc(e.Name, unicode.IsControl) >= 0 ||
		utf8.RuneCountInString(e.Name) > 160 {
		return false
	}
	switch e.Phase {
	case "BEFORE", "CODING", "PENDING_SYSTEM_TEST", "SYSTEM_TEST", "FINISHED":
		return e.Type == "CF" || e.Type == "ICPC" || e.Type == "IOI"
	}
	return false
}
