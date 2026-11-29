package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

type shopifyRuntimeConfig struct {
	ProductCurrency     string `json:"product_currency"`
	ShopifyPixAsPending bool   `json:"shopify_pix_as_pending"`
}

// AdminShopifyScript devolve o código do Custom Pixel (Eventos do cliente)
// e a URL do webhook nativo da Shopify autenticados no painel.
func (h *TrackerHandler) AdminShopifyScript(w http.ResponseWriter, r *http.Request) {
	pixel, ok := h.resolveAdminTrayPixel(w, r)
	if !ok {
		return
	}
	apiURL := resolveTrayAPIURL(r, h.fallbackAPIURL)
	pixOverride := parseOptionalBool(r.URL.Query().Get("pix_pending"))
	pixPending := pixel.TrackerConfig.ShopifyPixPending()
	if pixOverride != nil {
		pixPending = *pixOverride
	}

	customPixelCode, err := h.renderShopifyPixel(pixel, apiURL, pixOverride)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao gerar script da Shopify")
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"pixel_id":          pixel.ID,
		"pixel_name":        pixel.Name,
		"public_token":      pixel.PublicToken,
		"account_id":        pixel.AccountID,
		"custom_pixel_code": customPixelCode,
		"webhook_url":       buildShopifyWebhookURL(apiURL, pixel),
		"api_url":           apiURL,
		"pix_as_pending":    pixPending,
	})
}

func (h *TrackerHandler) renderShopifyPixel(pixel *domain.Pixel, apiURL string, pixOverride *bool) (string, error) {
	pixPending := pixel.TrackerConfig.ShopifyPixPending()
	if pixOverride != nil {
		pixPending = *pixOverride
	}
	currency := strings.TrimSpace(pixel.TrackerConfig.ProductCurrency)
	if currency == "" {
		currency = "BRL"
	}
	cfgJSON, err := json.Marshal(shopifyRuntimeConfig{
		ProductCurrency:     currency,
		ShopifyPixAsPending: pixPending,
	})
	if err != nil {
		return "", err
	}
	pixelNameJSON, _ := json.Marshal(pixel.Name)
	apiURLJSON, _ := json.Marshal(apiURL)
	genAt := "v1.0"
	if !pixel.UpdatedAt.IsZero() {
		genAt = pixel.UpdatedAt.UTC().Format(time.RFC3339)
	}

	var buf bytes.Buffer
	if err := h.shopifyPixelTpl.Execute(&buf, map[string]any{
		"PixelName":         safeSlug(pixel.Name),
		"PixelNameJSON":     string(pixelNameJSON),
		"ShopifyConfigJSON": string(cfgJSON),
		"APIURLJSON":        string(apiURLJSON),
		"GeneratedAt":       genAt,
	}); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func buildShopifyWebhookURL(apiURL string, pixel *domain.Pixel) string {
	base := strings.TrimRight(strings.TrimSpace(apiURL), "/")
	if !strings.HasSuffix(base, "/api/v1") {
		base += "/api/v1"
	}
	id := strings.TrimSpace(pixel.PublicToken)
	if id == "" {
		id = pixel.Name
	}
	return fmt.Sprintf("%s/webhooks/shopify?acc=%d&pixel=%s", base, pixel.AccountID, url.QueryEscape(id))
}
