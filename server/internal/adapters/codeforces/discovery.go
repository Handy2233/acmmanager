package codeforces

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

var (
	// A sponsor can prefix or replace "Codeforces Round". The explicit
	// division, not the name of the sponsor or the scoring system, is key.
	division    = regexp.MustCompile(`(?i)\bdiv(?:ision)?\.?\s*([0-9]+)\b(?:\s*(?:\+|&|/|and)\s*(?:div(?:ision)?\.?\s*)?([0-9]+)\b)?`)
	excluded    = regexp.MustCompile(`(?i)\b(gym|mashup|cancell?ed|postponed|testing round|practice|virtual|mirror|teams preferred|teams only|unofficial)\b`)
	educational = regexp.MustCompile(`(?i)\beducational\b`)
)

func divisionSeries(title string) string {
	if excluded.MatchString(title) {
		return ""
	}
	var divisions [5]bool
	for _, match := range division.FindAllStringSubmatch(title, -1) {
		for _, v := range match[1:] {
			if v == "" {
				continue
			}
			if len(v) != 1 || v[0] < '1' || v[0] > '4' {
				return ""
			}
			divisions[v[0]-'0'] = true
		}
	}
	var label string
	for i, ok := range divisions {
		if !ok {
			continue
		}
		if label != "" {
			if label != "Div. 1" || i != 2 {
				return ""
			}
			label += " + "
		}
		label += "Div. " + strconv.Itoa(i)
	}
	if label != "" && educational.MatchString(title) {
		label = "Educational " + label
	}
	return label
}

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
		series := divisionSeries(title)
		if series == "" {
			continue
		}
		seen[e.ID] = true
		events = append(events, platform.ScheduledContest{
			ExternalKey: strconv.FormatInt(e.ID, 10), Title: title, Ruleset: strings.ToLower(e.Type), Series: series,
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
