// Package platform defines the boundary between OJ clients and training data.
package platform

import (
	"context"
	"time"
)

type ImportKind string

const (
	Results ImportKind = "results"
	Cells   ImportKind = "cells"
	Tasks   ImportKind = "tasks"
)

// An adapter supplies only the operations it supports. ImportKinds refers
// to the shared team CSV templates. A file-only adapter needs no API client.
type Adapter struct {
	Code, Name       string
	NormalizeAccount func(string) (string, error)
	FetchSubmissions func(ctx context.Context, account, cursor string) (SubmissionPage, error)
	// Profile totals have no submission IDs or verdicts. A profile sync
	// never advances an individual submission checkpoint.
	FetchPractice   func(ctx context.Context, account string) (PracticeSnapshot, error)
	FetchPracticeAs func(ctx context.Context, account string, access Access) (PracticeSnapshot, error)
	// The schedule covers contests starting in [from, until). It contains
	// only public event metadata, never standings or account information.
	DiscoverContests func(ctx context.Context, from, until time.Time) ([]ScheduledContest, error)
	// ManualContestRefreshOnly opts out of periodic calendars and standings
	// without removing manual capabilities or affecting account sync.
	ManualContestRefreshOnly bool
	FetchStandings           func(ctx context.Context, contest string) (Standings, error)
	// Optional authenticated view. Access is scoped to a single request
	// from a verified, consenting leader; never copy it into job payloads.
	FetchStandingsAs func(ctx context.Context, contest string, access Access) (Standings, error)
	// Optional, local-only format check before replacing an installed session.
	// The remote reader must still verify the caller's actual identity.
	ValidSession func([]byte) bool
	// Optional cheaper metadata query. No contestant data is sent to the UI.
	DescribeContest func(ctx context.Context, contest string) (Standings, error)
	ImportKinds     []ImportKind
}

// Cursor values are private to the adapter. The worker advances the durable
// checkpoint only after committing all pages of a successful run.
type SubmissionPage struct {
	Items      []Submission
	NextPage   string // empty on the final page
	Checkpoint string // present on the final page
}

// Only submissions of the requested individual belong here. The caller adds
// the platform, account and batch IDs based on the job it dispatched.
type Submission struct {
	ExternalID, ProblemKey string
	ProblemName            string
	Topics                 []string
	NativeDifficulty       string
	SubmittedAt            time.Time
	Mode, Verdict          string
	Final                  bool
}

type ScheduledContest struct {
	ExternalKey, Title, Ruleset, Series string
	StartsAt, EndsAt                    time.Time
}

// Access never crosses the HTTP API or persistence boundary. The adapter
// must check the returned viewer's identity against ExternalKey.
type Access struct {
	ExternalKey string `json:"-"`
	Session     []byte `json:"-"`
	// Recheck a grant after waiting for rate limits and before each page.
	Check func(context.Context) error `json:"-"`
}

func (Access) String() string   { return "[redacted]" }
func (Access) GoString() string { return "[redacted]" }

type Standings struct {
	// UpdatedAt is an authoritative provider-side snapshot version. Leave
	// it zero when the provider exposes no such clock.
	UpdatedAt time.Time
	Final     bool
	Entries   []Entry
	// Optional contest metadata for building a training event. Notice records
	// scope limits separately from verdict finality.
	Notice, Title, Ruleset string
	StartsAt, EndsAt       time.Time
	Problems               []ContestProblem
	Limited                bool
	Subset                 bool // intentional school or group filter
	RankCount              *int
	FullScore              *float64 // reliable maximum for a point-based contest only
}

type ContestProblem struct {
	Label, Name, ExternalKey string
}

// A team has one entry, even when several accounts are listed.
// Nil numeric fields mean that the provider did not supply the value.
type Entry struct {
	Key                          string
	Accounts                     []string
	Team                         bool
	Rank, Solved, PenaltyMinutes *int
	Score                        *float64
	Cells                        []Cell
}

type Cell struct {
	Label, Outcome                string
	Score                         *float64
	WrongBeforeAC, FirstACSeconds *int
}
