// Package handlers: endpoints públicos de scripts (/loader.js, /tracker.js e Tray).
package handlers

import (
	"bytes"
	"embed"
	"encoding/json"
	"errors"
	"html"
	"log/slog"
	"net/http"
	"strings"
	"text/template"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/cache"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
)

//go:embed assets/loader.js.tmpl assets/tracker.js.tmpl assets/tray-loader.js.tmpl assets/tray-tracker.js.tmpl assets/tray-tracker-gtm.js.tmpl assets/nuvemshop-loader.js.tmpl assets/nuvemshop-tracker.js.tmpl assets/shopify-pixel.js.tmpl
var assetsFS embed.FS

// TrackerHandler serve /loader.js, /tracker.js e scripts de e-commerce (Tray, Nuvemshop e Shopify).
type TrackerHandler struct {
	pixels            *repo.PixelRepo
	branding          *repo.BrandingRepo
	pixelCache        *cache.PixelCache
	accessGuard       *cache.AccessGuard
	loaderTpl         *template.Template
	trackerTpl        *template.Template
	trayLoaderTpl     *template.Template
	trayTrackerTpl    *template.Template
	trayTrackerGTMTpl *template.Template
	nuvemLoaderTpl    *template.Template
	nuvemTrackerTpl   *template.Template
	shopifyPixelTpl   *template.Template
	fallbackAPIURL    string
}

func NewTracker(p *repo.PixelRepo, fallbackAPIURL string) (*TrackerHandler, error) {
	h := &TrackerHandler{pixels: p, fallbackAPIURL: fallbackAPIURL}
	if p != nil {
		h.pixelCache = p.PixelCache()
	}
	specs := []struct {
		dst  **template.Template
		path string
	}{
		{&h.loaderTpl, "assets/loader.js.tmpl"}, {&h.trackerTpl, "assets/tracker.js.tmpl"},
		{&h.trayLoaderTpl, "assets/tray-loader.js.tmpl"}, {&h.trayTrackerTpl, "assets/tray-tracker.js.tmpl"},
		{&h.trayTrackerGTMTpl, "assets/tray-tracker-gtm.js.tmpl"}, {&h.nuvemLoaderTpl, "assets/nuvemshop-loader.js.tmpl"},
		{&h.nuvemTrackerTpl, "assets/nuvemshop-tracker.js.tmpl"}, {&h.shopifyPixelTpl, "assets/shopify-pixel.js.tmpl"},
	}
	for _, s := range specs {
		tpl, err := template.ParseFS(assetsFS, s.path)
		if err != nil {
			return nil, err
		}
		*s.dst = tpl
	}
	return h, nil
}

func (h *TrackerHandler) SetBranding(b *repo.BrandingRepo)       { h.branding = b }
func (h *TrackerHandler) SetPixelCache(pc *cache.PixelCache)     { h.pixelCache = pc }
func (h *TrackerHandler) SetAccessGuard(g *cache.AccessGuard)    { h.accessGuard = g }

// Loader serve /api/v1/loader.js. Cache: 1h (estático).
func (h *TrackerHandler) Loader(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		h.writeBrandWall(w, r)
		return
	}
	pixel := r.URL.Query().Get("pixel")
	var buf bytes.Buffer
	err := h.loaderTpl.Execute(&buf, map[string]any{
		"PixelName":   safeSlug(pixel),
		"APIURL":      h.fallbackAPIURL,
		"GeneratedAt": time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		http.Error(w, "loader render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = w.Write(buf.Bytes())
}

// Tracker serve /api/v1/tracker.js?pixel=<slug>. Renderiza o template com a
// config persistida pra esse pixel. Cache curto (60s) pra refletir mudanças
// do painel rapidamente.
func (h *TrackerHandler) Tracker(w http.ResponseWriter, r *http.Request) {
	pixelName := strings.TrimSpace(r.URL.Query().Get("pixel"))
	if pixelName == "" {
		http.Error(w, "pixel param required", http.StatusBadRequest)
		return
	}

	pc := h.getPixelCache()
	if cached, ok := pc.GetTrackerScript(r.Context(), pixelName); ok {
		writeTrackerResponse(w, r, cached.Body, cached.ETag)
		return
	}

	pixel, err := h.pixels.FindByNameOrToken(r.Context(), pixelName)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			http.Error(w, "unknown pixel", http.StatusNotFound)
			return
		}
		slog.Error("tracker find pixel", "err", err, "pixel_name", pixelName)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	if !pixel.Enabled {
		http.Error(w, "pixel disabled", http.StatusForbidden)
		return
	}
	if h.accessGuard != nil && !h.accessGuard.IsAccountEnabled(r.Context(), pixel.AccountID) {
		http.Error(w, "account paused", http.StatusForbidden)
		return
	}

	configJSON, err := json.Marshal(pixel.TrackerConfig)
	if err != nil {
		slog.Error("tracker marshal config", "err", err, "pixel_name", pixelName)
		http.Error(w, "internal error", http.StatusInternalServerError)
		return
	}
	pixelNameJSON, _ := json.Marshal(pixel.Name)

	metaInitID := strings.TrimSpace(pixel.TrackerConfig.MetaInitPixelID)
	if metaInitID == "" && len(pixel.PixelIDs) > 0 {
		metaInitID = strings.TrimSpace(pixel.PixelIDs[0])
	}
	metaInitIDJSON, _ := json.Marshal(metaInitID)
	metaPixelIDs := uniqueNonEmptyStrings(append([]string{metaInitID}, pixel.PixelIDs...))
	metaPixelIDsJSON, _ := json.Marshal(metaPixelIDs)

	tiktokInitID := ""
	if len(pixel.TikTokPixelIDs) > 0 {
		tiktokInitID = strings.TrimSpace(pixel.TikTokPixelIDs[0])
	}
	tiktokInitIDJSON, _ := json.Marshal(tiktokInitID)
	tiktokPixelIDs := uniqueNonEmptyStrings(pixel.TikTokPixelIDs)
	tiktokPixelIDsJSON, _ := json.Marshal(tiktokPixelIDs)
	apiURLJSON, _ := json.Marshal(h.fallbackAPIURL)
	ga4MeasurementIDJSON, _ := json.Marshal(pixel.GA4MeasurementID)

	genAt := pixel.UpdatedAt.UTC().Format(time.RFC3339)
	if pixel.UpdatedAt.IsZero() {
		genAt = "v2"
	}

	var buf bytes.Buffer
	err = h.trackerTpl.Execute(&buf, map[string]any{
		"PixelName":             safeSlug(pixel.Name),
		"PixelNameJSON":         string(pixelNameJSON),
		"ConfigJSON":            string(configJSON),
		"MetaInitPixelIDJSON":   string(metaInitIDJSON),
		"MetaPixelIDsJSON":      string(metaPixelIDsJSON),
		"TiktokInitPixelIDJSON": string(tiktokInitIDJSON),
		"TiktokPixelIDsJSON":    string(tiktokPixelIDsJSON),
		"GA4MeasurementIDJSON":  string(ga4MeasurementIDJSON),
		"APIURLJSON":            string(apiURLJSON),
		"APIURL":                h.fallbackAPIURL,
		"GeneratedAt":           genAt,
	})
	if err != nil {
		slog.Error("tracker render", "err", err, "pixel_name", pixelName)
		http.Error(w, "tracker render error", http.StatusInternalServerError)
		return
	}

	script := pc.SetTrackerScript(r.Context(), buf.String(), pixel.Name, pixel.PublicToken)
	writeTrackerResponse(w, r, script.Body, script.ETag)
}

func (h *TrackerHandler) brandName(r *http.Request) string {
	if h.branding != nil {
		if b, err := h.branding.Get(r.Context()); err == nil && strings.TrimSpace(b.PlatformName) != "" {
			return strings.TrimSpace(b.PlatformName)
		}
	}
	return "Conversion Tracker"
}

func (h *TrackerHandler) writeBrandWall(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	_, _ = w.Write([]byte(`<!doctype html><html><head><meta charset="utf-8"><style>*{margin:0;padding:0}html,body{background:#000;height:100%;display:flex;align-items:center;justify-content:center}p{color:#fff;font-family:monospace;font-size:1rem}</style></head><body><p>` + html.EscapeString(h.brandName(r)) + `</p></body></html>`))
}

func (h *TrackerHandler) getPixelCache() *cache.PixelCache {
	if h.pixelCache != nil {
		return h.pixelCache
	}
	if h.pixels != nil {
		return h.pixels.PixelCache()
	}
	return nil
}

func writeTrackerResponse(w http.ResponseWriter, r *http.Request, body, etag string) {
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=0, must-revalidate")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	if etag != "" {
		w.Header().Set("ETag", etag)
		if inm := strings.TrimSpace(r.Header.Get("If-None-Match")); inm != "" && inm == etag {
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}
	_, _ = w.Write([]byte(body))
}

// safeSlug evita injetar caracteres estranhos no comentário do loader.
// Strip simples de tudo fora de [a-zA-Z0-9_-].
func safeSlug(s string) string {
	out := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			out = append(out, c)
		}
	}
	return string(out)
}

func uniqueNonEmptyStrings(in []string) []string {
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}
