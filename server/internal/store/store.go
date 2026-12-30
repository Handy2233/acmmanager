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
	"github.com/jackc/pgx/v5/pgconn"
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

// Use the same ordered plan for migration and startup. Adding a SQL file
// should never require editing a second list in the HTTP entry point.
type migration struct {
	name, digest, sql string
	baseline          bool
}

func readMigrations(source fs.FS) ([]migration, error) {
	files, err := fs.Glob(source, "migrations/*.sql")
	if err != nil || len(files) == 0 {
		return nil, errors.New("db directory is missing migrations, check ACM_DB_DIR")
	}
	files = append([]string{"schema.sql", "metrics.sql"}, files...)
	steps := make([]migration, 0, len(files))
	for i, name := range files {
		b, err := fs.ReadFile(source, name)
		if err != nil {
			return nil, err
		}
		content := strings.ReplaceAll(string(b), "\r\n", "\n")
		step := migration{name: name, sql: content, baseline: i < 2, digest: fmt.Sprintf("%x", sha256.Sum256([]byte(content)))}
		if step.baseline {
			_, sql, ok := strings.Cut(content, "BEGIN;")
			if !ok || !strings.HasSuffix(strings.TrimSpace(sql), "COMMIT;") {
				return nil, fmt.Errorf("expected standalone SQL script %s", name)
			}
			step.sql = strings.TrimSuffix(strings.TrimSpace(sql), "COMMIT;")
		}
		steps = append(steps, step)
	}
	return steps, nil
}

type ledger interface {
	Query(context.Context, string, ...any) (pgx.Rows, error)
}

// A valid ledger must be an exact prefix of this release's plan. A gap
// would run an old migration out of order. An extra file can mean that the
// application was rolled back without restoring its matching database.
func appliedCount(ctx context.Context, db ledger, steps []migration) (int, error) {
	rows, err := db.Query(ctx, "SELECT name,digest FROM schema_migration")
	if err != nil {
		var pg *pgconn.PgError
		if errors.As(err, &pg) && pg.Code == "42P01" {
			return 0, errors.New("database not initialized, run acm migrate")
		}
		return 0, err
	}
	defer rows.Close()
	done := make(map[string]string)
	for rows.Next() {
		var name, digest string
		if err := rows.Scan(&name, &digest); err != nil {
			return 0, err
		}
		done[name] = digest
	}
	if err := rows.Err(); err != nil {
		return 0, err
	}
	if len(done) > len(steps) {
		return 0, errors.New("database has migrations not present in this release, check database and application versions")
	}
	for _, step := range steps[:len(done)] {
		digest, ok := done[step.name]
		if !ok {
			return 0, fmt.Errorf("migration history is inconsistent at %s, check database and application versions", step.name)
		}
		if digest != step.digest {
			return 0, fmt.Errorf("applied migration %s changed, add a new migration", step.name)
		}
	}
	return len(done), nil
}

// CheckSchema never applies pending SQL or updates the platform catalog.
func CheckSchema(ctx context.Context, pool *pgxpool.Pool, source fs.FS) error {
	steps, err := readMigrations(source)
	if err != nil {
		return err
	}
	n, err := appliedCount(ctx, pool, steps)
	if err != nil {
		return err
	}
	if n < len(steps) {
		return fmt.Errorf("pending migration %s, run acm migrate", steps[n].name)
	}
	return nil
}

// Migrate preserves the original standalone SQL scripts. Their transactions
// are replaced by one transaction including the migration ledger and platform
// catalog. Baseline adoption is opt-in for pre-existing installations.
func Migrate(ctx context.Context, pool *pgxpool.Pool, source fs.FS, platforms []platform.Info, adopt bool) error {
	steps, err := readMigrations(source)
	if err != nil {
		return err
	}
	return pgx.BeginTxFunc(ctx, pool, pgx.TxOptions{}, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock(925104577)"); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migration(
            name text PRIMARY KEY, digest text NOT NULL, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
			return err
		}
		applied, err := appliedCount(ctx, tx, steps)
		if err != nil {
			return err
		}
		var hasTables, hasViews bool
		if err = tx.QueryRow(ctx, `SELECT to_regclass('member') IS NOT NULL,
            to_regclass('selection_summary') IS NOT NULL`).Scan(&hasTables, &hasViews); err != nil {
			return err
		}
		if applied == 0 && (hasTables || hasViews || adopt) && !(adopt && hasTables && hasViews) {
			return errors.New("unversioned database: verify the original schema.sql and metrics.sql and run migrate -adopt-baseline")
		}
		for _, step := range steps[applied:] {
			if !(step.baseline && adopt && applied == 0) {
				if _, err := tx.Exec(ctx, step.sql); err != nil {
					return fmt.Errorf("apply %s: %w", step.name, err)
				}
			}
			if _, err := tx.Exec(ctx, "INSERT INTO schema_migration(name,digest) VALUES($1,$2)", step.name, step.digest); err != nil {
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
