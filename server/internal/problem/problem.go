// Package problem owns the mapping between a platform key and a team problem.
package problem

import (
	"context"
	"errors"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

var ErrInvalid = errors.New("invalid problem reference")

type Ref struct {
	Platform, ExternalKey, Name, Band, NativeDifficulty string
	Topics                                              []string
	// Only coaches may replace an existing team's metadata.
	Curated bool
}

func NormalizeKey(platform, key string) string {
	key = strings.TrimSpace(key)
	if platform == "codeforces" || platform == "luogu" {
		return strings.ToUpper(key)
	}
	return key
}

// Ensure is idempotent across simultaneous imports. Never infer an alias from
// similar titles; existing aliases keep the same canonical id.
func Ensure(ctx context.Context, tx pgx.Tx, ref Ref) (int64, error) {
	key := NormalizeKey(ref.Platform, ref.ExternalKey)
	name, band := strings.TrimSpace(ref.Name), strings.TrimSpace(ref.Band)
	if key == "" || len(key) > 160 || strings.IndexFunc(key, unicode.IsControl) >= 0 ||
		utf8.RuneCountInString(name) > 160 || utf8.RuneCountInString(band) > 32 || len(ref.Topics) > 24 ||
		len(ref.NativeDifficulty) > 48 || strings.ContainsRune(name+band, 0) {
		return 0, ErrInvalid
	}
	var platform string
	if err := tx.QueryRow(ctx, "SELECT code FROM oj_platform WHERE code=$1", ref.Platform).Scan(&platform); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrInvalid
		}
		return 0, err
	}
	topics := []string{}
	seen := make(map[string]bool)
	for _, raw := range ref.Topics {
		t := strings.TrimSpace(raw)
		if t == "" || seen[t] {
			continue
		}
		if utf8.RuneCountInString(t) > 40 || strings.IndexFunc(t, unicode.IsControl) >= 0 {
			return 0, ErrInvalid
		}
		topics = append(topics, t)
		seen[t] = true
	}
	if name == "" {
		name = key
	}
	var existing int64
	err := tx.QueryRow(ctx, "SELECT problem_id FROM problem_ref WHERE platform=$1 AND external_key=$2", platform, key).Scan(&existing)
	if errors.Is(err, pgx.ErrNoRows) {
		var temp int64
		err = tx.QueryRow(ctx, "INSERT INTO problem(name,topics,band) VALUES($1,$2,NULLIF($3,'')) RETURNING id", name, topics, band).Scan(&temp)
		if err != nil {
			return 0, err
		}
		err = tx.QueryRow(ctx, `INSERT INTO problem_ref(platform,external_key,problem_id,native_difficulty)
           VALUES ($1,$2,$3,NULLIF($4,'')) ON CONFLICT (platform,external_key) DO NOTHING RETURNING problem_id`,
			platform, key, temp, ref.NativeDifficulty).Scan(&existing)
		if err == nil {
			return existing, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return 0, err
		}
		if _, err = tx.Exec(ctx, "DELETE FROM problem WHERE id=$1", temp); err != nil {
			return 0, err
		}
		err = tx.QueryRow(ctx, "SELECT problem_id FROM problem_ref WHERE platform=$1 AND external_key=$2", platform, key).Scan(&existing)
	}
	if err != nil {
		return 0, err
	}
	if ref.NativeDifficulty != "" {
		if _, err = tx.Exec(ctx, `UPDATE problem_ref SET native_difficulty=$3 WHERE platform=$1 AND external_key=$2 AND native_difficulty IS DISTINCT FROM $3`, platform, key, ref.NativeDifficulty); err != nil {
			return 0, err
		}
	}
	if ref.Curated || len(topics) > 0 || ref.NativeDifficulty != "" {
		_, err = tx.Exec(ctx, `UPDATE problem SET
          name=CASE WHEN ($2 OR name=$3) AND $4<>'' THEN $4 ELSE name END,
          topics=CASE WHEN ($2 OR cardinality(topics)=0) AND cardinality($5::text[])>0 THEN $5 ELSE topics END,
          band=CASE WHEN $2 AND $6<>'' THEN $6 ELSE band END
          WHERE id=$1`, existing, ref.Curated, key, strings.TrimSpace(ref.Name), topics, band)
	}
	return existing, err
}
