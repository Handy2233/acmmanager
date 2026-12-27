// Package ingestion prepares a contest preview without writing training data.
// HTTP handlers, background jobs and offline tools can share these rules.
package ingestion

import (
	"encoding/csv"
	"encoding/json"
	"errors"
	"io"
	"slices"

	"acmmanager/server/internal/snapshot"
)

// MemberLookup reads an already loaded roster. An unmatched external account
// is outside the team. A missing roster must not bypass membership checks.
type MemberLookup func(platform, uid string) (memberCode string, found bool)

func ReadRoster(src io.Reader) (MemberLookup, error) {
	csvIn := csv.NewReader(src)
	header, err := csvIn.Read()
	if err != nil || !slices.Equal(header, []string{"platform", "uid", "member_code"}) {
		return nil, errors.New("roster: expected header platform,uid,member_code")
	}
	members := map[[2]string]string{}
	codes := map[[2]string]bool{}
	for {
		row, err := csvIn.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, err
		}
		platform, uid, member := row[0], row[1], row[2]
		account := [2]string{platform, uid}
		code := [2]string{platform, member}
		if !snapshot.ValidAccount(platform, uid) || !snapshot.ValidCode(member) ||
			members[account] != "" || codes[code] {
			return nil, errors.New("roster: invalid or duplicate account/member within a platform")
		}
		members[account] = member
		codes[code] = true
	}
	return func(platform, uid string) (string, bool) {
		code, ok := members[[2]string{platform, uid}]
		return code, ok
	}, nil
}

// withMembers always obtains the member identity from the trusted roster,
// never from an unverified snapshot field.
func withMembers(lookup MemberLookup, visit func(snapshot.Record) error) func(snapshot.Record) error {
	return func(r snapshot.Record) error {
		code, ok := lookup(r.Text("platform"), r.Text("uid"))
		if !ok {
			return nil
		}
		r["member_code"] = code
		return visit(r)
	}
}

func Join(in, roster io.Reader, out io.Writer) error {
	members, err := ReadRoster(roster)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	return snapshot.Read(in, withMembers(members, func(r snapshot.Record) error { return enc.Encode(r) }))
}
