package httpapi

import (
	"encoding/json"
	"net/http"

	"acmmanager/server/internal/platform"
)

// RegisterPlatforms mounts the catalog on the application's authenticated mux.
func RegisterPlatforms(mux *http.ServeMux, registry *platform.Registry) {
	mux.HandleFunc("GET /api/v1/platforms", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(registry.List())
	})
}
