package platform

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"runtime/debug"
	"slices"
	"strings"
	"time"
)

var (
	ErrUnknown      = errors.New("platform not registered")
	ErrUnsupported  = errors.New("operation not supported")
	ErrAdapterPanic = errors.New("adapter panicked")
	validCode       = regexp.MustCompile("^[a-z][a-z0-9_]{0,31}$")
)

// Info is the public contract of GET /api/v1/platforms.
type Info struct {
	Code               string       `json:"code"`
	Name               string       `json:"name"`
	BindAccount        bool         `json:"bindAccount"`
	SyncSubmissions    bool         `json:"syncSubmissions"`
	SyncPractice       bool         `json:"syncPractice"`
	CollectorPractice  bool         `json:"collectorPractice"`
	DiscoverContests   bool         `json:"discoverContests"`
	SyncStandings      bool         `json:"syncStandings"`
	CollectorStandings bool         `json:"collectorStandings"`
	ImportKinds        []ImportKind `json:"importKinds"`
}

// Registry is built once from enabled adapters, then shared by HTTP and workers.
type Registry struct {
	modules map[string]Adapter
	codes   []string
}

func New(enabled ...Adapter) (*Registry, error) {
	r := &Registry{modules: make(map[string]Adapter, len(enabled))}
	for _, a := range enabled {
		if !validCode.MatchString(a.Code) || strings.TrimSpace(a.Name) == "" {
			return nil, fmt.Errorf("invalid platform %q", a.Code)
		}
		if _, exists := r.modules[a.Code]; exists {
			return nil, fmt.Errorf("duplicate platform %q", a.Code)
		}
		if a.FetchStandingsAs != nil && (a.FetchStandings == nil || a.NormalizeAccount == nil) {
			return nil, fmt.Errorf("%s needs public standings and account normalization to use authorized sources", a.Code)
		}
		if a.FetchPractice != nil && (a.NormalizeAccount == nil || a.FetchSubmissions != nil) {
			return nil, fmt.Errorf("%s needs a normalized account and a distinct profile sync mode", a.Code)
		}
		if a.FetchPracticeAs != nil && a.FetchPractice == nil {
			return nil, fmt.Errorf("%s needs profile sync to use authorized profile sources", a.Code)
		}
		if a.ValidSession != nil && a.FetchStandingsAs == nil && a.FetchPracticeAs == nil {
			return nil, fmt.Errorf("%s cannot validate sessions without authorized sources", a.Code)
		}
		if a.FetchSubmissions != nil && a.NormalizeAccount == nil {
			return nil, fmt.Errorf("%s needs account binding to sync submissions", a.Code)
		}
		if a.NormalizeAccount == nil && a.FetchStandings == nil && a.DiscoverContests == nil && len(a.ImportKinds) == 0 {
			return nil, fmt.Errorf("%s has no capabilities", a.Code)
		}
		for i, k := range a.ImportKinds {
			if (k != Results && k != Cells && k != Tasks) || slices.Contains(a.ImportKinds[:i], k) {
				return nil, fmt.Errorf("%s: invalid or duplicate import kind %q", a.Code, k)
			}
		}
		a.ImportKinds = slices.Clone(a.ImportKinds)
		r.modules[a.Code] = a
		r.codes = append(r.codes, a.Code)
	}
	slices.Sort(r.codes)
	return r, nil
}

func (r *Registry) List() []Info {
	out := make([]Info, 0, len(r.codes))
	for _, code := range r.codes {
		a := r.modules[code]
		out = append(out, Info{
			Code: code, Name: a.Name,
			BindAccount:        a.NormalizeAccount != nil,
			SyncSubmissions:    a.FetchSubmissions != nil,
			SyncPractice:       a.FetchPractice != nil,
			CollectorPractice:  a.FetchPracticeAs != nil,
			DiscoverContests:   a.DiscoverContests != nil,
			SyncStandings:      a.FetchStandings != nil,
			CollectorStandings: a.FetchStandingsAs != nil,
			ImportKinds:        append([]ImportKind{}, a.ImportKinds...),
		})
	}
	return out
}

func (r *Registry) lookup(code string) (Adapter, error) {
	a, ok := r.modules[code]
	if !ok {
		return Adapter{}, fmt.Errorf("%w: %s", ErrUnknown, code)
	}
	return a, nil
}

func (r *Registry) NormalizeAccount(code, raw string) (string, error) {
	a, err := r.lookup(code)
	if err != nil {
		return "", err
	}
	if a.NormalizeAccount == nil {
		return "", ErrUnsupported
	}
	return invoke(code, "normalize", func() (string, error) {
		return a.NormalizeAccount(raw)
	})
}

func (r *Registry) CheckImport(code string, kind ImportKind) error {
	a, err := r.lookup(code)
	if err != nil {
		return err
	}
	if !slices.Contains(a.ImportKinds, kind) {
		return ErrUnsupported
	}
	return nil
}

func (r *Registry) Submissions(ctx context.Context, code, account, cursor string) (SubmissionPage, error) {
	a, err := r.lookup(code)
	if err != nil {
		return SubmissionPage{}, err
	}
	if a.FetchSubmissions == nil {
		return SubmissionPage{}, ErrUnsupported
	}
	return fetch(ctx, code, "submissions", func() (SubmissionPage, error) {
		return a.FetchSubmissions(ctx, account, cursor)
	})
}

func (r *Registry) CanAutoRefreshContests(code string) bool {
	a := r.modules[code]
	return a.DiscoverContests != nil && !a.ManualContestRefreshOnly
}

func (r *Registry) DiscoverContests(ctx context.Context, code string, from, until time.Time) ([]ScheduledContest, error) {
	a, err := r.lookup(code)
	if err != nil {
		return nil, err
	}
	if a.DiscoverContests == nil {
		return nil, ErrUnsupported
	}
	if from.IsZero() || !from.Before(until) {
		return nil, errors.New("invalid contest discovery window")
	}
	return fetch(ctx, code, "contest_discovery", func() ([]ScheduledContest, error) {
		return a.DiscoverContests(ctx, from, until)
	})
}

func (r *Registry) Standings(ctx context.Context, code, contest string) (Standings, error) {
	a, err := r.lookup(code)
	if err != nil {
		return Standings{}, err
	}
	if a.FetchStandings == nil {
		return Standings{}, ErrUnsupported
	}
	return fetch(ctx, code, "standings", func() (Standings, error) {
		return a.FetchStandings(ctx, contest)
	})
}

// ValidSession only checks input syntax. Do not propagate parser errors,
// which may contain portions of the operator's private input.
func (r *Registry) ValidSession(code string, data []byte) bool {
	a, err := r.lookup(code)
	if err != nil || (a.FetchStandingsAs == nil && a.FetchPracticeAs == nil) || len(data) == 0 {
		return false
	}
	if a.ValidSession == nil {
		return true
	}
	ok, err := invoke(code, "session_format", func() (bool, error) { return a.ValidSession(data), nil })
	return ok && err == nil
}

func (r *Registry) StandingsAs(ctx context.Context, code, contest string, access Access) (Standings, error) {
	a, err := r.lookup(code)
	if err != nil {
		return Standings{}, err
	}
	if a.FetchStandingsAs == nil {
		return Standings{}, ErrUnsupported
	}
	if access.ExternalKey == "" || len(access.Session) == 0 {
		return Standings{}, errors.New("missing source authorization")
	}
	return fetch(ctx, code, "authorized_standings", func() (Standings, error) { return a.FetchStandingsAs(ctx, contest, access) })
}

func (r *Registry) ContestInfo(ctx context.Context, code, contest string) (Standings, error) {
	a, err := r.lookup(code)
	if err != nil {
		return Standings{}, err
	}
	if a.FetchStandings == nil {
		return Standings{}, ErrUnsupported
	}
	get := a.DescribeContest
	if get == nil {
		get = a.FetchStandings
	}
	board, err := fetch(ctx, code, "contest_info", func() (Standings, error) {
		return get(ctx, contest)
	})
	if err != nil {
		return Standings{}, err
	}
	if board.Final && !board.Limited && board.RankCount == nil && board.Entries != nil {
		n := len(board.Entries)
		board.RankCount = &n
	}
	board.Entries = nil
	return board, nil
}

// Keep calls synchronous. Each client must pass ctx to its network operations.
// A late response must not advance the checkpoint of a cancelled job.
func fetch[T any](ctx context.Context, code, operation string, call func() (T, error)) (T, error) {
	var zero T
	if err := ctx.Err(); err != nil {
		return zero, err
	}
	value, err := invoke(code, operation, call)
	if err == nil && ctx.Err() != nil {
		return zero, ctx.Err()
	}
	return value, err
}

// Contain failures at the adapter boundary. Raw panic values can contain
// response bodies, so log the stack without forwarding the value.
func invoke[T any](code, operation string, call func() (T, error)) (value T, err error) {
	defer func() {
		if recover() != nil {
			slog.Error("adapter panic", "platform", code, "operation", operation, "stack", string(debug.Stack()))
			err = fmt.Errorf("%s.%s: %w", code, operation, ErrAdapterPanic)
		}
	}()
	result, err := call()
	if err != nil {
		return value, fmt.Errorf("%s.%s: %w", code, operation, err)
	}
	return result, nil
}
