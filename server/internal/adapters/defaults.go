// Package adapters assembles the platform modules supported by this build.
package adapters

import (
	"errors"
	"strings"

	"acmmanager/server/internal/adapters/codeforces"
	"acmmanager/server/internal/adapters/luogu"
	"acmmanager/server/internal/adapters/nowcoder"
	"acmmanager/server/internal/adapters/ojhttp"
	"acmmanager/server/internal/platform"
)

// Defaults supplies only local account matching and import capabilities.
func Defaults() []platform.Adapter {
	return Modules(Config{})
}

type Config struct {
	Codeforces                          bool
	Nowcoder                            bool
	Luogu                               bool
	LuoguAutoContests                   bool
	NowcoderSchool, NowcoderSessionFile string
}

func Modules(config Config) []platform.Adapter {
	nc := platform.Adapter{Code: "nowcoder", Name: "牛客", NormalizeAccount: uid,
		ImportKinds: []platform.ImportKind{platform.Results, platform.Cells, platform.Tasks}}
	if config.Nowcoder {
		client := nowcoder.New(config.NowcoderSchool, config.NowcoderSessionFile)
		nc.DiscoverContests = client.DiscoverContests
		nc.FetchStandings = client.Standings
		nc.FetchStandingsAs = client.StandingsAs
		nc.ValidSession = ojhttp.ValidSession
		nc.DescribeContest = client.Describe
	}
	lg := platform.Adapter{Code: "luogu", Name: "洛谷", NormalizeAccount: uid,
		ImportKinds: []platform.ImportKind{platform.Results, platform.Cells, platform.Tasks}}
	if config.Luogu {
		client := luogu.New()
		lg.DiscoverContests = client.DiscoverContests
		lg.ManualContestRefreshOnly = !config.LuoguAutoContests
		lg.DescribeContest = client.Describe
		lg.FetchStandings = client.Standings
		lg.FetchStandingsAs = client.StandingsAs
		lg.FetchPractice = client.Profile
		lg.FetchPracticeAs = client.ProfileAs
		lg.ValidSession = ojhttp.ValidSession
	}
	return []platform.Adapter{
		codeforces.Adapter(config.Codeforces),
		nc,
		{Code: "vjudge", Name: "VJudge", NormalizeAccount: rosterName,
			ImportKinds: []platform.ImportKind{platform.Results, platform.Cells}},
		lg,
		{Code: "local", Name: "队内训练",
			ImportKinds: []platform.ImportKind{platform.Results, platform.Cells, platform.Tasks}},
	}
}

// Preserve case unless the platform's account policy explicitly folds it.
func rosterName(raw string) (string, error) {
	key := strings.TrimSpace(raw)
	if key == "" || strings.ContainsAny(key, " \t\r\n;") {
		return "", errors.New("invalid handle")
	}
	return key, nil
}

func uid(raw string) (string, error) {
	key := strings.TrimLeft(strings.TrimSpace(raw), "0")
	if key == "" || strings.Trim(key, "0123456789") != "" {
		return "", errors.New("expected positive numeric UID")
	}
	return key, nil
}
