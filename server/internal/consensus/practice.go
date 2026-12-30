package consensus

import (
	"slices"
	"strings"
	"time"

	"acmmanager/server/internal/platform"
)

const (
	totalPassed uint8 = iota
	totalTried
	dayCount
	dayDifficulty
)

// Practice uses only observations from the same read. In particular, a
// missing day is not a zero, and a larger count is not a newer version.
func Practice(inputs []platform.PracticeSnapshot) (platform.PracticeSnapshot, string, error) {
	var empty platform.PracticeSnapshot
	if len(inputs) == 0 {
		return empty, "", ErrConflict
	}
	votes := make([]ballot, 0, len(inputs))
	for _, p := range inputs {
		f := make(facts)
		for k, n := range map[uint8]*int{totalPassed: p.PassedProblems, totalTried: p.SubmittedProblems} {
			if !nonnegative(n) || !offer(f, field{kind: k}, n) {
				return empty, "", ErrConflict
			}
		}
		if len(p.Daily) > 366 {
			return empty, "", ErrConflict
		}
		for _, day := range p.Daily {
			if _, e := time.Parse(time.DateOnly, day.Date); e != nil || day.Passed < 0 || !nonnegative(day.MaxDifficulty) ||
				!offer(f, field{day.Date, dayCount}, &day.Passed) || !offer(f, field{day.Date, dayDifficulty}, day.MaxDifficulty) {
				return empty, "", ErrConflict
			}
		}
		if len(f) == 0 {
			return empty, "", ErrConflict
		}
		votes = append(votes, ballot{facts: f})
	}
	d := resolveVotes(votes, len(votes)/2+1, decision{})
	if !d.ok {
		return empty, "", ErrConflict
	}
	out := platform.PracticeSnapshot{PassedProblems: get[int](d.facts, field{kind: totalPassed}), SubmittedProblems: get[int](d.facts, field{kind: totalTried}), Daily: []platform.PracticeDay{}}
	for k, v := range d.facts {
		if k.kind == dayCount {
			out.Daily = append(out.Daily, platform.PracticeDay{Date: k.label, Passed: v.(int), MaxDifficulty: get[int](d.facts, field{k.label, dayDifficulty})})
		}
	}
	slices.SortFunc(out.Daily, func(a, b platform.PracticeDay) int { return strings.Compare(a.Date, b.Date) })
	method := "unanimous"
	switch {
	case len(inputs) == 1:
		method = "single"
	case d.disputed:
		method = "consensus"
	case d.enriched:
		method = "complementary"
	}
	return out, method, nil
}
