package main

import (
	"context"
	"errors"
	"flag"
	"log/slog"
	"os"

	"acmmanager/server/internal/collectors"
	"acmmanager/server/internal/platform"
	"github.com/jackc/pgx/v5/pgxpool"
)

func installCollector(ctx context.Context, db *pgxpool.Pool, registry *platform.Registry, args []string) error {
	flags := flag.NewFlagSet("install-collector", flag.ContinueOnError)
	id := flags.Int64("grant", 0, "active grant number shown in the collection dashboard")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *id <= 0 {
		return errors.New("provide -grant NUMBER and redirect the authorized session on stdin")
	}
	info, err := os.Stdin.Stat()
	if err != nil || info.Mode()&os.ModeCharDevice != 0 {
		return errors.New("use an authorized file or pipe as stdin; do not type credentials on the terminal")
	}
	service := collectors.New(db, registry, os.Getenv("ACM_COLLECTOR_DIR"))
	if err := service.Install(ctx, *id, os.Stdin); err != nil {
		return errors.New("cannot install authorization: check active consent, enabled platform, protected directory and single-line input")
	}
	slog.Info("installed authorization, platform identity pending verification", "grant", *id)
	return nil
}
