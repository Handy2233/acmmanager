package platform

import "context"

// PracticeSnapshot describes the totals and dated counts shown on a profile.
// It does not attest to individual submissions, verdicts or first-AC times.
// A nil value or an omitted date means that the platform did not disclose it.
type PracticeSnapshot struct {
	PassedProblems    *int          `json:"passedProblems"`
	SubmittedProblems *int          `json:"submittedProblems"`
	Daily             []PracticeDay `json:"daily"`
}

type PracticeDay struct {
	Date          string `json:"date"`
	Passed        int    `json:"passed"`
	MaxDifficulty *int   `json:"maxDifficulty"`
}

// HasPractice tells the scheduler which type of observation to request.
func (r *Registry) HasPractice(code string) bool {
	return r.modules[code].FetchPractice != nil
}

func (r *Registry) CanDelegate(code string, practice bool) bool {
	a := r.modules[code]
	if practice {
		return a.FetchPracticeAs != nil
	}
	return a.FetchStandingsAs != nil
}

func (r *Registry) Practice(ctx context.Context, code, account string, access *Access) (PracticeSnapshot, error) {
	a, err := r.lookup(code)
	if err != nil {
		return PracticeSnapshot{}, err
	}
	if a.FetchPractice == nil || (access != nil && (a.FetchPracticeAs == nil || access.ExternalKey == "" || len(access.Session) == 0)) {
		return PracticeSnapshot{}, ErrUnsupported
	}
	return fetch(ctx, code, "practice", func() (PracticeSnapshot, error) {
		if access != nil {
			return a.FetchPracticeAs(ctx, account, *access)
		}
		return a.FetchPractice(ctx, account)
	})
}
