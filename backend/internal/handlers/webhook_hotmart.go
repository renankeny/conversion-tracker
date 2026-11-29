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

// hotmartPhone aceita tanto string ("987654321") quanto objeto {local_code, number}
// no campo data.buyer.phone da Hotmart v2.0.0.
type hotmartPhone struct {
	LocalCode string
	Number    string
}

func (p *hotmartPhone) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		p.Number = strings.TrimSpace(s)
		return nil
	}
	var obj struct {
		LocalCode string `json:"local_code"`
		Number    string `json:"number"`
	}
	if json.Unmarshal(b, &obj) == nil {
		p.LocalCode = strings.TrimSpace(obj.LocalCode)
		p.Number = strings.TrimSpace(obj.Number)
	}
	return nil
}

type hotmartPrice struct {
	Value         any    `json:"value"`
	CurrencyValue string `json:"currency_value"`
	CurrencyCode  string `json:"currency_code"`
}

type hotmartCountry struct {
	ISO  string `json:"iso"`
	Name string `json:"name"`
}

// hotmartPayload reflete o JSON da Hotmart v2.0.0 e v1.x (origin.xcod/sck,
// sckPaymentLink, buyer.phone string ou objeto, buyer.address, order_bump).
type hotmartPayload struct {
	ID           string `json:"id"`
	CreationDate int64  `json:"creation_date"`
	Event        string `json:"event"`
	Hottok       string `json:"hottok"`
	Data         struct {
		Product struct {
			ID    any    `json:"id"`
			Ucode string `json:"ucode"`
			Name  string `json:"name"`
		} `json:"product"`
		Origin          map[string]any `json:"origin"`
		CheckoutCountry hotmartCountry `json:"checkout_country"`
		Buyer           struct {
			Name              string       `json:"name"`
			FirstName         string       `json:"first_name"`
			LastName          string       `json:"last_name"`
			Email             string       `json:"email"`
			CheckoutPhone     string       `json:"checkout_phone"`
			CheckoutPhoneCode string       `json:"checkout_phone_code"`
			Document          string       `json:"document"`
			Phone             hotmartPhone `json:"phone"`
			Address           struct {
				City          string `json:"city"`
				State         string `json:"state"`
				Zipcode       string `json:"zipcode"`
				Country       string `json:"country"`
				CountryISO    string `json:"country_iso"`
				CountryISOStr string `json:"country_isostring"`
			} `json:"address"`
		} `json:"buyer"`
		Purchase struct {
			Transaction        string         `json:"transaction"`
			Status             string         `json:"status"`
			Origin             map[string]any `json:"origin"`
			SCKPaymentLink     string         `json:"sckPaymentLink"`
			CheckoutCountry    hotmartCountry `json:"checkout_country"`
			CheckoutCountryISO string         `json:"checkout_country_iso"`
			Offer              struct {
				Code       string `json:"code"`
				CouponCode string `json:"coupon_code"`
			} `json:"offer"`
			OrderBump struct {
				IsOrderBump               bool   `json:"is_order_bump"`
				ParentPurchaseTransaction string `json:"parent_purchase_transaction"`
			} `json:"order_bump"`
			Tracking           map[string]any `json:"tracking"`
			Price              hotmartPrice   `json:"price"`
			FullPrice          hotmartPrice   `json:"full_price"`
			OriginalOfferPrice hotmartPrice   `json:"original_offer_price"`
		} `json:"purchase"`
		Affiliates []struct {
			AffiliateCode string `json:"affiliate_code"`
		} `json:"affiliates"`
	} `json:"data"`
}

// Hotmart processa o webhook /webhooks/hotmart (v2.0.0 e legado).
// Valida X-HOTMART-HOTTOK (ou hottok no body), aceita PURCHASE_APPROVED,
// PURCHASE_BILLET_PRINTED (Boleto/Pix pendente), reembolso e chargeback.
func (h *Webhooks) Hotmart(w http.ResponseWriter, r *http.Request) {
	raw, err := readWebhookBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var p hotmartPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	eventName := resolveHotmartEventName(p.Event)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: " + p.Event,
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "hotmart", p.Hottok) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildHotmartPurchaseInput(p, eventName, accID, webhookPixelQuery(r), raw)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveHotmartEventName(rawEvent string) string {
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

func buildHotmartPurchaseInput(p hotmartPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := hotmartName(p)
	phone := util.FirstNonEmpty(
		joinPhoneDDD("", p.Data.Buyer.CheckoutPhoneCode, p.Data.Buyer.CheckoutPhone),
		joinPhoneDDD("", util.FirstNonEmpty(p.Data.Buyer.Phone.LocalCode, p.Data.Buyer.CheckoutPhoneCode), p.Data.Buyer.Phone.Number),
	)

	value := util.ParseMoneyAny(p.Data.Purchase.Price.Value)
	for _, cand := range []any{p.Data.Purchase.FullPrice.Value, p.Data.Purchase.OriginalOfferPrice.Value} {
		if value == 0 {
			value = util.ParseMoneyAny(cand)
		}
	}

	currency := util.FirstNonEmpty(
		p.Data.Purchase.Price.CurrencyValue, p.Data.Purchase.Price.CurrencyCode,
		p.Data.Purchase.FullPrice.CurrencyValue, p.Data.Purchase.FullPrice.CurrencyCode,
		p.Data.Purchase.OriginalOfferPrice.CurrencyValue, p.Data.Purchase.OriginalOfferPrice.CurrencyCode,
	)

	userIDCandidates := []string{p.Data.Purchase.SCKPaymentLink, p.Data.Purchase.Offer.Code, p.Data.Purchase.Offer.CouponCode}
	for _, a := range p.Data.Affiliates {
		userIDCandidates = append(userIDCandidates, a.AffiliateCode)
	}
	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(p.Data.Purchase.Origin), util.ExtractUserIDFromMap(p.Data.Origin),
		util.ExtractUserIDFromMap(p.Data.Purchase.Tracking), util.ExtractUserIDFromAny(userIDCandidates...),
		util.ExtractUserIDDeep(raw),
	)

	tr, orig, dataOrig := p.Data.Purchase.Tracking, p.Data.Purchase.Origin, p.Data.Origin
	addr := p.Data.Buyer.Address
	country := util.FirstNonEmpty(
		strings.TrimSpace(addr.CountryISO), strings.TrimSpace(addr.CountryISOStr),
		strings.TrimSpace(p.Data.Purchase.CheckoutCountry.ISO), strings.TrimSpace(p.Data.Purchase.CheckoutCountryISO),
		strings.TrimSpace(p.Data.CheckoutCountry.ISO), strings.TrimSpace(addr.Country),
	)
	refundedAtISO := ""
	if domain.IsRefundEvent(eventName) && p.CreationDate > 0 {
		refundedAtISO = time.UnixMilli(p.CreationDate).UTC().Format(time.RFC3339)
	}

	return purchaseInput{
		GatewayName:       "hotmart",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(p.Data.Purchase.Transaction, p.ID),
		Value:             value,
		Currency:          currency,
		FirstName:         first,
		LastName:          last,
		Email:             p.Data.Buyer.Email,
		Phone:             phone,
		ProductID:         util.FirstNonEmpty(anyString(p.Data.Product.ID), p.Data.Product.Ucode),
		ProductName:       p.Data.Product.Name,
		IsOrderBump:       p.Data.Purchase.OrderBump.IsOrderBump,
		City:              strings.TrimSpace(addr.City),
		State:             strings.TrimSpace(addr.State),
		PostalCode:        strings.TrimSpace(addr.Zipcode),
		Country:           country,
		UTMSource:         util.FirstNonEmpty(anyString(tr["utm_source"]), anyString(orig["src"]), anyString(orig["xcod"]), anyString(orig["sck"]), anyString(dataOrig["src"]), anyString(dataOrig["xcod"])),
		UTMMedium:         anyString(tr["utm_medium"]),
		UTMCampaign:       anyString(tr["utm_campaign"]),
		UTMContent:        anyString(tr["utm_content"]),
		UTMTerm:           anyString(tr["utm_term"]),
		GCLID:             anyString(tr["gclid"]),
		TTClid:            anyString(tr["ttclid"]),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RefundedAtISO:     refundedAtISO,
		RawPayload:        raw,
	}
}

func hotmartName(p hotmartPayload) (string, string) {
	first := strings.TrimSpace(p.Data.Buyer.FirstName)
	last := strings.TrimSpace(p.Data.Buyer.LastName)
	if first != "" || last != "" {
		return first, last
	}
	return util.SplitFullName(p.Data.Buyer.Name)
}
