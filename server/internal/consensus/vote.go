package consensus

import (
	"maps"
	"math"
	"slices"
	"strings"
	"time"

	"acmmanager/server/internal/platform"
)

// A field is either an aggregate or a fact about one problem. Omitted values
// are absent from the map. A marker preserves a known cell with unknown status.
type field struct {
	label string
	kind  uint8
}

const (
	rank uint8 = iota
	solved
	score
	penalty
	cell
	outcome
	wrong
	firstAC
)

type facts map[field]any

func offer[T comparable](f facts, k field, value *T) bool {
	if value == nil {
		return true
	}
	if old, ok := f[k]; ok && old != *value {
		return false
	}
	f[k] = *value
	return true
}
func get[T comparable](f facts, k field) *T {
	v, ok := f[k].(T)
	if !ok {
		return nil
	}
	return &v
}

type paper struct {
	labels   map[string]bool
	duration int64
	limit    *float64
}

func newPaper(board platform.Standings) paper {
	p := paper{limit: board.FullScore, labels: make(map[string]bool, len(board.Problems))}
	if !board.StartsAt.IsZero() && !board.EndsAt.IsZero() {
		d := board.EndsAt.Sub(board.StartsAt)
		p.duration = int64((d-1)/time.Second) + 1
	}
	for _, q := range board.Problems {
		p.labels[q.Label] = true
	}
	return p
}

func nonnegative(v *int) bool { return v == nil || *v >= 0 }

// The adapter rounds each component and the total to six decimal places.
// Allow half a unit per rounded value, plus floating-point summation error.
func exceeds(sum, limit float64, terms int) bool {
	ulp := math.Nextafter(limit, math.Inf(1)) - limit
	return sum-limit > float64(terms+1)*(0.5e-6+ulp)
}

func (p paper) validScore(value *float64) bool {
	if value == nil {
		return true
	}
	v := *value
	if math.IsNaN(v) || math.IsInf(v, 0) {
		return false
	}
	return p.limit == nil || v >= 0 && !exceeds(v, *p.limit, 1)
}

func (p paper) record(f facts, e platform.Entry) bool {
	if e.Rank != nil && *e.Rank < 1 || !nonnegative(e.Solved) || !nonnegative(e.PenaltyMinutes) || !p.validScore(e.Score) ||
		!offer(f, field{kind: rank}, e.Rank) || !offer(f, field{kind: solved}, e.Solved) ||
		!offer(f, field{kind: score}, e.Score) || !offer(f, field{kind: penalty}, e.PenaltyMinutes) {
		return false
	}
	for _, c := range e.Cells {
		label := strings.ToUpper(strings.TrimSpace(c.Label))
		if label == "" || len(p.labels) > 0 && !p.labels[label] || !p.validScore(c.Score) ||
			!nonnegative(c.WrongBeforeAC) || !nonnegative(c.FirstACSeconds) ||
			c.FirstACSeconds != nil && p.duration > 0 && int64(*c.FirstACSeconds) >= p.duration {
			return false
		}
		f[field{label, cell}] = true
		switch c.Outcome {
		case "", "unknown":
		case "solved", "attempted", "untried":
			if !offer(f, field{label, outcome}, &c.Outcome) {
				return false
			}
		default:
			return false
		}
		if !offer(f, field{label, score}, c.Score) || !offer(f, field{label, wrong}, c.WrongBeforeAC) ||
			!offer(f, field{label, firstAC}, c.FirstACSeconds) {
			return false
		}
	}
	return true
}

func (p paper) entry(key string, f facts) (platform.Entry, bool) {
	e := platform.Entry{Key: key, Accounts: []string{key}, Rank: get[int](f, field{kind: rank}), Solved: get[int](f, field{kind: solved}),
		Score: get[float64](f, field{kind: score}), PenaltyMinutes: get[int](f, field{kind: penalty})}
	passed, failed := 0, 0
	for k := range f {
		if k.kind != cell {
			continue
		}
		v, _ := f[field{k.label, outcome}].(string)
		switch v {
		case "solved":
			passed++
		case "attempted", "untried":
			failed++
		default:
			v = "unknown"
		}
		c := platform.Cell{Label: k.label, Outcome: v, Score: get[float64](f, field{k.label, score}),
			WrongBeforeAC: get[int](f, field{k.label, wrong}), FirstACSeconds: get[int](f, field{k.label, firstAC})}
		if c.FirstACSeconds != nil && c.Outcome != "solved" ||
			c.Outcome == "untried" && (c.WrongBeforeAC != nil && *c.WrongBeforeAC > 0 || c.Score != nil && *c.Score != 0) {
			return e, false
		}
		e.Cells = append(e.Cells, c)
	}
	// Individually compatible pieces can still contradict the solved total.
	if e.Solved != nil && (*e.Solved < passed || len(p.labels) > 0 && *e.Solved > len(p.labels)-failed) {
		return e, false
	}
	slices.SortFunc(e.Cells, func(a, b platform.Cell) int { return strings.Compare(a.Label, b.Label) })
	if p.limit != nil {
		// In a points contest, known nonnegative components are a lower
		// bound. Do not require equality or fill unobserved cells with zero.
		sum, n := 0.0, 0
		for _, c := range e.Cells {
			if c.Score != nil {
				sum += *c.Score
				n++
			}
		}
		if exceeds(sum, *p.limit, n) || e.Score != nil && exceeds(sum, *e.Score, n) {
			return e, false
		}
	}
	return e, true
}

type ballot struct {
	facts
	full bool
}

type decision struct {
	ballot
	sources                         int
	ok, present, disputed, enriched bool
}

func decide(rows []observation, absent int, p paper) decision {
	var d decision
	votes := make([]ballot, 0, len(rows))
	for i, o := range rows {
		if i == 0 || rows[i-1].source != o.source {
			votes = append(votes, ballot{make(facts, 4+len(o.entry.Cells)*3), o.full})
			d.full = d.full || o.full
		}
		// Duplicate rows in one source can add information but never votes.
		if !p.record(votes[len(votes)-1].facts, o.entry) {
			return d
		}
	}
	d.sources = len(votes)
	quorum := (len(votes)+absent)/2 + 1
	d.disputed = absent > 0
	if absent >= quorum {
		d.ok = true
		return d
	}
	if len(votes) < quorum {
		return d
	}
	d.present = true
	if len(votes) == 1 {
		d.ok = true
		d.ballot = votes[0]
		return d
	}

	return resolveVotes(votes, quorum, d)
}

// Both scoreboards and daily summaries can contain comparable, incomplete
// facts. Missing values never count as votes against an observed value.
func resolveVotes(votes []ballot, quorum int, d decision) decision {
	union := make(facts, len(votes[0].facts))
	var disputed []field
	for _, vote := range votes {
		for k, v := range vote.facts {
			if prev, ok := union[k]; !ok {
				union[k] = v
			} else if prev != nil && prev != v {
				union[k] = nil
				disputed = append(disputed, k)
			}
		}
	}
	if len(disputed) == 0 {
		d.enriched = slices.ContainsFunc(votes, func(v ballot) bool { return len(v.facts) != len(union) })
		d.ok, d.facts = true, union
		return d
	}
	d.disputed = true
	d.ballot, d.ok = majority(votes, disputed, quorum)
	return d
}

// Require the same strict majority to support the entire vector of disputed
// facts. Independent majorities per column could invent a result endorsed by
// no one. Missing fields do not vote; rejected ballots cannot supply extras.
func majority(votes []ballot, disputed []field, quorum int) (ballot, bool) {
	agrees := func(a, b facts) bool {
		for _, k := range disputed {
			if a[k] == nil || a[k] != b[k] {
				return false
			}
		}
		return true
	}
	// Cancel disagreeing pairs to find the only possible majority. Verify
	// that candidate explicitly in a second pass, including abstentions.
	var candidate facts
	balance := 0
	for _, vote := range votes {
		if balance == 0 {
			candidate = vote.facts
			balance = 1
		} else if agrees(candidate, vote.facts) {
			balance++
		} else {
			balance--
		}
	}
	if balance == 0 {
		return ballot{}, false
	}
	out := ballot{facts: make(facts, len(candidate))}
	support := 0
	for _, vote := range votes {
		if agrees(candidate, vote.facts) {
			support++
			out.full = out.full || vote.full
			maps.Copy(out.facts, vote.facts)
		}
	}
	return out, support >= quorum
}
