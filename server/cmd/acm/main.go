// Command acm runs the HTTP service and its database maintenance commands.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strconv"
	"syscall"
	"time"
	_ "time/tzdata"

	"acmmanager/server/internal/adapters"
	"acmmanager/server/internal/httpapi"
	"acmmanager/server/internal/platform"
	"acmmanager/server/internal/store"
	"acmmanager/server/internal/syncer"
	"github.com/jackc/pgx/v5/pgxpool"
)

const version = "1.3.5"

func main() {
	if err := run(); err != nil {
		slog.Error("acm", "error", err)
		os.Exit(1)
	}
}

func env(name, fallback string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return fallback
}
func toggle(name string, fallback bool) (bool, error) {
	value := os.Getenv(name)
	if value == "" {
		return fallback, nil
	}
	b, err := strconv.ParseBool(value)
	if err != nil {
		return false, fmt.Errorf("%s must be true or false", name)
	}
	return b, nil
}

func run() error {
	command := "serve"
	if len(os.Args) > 1 {
		command = os.Args[1]
	}
	args := os.Args[min(len(os.Args), 2):]
	if command == "version" && len(args) == 0 {
		fmt.Println("ACM Manager", version)
		return nil
	}
	switch command {
	case "serve", "migrate", "init-admin", "create-user", "reset-password", "check", "install-collector":
	default:
		return errors.New("usage: acm [version | check | serve | migrate [-adopt-baseline] | init-admin [-pending-code CODE] | create-user -code CODE -name NAME -role coach|admin|member [-require-change] | reset-password -code CODE | install-collector -grant NUMBER]")
	}
	url := os.Getenv("DATABASE_URL")
	if url == "" {
		return errors.New("DATABASE_URL is required")
	}
	cf, err := toggle("ACM_CODEFORCES", true)
	if err != nil {
		return err
	}
	nowcoder, err := toggle("ACM_NOWCODER", true)
	if err != nil {
		return err
	}
	luogu, err := toggle("ACM_LUOGU", true)
	if err != nil {
		return err
	}
	luoguAutoContests, err := toggle("ACM_LUOGU_AUTO_CONTESTS", false)
	if err != nil {
		return err
	}
	registry, err := platform.New(adapters.Modules(adapters.Config{
		Luogu: luogu, LuoguAutoContests: luoguAutoContests,
		Codeforces: cf, Nowcoder: nowcoder, NowcoderSchool: os.Getenv("ACM_NOWCODER_SCHOOL"),
		NowcoderSessionFile: os.Getenv("ACM_NOWCODER_SESSION_FILE"),
	})...)
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	pool, err := store.Open(ctx, url)
	if err != nil {
		return err
	}
	defer pool.Close()
	source := os.DirFS(env("ACM_DB_DIR", "db"))
	if command != "migrate" {
		if err := store.CheckSchema(ctx, pool, source); err != nil {
			return err
		}
	}
	switch command {
	case "migrate":
		set := flag.NewFlagSet(command, flag.ContinueOnError)
		adopt := set.Bool("adopt-baseline", false, "mark the already-installed original schema and metrics scripts as applied")
		if err = set.Parse(args); err != nil {
			return err
		}
		if set.NArg() != 0 {
			return errors.New("unexpected migration arguments")
		}
		if err := store.Migrate(ctx, pool, source, registry.List(), *adopt); err != nil {
			return err
		}
		slog.Info("database ready")
		return nil
	case "install-collector":
		return installCollector(ctx, pool, registry, args)
	case "init-admin":
		return initAdmin(ctx, pool, args)
	case "create-user":
		return createUser(ctx, pool, args)
	case "reset-password":
		return resetPassword(ctx, pool, args)
	}
	if len(args) != 0 {
		return fmt.Errorf("%s takes no arguments", command)
	}
	return serve(ctx, pool, registry, command == "check")
}

func serve(ctx context.Context, pool *pgxpool.Pool, registry *platform.Registry, checkOnly bool) error {
	secure, err := toggle("ACM_SECURE_COOKIE", true)
	if err != nil {
		return err
	}
	addr := env("ACM_LISTEN", "127.0.0.1:8080")
	if !secure {
		slog.Warn("secure cookies disabled for local HTTP")
	}
	interval, err := time.ParseDuration(env("ACM_SYNC_INTERVAL", "30m"))
	if err != nil || interval < 0 || interval > 0 && interval < time.Minute {
		return errors.New("ACM_SYNC_INTERVAL must be 0s or at least 1m")
	}
	contestInterval, err := time.ParseDuration(env("ACM_CONTEST_INTERVAL", "30m"))
	if err != nil || contestInterval < 0 || contestInterval > 0 && contestInterval < time.Minute {
		return errors.New("ACM_CONTEST_INTERVAL must be 0s or at least 1m")
	}
	jobs := syncer.New(pool, registry)
	jobs.SetContestInterval(contestInterval)
	jobs.SetAccountInterval(interval)
	jobs.SetCollectorDir(os.Getenv("ACM_COLLECTOR_DIR"))
	webDir := env("ACM_WEB_DIR", "web/dist")
	apiOnly, err := toggle("ACM_API_ONLY", false)
	if err != nil {
		return err
	}
	if apiOnly {
		webDir = ""
	}
	handler, err := httpapi.Handler(pool, registry, httpapi.Config{WebDir: webDir, Secure: secure,
		TeamName: os.Getenv("ACM_TEAM_NAME"), CookieName: os.Getenv("ACM_COOKIE_NAME"), Version: version}, jobs.Register)
	if err != nil {
		return err
	}
	if checkOnly {
		if _, err := net.ResolveTCPAddr("tcp", addr); err != nil {
			return errors.New("invalid ACM_LISTEN address")
		}
		var coaches, admins int
		if err := pool.QueryRow(ctx, `SELECT count(*) FILTER(WHERE role='coach'),count(*) FILTER(WHERE role='admin')
              FROM member WHERE archived_at IS NULL AND password_hash IS NOT NULL`).Scan(&coaches, &admins); err != nil {
			return err
		}
		if coaches == 0 {
			return errors.New("no active coach with a password, use create-user -role coach")
		}
		if admins == 0 {
			slog.Warn("no active administrator, use create-user -role admin to manage staff")
		}
		slog.Info("installation ready", "version", version, "frontend", !apiOnly, "secure_cookie", secure, "contest_interval", contestInterval, "account_interval", interval)
		return nil
	}
	workerCtx, cancelWorkers := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() { defer close(done); jobs.Run(workerCtx, interval) }()
	defer func() { cancelWorkers(); <-done }()
	srv := http.Server{Addr: addr, Handler: handler, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, IdleTimeout: 90 * time.Second, MaxHeaderBytes: 32 << 10}
	errCh := make(chan error, 1)
	go func() { errCh <- srv.ListenAndServe() }()
	slog.Info("serving", "address", addr, "version", version)
	select {
	case err := <-errCh:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 12*time.Second)
		defer cancel()
		return srv.Shutdown(shutdown)
	}
}
