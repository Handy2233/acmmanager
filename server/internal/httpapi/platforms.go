package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"acmmanager/server/internal/httpx"
	"acmmanager/server/internal/platform"
)

// RegisterPlatforms mounts the catalog on the application's authenticated mux.
func RegisterPlatforms(mux *http.ServeMux, registry *platform.Registry) {
	mux.HandleFunc("GET /api/v1/platforms", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		_ = json.NewEncoder(w).Encode(registry.List())
	})
	mux.HandleFunc("GET /api/v1/platforms/{platform}/contests/{externalKey}", httpx.RequireCoach(func(w http.ResponseWriter, r *http.Request) {
		code, key := r.PathValue("platform"), r.PathValue("externalKey")
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		info, err := registry.ContestInfo(ctx, code, key)
		if err != nil {
			var upstream interface{ SyncFailure() (string, bool) }
			switch {
			case errors.Is(err, platform.ErrUnknown), errors.Is(err, platform.ErrUnsupported):
				httpx.Error(w, r, 422, "CAPABILITY_UNSUPPORTED", "当前平台未启用远程比赛信息")
			case errors.As(err, &upstream):
				msg, _ := upstream.SyncFailure()
				httpx.Error(w, r, 502, "SOURCE_ERROR", msg)
			default:
				httpx.Error(w, r, 502, "SOURCE_ERROR", "比赛信息暂不可用，请手工填写或稍后重试")
			}
			return
		}
		if info.Title == "" || info.StartsAt.IsZero() || !info.EndsAt.After(info.StartsAt) {
			httpx.Error(w, r, 502, "INCOMPLETE_SOURCE", "来源未提供完整赛程，请核实后手动建赛")
			return
		}
		problems := make([]map[string]string, 0, len(info.Problems))
		for _, p := range info.Problems {
			problems = append(problems, map[string]string{"platform": code, "label": p.Label, "name": p.Name, "externalKey": p.ExternalKey})
		}
		httpx.JSON(w, 200, map[string]any{
			"title": info.Title, "platform": code, "externalKey": key, "kind": "official",
			"ruleset": info.Ruleset, "startsAt": info.StartsAt, "endsAt": info.EndsAt,
			"problems": problems, "finished": info.Final, "rankCount": info.RankCount,
			"limited": info.Limited, "notice": info.Notice,
		})
	}))
}
