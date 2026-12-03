package handlers

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"text/template"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
)

type nuvemshopRuntimeConfig struct {
	ProductCurrency       string `json:"product_currency"`
	AutoFormScraping      bool   `json:"auto_form_scraping"`
	WhatsAppProtocol      bool   `json:"whatsapp_protocol"`
	WhatsAppLead          bool   `json:"whatsapp_lead"`
	WhatsAppLeadEvent     string `json:"whatsapp_lead_event,omitempty"`
	NuvemshopPixAsPending bool   `json:"nuvemshop_pix_as_pending"`
}

// NuvemshopLoader serve /api/v1/nuvemshop-loader.js (stub leve e cacheável).
func (h *TrackerHandler) NuvemshopLoader(w http.ResponseWriter, r *http.Request) {
	if strings.Contains(r.Header.Get("Accept"), "text/html") {
		h.writeBrandWall(w, r)
		return
	}
	pixel := strings.TrimSpace(r.URL.Query().Get("pixel"))
	var buf bytes.Buffer
	err := h.nuvemLoaderTpl.Execute(&buf, map[string]any{
		"PixelName":   safeSlug(pixel),
		"APIURL":      resolveTrayAPIURL(r, h.fallbackAPIURL),
		"GeneratedAt": time.Now().UTC().Format(time.RFC3339),
	})
	if err != nil {
		http.Error(w, "nuvemshop-loader render error", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/javascript; charset=utf-8")
	w.Header().Set("Cache-Control", "public, max-age=3600")
	w.Header().Set("Access-Control-Allow-Origin", "*")
	_, _ = w.Write(buf.Bytes())
}

// NuvemshopTracker serve /api/v1/nuvemshop-tracker.js?pixel=<token|slug> com Redis cache e ETag.
func (h *TrackerHandler) NuvemshopTracker(w http.ResponseWriter, r *http.Request) {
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
		if cached, ok := pc.GetScriptVariant(r.Context(), "nuvemshop", pixelName, apiURL); ok {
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
		slog.Error("nuvemshop tracker find pixel", "err", err, "pixel_name", pixelName)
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

	rendered, err := h.renderNuvemshopTemplate(h.nuvemTrackerTpl, pixel, apiURL, pixOverride)
	if err != nil {
		slog.Error("nuvemshop tracker render", "err", err, "pixel_name", pixel.Name)
		http.Error(w, "nuvemshop render error", http.StatusInternalServerError)
		return
	}

	if pixOverride == nil && pc != nil {
		script := pc.SetScriptVariant(r.Context(), "nuvemshop", rendered, apiURL, pixel.Name, pixel.PublicToken)
		writeTrackerResponse(w, r, script.Body, script.ETag)
		return
	}
	writeTrackerResponse(w, r, rendered, "")
}

func (h *TrackerHandler) renderNuvemshopTemplate(tpl *template.Template, pixel *domain.Pixel, apiURL string, pixOverride *bool) (string, error) {
	pixPending := pixel.TrackerConfig.NuvemshopPixPending()
	if pixOverride != nil {
		pixPending = *pixOverride
	}
	currency := strings.TrimSpace(pixel.TrackerConfig.ProductCurrency)
	if currency == "" {
		currency = "BRL"
	}
	cfg := nuvemshopRuntimeConfig{
		ProductCurrency:       currency,
		AutoFormScraping:      pixel.TrackerConfig.AutoFormScraping,
		WhatsAppProtocol:      pixel.TrackerConfig.WhatsAppProtocol,
		WhatsAppLead:          pixel.TrackerConfig.WhatsAppLead,
		WhatsAppLeadEvent:     strings.TrimSpace(pixel.TrackerConfig.WhatsAppLeadEvent),
		NuvemshopPixAsPending: pixPending,
	}
	cfgJSON, err := json.Marshal(cfg)
	if err != nil {
		return "", err
	}

	metaInit := strings.TrimSpace(pixel.TrackerConfig.MetaInitPixelID)
	if metaInit == "" && len(pixel.PixelIDs) > 0 {
		metaInit = strings.TrimSpace(pixel.PixelIDs[0])
	}
	pixelNameJSON, _ := json.Marshal(pixel.Name)
	metaIDsJSON, _ := json.Marshal(uniqueNonEmptyStrings(append([]string{metaInit}, pixel.PixelIDs...)))
	ttIDsJSON, _ := json.Marshal(uniqueNonEmptyStrings(pixel.TikTokPixelIDs))
	ga4JSON, _ := json.Marshal(strings.TrimSpace(pixel.GA4MeasurementID))
	apiURLJSON, _ := json.Marshal(apiURL)
	genAt := "v1.0"
	if !pixel.UpdatedAt.IsZero() {
		genAt = pixel.UpdatedAt.UTC().Format(time.RFC3339)
	}

	var buf bytes.Buffer
	if err := tpl.Execute(&buf, map[string]any{
		"PixelName":            safeSlug(pixel.Name),
		"PixelNameJSON":        string(pixelNameJSON),
		"NuvemshopConfigJSON":  string(cfgJSON),
		"MetaPixelIDsJSON":     string(metaIDsJSON),
		"TiktokPixelIDsJSON":   string(ttIDsJSON),
		"GA4MeasurementIDJSON": string(ga4JSON),
		"APIURLJSON":           string(apiURLJSON),
		"GeneratedAt":          genAt,
	}); err != nil {
		return "", err
	}
	return buf.String(), nil
}

// AdminNuvemshopScript devolve o snippet HTML único (All Pages) autenticado no painel.
func (h *TrackerHandler) AdminNuvemshopScript(w http.ResponseWriter, r *http.Request) {
	pixel, ok := h.resolveAdminTrayPixel(w, r)
	if !ok {
		return
	}
	apiURL := resolveTrayAPIURL(r, h.fallbackAPIURL)
	pixPending := pixel.TrackerConfig.NuvemshopPixPending()
	if pixOverride := parseOptionalBool(r.URL.Query().Get("pix_pending")); pixOverride != nil {
		pixPending = *pixOverride
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"pixel_id":       pixel.ID,
		"pixel_name":     pixel.Name,
		"public_token":   pixel.PublicToken,
		"loader_snippet": buildNuvemshopLoaderSnippet(apiURL, pixel, h.brandName(r)),
		"api_url":        apiURL,
		"pix_as_pending": pixPending,
	})
}

// AdminNuvemshopGTMTemplate gera container JSON (exportFormatVersion 2) com 1 Tag HTML em All Pages.
func (h *TrackerHandler) AdminNuvemshopGTMTemplate(w http.ResponseWriter, r *http.Request) {
	pixel, ok := h.resolveAdminTrayPixel(w, r)
	if !ok {
		return
	}
	apiURL, brand := resolveTrayAPIURL(r, h.fallbackAPIURL), h.brandName(r)
	container := buildNuvemshopGTMContainer(brand, pixel.Name, buildNuvemshopLoaderSnippet(apiURL, pixel, brand))
	raw, err := json.MarshalIndent(container, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao serializar container GTM")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="gtm-nuvemshop-%s.json"`, safeSlug(pixel.Name)))
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func buildNuvemshopLoaderSnippet(apiURL string, pixel *domain.Pixel, brand string) string {
	origin := strings.TrimSuffix(strings.TrimRight(apiURL, "/"), "/api/v1")
	id := strings.TrimSpace(pixel.PublicToken)
	if id == "" {
		id = pixel.Name
	}
	return fmt.Sprintf("<!-- %s Nuvemshop: %s -->\n<script async src=\"%s/api/v1/nuvemshop-loader.js?pixel=%s\"></script>", brand, pixel.Name, origin, url.QueryEscape(id))
}

func buildNuvemshopGTMContainer(brand, pixelName, loaderSnippet string) map[string]any {
	nowStr := time.Now().UTC().Format("2006-01-02 15:04:05")
	fp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	return map[string]any{
		"exportFormatVersion": 2,
		"exportTime":          nowStr,
		"containerVersion": map[string]any{
			"name": fmt.Sprintf("%s - Nuvemshop (%s)", brand, pixelName),
			"container": map[string]any{
				"name":         fmt.Sprintf("%s Nuvemshop - %s", brand, pixelName),
				"usageContext": []string{"WEB"},
			},
			"tag": []map[string]any{
				{
					"tagId": "1",
					"name":  fmt.Sprintf("%s - Nuvemshop (Vitrine e Checkout)", brand),
					"type":  "html",
					"parameter": []map[string]any{
						{"type": "TEMPLATE", "key": "html", "value": loaderSnippet},
						{"type": "BOOLEAN", "key": "supportDocumentWrite", "value": "false"},
					},
					"firingTriggerId": []string{"2147479553"},
					"tagFiringOption": "ONCE_PER_EVENT",
					"fingerprint":     fp,
				},
			},
			"fingerprint": fp,
		},
	}
}
