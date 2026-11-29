package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
)

// AdminTrayScript devolve o snippet da Etapa 1 (loader externo) e o código
// minificado da Etapa 2 (Variável JS GTM <= 20k chars) autenticados no painel.
func (h *TrackerHandler) AdminTrayScript(w http.ResponseWriter, r *http.Request) {
	pixel, ok := h.resolveAdminTrayPixel(w, r)
	if !ok {
		return
	}
	apiURL := resolveTrayAPIURL(r, h.fallbackAPIURL)
	pixOverride := parseOptionalBool(r.URL.Query().Get("pix_pending"))
	gtmScript, err := h.renderTrayTemplate(h.trayTrackerGTMTpl, pixel, apiURL, pixOverride)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao gerar script Tray")
		return
	}
	pixPending := pixel.TrackerConfig.TrayPixPending()
	if pixOverride != nil {
		pixPending = *pixOverride
	}
	brand := h.brandName(r)
	loaderSnippet := buildTrayLoaderSnippet(apiURL, pixel, brand)

	writeJSON(w, http.StatusOK, map[string]any{
		"pixel_id":       pixel.ID,
		"pixel_name":     pixel.Name,
		"public_token":   pixel.PublicToken,
		"loader_snippet": loaderSnippet,
		"gtm_script":     gtmScript,
		"gtm_char_count": len(gtmScript),
		"gtm_char_limit": trayGTMCharLimit,
		"api_url":        apiURL,
		"pix_as_pending": pixPending,
	})
}

// AdminTrayGTMTemplate gera um container JSON (exportFormatVersion 2) pronto
// para "Importar Contêiner → Mesclar" no Google Tag Manager do cliente.
func (h *TrackerHandler) AdminTrayGTMTemplate(w http.ResponseWriter, r *http.Request) {
	pixel, ok := h.resolveAdminTrayPixel(w, r)
	if !ok {
		return
	}
	apiURL := resolveTrayAPIURL(r, h.fallbackAPIURL)
	pixOverride := parseOptionalBool(r.URL.Query().Get("pix_pending"))
	gtmScript, err := h.renderTrayTemplate(h.trayTrackerGTMTpl, pixel, apiURL, pixOverride)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao gerar template GTM")
		return
	}
	brand := h.brandName(r)
	loaderSnippet := buildTrayLoaderSnippet(apiURL, pixel, brand)
	container := buildTrayGTMContainer(brand, pixel.Name, loaderSnippet, gtmScript)

	raw, err := json.MarshalIndent(container, "", "  ")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao serializar container GTM")
		return
	}
	filename := fmt.Sprintf("gtm-tray-%s.json", safeSlug(pixel.Name))
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Content-Disposition", `attachment; filename="`+filename+`"`)
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(raw)
}

func (h *TrackerHandler) resolveAdminTrayPixel(w http.ResponseWriter, r *http.Request) (*domain.Pixel, bool) {
	raw := strings.TrimSpace(r.URL.Query().Get("pixel"))
	if raw == "" {
		writeError(w, http.StatusBadRequest, "parâmetro pixel obrigatório")
		return nil, false
	}

	var (
		pixel *domain.Pixel
		err   error
	)
	if id, pErr := strconv.ParseInt(raw, 10, 64); pErr == nil && id > 0 {
		pixel, err = h.pixels.FindByID(r.Context(), id)
	} else {
		pixel, err = h.pixels.FindByNameOrToken(r.Context(), raw)
	}
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			writeError(w, http.StatusNotFound, "pixel não encontrado")
			return nil, false
		}
		writeError(w, http.StatusInternalServerError, "erro ao carregar pixel")
		return nil, false
	}

	scope := TenantFromContext(r.Context())
	if !scope.IsOwner && pixel.AccountID != scope.AccountID {
		writeError(w, http.StatusForbidden, "sem acesso a este pixel")
		return nil, false
	}
	return pixel, true
}

func buildTrayLoaderSnippet(apiURL string, pixel *domain.Pixel, brand string) string {
	origin := strings.TrimSuffix(strings.TrimRight(apiURL, "/"), "/api/v1")
	identifier := pixel.PublicToken
	if strings.TrimSpace(identifier) == "" {
		identifier = pixel.Name
	}
	return fmt.Sprintf(
		"<!-- %s Tray: %s -->\n<script async src=\"%s/api/v1/tray-loader.js?pixel=%s\"></script>",
		brand,
		pixel.Name,
		origin,
		url.QueryEscape(identifier),
	)
}

func buildTrayGTMContainer(brand, pixelName, loaderSnippet, gtmScript string) map[string]any {
	nowStr := time.Now().UTC().Format("2006-01-02 15:04:05")
	fp := strconv.FormatInt(time.Now().UnixMilli(), 10)
	return map[string]any{
		"exportFormatVersion": 2,
		"exportTime":          nowStr,
		"containerVersion": map[string]any{
			"name": fmt.Sprintf("%s - Tray (%s)", brand, pixelName),
			"container": map[string]any{
				"name":         fmt.Sprintf("%s Tray - %s", brand, pixelName),
				"usageContext": []string{"WEB"},
			},
			"tag": []map[string]any{
				{
					"tagId": "1",
					"name":  fmt.Sprintf("%s - Tray Vitrine (HTML)", brand),
					"type":  "html",
					"parameter": []map[string]any{
						{"type": "TEMPLATE", "key": "html", "value": loaderSnippet},
						{"type": "BOOLEAN", "key": "supportDocumentWrite", "value": "false"},
					},
					"firingTriggerId": []string{"2147479553"},
					"tagFiringOption": "ONCE_PER_EVENT",
					"fingerprint":     fp,
				},
				{
					"tagId": "2",
					"name":  fmt.Sprintf("%s - Tray EasyCheckout", brand),
					"type":  "gaawe",
					"parameter": []map[string]any{
						{"type": "BOOLEAN", "key": "sendEcommerceData", "value": "false"},
						{
							"type": "LIST",
							"key":  "eventSettingsTable",
							"list": []map[string]any{
								{
									"type": "MAP",
									"map": []map[string]any{
										{"type": "TEMPLATE", "key": "parameter", "value": "trk_tray_init"},
										{"type": "TEMPLATE", "key": "parameterValue", "value": "{{tray}}"},
									},
								},
							},
						},
						{"type": "TEMPLATE", "key": "eventName", "value": "trk_tray_init"},
						{"type": "TEMPLATE", "key": "measurementIdOverride", "value": "G-0000000000"},
					},
					"firingTriggerId": []string{"1"},
					"tagFiringOption": "ONCE_PER_EVENT",
					"fingerprint":     fp,
				},
			},
			"trigger": []map[string]any{
				{
					"triggerId": "1",
					"name":      fmt.Sprintf("%s - Tray EasyCheckout", brand),
					"type":      "PAGEVIEW",
					"filter": []map[string]any{
						{
							"type": "MATCH_REGEX",
							"parameter": []map[string]any{
								{"type": "TEMPLATE", "key": "arg0", "value": "{{Page URL}}"},
								{"type": "TEMPLATE", "key": "arg1", "value": "checkout|commercesuite"},
							},
						},
					},
					"fingerprint": fp,
				},
			},
			"variable": []map[string]any{
				{
					"variableId": "1",
					"name":       "tray",
					"type":       "jsm",
					"parameter": []map[string]any{
						{"type": "TEMPLATE", "key": "javascript", "value": gtmScript},
					},
					"fingerprint": fp,
				},
			},
			"builtInVariable": []map[string]any{
				{"type": "PAGE_URL", "name": "Page URL"},
			},
			"fingerprint": fp,
		},
	}
}
