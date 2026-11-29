package handlers

import (
	"context"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type caktoSharedAttribution struct {
	ExternalID string
	FBC        string
	FBP        string
}

// Cakto processa o webhook /webhooks/cakto.
// Suporta modo individual, empilhado (data array, events array ou array raiz),
// assinatura X-Cakto-Signature + X-Cakto-Timestamp e secret no corpo JSON.
func (h *Webhooks) Cakto(w http.ResponseWriter, r *http.Request) {
	raw, err := readWebhookBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	envelopes, err := parseCaktoEnvelopes(raw)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	totalItems := 0
	secrets := make([]string, 0, len(envelopes))
	for _, env := range envelopes {
		totalItems += len(env.Data)
		if s := strings.TrimSpace(env.Secret); s != "" {
			secrets = append(secrets, s)
		}
	}
	if totalItems == 0 {
		writeJSON(w, http.StatusOK, map[string]any{"received": true, "reason": "no data items"})
		return
	}

	accID := ExtractAccountID(r)
	if !h.validateCaktoAuth(r, accID, raw, secrets) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	pixelQuery := webhookPixelQuery(r)
	results := make([]map[string]any, 0, totalItems)
	highestStatus := http.StatusOK
	lastEvent := ""
	idx := 0

	for _, env := range envelopes {
		if env.Event != "" {
			lastEvent = env.Event
		}
		topEvent := resolveCaktoTopEvent(env.Event)
		shared := collectCaktoSharedAttribution(env.Data)
		for i := range env.Data {
			item := &env.Data[i]
			itemRaw := raw
			if len(item.RawItem) > 0 {
				itemRaw = item.RawItem
			}
			body, status := h.processCaktoItem(r.Context(), item, topEvent, pixelQuery, accID, shared, totalItems == 1, itemRaw)
			body["index"] = idx
			idx++
			results = append(results, body)
			if status > highestStatus {
				highestStatus = status
			}
		}
	}

	writeJSON(w, highestStatus, map[string]any{
		"received":  true,
		"processed": len(results),
		"event":     lastEvent,
		"results":   results,
	})
}

func (h *Webhooks) validateCaktoAuth(r *http.Request, accID int64, raw []byte, secrets []string) bool {
	sigHeader := stripCaktoSigPrefix(r.Header.Get("X-Cakto-Signature"))
	tsHeader := strings.TrimSpace(r.Header.Get("X-Cakto-Timestamp"))
	signedPayload := raw
	if sigHeader != "" && tsHeader != "" {
		signedPayload = append([]byte(tsHeader+"."), raw...)
	}
	return h.validateHMACOrToken(r.Context(), r, accID, "cakto", signedPayload, sigHeader, "", secrets...)
}

func resolveCaktoTopEvent(rawEvent string) string {
	switch strings.ToLower(strings.TrimSpace(rawEvent)) {
	case "purchase_approved", "pedido_aprovado", "approved", "subscription_renewed":
		return domain.EventPurchase
	case "pix_gerado", "boleto_gerado", "picpay_gerado", "openfinance_nubank_gerado":
		return domain.EventAddPaymentInfo
	case "purchase_refused", "checkout_abandonment", "subscription_canceled":
		return ""
	default:
		return detectRefundOrChargeback(rawEvent)
	}
}

func resolveCaktoItemEvent(item *caktoItem, topEvent string) string {
	if strings.TrimSpace(item.ChargedbackAt) != "" {
		return domain.EventChargeback
	}
	st := strings.ToLower(strings.TrimSpace(item.Status))
	if rev := detectRefundOrChargeback(st); rev != "" {
		return rev
	}
	if st == "refused" || st == "canceled" || st == "cancelled" || st == "expired" {
		return ""
	}
	if st == "waiting_payment" || st == "pending" {
		return domain.EventAddPaymentInfo
	}
	if topEvent != "" {
		return topEvent
	}
	if st == "paid" || st == "approved" {
		return domain.EventPurchase
	}
	return ""
}

func collectCaktoSharedAttribution(items []caktoItem) map[string]caktoSharedAttribution {
	m := make(map[string]caktoSharedAttribution)
	for i := range items {
		it := &items[i]
		uid := extractCaktoItemExternalID(it)
		fbc, fbp := strings.TrimSpace(it.FBC), strings.TrimSpace(it.FBP)
		if uid == "" && fbc == "" && fbp == "" {
			continue
		}
		attr := caktoSharedAttribution{ExternalID: uid, FBC: fbc, FBP: fbp}
		for _, k := range caktoShareKeys(it) {
			if _, exists := m[k]; !exists {
				m[k] = attr
			}
		}
	}
	return m
}

func caktoShareKeys(it *caktoItem) []string {
	keys := make([]string, 0, 3)
	if id := strings.TrimSpace(it.ID); id != "" {
		keys = append(keys, "ord:"+id)
	}
	if po := anyString(it.ParentOrder); po != "" {
		keys = append(keys, "ord:"+po)
	}
	if em := util.NormalizeEmail(it.Customer.Email); em != "" {
		keys = append(keys, "em:"+em)
	}
	return keys
}

func extractCaktoItemExternalID(item *caktoItem) string {
	uid := util.ExtractUserIDFromAny(
		item.UTMSource, item.UTMTerm, item.UTMContent,
		item.UTMMedium, item.UTMCampaign, item.SCK, item.SRC,
	)
	if uid != "" {
		return uid
	}
	if len(item.RawItem) > 0 {
		return util.ExtractUserIDDeep(item.RawItem)
	}
	return ""
}

func (h *Webhooks) processCaktoItem(
	ctx context.Context,
	item *caktoItem,
	topEvent, pixelQuery string,
	accountID int64,
	shared map[string]caktoSharedAttribution,
	isSingleItem bool,
	raw []byte,
) (map[string]any, int) {
	eventName := resolveCaktoItemEvent(item, topEvent)
	if eventName == "" {
		return map[string]any{"received": true, "queued": false, "reason": "status ignorado: " + item.Status}, http.StatusOK
	}

	first, last := util.SplitFullName(item.Customer.Name)
	value := util.ParseMoneyAny(item.BaseAmount)
	if value == 0 {
		value = util.ParseMoneyAny(item.Amount)
	}
	if value == 0 {
		value = util.ParseMoneyAny(item.Offer.Price)
	}

	extID := extractCaktoItemExternalID(item)
	fbc, fbp := strings.TrimSpace(item.FBC), strings.TrimSpace(item.FBP)
	if extID == "" || fbc == "" || fbp == "" {
		for _, k := range caktoShareKeys(item) {
			if attr, ok := shared[k]; ok {
				extID, fbc, fbp = util.FirstNonEmpty(extID, attr.ExternalID), util.FirstNonEmpty(fbc, attr.FBC), util.FirstNonEmpty(fbp, attr.FBP)
			}
		}
	}
	if extID == "" && isSingleItem {
		extID = util.ExtractUserIDDeep(raw)
	}

	offerType := strings.ToLower(strings.TrimSpace(util.FirstNonEmpty(item.OfferType, item.Type)))
	in := purchaseInput{
		GatewayName: "cakto", EventName: eventName, ExternalID: extID, OrderID: item.ID,
		Value: value, Currency: util.FirstNonEmpty(item.Currency, item.Offer.Currency, "BRL"),
		FirstName: first, LastName: last, Email: item.Customer.Email, Phone: item.Customer.Phone,
		FBC: fbc, FBP: fbp,
		ProductID: util.FirstNonEmpty(anyString(item.Product.ID), item.Offer.ID),
		ProductName: util.FirstNonEmpty(item.Product.Name, item.Offer.Name),
		IsOrderBump: offerType == "order_bump" || offerType == "orderbump", IsUpsell: offerType == "upsell", OfferType: offerType,
		UTMSource: util.FirstNonEmpty(strings.TrimSpace(item.UTMSource), strings.TrimSpace(item.SRC)),
		UTMMedium: strings.TrimSpace(item.UTMMedium), UTMCampaign: strings.TrimSpace(item.UTMCampaign),
		UTMContent: strings.TrimSpace(item.UTMContent), UTMTerm: strings.TrimSpace(item.UTMTerm),
		AccountID: accountID, PixelQuery: pixelQuery, AlsoSearchByEmail: true, RawPayload: raw,
		RefundReason: strings.TrimSpace(item.RefundReason),
		RefundedAtISO: util.FirstNonEmpty(strings.TrimSpace(item.ChargedbackAt), strings.TrimSpace(item.RefundedAt)),
	}
	if addr := item.Customer.Address; addr != nil {
		in.City, in.State = strings.TrimSpace(addr.City), strings.TrimSpace(addr.State)
		in.PostalCode, in.Country = strings.TrimSpace(addr.Zipcode), strings.TrimSpace(addr.Country)
	}
	return h.enqueueGenericPurchase(ctx, in, fromPurchaseInput(in))
}
