package ingestion

import (
	"encoding/csv"
	"errors"
	"io"
	"strconv"

	"acmmanager/server/internal/snapshot"
)

func optionalInt(n *int) string {
	if n == nil {
		return ""
	}
	return strconv.Itoa(*n)
}

// WriteCSV is optional. The application can consume Preview.Rows directly.
func (p Preview) WriteCSV(out io.Writer) error {
	if len(p.Rows) == 0 {
		return errors.New("no standings")
	}
	w := csv.NewWriter(out)
	if err := w.Write([]string{"entry_key", "member_code", "rank_no", "solved", "score", "penalty_minutes"}); err != nil {
		return err
	}
	for _, r := range p.Rows {
		if err := w.Write([]string{r.EntryKey, r.MemberCode, strconv.Itoa(r.Rank), optionalInt(r.Solved), r.Score, optionalInt(r.PenaltyMinutes)}); err != nil {
			return err
		}
	}
	w.Flush()
	return w.Error()
}

// Convert preserves the offline converter's semantics: pre-labelled rows,
// no automatic roster lookup or deduplication.
func Convert(in io.Reader, out io.Writer, numericMinutes bool) error {
	var p Preview
	opts := Options{NumericPenaltyMinutes: numericMinutes}
	if err := snapshot.Read(in, func(r snapshot.Record) error { return p.add(r, opts) }); err != nil {
		return err
	}
	return p.WriteCSV(out)
}
