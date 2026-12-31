package httpapi

import (
	"bytes"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"net/http"
	"os"
	"path"
	"regexp"
	"strings"
	"time"
)

var assetPath = regexp.MustCompile(`(?:src|href)=["']/((?:assets/[^"'?]+|mark\.svg))["']`)
var extensionZip = regexp.MustCompile(`^assets/acm-luogu-[0-9]+(\.[0-9]+){1,3}\.zip$`)

func frontend(cfg Config) (http.Handler, error) {
	files := os.DirFS(cfg.WebDir)
	htmlBody, err := fs.ReadFile(files, "index.html")
	if err != nil {
		return nil, errors.New("web/dist/index.html not found, build the frontend or check ACM_WEB_DIR")
	}
	// One process serves one coherent build. The Vite output is small and
	// immutable. Retain the index and its entire bundle together so rebuilding
	// web/dist never leaves this process pointing at missing hashed chunks.
	assets := map[string][]byte{}
	const limit = 64 << 20
	remaining := int64(limit)
	load := func(name string) error {
		info, err := fs.Stat(files, name)
		if err != nil || !info.Mode().IsRegular() || info.Size() <= 0 || info.Size() > remaining {
			return fmt.Errorf("missing or invalid frontend asset %s (64 MiB total limit)", name)
		}
		data, err := fs.ReadFile(files, name)
		if err != nil {
			return fmt.Errorf("cannot read frontend asset %s", name)
		}
		remaining -= int64(len(data))
		assets[name] = data
		return nil
	}
	if err := fs.WalkDir(files, "assets", func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			return errors.New("cannot read web assets directory")
		}
		if entry.IsDir() || !entry.Type().IsRegular() {
			return nil
		}
		switch path.Ext(name) {
		case ".js", ".css", ".woff2", ".woff", ".svg", ".png", ".webp", ".jpg", ".ico":
			return load(name)
		case ".zip":
			if extensionZip.MatchString(name) {
				return load(name)
			}
		}
		return nil
	}); err != nil {
		return nil, err
	}

	var hasScript bool
	for _, ref := range assetPath.FindAllSubmatch(htmlBody, -1) {
		name := string(ref[1])
		if name == "mark.svg" {
			if err := load(name); err != nil {
				return nil, err
			}
		}
		if assets[name] == nil {
			return nil, fmt.Errorf("frontend build is incomplete: missing %s", name)
		}
		hasScript = hasScript || strings.HasSuffix(name, ".js")
	}
	if !hasScript || !strings.Contains(string(htmlBody), "</head>") {
		return nil, errors.New("frontend build has no application entry, run make web")
	}
	meta := `<meta name="acm-team" content="` + html.EscapeString(cfg.TeamName) + `"><meta name="acm-version" content="` + html.EscapeString(cfg.Version) + `">`
	assets["index.html"] = []byte(strings.Replace(string(htmlBody), "</head>", meta+"</head>", 1))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		name := strings.TrimPrefix(r.URL.Path, "/")
		if name == "" {
			name = "index.html"
		}
		data, ok := assets[name]
		if !ok {
			http.NotFound(w, r)
			return
		}
		if extensionZip.MatchString(name) {
			w.Header().Set("Content-Type", "application/zip")
			w.Header().Set("Content-Disposition", `attachment; filename="`+path.Base(name)+`"`)
		} else if strings.HasPrefix(name, "assets/") {
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		http.ServeContent(w, r, name, time.Time{}, bytes.NewReader(data))
	}), nil
}
