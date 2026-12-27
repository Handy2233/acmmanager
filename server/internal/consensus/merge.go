// Package consensus reconciles independent final standings for one platform
// and contest. Callers supply one board per verified source and prefilter it
// to canonical, authorized individual accounts.
package consensus

import (
	"cmp"
	"errors"
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"acmmanager/server/internal/platform"
)

// ErrConflict deliberately omits account identifiers, grades and source data.
var ErrConflict = errors.New("采集结果无法一致核实，请教练复核后再同步")

type Result struct {
	Board      platform.Standings
	Conflicts  int    // Unresolved accounts, or one event-wide incompatibility.
	Duplicates int    // Extra rows for the same account among eligible snapshots.
	Method     string // single, latest, unanimous, complementary or consensus on success.
}

type observation struct {
	source int
	entry  platform.Entry
}

type member struct {
	rows []observation
	full int
}

// Merge never uses arrival order, a local fetch clock or the higher score as
// evidence. When it cannot resolve a conflict, the entire output is withheld.
func Merge(boards []platform.Standings) (Result, error) {
	var latest time.Time
	for _, b := range boards {
		if stamp := b.UpdatedAt.UTC(); !stamp.IsZero() && (latest.IsZero() || stamp.After(latest)) {
			latest = stamp
		}
	}
	active := make([]platform.Standings, 0, len(boards))
	for _, b := range boards {
		if b.UpdatedAt.UTC().Equal(latest) {
			active = append(active, b)
		}
	}
	board, full, ok := metadata(active)
	if !ok {
		return Result{Conflicts: 1}, ErrConflict
	}
	board.UpdatedAt = latest
	result := Result{Method: "unanimous"}
	if len(active) == 1 {
		result.Method = "single"
		if len(boards) > 1 {
			result.Method = "latest"
		}
	}
	groups := make(map[string]*member)
	for i, b := range active {
		for _, e := range b.Entries {
			if e.Team || len(e.Accounts) > 1 {
				continue
			}
			key := e.Key
			if len(e.Accounts) == 1 {
				key = e.Accounts[0]
			}
			key = strings.TrimSpace(key)
			if key == "" {
				return Result{Conflicts: 1}, ErrConflict
			}
			g := groups[key]
			if g == nil {
				g = &member{}
				groups[key] = g
			} else {
				result.Duplicates++
			}
			// A repeated page contributes at most one vote for this account.
			if !b.Limited && !b.Subset && (len(g.rows) == 0 || g.rows[len(g.rows)-1].source != i) {
				g.full++
			}
			g.rows = append(g.rows, observation{i, e})
		}
	}
	paper := newPaper(board)
	for key, g := range groups {
		// An omission is evidence only when that source saw the full field.
		choice := decide(g.rows, full-g.full, paper)
		if !choice.ok {
			result.Conflicts++
			continue
		}
		if choice.disputed {
			result.Method = "consensus"
		} else if result.Method == "unanimous" && (choice.enriched || choice.sources != len(active)) {
			result.Method = "complementary"
		}
		if !choice.present {
			continue
		}
		if full > 0 && g.full == 0 {
			// Only partial views support this entrant. Their majority may
			// establish a result but cannot certify complete coverage.
			board.Limited = true
			board.RankCount = nil
		}
		e, ok := paper.entry(key, choice.facts)
		if !ok {
			result.Conflicts++
			continue
		}
		board.Entries = append(board.Entries, e)
	}
	if full > 0 && board.RankCount != nil {
		for _, e := range board.Entries {
			if e.Rank != nil && *e.Rank > *board.RankCount {
				result.Conflicts++
			}
		}
		if result.Conflicts == 0 && len(board.Entries) > *board.RankCount {
			result.Conflicts = 1
		}
	}
	if result.Conflicts > 0 {
		result.Method = ""
		return result, ErrConflict
	}
	slices.SortFunc(board.Entries, func(a, b platform.Entry) int {
		if a.Rank != nil && b.Rank != nil {
			if d := cmp.Compare(*a.Rank, *b.Rank); d != 0 {
				return d
			}
		} else if a.Rank != nil {
			return -1
		} else if b.Rank != nil {
			return 1
		}
		return strings.Compare(a.Key, b.Key)
	})
	result.Board = board
	return result, nil
}

// Keep event identity and paper mappings separate from result voting.
// A majority cannot reconcile two different contests or scoring ceilings.
func metadata(boards []platform.Standings) (platform.Standings, int, bool) {
	var out platform.Standings
	if len(boards) == 0 {
		return out, 0, false
	}
	out.Final = true
	full := 0
	notices := map[string]bool{}
	var fullCount, subsetCount *int
	var differentCounts bool
	for _, b := range boards {
		if !b.Final || !known(&out.Title, strings.Join(strings.Fields(b.Title), " ")) ||
			!known(&out.Ruleset, strings.ToLower(strings.TrimSpace(b.Ruleset))) ||
			!known(&out.StartsAt, b.StartsAt.UTC()) || !known(&out.EndsAt, b.EndsAt.UTC()) {
			return out, 0, false
		}
		if b.FullScore != nil {
			v := *b.FullScore
			if !(v > 0 && v <= 1e9) || out.FullScore != nil && *out.FullScore != v {
				return out, 0, false
			}
			out.FullScore = &v
		}
		if b.RankCount != nil && *b.RankCount < 0 {
			return out, 0, false
		}
		if !b.Limited && !b.Subset {
			full++
			if b.RankCount != nil {
				v := *b.RankCount
				if fullCount != nil && *fullCount != v {
					return out, 0, false
				}
				fullCount = &v
			}
		} else if b.Subset && !b.Limited && b.RankCount != nil {
			v := *b.RankCount
			if subsetCount != nil && *subsetCount != v {
				differentCounts = true
			}
			subsetCount = &v
		}
		out.Limited = out.Limited || b.Limited
		out.Subset = out.Subset || b.Subset
		if s := strings.TrimSpace(b.Notice); s != "" {
			notices[s] = true
		}
		if !mergePaper(&out, b.Problems) {
			return out, 0, false
		}
	}
	if !out.StartsAt.IsZero() && !out.EndsAt.IsZero() && !out.StartsAt.Before(out.EndsAt) {
		return out, 0, false
	}
	if full > 0 {
		out.Limited, out.Subset, out.RankCount = false, false, fullCount
	} else if !out.Limited && !differentCounts {
		out.RankCount = subsetCount
	}
	out.Notice = strings.Join(slices.Sorted(maps.Keys(notices)), " ")
	return out, full, true
}

// Missing optional metadata carries no vote. Two supplied values must match.
func known[T comparable](field *T, value T) bool {
	var zero T
	if value == zero {
		return true
	}
	if *field == zero {
		*field = value
	}
	return *field == value
}

func mergePaper(out *platform.Standings, problems []platform.ContestProblem) bool {
	if len(problems) == 0 {
		return true
	}
	paper := slices.Clone(problems)
	for i, p := range paper {
		p.Label = strings.ToUpper(strings.TrimSpace(p.Label))
		p.ExternalKey = strings.TrimSpace(p.ExternalKey)
		p.Name = strings.TrimSpace(p.Name)
		paper[i] = p
	}
	slices.SortFunc(paper, func(a, b platform.ContestProblem) int { return strings.Compare(a.Label, b.Label) })
	if len(out.Problems) == 0 {
		out.Problems = paper
	}
	if len(paper) != len(out.Problems) {
		return false
	}
	keys := make(map[string]bool, len(paper))
	for i, p := range paper {
		prev := &out.Problems[i]
		if p.Label == "" || i > 0 && paper[i-1].Label == p.Label || prev.Label != p.Label ||
			!known(&prev.ExternalKey, p.ExternalKey) || !known(&prev.Name, p.Name) {
			return false
		}
		if key := prev.ExternalKey; key != "" {
			if keys[key] {
				return false
			}
			keys[key] = true
		}
	}
	return true
}

// Nil pointers are not zeros. A non-finite number is never a ballot.
func finite(x *float64) bool {
	return x == nil || !math.IsInf(*x, 0) && !math.IsNaN(*x)
}
