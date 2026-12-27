package ingestion

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"reflect"

	"acmmanager/server/internal/snapshot"
)

// Each import owns its accumulator. Nothing is shared across jobs.
type entryKey struct{ platform, contest, uid string }
type uniqueRows struct {
	index map[entryKey]int
	rows  []snapshot.Record
}

func (u *uniqueRows) add(r snapshot.Record) error {
	if r.Text("kind") != "standing" {
		return errors.New("expected individual standings")
	}
	key := entryKey{r.Text("platform"), r.Text("contest"), r.Text("uid")}
	if i, ok := u.index[key]; ok {
		prev := u.rows[i]
		candidate := maps.Clone(r)
		candidate["at"] = prev["at"]
		if !reflect.DeepEqual(prev, candidate) {
			return fmt.Errorf("conflicting standings for %s/%s/%s", key.platform, key.contest, key.uid)
		}
		return nil
	}
	if u.index == nil {
		u.index = make(map[entryKey]int)
	}
	u.index[key] = len(u.rows)
	u.rows = append(u.rows, r)
	return nil
}

func Deduplicate(in io.Reader, out io.Writer) error {
	var unique uniqueRows
	if err := snapshot.Read(in, unique.add); err != nil {
		return err
	}
	enc := json.NewEncoder(out)
	for _, row := range unique.rows {
		if err := enc.Encode(row); err != nil {
			return err
		}
	}
	return nil
}
