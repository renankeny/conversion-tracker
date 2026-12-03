package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
)

const trayGTMCharLimit = 20000

// trayRuntimeConfig contém apenas o subconjunto enxuto de configurações usado
// pelo tracker da Tray, evitando que regras de página (page_rules) estourem o
// limite rígido de 20.000 caracteres de Variável JS do GTM.
type trayRuntimeConfig struct {
	ProductCurrency   string `json:"product_currency"`
	AutoFormScraping  bool   `json:"auto_form_scraping"`
	WhatsAppProtocol  bool   `json:"whatsapp_protocol"`
	WhatsAppLead      bool   `json:"whatsapp_lead"`
	WhatsAppLeadEvent string `json:"whatsapp_lead_event,omitempty"`
	TrayPixAsPending  bool   `json:"tray_pix_as_pending"`
}

// TrayLoader serve /api/v1/tray-loader.js (stub leve e cacheável).
func (h *TrackerHandler) TrayLoader(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		h.writeBrandWall(w, r)
		return
	}
	pixel := strings.TrimSpace(r.URL.Query().Get("pixel"))
	var buf bytes.Buffer
	err := h.trayLoaderTpl.Execute(&buf, map[string]any{
		"PixelName":   safeSlug(pixel),
		"APIURL":      resolveTrayAPIURL(r, h.fallbackAPIURL),
		"GeneratedAt": time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		http.Error(w, "tray-loader render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = w.Write(buf.Bytes())
}

// TrayTracker serve /api/v1/tray-tracker.js?pixel=<token|slug> com Redis cache e ETag.
func (h *TrackerHandler) TrayTracker(w http.ResponseWriter, r *http.Request) {
	h.serveTrayScript(w, r, "tray", h.trayTrackerTpl)
}

// TrayTrackerGTM serve /api/v1/tray-tracker-gtm.js?pixel=<token|slug> (minificado <= 20k chars).
func (h *TrackerHandler) TrayTrackerGTM(w http.ResponseWriter, r *http.Request) {
	h.serveTrayScript(w, r, "tray-gtm", h.trayTrackerGTMTpl)
}

func (h *TrackerHandler) serveTrayScript(w http.ResponseWriter, r *http.Request, variant string, tpl *template.Template) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		h.writeBrandWall(w, r)
		return
	}
	pixelName := strings.TrimSpace(r.URL.Query().Get("pixel"))
	if pixelName == "" {
		http.Error(w, "pixel param required", http.StatusBadRequest)
		return
	}

	apiURL := resolveTrayAPIURL(r, h.fallbackAPIURL)
	pixOverride := parseOptionalBool(r.URL.Query().Get("pix_pending"))
	pc := h.getPixelCache()
	if pixOverride == nil && pc != nil {
		if cached, ok := pc.GetScriptVariant(r.Context(), variant, pixelName, apiURL); ok {
			writeTrackerResponse(w, r, cached.Body, cached.ETag)
			return
		}
	}

	pixel, err := h.pixels.FindByNameOrToken(r.Context(), pixelName)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			http.Error(w, "unknown pixel", http.StatusNotFound)
			return
		}
		slog.Error("tray tracker find pixel", "err", err, "pixel_name", pixelName)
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

	rendered, err := h.renderTrayTemplate(tpl, pixel, apiURL, pixOverride)
	if err != nil {
		slog.Error("tray tracker render", "err", err, "pixel_name", pixel.Name, "variant", variant)
		http.Error(w, "tray render error", http.StatusInternalServerError)
		return
	}

	if pixOverride == nil && pc != nil {
		script := pc.SetScriptVariant(r.Context(), variant, rendered, apiURL, pixel.Name, pixel.PublicToken)
		writeTrackerResponse(w, r, script.Body, script.ETag)
		return
	}
	writeTrackerResponse(w, r, rendered, "")
}

func (h *TrackerHandler) renderTrayTemplate(tpl *template.Template, pixel *domain.Pixel, apiURL string, pixOverride *bool) (string, error) {
	pixPending := pixel.TrackerConfig.TrayPixPending()
	if pixOverride != nil {
		pixPending = *pixOverride
	}
	currency := strings.TrimSpace(pixel.TrackerConfig.ProductCurrency)
	if currency == "" {
		currency = "BRL"
	}
	cfg := trayRuntimeConfig{
		ProductCurrency:   currency,
		AutoFormScraping:  pixel.TrackerConfig.AutoFormScraping,
		WhatsAppProtocol:  pixel.TrackerConfig.WhatsAppProtocol,
		WhatsAppLead:      pixel.TrackerConfig.WhatsAppLead,
		WhatsAppLeadEvent: strings.TrimSpace(pixel.TrackerConfig.WhatsAppLeadEvent),
		TrayPixAsPending:  pixPending,
	}
	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}

	metaInit := strings.TrimSpace(pixel.TrackerConfig.MetaInitPixelID)
	if metaInit == "" && len(pixel.PixelIDs) > 0 {
		metaInit = strings.TrimSpace(pixel.PixelIDs[0])
	}
	metaIDs := uniqueNonEmptyStrings(append([]string{metaInit}, pixel.PixelIDs...))
	ttIDs := uniqueNonEmptyStrings(pixel.TikTokPixelIDs)

	pixelNameJSON, _ := json.Marshal(pixel.Name)
	metaIDsJSON, _ := json.Marshal(metaIDs)
	ttIDsJSON, _ := json.Marshal(ttIDs)
	ga4JSON, _ := json.Marshal(strings.TrimSpace(pixel.GA4MeasurementID))
	apiURLJSON, _ := json.Marshal(apiURL)

	genAt := pixel.UpdatedAt.UTC().Format(time.RFC3339)
	if pixel.UpdatedAt.IsZero() {
		genAt = "v2.1"
	}

	var buf bytes.Buffer
	err = tpl.Execute(&buf, map[string]any{
		"PixelName":            safeSlug(pixel.Name),
		"PixelNameJSON":        string(pixelNameJSON),
		"TrayConfigJSON":       string(cfgJSON),
		"MetaPixelIDsJSON":     string(metaIDsJSON),
		"TiktokPixelIDsJSON":   string(ttIDsJSON),
		"GA4MeasurementIDJSON": string(ga4JSON),
		"APIURLJSON":           string(apiURLJSON),
		"GeneratedAt":          genAt,
	})
	if err != nil {
		return "", err
	}
	return buf.String(), nil
}

// resolveTrayAPIURL garante a URL pública da plataforma (sem CNAME customizado),
// priorizando o Host público da requisição quando não for localhost/IP local.
func resolveTrayAPIURL(r *http.Request, fallbackAPIURL string) string {
	fb := strings.TrimRight(strings.TrimSpace(fallbackAPIURL), "/")
	if r != nil {
		host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
		if idx := strings.Index(host, ","); idx > -1 {
			host = strings.TrimSpace(host[:idx])
		}
		if host == "" {
			host = strings.TrimSpace(r.Host)
		}
		if host != "" && !isLocalHost(host) {
			scheme := "https"
			if proto := strings.TrimSpace(r.Header.Get("X-Forwarded-Proto")); proto != "" {
				if idx := strings.Index(proto, ","); idx > -1 {
					proto = strings.TrimSpace(proto[:idx])
				}
				if strings.EqualFold(proto, "http") || strings.EqualFold(proto, "https") {
					scheme = strings.ToLower(proto)
				}
			} else if r.TLS == nil {
				scheme = "http"
			}
			return scheme + "://" + host + "/api/v1"
		}
	}
	if fb != "" {
		if strings.HasSuffix(fb, "/api/v1") {
			return fb
		}
		return fb + "/api/v1"
	}
	return "http://localhost:8080/api/v1"
}

func isLocalHost(host string) bool {
	h := host
	if parsed, _, err := net.SplitHostPort(host); err == nil {
		h = parsed
	}
	h = strings.ToLower(strings.Trim(strings.TrimSpace(h), "[]"))
	if h == "" || h == "localhost" || strings.HasSuffix(h, ".local") || h == "api" || h == "backend" {
		return true
	}
	if ip := net.ParseIP(h); ip != nil && (ip.IsLoopback() || ip.IsPrivate()) {
		return true
	}
	return false
}

func parseOptionalBool(raw string) *bool {
	s := strings.ToLower(strings.TrimSpace(raw))
	if s == "" {
		return nil
	}
	b, err := strconv.ParseBool(s)
	if err != nil {
		return nil
	}
	return &b
}
