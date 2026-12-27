package codeforces

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"acmmanager/server/internal/platform"
)

type standings struct {
	Contest struct {
		ID                                int64
		Name, Type, Phase                 string
		Frozen                            *bool
		StartTimeSeconds, DurationSeconds int64
	}
	Problems []problem
	Rows     []struct {
		Party          party
		Rank           int
		Points         *float64
		Penalty        *int
		ProblemResults []cell
	}
}

type cell struct {
	Points                    *float64
	RejectedAttemptCount      *int
	Type                      string
	BestSubmissionTimeSeconds *int
}

// Standings uses anonymous public mode. Even pagination and handle filters
// are disallowed for regular contests; the consumer joins the local roster.
func (c *Client) Standings(ctx context.Context, contest string) (platform.Standings, error) {
	var empty platform.Standings
	if !contestPattern.MatchString(contest) {
		return empty, ErrContest
	}
	board, err := request[standings](ctx, c, "contest.standings", url.Values{"contestId": {contest}}, 96<<20)
	if err != nil {
		return empty, err
	}
	event := board.Contest
	if strconv.FormatInt(event.ID, 10) != contest || event.Frozen == nil {
		return empty, ErrInvalid
	}
	if event.Type != "CF" && event.Type != "ICPC" && event.Type != "IOI" {
		return empty, ErrInvalid
	}
	result := platform.Standings{
		Title: event.Name, Ruleset: strings.ToLower(event.Type),
		Notice: "仅含官方公开榜单中的正式个人参赛记录，不含虚拟赛和非正式参赛。",
	}
	if event.StartTimeSeconds > 0 && event.DurationSeconds > 0 {
		result.StartsAt = time.Unix(event.StartTimeSeconds, 0).UTC()
		result.EndsAt = time.Unix(event.StartTimeSeconds+event.DurationSeconds, 0).UTC()
	}
	if event.Phase != "FINISHED" || *event.Frozen {
		result.Notice = "比赛尚未结束、封榜或终测中，仅返回公开赛程。"
		return result, nil
	}
	if len(board.Problems) == 0 || board.Rows == nil {
		return empty, ErrInvalid
	}
	labels := make(map[string]bool, len(board.Problems))
	for i, p := range board.Problems {
		label := strings.ToUpper(p.Index)
		if !indexPattern.MatchString(label) || labels[label] {
			return empty, ErrInvalid
		}
		labels[label] = true
		board.Problems[i].Index = label
		problemContest := p.ContestID
		if problemContest == 0 {
			problemContest = event.ID
		}
		result.Problems = append(result.Problems, platform.ContestProblem{
			Label: label, Name: p.Name, ExternalKey: strconv.FormatInt(problemContest, 10) + label,
		})
	}
	result.Final = true
	for _, row := range board.Rows {
		if row.Party.ParticipantType != "CONTESTANT" || !row.Party.personal() {
			continue
		}
		if row.Party.ContestID != 0 && row.Party.ContestID != event.ID {
			return empty, ErrInvalid
		}
		handle, err := normalize(row.Party.Members[0].Handle)
		if err != nil || row.Rank < 1 || len(row.ProblemResults) != len(board.Problems) {
			return empty, ErrInvalid
		}
		entry := platform.Entry{
			Key: handle, Accounts: []string{handle}, Rank: &row.Rank, Score: row.Points,
			Cells: make([]platform.Cell, 0, len(board.Problems)),
		}
		if event.Type == "ICPC" {
			entry.PenaltyMinutes = row.Penalty
		}
		solved, known := 0, true
		for i, raw := range row.ProblemResults {
			parsed, err := raw.result(board.Problems[i], event.Type)
			if err != nil {
				return empty, err
			}
			switch parsed.Outcome {
			case "solved":
				solved++
			case "unknown":
				known = false
			}
			entry.Cells = append(entry.Cells, parsed)
		}
		if known {
			entry.Solved = &solved
		}
		result.Entries = append(result.Entries, entry)
	}
	return result, nil
}

func (raw cell) result(p problem, ruleset string) (platform.Cell, error) {
	out := platform.Cell{Label: p.Index, Outcome: "unknown", Score: raw.Points}
	if raw.Type != "FINAL" {
		return out, ErrPending
	}
	if raw.Points == nil || p.Type == "QUESTION" {
		return out, nil
	}
	if *raw.Points > 0 {
		// Standard CF loses points for elapsed time, so a solved problem
		// need not attain its nominal maximum. IOI awards partial credit.
		if ruleset == "IOI" {
			if p.Points == nil || *p.Points <= 0 {
				return out, nil
			}
			if *raw.Points < *p.Points {
				out.Outcome = "attempted"
				return out, nil
			}
		}
		out.Outcome = "solved"
		if ruleset != "IOI" {
			out.WrongBeforeAC = raw.RejectedAttemptCount
			out.FirstACSeconds = raw.BestSubmissionTimeSeconds
		}
	} else if raw.BestSubmissionTimeSeconds != nil || (raw.RejectedAttemptCount != nil && *raw.RejectedAttemptCount > 0) {
		out.Outcome = "attempted"
	} else if raw.RejectedAttemptCount != nil {
		out.Outcome = "untried"
	}
	return out, nil
}
