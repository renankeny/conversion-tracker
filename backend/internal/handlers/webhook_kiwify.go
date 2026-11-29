package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type kiwifyOrder struct {
	OrderID            string `json:"order_id"`
	OrderRef           string `json:"order_ref"`
	OrderStatus        string `json:"order_status"`
	WebhookEventType   string `json:"webhook_event_type"`
	Type               string `json:"type"`
	PaymentMethod      string `json:"payment_method"`
	Amount             any    `json:"amount"`
	OriginalOfferPrice any    `json:"original_offer_price"`
	RefundedAt         string `json:"refunded_at"`
	Product            struct {
		ProductID   string `json:"product_id"`
		ProductName string `json:"product_name"`
	} `json:"Product"`
	Customer struct {
		FullName  string `json:"full_name"`
		FirstName string `json:"first_name"`
		Email     string `json:"email"`
		Mobile    string `json:"mobile"`
		IP        string `json:"ip"`
		City      string `json:"city"`
		State     string `json:"state"`
		Zipcode   string `json:"zipcode"`
		Country   string `json:"country"`
	} `json:"Customer"`
	Commissions struct {
		ChargeAmount             any    `json:"charge_amount"`
		ProductBasePrice         any    `json:"product_base_price"`
		Currency                 string `json:"currency"`
		ChargeCurrency           string `json:"charge_currency"`
		ProductBasePriceCurrency string `json:"product_base_price_currency"`
	} `json:"Commissions"`
	TrackingParameters map[string]any `json:"TrackingParameters"`
}

type kiwifyPayload struct {
	Signature string       `json:"signature"`
	Order     *kiwifyOrder `json:"order"`
	kiwifyOrder
}

// Kiwify processa o webhook /webhooks/kiwify.
// Valida HMAC-SHA1 (?signature= ou X-Kiwify-Signature) sobre o raw body quando
// o token está configurado no painel. Suporta compra aprovada, renovação de
// assinatura, Pix/Boleto pendente, reembolso e chargeback.
func (h *Webhooks) Kiwify(w http.ResponseWriter, r *http.Request) {
	raw, err := readWebhookBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}

	var p kiwifyPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	ord := resolveKiwifyOrder(p)
	eventName := resolveKiwifyEventName(ord.WebhookEventType, ord.OrderStatus)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: " + util.FirstNonEmpty(ord.WebhookEventType, ord.OrderStatus),
		})
		return
	}

	accID := ExtractAccountID(r)
	sigSHA1 := util.FirstNonEmpty(r.URL.Query().Get("signature"), r.Header.Get("X-Kiwify-Signature"), p.Signature)
	if !h.validateHMACOrToken(r.Context(), r, accID, "kiwify", raw, "", sigSHA1) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildKiwifyPurchaseInput(ord, eventName, accID, webhookPixelQuery(r), raw)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveKiwifyOrder(p kiwifyPayload) kiwifyOrder {
	if p.Order != nil && p.OrderID == "" && p.OrderRef == "" {
		return *p.Order
	}
	return p.kiwifyOrder
}

func resolveKiwifyEventName(rawEvent, rawStatus string) string {
	ev := strings.ToLower(strings.TrimSpace(rawEvent))
	st := strings.ToLower(strings.TrimSpace(rawStatus))
	switch ev {
	case "order_approved", "compra_aprovada":
		return domain.EventPurchase
	case "subscription_renewed", "assinatura_renovada":
		if st == "" || st == "paid" || st == "approved" {
			return domain.EventPurchase
		}
	case "pix_created", "pix_gerado", "billet_created", "boleto_gerado":
		if st == "paid" || st == "approved" {
			return domain.EventPurchase
		}
		return domain.EventAddPaymentInfo
	case "":
		if st == "paid" || st == "approved" {
			return domain.EventPurchase
		}
	}
	return detectRefundOrChargeback(ev, st)
}

func buildKiwifyPurchaseInput(ord kiwifyOrder, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(ord.Customer.FullName)
	if first == "" && ord.Customer.FirstName != "" {
		first = strings.TrimSpace(ord.Customer.FirstName)
	}

	value := util.ParseMoneyCents(ord.Commissions.ChargeAmount)
	for _, cand := range []any{ord.Commissions.ProductBasePrice, ord.Amount, ord.OriginalOfferPrice} {
		if value == 0 {
			value = util.ParseMoneyCents(cand)
		}
	}

	currency := util.FirstNonEmpty(
		strings.TrimSpace(ord.Commissions.ChargeCurrency),
		strings.TrimSpace(ord.Commissions.Currency),
		strings.TrimSpace(ord.Commissions.ProductBasePriceCurrency),
		"BRL",
	)

	tp := ord.TrackingParameters
	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(tp),
		util.ExtractUserIDDeep(raw),
	)

	return purchaseInput{
		GatewayName:       "kiwify",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(ord.OrderID, ord.OrderRef),
		Value:             value,
		Currency:          currency,
		FirstName:         first,
		LastName:          last,
		Email:             ord.Customer.Email,
		Phone:             ord.Customer.Mobile,
		ProductID:         ord.Product.ProductID,
		ProductName:       ord.Product.ProductName,
		IsOrderBump:       strings.EqualFold(ord.Type, "order_bump"),
		IsUpsell:          strings.EqualFold(ord.Type, "upsell"),
		ClientIP:          strings.TrimSpace(ord.Customer.IP),
		City:              strings.TrimSpace(ord.Customer.City),
		State:             strings.TrimSpace(ord.Customer.State),
		PostalCode:        strings.TrimSpace(ord.Customer.Zipcode),
		Country:           strings.TrimSpace(ord.Customer.Country),
		UTMSource:         util.FirstNonEmpty(anyString(tp["utm_source"]), anyString(tp["src"])),
		UTMMedium:         anyString(tp["utm_medium"]),
		UTMCampaign:       anyString(tp["utm_campaign"]),
		UTMContent:        anyString(tp["utm_content"]),
		UTMTerm:           anyString(tp["utm_term"]),
		GCLID:             anyString(tp["gclid"]),
		TTClid:            anyString(tp["ttclid"]),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RefundedAtISO:     strings.TrimSpace(ord.RefundedAt),
		RawPayload:        raw,
	}
}
