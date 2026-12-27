// Package performance scores verified solo contests independently of
// attendance, assignments and selection. It never issues requests to an OJ.
package performance

import (
	"context"
	"strings"

	"github.com/jackc/pgx/v5"

	"acmmanager/server/internal/series"
)

const Version = "difficulty-v1"

// Rule is the effective policy for an event. Only a coach can see the
// internal reason for a previous adjustment.
type Rule struct {
	Series             string   `json:"series"`
	Level              int      `json:"level"`
	DefaultLevel       int      `json:"defaultLevel"`
	Weight             float64  `json:"weight"`
	FullScore          *float64 `json:"fullScore"`
	SuggestedFullScore *float64 `json:"suggestedFullScore"`
	Excluded           bool     `json:"excluded"`
	Overridden         bool     `json:"overridden"`
	Reason             string   `json:"reason,omitempty"`
	Revision           int      `json:"revision"`
}

func defaultLevel(platform, title, label string) (string, int) {
	switch platform {
	case "nowcoder":
		if label == "" {
			label = series.Nowcoder(title)
		}
		switch label {
		case "牛客周赛":
			return label, 1
		case "牛客小白月赛", "牛客月赛":
			return label, 2
		case "牛客练习赛":
			return label, 3
		case "牛客挑战赛":
			return label, 4
		}
	case "codeforces":
		if label == "" {
			label = series.Codeforces(title)
		}
		switch strings.TrimPrefix(label, "Educational ") {
		case "Div. 4":
			return label, 1
		case "Div. 3":
			return label, 2
		case "Div. 2", "Div. 1 + Div. 2":
			return label, 3
		case "Div. 1":
			return label, 4
		}
	}
	return "", 0
}

func pointBased(ruleset string) bool { return ruleset == "ioi" || ruleset == "oi" }

// Rules resolves the stored overrides and platform suggestions for the
// requested events in a single query. No rule is returned for other series,
// virtual contests or team events.
func Rules(ctx context.Context, tx pgx.Tx, ids []int64, coach bool) (map[int64]Rule, error) {
	out := make(map[int64]Rule)
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := tx.Query(ctx, `SELECT c.id,c.platform,c.title,c.ruleset,coalesce(a.series,''),
        c.platform_full_score,coalesce(s.level,0),s.full_score,coalesce(s.excluded,false),
        coalesce(s.reason,''),coalesce(s.revision,0)
        FROM contest c LEFT JOIN contest_automation a ON a.contest_id=c.id
        LEFT JOIN contest_scoring s ON s.contest_id=c.id
        WHERE c.id=ANY($1::bigint[]) AND c.format='solo' AND c.kind<>'virtual'
          AND c.platform IN ('nowcoder','codeforces')`, ids)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var source, title, ruleset, label string
		var r Rule
		if err := rows.Scan(&id, &source, &title, &ruleset, &label, &r.SuggestedFullScore, &r.Level, &r.FullScore, &r.Excluded, &r.Reason, &r.Revision); err != nil {
			return nil, err
		}
		r.Series, r.DefaultLevel = defaultLevel(source, title, label)
		if r.DefaultLevel == 0 {
			continue
		}
		if !coach {
			r.Reason = ""
		}
		if !pointBased(ruleset) {
			r.FullScore, r.SuggestedFullScore = nil, nil
		}
		r.Overridden = r.Level != 0 || r.FullScore != nil || r.Excluded
		if r.Level == 0 {
			r.Level = r.DefaultLevel
		}
		r.Weight = 1 + float64(r.Level-1)*0.5
		if r.FullScore == nil {
			r.FullScore = r.SuggestedFullScore
		}
		out[id] = r
	}
	return out, rows.Err()
}
