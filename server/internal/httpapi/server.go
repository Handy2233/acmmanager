package httpapi

import (
	"context"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"acmmanager/server/internal/contests"
	"acmmanager/server/internal/evaluation"
	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/identity"
	"acmmanager/server/internal/performance"
	"acmmanager/server/internal/platform"
	"acmmanager/server/internal/reports"
	"acmmanager/server/internal/selection"
	"acmmanager/server/internal/training"
	"github.com/jackc/pgx/v5/pgxpool"
)

type Routes func(*http.ServeMux)

// Config is bound to one running instance. Separate cookie names allow two
// team workspaces on the same host to keep their own session.
type Config struct {
	WebDir, TeamName, CookieName, Version string
	Secure                                bool
}

var cookieID = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_-]{0,63}$`)
var assetPath = regexp.MustCompile(`(?:src|href)=["']/((?:assets/[^"'?]+|mark\.svg))["']`)

// Handler serves one origin for the Vue build and API. Background jobs use
// the same domain packages but run outside the request's lifetime.
func Handler(pool *pgxpool.Pool, registry *platform.Registry, cfg Config, extra ...Routes) (http.Handler, error) {
	if cfg.CookieName != "" && !cookieID.MatchString(cfg.CookieName) {
		return nil, errors.New("ACM_COOKIE_NAME must start with a letter and contain at most 64 letters, digits, - or _")
	}
	cfg.TeamName = strings.TrimSpace(cfg.TeamName)
	if utf8.RuneCountInString(cfg.TeamName) > 48 || strings.IndexFunc(cfg.TeamName, unicode.IsControl) >= 0 {
		return nil, errors.New("ACM_TEAM_NAME must be a single line with up to 48 characters")
	}
	root, api := http.NewServeMux(), http.NewServeMux()
	RegisterPlatforms(api, registry)
	contests.Register(api, pool, registry)
	performance.Register(api, pool)
	selection.Register(api, pool)
	training.Register(api, pool)
	evaluation.Register(api, pool)
	reports.Register(api, pool)
	for _, register := range extra {
		register(api)
	}
	root.Handle("/api/v1/", identity.Routes(pool, registry, cfg.Secure, cfg.CookieName, api))
	root.HandleFunc("/api/", func(w http.ResponseWriter, r *http.Request) { httpx.Error(w, r, 404, "NOT_FOUND", "未找到接口") })
	root.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := pool.Ping(ctx); err != nil {
			httpx.Error(w, r, 503, "UNAVAILABLE", "数据库不可用")
			return
		}
		httpx.JSON(w, 200, map[string]string{"status": "ok"})
	})
	if cfg.WebDir != "" {
		ui, err := frontend(cfg)
		if err != nil {
			return nil, err
		}
		root.Handle("/", ui)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := httpx.RequestID(w)
		defer func() {
			if recover() != nil {
				slog.Error("request panic", "requestId", id)
				httpx.Error(w, r, 500, "INTERNAL", "请求处理失败")
			}
		}()
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "same-origin")
		w.Header().Set("X-Frame-Options", "DENY")
		w.Header().Set("Content-Security-Policy", "default-src 'self'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'self'")
		w.Header().Set("Cache-Control", "no-store")
		root.ServeHTTP(w, r)
	}), nil
}

func frontend(cfg Config) (http.Handler, error) {
	files := os.DirFS(cfg.WebDir)
	htmlBody, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, errors.New("web/dist/index.html not found, build the frontend or check ACM_WEB_DIR")
	}
	// Validate the actual hashed entry points before accepting connections.
	var hasScript bool
	for _, ref := range assetPath.FindAllSubmatch(htmlBody, -1) {
		filename := string(ref[1])
		asset, err := fs.Stat(files, filename)
		if err != nil || !asset.Mode().IsRegular() || asset.Size() == 0 {
			return nil, fmt.Errorf("frontend build is incomplete: missing %s", filename)
		}
		hasScript = hasScript || strings.HasSuffix(filename, ".js")
	}
	if !hasScript || !strings.Contains(string(htmlBody), "</head>") {
		return nil, errors.New("frontend build has no application entry, run make web")
	}
	// Keep the deployable Vue bundle identical across installations. Put
	// only public, HTML-escaped display information into the landing page.
	meta := `<meta name="acm-team" content="` + html.EscapeString(cfg.TeamName) + `"><meta name="acm-version" content="` + html.EscapeString(cfg.Version) + `">`
	page := strings.Replace(string(htmlBody), "</head>", meta+"</head>", 1)
	next := http.FileServerFS(files)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		// The public root contains only the production build. Never expose
		// repository files or enable directory browsing.
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" || name == "index.html" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			http.ServeContent(w, r, "index.html", time.Time{}, strings.NewReader(page))
			return
		}
		if name != "mark.svg" && !strings.HasPrefix(name, "assets/") {
			http.NotFound(w, r)
			return
		}
		if strings.Contains(name, "..") || strings.HasSuffix(name, "/") || strings.Contains(name, `\`) {
			http.NotFound(w, r)
			return
		}
		stat, err := files.Open(name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		info, err := stat.Stat()
		_ = stat.Close()
		if err != nil || !info.Mode().IsRegular() {
			http.NotFound(w, r)
			return
		}
		if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		next.ServeHTTP(w, r)
	}), nil
}
