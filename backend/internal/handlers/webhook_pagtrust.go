package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type pagtrustMoney struct {
	Price         any    `json:"price"`
	Value         any    `json:"value"`
	CurrencyValue string `json:"currency_value"`
	CurrencyCode  string `json:"currency_code"`
}

// pagtrustPayload reflete o Webhook Versão 2 oficial da PagTrust.
type pagtrustPayload struct {
	ID           any    `json:"id"`
	OrderID      any    `json:"orderId"`
	CreationDate int64  `json:"creation_date"`
	Event        string `json:"event"`
	Hottok       string `json:"hottok"`
	Token        string `json:"token"`
	Data         struct {
		Product struct {
			ID   any    `json:"id"`
			Name string `json:"name"`
		} `json:"product"`
		Buyer struct {
			Name              string `json:"name"`
			Email             string `json:"email"`
			CheckoutPhone     string `json:"checkout_phone"`
			CheckoutFullPhone string `json:"checkout_full_phone"`
			Address           struct {
				City       string `json:"city"`
				State      string `json:"state"`
				Zipcode    string `json:"zipcode"`
				Country    string `json:"country"`
				CountryISO string `json:"country_iso"`
			} `json:"address"`
		} `json:"buyer"`
		Purchase struct {
			Transaction        any           `json:"transaction"`
			Price              pagtrustMoney `json:"price"`
			FullPrice          pagtrustMoney `json:"full_price"`
			OriginalOfferPrice pagtrustMoney `json:"original_offer_price"`
			CheckoutCountry    struct {
				ISO  string `json:"iso"`
				Name string `json:"name"`
			} `json:"checkout_country"`
			OrderBump struct {
				IsOrderBump               bool `json:"is_order_bump"`
				ParentPurchaseTransaction any  `json:"parent_purchase_transaction"`
			} `json:"order_bump"`
			Origin struct {
				Xcod        string `json:"xcod"`
				Src         string `json:"src"`
				Sck         string `json:"sck"`
				UTMCampaign string `json:"utmcampaign"`
				UTMMedium   string `json:"utmmedium"`
				UTMSource   string `json:"utmsource"`
				Content     string `json:"content"`
				Term        string `json:"term"`
			} `json:"origin"`
		} `json:"purchase"`
	} `json:"data"`
}

// PagTrust processa o webhook /webhooks/pagtrust (Versão 2).
// Prioriza full_price/original_offer_price (valor pago pelo cliente) sobre price (líquido do produtor).
func (h *Webhooks) PagTrust(w http.ResponseWriter, r *http.Request) {
	raw, err := readWebhookBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var p pagtrustPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	eventName := resolvePagTrustEventName(p.Event)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: " + p.Event,
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "pagtrust", p.Hottok, p.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildPagTrustPurchaseInput(p, eventName, accID, webhookPixelQuery(r), raw)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolvePagTrustEventName(rawEvent string) string {
	switch strings.ToUpper(strings.TrimSpace(rawEvent)) {
	case "PURCHASE_APPROVED":
		return domain.EventPurchase
	case "PURCHASE_BILLET_PRINTED":
		return domain.EventAddPaymentInfo
	case "PURCHASE_CHARGEBACK", "PURCHASE_PROTEST":
		return domain.EventChargeback
	case "PURCHASE_COMPLETE", "PURCHASE_CANCELED", "PURCHASE_EXPIRED", "PURCHASE_DELAYED", "PURCHASE_OUT_OF_SHOPPING_CART":
		return ""
	default:
		return detectRefundOrChargeback(rawEvent)
	}
}

func buildPagTrustPurchaseInput(p pagtrustPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.Data.Buyer.Name)
	phone := util.FirstNonEmpty(p.Data.Buyer.CheckoutFullPhone, p.Data.Buyer.CheckoutPhone)

	// Na PagTrust v2, full_price/original_offer_price trazem o valor bruto pago; price.value traz o líquido do produtor
	var value float64
	for _, cand := range []any{
		p.Data.Purchase.FullPrice.Value,
		p.Data.Purchase.OriginalOfferPrice.Value,
		p.Data.Purchase.Price.Price,
		p.Data.Purchase.Price.Value,
	} {
		if value = util.ParseMoneyAny(cand); value > 0 {
			break
		}
	}

	currency := util.FirstNonEmpty(
		p.Data.Purchase.FullPrice.CurrencyValue, p.Data.Purchase.FullPrice.CurrencyCode,
		p.Data.Purchase.OriginalOfferPrice.CurrencyValue,
		p.Data.Purchase.Price.CurrencyValue, p.Data.Purchase.Price.CurrencyCode,
		"BRL",
	)

	o := p.Data.Purchase.Origin
	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromAny(o.Xcod, o.Src, o.Sck, o.UTMSource, o.UTMCampaign, o.UTMMedium, o.Content, o.Term),
		util.ExtractUserIDDeep(raw),
	)

	refundedAtISO := ""
	if domain.IsRefundEvent(eventName) && p.CreationDate > 0 {
		refundedAtISO = time.UnixMilli(p.CreationDate).UTC().Format(time.RFC3339)
	}

	addr := p.Data.Buyer.Address
	return purchaseInput{
		GatewayName:       "pagtrust",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(anyString(p.Data.Purchase.Transaction), anyString(p.OrderID), anyString(p.ID)),
		Value:             value,
		Currency:          currency,
		FirstName:         first,
		LastName:          last,
		Email:             p.Data.Buyer.Email,
		Phone:             phone,
		ProductID:         anyString(p.Data.Product.ID),
		ProductName:       p.Data.Product.Name,
		IsOrderBump:       p.Data.Purchase.OrderBump.IsOrderBump,
		City:              strings.TrimSpace(addr.City),
		State:             strings.TrimSpace(addr.State),
		PostalCode:        strings.TrimSpace(addr.Zipcode),
		Country:           util.FirstNonEmpty(strings.TrimSpace(addr.CountryISO), strings.TrimSpace(p.Data.Purchase.CheckoutCountry.ISO), strings.TrimSpace(addr.Country)),
		UTMSource:         util.FirstNonEmpty(strings.TrimSpace(o.UTMSource), strings.TrimSpace(o.Src), strings.TrimSpace(o.Xcod), strings.TrimSpace(o.Sck)),
		UTMMedium:         strings.TrimSpace(o.UTMMedium),
		UTMCampaign:       strings.TrimSpace(o.UTMCampaign),
		UTMContent:        strings.TrimSpace(o.Content),
		UTMTerm:           strings.TrimSpace(o.Term),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RefundedAtISO:     refundedAtISO,
		RawPayload:        raw,
	}
}
