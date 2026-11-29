package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// Shopify processa webhooks nativos da Shopify (/webhooks/shopify):
// orders/paid -> Purchase, orders/create (pending) -> AddPaymentInfo,
// orders/cancelled e refunds/create -> Refund.
func (h *Webhooks) Shopify(w http.ResponseWriter, r *http.Request) {
	raw, err := readWebhookBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	accID := ExtractAccountID(r)
	hmacHeader := r.Header.Get("X-Shopify-Hmac-Sha256")
	if !h.validateHMACOrToken(r.Context(), r, accID, "shopify", raw, hmacHeader, "") {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	var p shopifyOrderPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	topic := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Shopify-Topic")))
	eventName, ok := resolveShopifyEventName(topic, p.FinancialStatus)
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: topic=" + topic + " financial_status=" + p.FinancialStatus,
		})
		return
	}

	in := buildShopifyPurchaseInput(p, topic, eventName, accID, webhookPixelQuery(r), raw)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveShopifyEventName(topic, financialStatus string) (string, bool) {
	st := strings.ToLower(strings.TrimSpace(financialStatus))
	switch topic {
	case "orders/paid":
		return domain.EventPurchase, true
	case "orders/create":
		if st == "paid" {
			return domain.EventPurchase, true
		}
		return domain.EventAddPaymentInfo, st == "pending" || st == "authorized"
	case "orders/cancelled", "refunds/create":
		return domain.EventRefund, true
	case "orders/updated", "":
		if st == "paid" {
			return domain.EventPurchase, true
		}
		if st == "pending" && topic == "" {
			return domain.EventAddPaymentInfo, true
		}
		return domain.EventRefund, st == "refunded" || st == "voided"
	}
	return "", false
}

func buildShopifyPurchaseInput(p shopifyOrderPayload, topic, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	addr := p.ShippingAddress
	if addr == nil {
		addr = p.BillingAddress
	}
	orderID := shopifyAnyStr(p.ID)
	if topic == "refunds/create" && shopifyAnyStr(p.OrderID) != "" {
		orderID = shopifyAnyStr(p.OrderID)
	}
	if orderID == "" {
		orderID = shopifyAnyStr(p.OrderNumber)
	}

	val, currency := extractShopifyAmountAndCurrency(p, topic)
	prodIDs, prodNames := extractShopifyProducts(p)
	extID, utmSrc, utmMed, utmCamp, utmCont, utmTerm, gclid, ttclid := parseShopifyLanding(p.LandingSite)

	return purchaseInput{
		GatewayName:       "shopify",
		EventName:         eventName,
		ExternalID:        extID,
		OrderID:           orderID,
		Value:             val,
		Currency:          currency,
		FirstName:         util.FirstNonEmpty(p.Customer.FirstName, addrField(addr, func(a *shopifyAddress) string { return a.FirstName })),
		LastName:          util.FirstNonEmpty(p.Customer.LastName, addrField(addr, func(a *shopifyAddress) string { return a.LastName })),
		Email:             util.FirstNonEmpty(p.Email, p.ContactEmail, p.Customer.Email),
		Phone:             util.FirstNonEmpty(p.Phone, p.Customer.Phone, addrField(addr, func(a *shopifyAddress) string { return a.Phone })),
		ProductID:         strings.Join(prodIDs, ","),
		ProductName:       strings.Join(prodNames, ","),
		ClientIP:          strings.TrimSpace(p.ClientDetails.BrowserIP),
		ClientUserAgent:   strings.TrimSpace(p.ClientDetails.UserAgent),
		Country:           addrField(addr, func(a *shopifyAddress) string { return a.CountryCode }),
		State:             util.FirstNonEmpty(addrField(addr, func(a *shopifyAddress) string { return a.ProvinceCode }), addrField(addr, func(a *shopifyAddress) string { return a.Province })),
		City:              addrField(addr, func(a *shopifyAddress) string { return a.City }),
		PostalCode:        addrField(addr, func(a *shopifyAddress) string { return a.Zip }),
		SourceURL:         strings.TrimSpace(p.OrderStatusURL),
		UTMSource:         utmSrc,
		UTMMedium:         utmMed,
		UTMCampaign:       utmCamp,
		UTMContent:        utmCont,
		UTMTerm:           utmTerm,
		GCLID:             gclid,
		TTClid:            ttclid,
		PixelQuery:        pixelQuery,
		AccountID:         accID,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
		RefundReason:      util.FirstNonEmpty(strings.TrimSpace(p.CancelReason), strings.TrimSpace(p.Note)),
	}
}
