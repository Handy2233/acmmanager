package luogu

import (
	"cmp"
	"context"
	"encoding/binary"
	"slices"
	"strconv"
	"time"

	"acmmanager/server/internal/platform"
)

// The header contains contest ID, generation timestamp, freeze bit, time
// scale, problem IDs and a same-length first-blood vector. Join by problem
// ID rather than assuming that the paper and scoreboard use the same order.
func (meta eventMeta) readHeader(frame scoreFrame) ([]eventProblem, error) {
	t, ok := frame.table(0, 6)
	if !ok {
		return nil, invalid
	}
	id, idOK := t.number(0)
	stamp, timeOK := t.number(1)
	frozen, flagOK := t.octet(2)
	if !idOK || !timeOK || !flagOK || strconv.FormatUint(id, 10) != meta.schedule.ExternalKey ||
		stamp == 0 || stamp > uint64(time.Now().Add(5*time.Minute).Unix()) {
		return nil, invalid
	}
	if frozen != 0 || int64(stamp) < meta.schedule.EndsAt.Unix() {
		return nil, pending
	}
	index, n, ok := t.vector(4, 4)
	_, firstCount, valid := t.vector(5, 8)
	if !ok || !valid || n != firstCount || n != len(meta.problems) || n == 0 || n > maxEventProblems {
		return nil, invalid
	}
	byID := make(map[string]eventProblem, n)
	for _, p := range meta.problems {
		byID[p.pid] = p
	}
	ordered := make([]eventProblem, n)
	for i := range ordered {
		pid, ok := frame.problemID(index + 4*i)
		p, known := byID[pid]
		if !ok || !known {
			return nil, invalid
		}
		ordered[i] = p
		delete(byID, pid)
	}
	return ordered, nil
}

type rankedEntry struct {
	uid     uint64
	total   int64
	elapsed uint64
	judged  bool
	entry   platform.Entry
}

func decodeStandings(ctx context.Context, data []byte, meta eventMeta) ([]platform.Entry, error) {
	header, rest, err := nextScoreFrame(data)
	if err != nil {
		return nil, err
	}
	problems, err := meta.readHeader(header)
	if err != nil {
		return nil, err
	}
	if len(rest) == 0 {
		return nil, invalid
	}
	seen := map[uint64]bool{}
	var ranked []rankedEntry
	hasResults := false
	for frames := 0; len(rest) > 0; frames++ {
		if frames >= 256 {
			return nil, limited
		}
		frame, next, err := nextScoreFrame(rest)
		if err != nil {
			return nil, err
		}
		rest = next
		t, ok := frame.table(0, 1)
		if !ok {
			return nil, invalid
		}
		begin, n, ok := t.vector(0, 4)
		if !ok {
			return nil, invalid
		}
		if n > maxContestEntries-len(seen) || n > maxContestCells/len(problems)-len(seen) {
			return nil, limited
		}
		for i := 0; i < n; i++ {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			row, ok := frame.table(begin+i*4, 6)
			if !ok {
				return nil, invalid
			}
			r, err := meta.readRow(row, problems)
			if err != nil {
				return nil, err
			}
			if seen[r.uid] {
				return nil, invalid
			}
			seen[r.uid] = true
			// A sanctioned -1 result is not a valid score or an absence.
			if r.total != -1 {
				hasResults = hasResults || r.judged
				ranked = append(ranked, r)
			}
		}
	}
	// A board made entirely of placeholders may still be populating.
	// One entrant with no attempts does not invalidate everybody else's results.
	if !hasResults {
		return nil, pending
	}
	// The official scoreboard computes ordinal positions over the whole
	// published field. Filtering team accounts here would change ranks.
	slices.SortFunc(ranked, func(a, b rankedEntry) int {
		if d := cmp.Compare(b.total, a.total); d != 0 {
			return d
		}
		if d := cmp.Compare(a.elapsed, b.elapsed); d != 0 {
			return d
		}
		return cmp.Compare(a.uid, b.uid)
	})
	rows := make([]platform.Entry, len(ranked))
	for i, r := range ranked {
		rank := i + 1
		rows[i] = r.entry
		rows[i].Rank = &rank
	}
	return rows, nil
}

func (meta eventMeta) readRow(t scoreTable, problems []eventProblem) (rankedEntry, error) {
	var r rankedEntry
	// Reject a mixed/squad board even if the event metadata claimed solo.
	for _, slot := range []int{4, 5} {
		offset, ok := t.field(slot, 4)
		if !ok {
			return r, invalid
		}
		if offset != 0 {
			return r, excludedEvent
		}
	}
	ref, ok := t.field(0, 4)
	if !ok || ref == 0 {
		return r, invalid
	}
	user, ok := t.data.table(ref, 6)
	if !ok {
		return r, invalid
	}
	uid, uidOK := user.number(0)
	total, totalOK := t.number(1)
	elapsed, timeOK := t.number(2)
	start, n, vectorOK := t.vector(3, 12)
	if !uidOK || !totalOK || !timeOK || !vectorOK || n != len(problems) || uid == 0 || uid > 999999999999 ||
		int64(total) < -1 || int64(total) > 1e9 || elapsed > 1<<53-1 {
		return r, invalid
	}
	r.uid, r.total, r.elapsed = uid, int64(total), elapsed
	key := strconv.FormatUint(uid, 10)
	r.entry = platform.Entry{Key: key, Accounts: []string{key}, Cells: make([]platform.Cell, 0, n)}
	var points, penalty int64
	solved := 0
	known := meta.method != rakutaEvent
	for i, p := range problems {
		pos := start + 12*i
		state, locked := t.data[pos], t.data[pos+1]
		value := int64(int32(binary.LittleEndian.Uint32(t.data[pos+4:])))
		seconds := int64(binary.LittleEndian.Uint32(t.data[pos+8:]))
		if locked != 0 || state == 1 || state == 50 {
			return r, pending
		}
		cell := platform.Cell{Label: p.label}
		switch state {
		case 0:
			if value != 0 || seconds != 0 {
				return r, invalid
			}
			cell.Outcome = "untried"
		case 10:
			r.judged = true
			if meta.method == icpcEvent {
				// An ICPC result encodes the wrong attempts before AC as
				// a nonnegative integer. Negative values mean no AC.
				if value < 0 {
					cell.Outcome = "attempted"
				} else {
					if seconds > 1<<31-1 || seconds >= meta.schedule.EndsAt.Unix()-meta.schedule.StartsAt.Unix() {
						return r, invalid
					}
					wrong, first := int(value), int(seconds)
					cell.Outcome = "solved"
					cell.WrongBeforeAC = &wrong
					cell.FirstACSeconds = &first
					solved++
					penalty += seconds + 1200*value
				}
			} else {
				if value < 0 || p.maximum > 0 && value > p.maximum {
					return r, invalid
				}
				points += value
				score := float64(value)
				cell.Score = &score
				switch {
				case p.maximum <= 0:
					cell.Outcome = "unknown"
					known = false
				case value == p.maximum:
					cell.Outcome = "solved"
					solved++
				default:
					cell.Outcome = "attempted"
				}
			}
		default:
			return r, invalid
		}
		r.entry.Cells = append(r.entry.Cells, cell)
	}
	if r.total == -1 {
		return r, nil
	}
	if !r.judged && (r.total != 0 || elapsed != 0) {
		return r, invalid
	}
	if meta.method == icpcEvent {
		if int64(solved) != r.total || uint64(penalty) != elapsed || elapsed/60 > 1<<31-1 {
			return r, invalid
		}
		minutes := int(elapsed / 60)
		r.entry.PenaltyMinutes = &minutes
	} else {
		if meta.method != rakutaEvent && points != r.total {
			return r, invalid
		}
		score := float64(r.total)
		r.entry.Score = &score
	}
	if known {
		r.entry.Solved = &solved
	}
	return r, nil
}
