package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/identity"
	"github.com/jackc/pgx/v5/pgxpool"
)

// Passwords must never be placed in argv or echoed in diagnostics. Read
// only one short secret from an operator-provisioned file or environment.
func initialPassword(minBytes int) (string, error) {
	password := os.Getenv("ACM_INITIAL_PASSWORD")
	if path := os.Getenv("ACM_INITIAL_PASSWORD_FILE"); path != "" {
		file, err := os.Open(path)
		if err != nil {
			return "", errors.New("cannot open ACM_INITIAL_PASSWORD_FILE")
		}
		defer file.Close()
		data, err := io.ReadAll(io.LimitReader(file, 75))
		if err != nil || len(data) > 74 {
			return "", fmt.Errorf("check the initial password file (one line, %d–72 bytes)", minBytes)
		}
		password = strings.TrimSuffix(strings.TrimSuffix(string(data), "\n"), "\r")
	}
	if password == "" {
		return "", errors.New("provide ACM_INITIAL_PASSWORD_FILE or ACM_INITIAL_PASSWORD")
	}
	if len(password) < minBytes || len(password) > 72 || strings.ContainsAny(password, "\r\n\x00") {
		return "", fmt.Errorf("initial password must be one line of %d–72 bytes", minBytes)
	}
	return password, nil
}

func initAdmin(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	flags := flag.NewFlagSet("init-admin", flag.ContinueOnError)
	prior := flags.String("pending-code", "", "rename the only pending administrator before first use")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected init-admin arguments")
	}
	password, err := initialPassword(9)
	if err != nil {
		return err
	}
	if err := identity.InitializeAdmin(ctx, pool, *prior, password); err != nil {
		return errors.New("cannot initialize admin: verify the initial password, available account code and whether an administrator is already in use")
	}
	slog.Info("initialized administrator", "code", identity.DefaultAdminCode, "require_change", true)
	return nil
}

func createUser(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	flags := flag.NewFlagSet("create-user", flag.ContinueOnError)
	role := flags.String("role", "", "member, coach or admin")
	code := flags.String("code", "", "unique team code")
	name := flags.String("name", "", "display name")
	change := flags.Bool("require-change", false, "require a new password at first sign-in")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *role == "" || *code == "" || *name == "" {
		return errors.New("provide -role, -code and -name")
	}
	password, err := initialPassword(10)
	if err != nil {
		return err
	}
	u, err := identity.CreateMember(ctx, pool, httpx.User{}, httpx.User{Code: *code, DisplayName: strings.TrimSpace(*name), Role: *role, MustChangePassword: *change}, password)
	if err != nil {
		return errors.New("cannot create user: verify role, code, name, password (10–72 bytes), database migrations and whether the code is already in use")
	}
	slog.Info("created user", "id", u.ID, "role", u.Role, "require_change", u.MustChangePassword)
	return nil
}

func resetPassword(ctx context.Context, pool *pgxpool.Pool, args []string) error {
	flags := flag.NewFlagSet("reset-password", flag.ContinueOnError)
	code := flags.String("code", "", "active team code")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 || *code == "" {
		return errors.New("provide -code")
	}
	password, err := initialPassword(10)
	if err != nil {
		return err
	}
	if err = identity.ResetLocalPassword(ctx, pool, *code, password); err != nil {
		return errors.New("password reset failed: check the active account and use a new password")
	}
	slog.Info("password reset, previous sessions revoked, change required")
	return nil
}
