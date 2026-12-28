package luogu

import (
	"bytes"
	"context"
	"encoding/json"
	"math"
	"slices"
	"strconv"
	"strings"
	"time"

	"acmmanager/server/internal/platform"
)

// Profile reads only aggregates shown on the public profile. They are not
// individual submissions, a first-solve history or proof of continuous coverage.
func (c *Client) Profile(ctx context.Context, account string) (platform.PracticeSnapshot, error) {
	return c.profile(ctx, account, nil)
}

// ProfileAs uses the viewer's authorized scope. The authenticated viewer and
// the requested profile are separate identities. Both must match the request.
func (c *Client) ProfileAs(ctx context.Context, account string, access platform.Access) (platform.PracticeSnapshot, error) {
	return c.profile(ctx, account, &access)
}

func (c *Client) profile(ctx context.Context, account string, access *platform.Access) (platform.PracticeSnapshot, error) {
	var empty platform.PracticeSnapshot
	if !validID(account) {
		return empty, invalid
	}
	var data struct {
		User *struct {
			UID                   int64
			PassedProblemCount    *int
			SubmittedProblemCount *int
		}
		Privacy     bool
		DailyCounts json.RawMessage
	}
	if err := c.page(ctx, "/user/"+account, nil, access, "user.show", &data); err != nil {
		return empty, err
	}
	if data.Privacy || data.User == nil {
		return empty, limited
	}
	if strconv.FormatInt(data.User.UID, 10) != account {
		return empty, invalid
	}
	passed, submitted := data.User.PassedProblemCount, data.User.SubmittedProblemCount
	// The published counters and the chart need not be refreshed together.
	// Do not infer an ordering or sum between independent observations.
	if !validProfileCount(passed) || !validProfileCount(submitted) {
		return empty, invalid
	}
	daily, err := profileDays(data.DailyCounts, time.Now())
	if err != nil {
		return empty, err
	}
	if passed == nil && submitted == nil && len(daily) == 0 {
		return empty, limited
	}
	return platform.PracticeSnapshot{PassedProblems: passed, SubmittedProblems: submitted, Daily: daily}, nil
}

func validProfileCount(v *int) bool {
	return v == nil || *v >= 0 && *v <= math.MaxInt32
}

// When disclosed, the 180-day chart maps Beijing dates to [daily distinct
// passes, highest difficulty]. The empty view may be [] even for a private
// account. Never fill in omitted days or count an incomplete current day.
func profileDays(raw json.RawMessage, now time.Time) ([]platform.PracticeDay, error) {
	out := []platform.PracticeDay{}
	if len(raw) == 0 {
		return out, nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	start, err := dec.Token()
	if err != nil {
		return nil, invalid
	}
	if start == nil {
		return out, nil
	}
	if start == json.Delim('[') {
		if end, err := dec.Token(); err != nil || end != json.Delim(']') {
			return nil, invalid
		}
		return out, nil
	}
	if start != json.Delim('{') {
		return nil, invalid
	}
	zone := time.FixedZone("Asia/Shanghai", 8*3600)
	today := now.In(zone).Format(time.DateOnly)
	seen := map[string]bool{}
	for dec.More() {
		key, err := dec.Token()
		date, ok := key.(string)
		if err != nil || !ok || seen[date] || len(seen) >= 180 || date > today {
			return nil, invalid
		}
		if d, err := time.ParseInLocation(time.DateOnly, date, zone); err != nil || d.Year() == 0 {
			return nil, invalid
		}
		seen[date] = true
		// Stream both the date keys and tuples. A map would silently replace
		// duplicate observations, and a fixed Go array would ignore extras.
		if open, err := dec.Token(); err != nil || open != json.Delim('[') {
			return nil, invalid
		}
		var passed, difficulty *int
		if dec.Decode(&passed) != nil || passed == nil || !validProfileCount(passed) || dec.Decode(&difficulty) != nil {
			return nil, invalid
		}
		if close, err := dec.Token(); err != nil || close != json.Delim(']') {
			return nil, invalid
		}
		if *passed == 0 && difficulty != nil && *difficulty > 0 {
			return nil, invalid
		}
		if date == today {
			continue
		}
		// Unrated and unrecognized difficulties do not establish a level.
		// The provider currently documents eight levels from red to black.
		if difficulty != nil && (*difficulty < 1 || *difficulty > 8) {
			difficulty = nil
		}
		out = append(out, platform.PracticeDay{Date: date, Passed: *passed, MaxDifficulty: difficulty})
	}
	if end, err := dec.Token(); err != nil || end != json.Delim('}') {
		return nil, invalid
	}
	slices.SortFunc(out, func(a, b platform.PracticeDay) int { return strings.Compare(a.Date, b.Date) })
	return out, nil
}
