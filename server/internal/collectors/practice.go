package collectors

import (
	"context"
	"maps"
	"slices"
	"time"

	"acmmanager/server/internal/consensus"
	"acmmanager/server/internal/platform"
	"github.com/jackc/pgx/v5"
)

type PracticeDecision struct {
	Started         time.Time
	Snapshot        platform.PracticeSnapshot
	Origin, Method  string
	Sources, Usable int
	Rejected        *Rejection
}

// ResolvePractice keeps the target account separate from the viewing
// identities. Only a successful merge can replace the previous snapshot.
func (s *Service) ResolvePractice(ctx context.Context, tx pgx.Tx, r Round) (PracticeDecision, error) {
	d := PracticeDecision{Started: r.started, Origin: "standard", Sources: 1, Usable: 1}
	if !r.practice {
		return d, errIneligible
	}
	conflicting := func() (PracticeDecision, error) {
		d.Rejected = &Rejection{Message: "练习汇总存在分歧，已保留上次核对结果。请稍后复查", PreserveCache: true}
		return d, nil
	}
	if len(r.samples) == 0 {
		if r.profile == nil {
			return d, errIneligible
		}
		var err error
		d.Snapshot, d.Method, err = consensus.Practice([]platform.PracticeSnapshot{*r.profile})
		if err != nil {
			return conflicting()
		}
		return d, nil
	}
	accepted, retry, err := s.recheck(ctx, tx, r)
	if err != nil {
		return d, err
	}
	d.Origin, d.Sources, d.Usable = "leader", len(r.samples), len(accepted)
	if len(accepted) == 0 {
		d.Rejected = &Rejection{Message: "未取得可见的练习汇总，请检查授权状态或账号公开范围", Retry: retry, PreserveCache: true}
		return d, nil
	}
	groups := map[int64][]platform.PracticeSnapshot{}
	for _, src := range accepted {
		if src.profile == nil {
			return d, errIneligible
		}
		groups[src.owner] = append(groups[src.owner], *src.profile)
	}
	// Multiple accounts of a single leader can add compatible information
	// but cannot outvote another person.
	votes := make([]platform.PracticeSnapshot, 0, len(groups))
	for _, id := range slices.Sorted(maps.Keys(groups)) {
		p, _, err := consensus.Practice(groups[id])
		if err != nil {
			return conflicting()
		}
		votes = append(votes, p)
	}
	d.Snapshot, d.Method, err = consensus.Practice(votes)
	if err != nil {
		return conflicting()
	}
	return d, nil
}
