package codeforces

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/platform"
)

type submission struct {
	ID                  int64
	CreationTimeSeconds int64
	Author              party
	Problem             problem
	Verdict, Testset    string
}

// Only Latest and FullAt belong to the durable checkpoint. The remaining
// fields are offsets within the current pass over a descending, moving list.
type cursor struct {
	Latest  int64 `json:"latest"`
	FullAt  int64 `json:"fullAt"`
	From    int   `json:"from,omitempty"`
	Head    int64 `json:"head,omitempty"`
	Oldest  int64 `json:"oldest,omitempty"`
	Overlap bool  `json:"overlap,omitempty"`
}

func (cur cursor) encode() string {
	data, _ := json.Marshal(cur) // contains only integers and a boolean
	return string(data)
}

// Submissions returns one user.status page. A full pass runs on first use
// and weekly for historical rejudges. Incremental runs include one extra
// page behind the last observed ID. A failed run resumes at page 1.
func (c *Client) Submissions(ctx context.Context, account, token string) (platform.SubmissionPage, error) {
	var empty platform.SubmissionPage
	handle, err := normalize(account)
	if err != nil {
		return empty, err
	}
	var cur cursor
	if token != "" {
		if err := json.Unmarshal([]byte(token), &cur); err != nil || cur.From < 0 || cur.Latest < 0 || cur.FullAt < 0 || cur.Head < 0 || cur.Oldest < 0 {
			return empty, ErrCursor
		}
	}
	now := time.Now().Unix()
	if cur.From == 0 {
		if cur.FullAt == 0 || now-cur.FullAt >= 7*24*3600 {
			cur = cursor{}
		}
		cur.From = 1
	}
	records, err := request[[]submission](ctx, c, "user.status", url.Values{
		"handle": {handle}, "from": {strconv.Itoa(cur.From)}, "count": {strconv.Itoa(c.pageSize)},
	}, 8<<20)
	if err != nil {
		return empty, err
	}
	rows := *records
	if len(rows) > c.pageSize {
		return empty, ErrInvalid
	}
	if cur.From == 1 && len(rows) > 0 {
		cur.Head = rows[0].ID
	}
	out := platform.SubmissionPage{Items: make([]platform.Submission, 0, len(rows))}
	var last int64
	for i, s := range rows {
		// Pagination offsets can shift between requests, so IDs may repeat
		// across pages, but each page itself must be in descending order.
		if s.ID <= 0 || (i > 0 && s.ID >= last) {
			return empty, ErrInvalid
		}
		last = s.ID
		row, ok, err := s.personalSubmission(handle)
		if err != nil {
			return empty, err
		}
		if ok {
			out.Items = append(out.Items, row)
		}
	}
	if last != 0 && cur.Oldest > 0 && last >= cur.Oldest {
		return empty, ErrInvalid
	}
	if len(rows) == c.pageSize && !cur.Overlap {
		cur.From += len(rows)
		cur.Oldest = last
		cur.Overlap = last <= cur.Latest
		out.NextPage = cur.encode()
		return out, nil
	}
	if cur.Latest == 0 {
		cur.FullAt = now
	}
	out.Checkpoint = cursor{Latest: max(cur.Latest, cur.Head), FullAt: cur.FullAt}.encode()
	return out, nil
}

func (s submission) personalSubmission(handle string) (platform.Submission, bool, error) {
	var out platform.Submission
	if !s.Author.personal() || s.Author.ParticipantType == "MANAGER" {
		return out, false, nil
	}
	if !strings.EqualFold(handle, s.Author.Members[0].Handle) {
		return out, false, ErrHandle
	}
	switch s.Author.ParticipantType {
	case "CONTESTANT":
		out.Mode = "contest"
	case "PRACTICE":
		out.Mode = "practice"
	case "VIRTUAL":
		out.Mode = "virtual"
	case "OUT_OF_COMPETITION":
		out.Mode = "unofficial"
	default:
		return out, false, nil
	}
	p := s.Problem
	// A custom problemset without a stable contest/index pair must not
	// collide with a normal CF problem of the same index.
	if p.ContestID <= 0 || p.ProblemsetName != "" || p.Type == "QUESTION" {
		return out, false, nil
	}
	idx := strings.ToUpper(p.Index)
	if !indexPattern.MatchString(idx) || s.CreationTimeSeconds <= 0 || s.CreationTimeSeconds > time.Now().Unix()+300 {
		return out, false, ErrInvalid
	}
	out.ExternalID = strconv.FormatInt(s.ID, 10)
	out.SubmittedAt = time.Unix(s.CreationTimeSeconds, 0).UTC()
	out.ProblemKey = strconv.FormatInt(p.ContestID, 10) + idx
	if utf8.RuneCountInString(p.Name) <= 160 && strings.IndexFunc(p.Name, unicode.IsControl) < 0 {
		out.ProblemName = p.Name
	}
	for _, tag := range p.Tags {
		if len(out.Topics) >= 24 {
			break
		}
		if utf8.RuneCountInString(tag) <= 40 && strings.IndexFunc(tag, unicode.IsControl) < 0 {
			out.Topics = append(out.Topics, tag)
		}
	}
	if p.Rating > 0 {
		out.NativeDifficulty = strconv.Itoa(p.Rating)
	}
	out.Verdict, out.Final = verdict(s.Verdict, s.Testset)
	return out, true, nil
}

func verdict(v, testset string) (string, bool) {
	switch v {
	case "OK":
		// Pretests do not constitute a final AC.
		switch testset {
		case "TESTS", "TESTS1", "TESTS2", "TESTS3", "TESTS4", "TESTS5", "TESTS6", "TESTS7", "TESTS8", "TESTS9", "TESTS10":
			return "AC", true
		}
	case "WRONG_ANSWER":
		return "WA", true
	case "TIME_LIMIT_EXCEEDED":
		return "TLE", true
	case "MEMORY_LIMIT_EXCEEDED":
		return "MLE", true
	case "RUNTIME_ERROR":
		return "RE", true
	case "COMPILATION_ERROR":
		return "CE", true
	case "PARTIAL", "CHALLENGED", "REJECTED", "IDLENESS_LIMIT_EXCEEDED", "SECURITY_VIOLATED", "CRASHED":
		return v, true
	}
	// Includes TESTING, SUBMITTED, failed judging or a new unknown verdict.
	return "PENDING", false
}
