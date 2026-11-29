package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// guruPhone aceita string ("21983491234") ou objeto ({local_code, number}) do Order Webhook v2.
type guruPhone struct {
	LocalCode string
	Number    string
}

func (p *guruPhone) UnmarshalJSON(b []byte) error {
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
		LocalCode any `json:"local_code"`
		Number    any `json:"number"`
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.UseNumber()
	if dec.Decode(&obj) == nil {
		p.LocalCode = anyString(obj.LocalCode)
		p.Number = anyString(obj.Number)
	}
	return nil
}

type guruContact struct {
	Name           string    `json:"name"`
	Email          string    `json:"email"`
	PhoneLocalCode string    `json:"phone_local_code"`
	PhoneNumber    string    `json:"phone_number"`
	Phone          guruPhone `json:"phone"`
	City           string    `json:"city"`
	State          string    `json:"state"`
	Zip            string    `json:"zip"`
	PostalCode     string    `json:"postal_code"`
	Country        string    `json:"country"`
}

// guruPayload suporta Webhook de Vendas (transaction v1) e Pedidos (order v2/Preview).
type guruPayload struct {
	APIToken    string      `json:"api_token"`
	WebhookType string      `json:"webhook_type"`
	ID          any         `json:"id"`
	Event       string      `json:"event"`
	Status      string      `json:"status"`
	Currency    string      `json:"currency"`
	Contact     guruContact `json:"contact"`
	Customer    guruContact `json:"customer"`
	Payment     struct {
		Status           string `json:"status"`
		Method           string `json:"method"`
		Total            any    `json:"total"`
		Gross            any    `json:"gross"`
		Net              any    `json:"net"`
		MarketplaceValue any    `json:"marketplace_value"`
		Value            any    `json:"value"`
		Amount           any    `json:"amount"`
		Currency         string `json:"currency"`
		TID              string `json:"tid"`
		MarketplaceID    string `json:"marketplace_id"`
	} `json:"payment"`
	Totals struct {
		PaymentIntents struct {
			ChargedAmount any `json:"charged_amount"`
			PaidAmount    any `json:"paid_amount"`
		} `json:"payment_intents"`
		Lines struct {
			PaidAmount any `json:"paid_amount"`
		} `json:"lines"`
	} `json:"totals"`
	Dates struct {
		CanceledAt string `json:"canceled_at"`
	} `json:"dates"`
	Product struct {
		ID   any    `json:"id"`
		Name string `json:"name"`
	} `json:"product"`
	Items []struct {
		ID          any    `json:"id"`
		Name        string `json:"name"`
		IsOrderBump bool   `json:"is_order_bump"`
		Product     struct {
			ID   any    `json:"id"`
			Name string `json:"name"`
		} `json:"product"`
	} `json:"items"`
	Products []struct {
		ID          any    `json:"id"`
		Name        string `json:"name"`
		IsOrderBump bool   `json:"is_order_bump"`
	} `json:"products"`
	Source    map[string]any `json:"source"`
	Tracking  map[string]any `json:"tracking"`
	Trackings map[string]any `json:"trackings"`
}

// Guru processa o webhook /webhooks/guru (Digital Manager Guru).
func (h *Webhooks) Guru(w http.ResponseWriter, r *http.Request) {
	var p guruPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	eventName := resolveGuruEventName(p.Status, p.Payment.Status, p.Event)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + util.FirstNonEmpty(p.Status, p.Payment.Status, p.Event),
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "guru", p.APIToken) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildGuruPurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveGuruEventName(rawStatus, rawPayStatus, rawEvent string) string {
	st := strings.ToLower(strings.TrimSpace(rawStatus))
	paySt := strings.ToLower(strings.TrimSpace(rawPayStatus))
	ev := strings.ToLower(strings.TrimSpace(rawEvent))

	if st == "in_protest" || paySt == "in_protest" {
		return domain.EventChargeback
	}
	if rev := detectRefundOrChargeback(st, paySt, ev); rev != "" {
		return rev
	}
	if st == "approved" || st == "paid" || st == "complete" || paySt == "approved" || paySt == "paid" || ev == "order_approved" {
		return domain.EventPurchase
	}
	if st == "waiting_payment" || st == "billet_printed" || st == "awaiting_payment" || st == "pending" ||
		paySt == "waiting_payment" || paySt == "billet_printed" || paySt == "awaiting_payment" {
		return domain.EventAddPaymentInfo
	}
	return ""
}

func buildGuruPurchaseInput(p guruPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	c := p.Contact
	if c.Email == "" && c.Name == "" && c.PhoneNumber == "" && c.Phone.Number == "" {
		c = p.Customer
	}
	first, last := util.SplitFullName(c.Name)
	phone := util.FirstNonEmpty(
		joinPhoneDDD(c.PhoneLocalCode, "", c.PhoneNumber),
		joinPhoneDDD(util.FirstNonEmpty(c.Phone.LocalCode, c.PhoneLocalCode), "", c.Phone.Number),
	)

	// No webhook_type="order" v2 os valores vêm em centavos em totals.*; no v1 (transaction) em reais em payment.*
	value := util.ParseMoneyAny(p.Payment.Total)
	for _, cand := range []any{p.Payment.Gross, p.Payment.MarketplaceValue, p.Payment.Value, p.Payment.Amount, p.Payment.Net} {
		if value == 0 {
			value = util.ParseMoneyAny(cand)
		}
	}
	if value == 0 {
		for _, cand := range []any{p.Totals.PaymentIntents.ChargedAmount, p.Totals.PaymentIntents.PaidAmount, p.Totals.Lines.PaidAmount} {
			if value == 0 {
				value = util.ParseMoneyCents(cand)
			}
		}
	}

	prodID, prodName := anyString(p.Product.ID), p.Product.Name
	isOrderBump := false
	if prodID == "" && len(p.Items) > 0 {
		prodID = util.FirstNonEmpty(anyString(p.Items[0].Product.ID), anyString(p.Items[0].ID))
		prodName = util.FirstNonEmpty(p.Items[0].Product.Name, p.Items[0].Name)
		isOrderBump = p.Items[0].IsOrderBump
	} else if prodID == "" && len(p.Products) > 0 {
		prodID = anyString(p.Products[0].ID)
		prodName = p.Products[0].Name
		isOrderBump = p.Products[0].IsOrderBump
	}

	utmMaps := []map[string]any{p.Source, p.Tracking, p.Trackings}
	pick := func(keys ...string) string {
		for _, m := range utmMaps {
			for _, k := range keys {
				if v := anyString(m[k]); v != "" {
					return v
				}
			}
		}
		return ""
	}
	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(p.Source),
		util.ExtractUserIDFromMap(p.Tracking),
		util.ExtractUserIDFromMap(p.Trackings),
		util.ExtractUserIDDeep(raw),
	)

	return purchaseInput{
		GatewayName:       "guru",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(anyString(p.ID), p.Payment.MarketplaceID, p.Payment.TID),
		Value:             value,
		Currency:          util.FirstNonEmpty(p.Payment.Currency, p.Currency, "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             c.Email,
		Phone:             phone,
		ProductID:         prodID,
		ProductName:       prodName,
		IsOrderBump:       isOrderBump,
		City:              strings.TrimSpace(c.City),
		State:             strings.TrimSpace(c.State),
		PostalCode:        util.FirstNonEmpty(strings.TrimSpace(c.PostalCode), strings.TrimSpace(c.Zip)),
		Country:           strings.TrimSpace(c.Country),
		UTMSource:         pick("utm_source", "source", "checkout_source", "src"),
		UTMMedium:         pick("utm_medium", "medium"),
		UTMCampaign:       pick("utm_campaign", "campaign"),
		UTMContent:        pick("utm_content", "content"),
		UTMTerm:           pick("utm_term", "term"),
		GCLID:             pick("gclid"),
		TTClid:            pick("ttclid"),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RefundedAtISO:     strings.TrimSpace(p.Dates.CanceledAt),
		RawPayload:        raw,
	}
}
