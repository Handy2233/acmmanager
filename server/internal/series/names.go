// Package series recognizes public event names. It is shared by calendar
// adapters and scoring so that manually entered historical events use the
// same taxonomy, without calling a platform or re-fetching old contests.
package series

import (
	"regexp"
	"strconv"
	"strings"
)

var seriesName = regexp.MustCompile(`(?i)^牛客(周赛|小白月赛|月赛|练习赛|挑战赛)(?:\s*(?:round\.?\s*)?[#第]?\s*[0-9]+(?:期|场)?(?:$|[^0-9a-z].*)|$)`)

// Nowcoder identifies only the four original series. The official listings
// also include holiday camps, regional events and school competitions.
func Nowcoder(title string) string {
	parts := seriesName.FindStringSubmatch(strings.TrimSpace(title))
	if parts == nil {
		return ""
	}
	if parts[1] == "月赛" {
		return "牛客小白月赛"
	}
	return "牛客" + parts[1]
}

var (
	// A sponsor can prefix or replace "Codeforces Round". The explicit
	// division, not the name of the sponsor or the scoring system, is key.
	division    = regexp.MustCompile(`(?i)\bdiv(?:ision)?\.?\s*([0-9]+)\b(?:\s*(?:\+|&|/|and)\s*(?:div(?:ision)?\.?\s*)?([0-9]+)\b)?`)
	excluded    = regexp.MustCompile(`(?i)\b(gym|mashup|cancell?ed|postponed|testing round|practice|virtual|mirror|teams preferred|teams only|unofficial)\b`)
	educational = regexp.MustCompile(`(?i)\beducational\b`)
)

// Codeforces returns a normalized division or an empty label.
func Codeforces(title string) string {
	if excluded.MatchString(title) {
		return ""
	}
	var divisions [5]bool
	for _, match := range division.FindAllStringSubmatch(title, -1) {
		for _, v := range match[1:] {
			if v == "" {
				continue
			}
			if len(v) != 1 || v[0] < '1' || v[0] > '4' {
				return ""
			}
			divisions[v[0]-'0'] = true
		}
	}
	var label string
	for i, ok := range divisions {
		if !ok {
			continue
		}
		if label != "" {
			if label != "Div. 1" || i != 2 {
				return ""
			}
			label += " + "
		}
		label += "Div. " + strconv.Itoa(i)
	}
	if label != "" && educational.MatchString(title) {
		label = "Educational " + label
	}
	return label
}
