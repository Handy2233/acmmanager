// Package store owns connection setup and forward-only database migrations.
package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"acmmanager/server/internal/platform"
)

func Open(ctx context.Context, url string) (*pgxpool.Pool, error) {
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, errors.New("invalid DATABASE_URL")
	}
	cfg.MaxConns = 16
	cfg.ConnConfig.ConnectTimeout = 6 * time.Second
	cfg.ConnConfig.RuntimeParams["timezone"] = "Asia/Shanghai"
	cfg.ConnConfig.RuntimeParams["idle_in_transaction_session_timeout"] = "30s"
	cfg.ConnConfig.RuntimeParams["statement_timeout"] = "30s"
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		return nil, errors.New("cannot create PostgreSQL pool")
	}
	if err = pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, errors.New("cannot connect to PostgreSQL, check DATABASE_URL")
	}
	return pool, nil
}

// Migrate preserves the original standalone SQL scripts. Their transactions
// are replaced by one transaction including the migration ledger and platform
// catalog. Baseline adoption is opt-in for pre-existing installations.
func Migrate(ctx context.Context, pool *pgxpool.Pool, source fs.FS, platforms []platform.Info, adopt bool) error {
	files, err := fs.Glob(source, "migrations/*.sql")
	if err != nil || len(files) == 0 {
		return errors.New("db directory is missing migrations")
	}
	files = append([]string{"schema.sql", "metrics.sql"}, files...)
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(925104577)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migration(
            name text PRIMARY KEY, digest text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		var hasTables, hasViews, recorded bool
		err := tx.QueryRow(ctx, `SELECT to_regclass('member') IS NOT NULL,
            to_regclass('selection_summary') IS NOT NULL,EXISTS(SELECT FROM schema_migration)`).Scan(&hasTables, &hasViews, &recorded)
		if err != nil {
			return err
		}
		if !recorded && (hasTables || hasViews || adopt) && !(adopt && hasTables && hasViews) {
			return errors.New("unversioned database: verify the original schema.sql and metrics.sql and run migrate -adopt-baseline")
		}
		for i, name := range files {
			b, err := fs.ReadFile(source, name)
			if err != nil {
				return err
			}
			content := strings.ReplaceAll(string(b), "\r\n", "\n")
			digest := fmt.Sprintf("%x", sha256.Sum256([]byte(content)))
			var existing string
			err = tx.QueryRow(ctx, "SELECT digest FROM schema_migration WHERE name=$1", name).Scan(&existing)
			if err == nil {
				if digest != existing {
					return fmt.Errorf("applied migration %s changed, add a new migration", name)
				}
				continue
			}
			if !errors.Is(err, pgx.ErrNoRows) {
				return err
			}
			if i < 2 {
				_, sql, ok := strings.Cut(content, "BEGIN;")
				if !ok || !strings.HasSuffix(strings.TrimSpace(sql), "COMMIT;") {
					return fmt.Errorf("expected standalone SQL script %s", name)
				}
				content = strings.TrimSuffix(strings.TrimSpace(sql), "COMMIT;")
			}
			if !(i < 2 && adopt && !recorded) {
				if _, err := tx.Exec(ctx, content); err != nil {
					return fmt.Errorf("apply %s: %w", name, err)
				}
			}
			if _, err := tx.Exec(ctx, "INSERT INTO schema_migration(name,digest) VALUES($1,$2)", name, digest); err != nil {
				return err
			}
		}
		for _, p := range platforms {
			_, err = tx.Exec(ctx, `INSERT INTO oj_platform(code,display_name) VALUES($1,$2)
             ON CONFLICT(code) DO UPDATE SET display_name=excluded.display_name
             WHERE oj_platform.display_name<>excluded.display_name`, p.Code, p.Name)
			if err != nil {
				return err
			}
		}
		return nil
	})
}
