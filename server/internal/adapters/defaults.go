// Package adapters assembles the platform modules supported by this build.
package adapters

import (
	"errors"
	"strings"

	"acmmanager/server/internal/platform"
)

// Defaults supplies account key rules and the allowed team templates.
// Only wire API callbacks once the corresponding client is ready.
func Defaults() []platform.Adapter {
	return []platform.Adapter{
		{Code: "codeforces", Name: "Codeforces", NormalizeAccount: handle,
			ImportKinds: []platform.ImportKind{platform.Results, platform.Cells}},
		{Code: "nowcoder", Name: "牛客", NormalizeAccount: uid,
			ImportKinds: []platform.ImportKind{platform.Results, platform.Cells, platform.Tasks}},
		{Code: "vjudge", Name: "VJudge", NormalizeAccount: rosterName,
			ImportKinds: []platform.ImportKind{platform.Results, platform.Cells}},
		// Standard individual scoreboard CSV, independent of paid team exports.
		{Code: "luogu", Name: "洛谷", NormalizeAccount: uid,
			ImportKinds: []platform.ImportKind{platform.Results}},
		{Code: "local", Name: "队内训练",
			ImportKinds: []platform.ImportKind{platform.Results, platform.Cells, platform.Tasks}},
	}
}

// Normalization for matching is separate from verifying existence and ownership.
func handle(raw string) (string, error) {
	return rosterName(strings.ToLower(raw))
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
