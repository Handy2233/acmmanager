package httpapi

import (
	"context"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"time"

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

// Handler serves one origin for the Vue build and API. Background jobs use
// the same domain packages but run outside the request's lifetime.
func Handler(pool *pgxpool.Pool, registry *platform.Registry, webDir string, secure bool, extra ...Routes) http.Handler {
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
	root.Handle("/api/v1/", identity.Routes(pool, registry, secure, api))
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
	if webDir != "" {
		root.Handle("/", frontend(webDir))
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
	})
}

func frontend(dir string) http.Handler {
	files := os.DirFS(dir)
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
		if name == "" {
			name = "index.html"
		}
		if name != "index.html" && name != "mark.svg" && !strings.HasPrefix(name, "assets/") {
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
	})
}
