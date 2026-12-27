package ingestion

import (
	"errors"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"

	"acmmanager/server/internal/snapshot"
)

// Preview is one validated individual scoreboard, never an official result
// until the training module confirms the batch against the scheduled event.
type Preview struct {
	Platform, Contest string
	Rows              []Result
}

type Result struct {
	EntryKey, MemberCode   string
	Rank                   int
	Solved, PenaltyMinutes *int   // nil is unknown, distinct from zero
	Score                  string // decimal text, empty when not reported
}

type Options struct {
	NumericPenaltyMinutes bool
}

// PrepareStandings is the in-process entry point for a single contest.
// A bad row or conflict discards the whole preview before any persistence.
func PrepareStandings(in io.Reader, members MemberLookup, options Options) (*Preview, error) {
	if members == nil {
		return nil, errors.New("member lookup required")
	}
	var unique uniqueRows
	if err := snapshot.Read(in, withMembers(members, unique.add)); err != nil {
		return nil, fmt.Errorf("match standings: %w", err)
	}
	var preview Preview
	for _, r := range unique.rows {
		if err := preview.add(r, options); err != nil {
			return nil, fmt.Errorf("entry %s: %w", r.Text("uid"), err)
		}
	}
	if len(preview.Rows) == 0 {
		return nil, errors.New("no matching standings")
	}
	return &preview, nil
}

var (
	countPattern   = regexp.MustCompile(`^[0-9]{1,5}$`)
	scorePattern   = regexp.MustCompile(`^-?[0-9]{1,10}(\.[0-9]{1,6})?$`)
	minutesPattern = regexp.MustCompile(`^[0-9]{1,8}$`)
	clockPattern   = regexp.MustCompile(`^[0-9]{1,5}:[0-5][0-9]:[0-5][0-9]$`)
)

func penaltyMinutes(s string, numericMinutes bool) *int {
	if numericMinutes && minutesPattern.MatchString(s) {
		m, _ := strconv.Atoi(s)
		return &m
	}
	if clockPattern.MatchString(s) && strings.HasSuffix(s, ":00") {
		parts := strings.Split(s, ":")
		h, _ := strconv.Atoi(parts[0])
		m, _ := strconv.Atoi(parts[1])
		m += h * 60
		return &m
	}
	return nil
}

func (p *Preview) add(r snapshot.Record, options Options) error {
	if p.Platform == "" {
		p.Platform, p.Contest = r.Text("platform"), r.Text("contest")
	}
	if r.Text("kind") != "standing" || r.Text("platform") != p.Platform || r.Text("contest") != p.Contest {
		return errors.New("expected standings from a single contest")
	}
	code, place := r.Text("member_code"), r.Text("rank")
	rank, err := strconv.ParseInt(place, 10, 32)
	solved, score, penalty := r.Text("solved"), r.Text("score"), r.Text("penalty")
	if !snapshot.ValidCode(code) {
		return errors.New("missing or invalid member_code")
	}
	if err != nil || rank < 1 || strconv.FormatInt(rank, 10) != place ||
		(solved == "" && score == "") ||
		(solved != "" && !countPattern.MatchString(solved)) ||
		(score != "" && !scorePattern.MatchString(score)) ||
		(penalty != "" && !minutesPattern.MatchString(penalty) && !clockPattern.MatchString(penalty)) {
		return errors.New("invalid standing")
	}
	row := Result{EntryKey: r.Text("uid"), MemberCode: code, Rank: int(rank), Score: score,
		PenaltyMinutes: penaltyMinutes(penalty, options.NumericPenaltyMinutes)}
	if solved != "" {
		n, _ := strconv.Atoi(solved)
		row.Solved = &n
	}
	p.Rows = append(p.Rows, row)
	return nil
}
