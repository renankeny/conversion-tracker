package handlers

import (
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// vegaPayload reflete o JSON de Webhooks 1.0 e 2.0 da Vega Checkout.
type vegaPayload struct {
	ID               any    `json:"id"`
	TransactionToken string `json:"transaction_token"`
	TransactionID    string `json:"transaction_id"`
	OrderID          string `json:"order_id"`
	ExternalCode     string `json:"external_code"`
	CheckoutID       string `json:"checkout_id"`
	Event            string `json:"event"`
	Status           string `json:"status"`
	PaymentStatus    string `json:"payment_status"`
	Token            string `json:"token"`
	Secret           string `json:"secret"`
	TotalPrice       any    `json:"total_price"`
	Amount           any    `json:"amount"`
	Customer         struct {
		Name  string `json:"name"`
		Email string `json:"email"`
		Phone string `json:"phone"`
	} `json:"customer"`
	Address *struct {
		City    string `json:"city"`
		State   string `json:"state"`
		ZipCode string `json:"zip_code"`
		Country string `json:"country"`
	} `json:"address"`
	Plans []struct {
		ID       any    `json:"id"`
		Name     string `json:"name"`
		Value    any    `json:"value"`
		Products []struct {
			ID   any    `json:"id"`
			Name string `json:"name"`
		} `json:"products"`
	} `json:"plans"`
	Products []struct {
		ID   any    `json:"id"`
		Name string `json:"name"`
	} `json:"products"`
	Checkout map[string]any `json:"checkout"`
	UTMs     map[string]any `json:"utms"`
}

// Vega processa o webhook /webhooks/vega (Vega Checkout 1.0 e 2.0).
// Usa ParseMoneyCents (suporta inteiros em centavos da v2 e decimais em reais da v1).
func (h *Webhooks) Vega(w http.ResponseWriter, r *http.Request) {
	var p vegaPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	st := util.FirstNonEmpty(p.Status, p.PaymentStatus)
	eventName := resolveVegaEventName(p.Event, st)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + util.FirstNonEmpty(st, p.Event),
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "vega", p.Token, p.Secret) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildVegaPurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveVegaEventName(rawEvent, rawStatus string) string {
	ev := strings.ToLower(strings.TrimSpace(rawEvent))
	st := strings.ToLower(strings.TrimSpace(rawStatus))

	switch st {
	case "approved", "paid", "pago", "aprovado":
		return domain.EventPurchase
	case "pending", "waiting_payment":
		return domain.EventAddPaymentInfo
	case "charge_back", "chargeback", "chargedback":
		return domain.EventChargeback
	case "refused", "canceled", "cancelled", "abandoned_cart":
		return ""
	}
	switch ev {
	case "order.approved", "sale.approved", "purchase_approved":
		return domain.EventPurchase
	}
	return detectRefundOrChargeback(ev, st)
}

func buildVegaPurchaseInput(p vegaPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.Customer.Name)

	value := util.ParseMoneyCents(p.TotalPrice)
	if value == 0 {
		value = util.ParseMoneyCents(p.Amount)
	}

	var prodID, prodName string
	if len(p.Plans) > 0 {
		plan := p.Plans[0]
		if value == 0 {
			value = util.ParseMoneyCents(plan.Value)
		}
		if len(plan.Products) > 0 {
			prodID = anyString(plan.Products[0].ID)
			prodName = plan.Products[0].Name
		}
		prodID = util.FirstNonEmpty(prodID, anyString(plan.ID))
		prodName = util.FirstNonEmpty(prodName, plan.Name)
	} else if len(p.Products) > 0 {
		prodID = anyString(p.Products[0].ID)
		prodName = p.Products[0].Name
	}

	utmMaps := []map[string]any{p.Checkout, p.UTMs}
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
		util.ExtractUserIDFromMap(p.Checkout),
		util.ExtractUserIDFromMap(p.UTMs),
		util.ExtractUserIDDeep(raw),
	)

	in := purchaseInput{
		GatewayName:       "vega",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(p.TransactionToken, p.TransactionID, p.OrderID, p.ExternalCode, anyString(p.ID), p.CheckoutID),
		Value:             value,
		Currency:          "BRL",
		FirstName:         first,
		LastName:          last,
		Email:             p.Customer.Email,
		Phone:             p.Customer.Phone,
		ProductID:         prodID,
		ProductName:       prodName,
		UTMSource:         pick("utm_source", "src"),
		UTMMedium:         pick("utm_medium"),
		UTMCampaign:       pick("utm_campaign"),
		UTMContent:        pick("utm_content"),
		UTMTerm:           pick("utm_term"),
		GCLID:             pick("gclid"),
		TTClid:            pick("ttclid"),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
	}
	if addr := p.Address; addr != nil {
		in.City = strings.TrimSpace(addr.City)
		in.State = strings.TrimSpace(addr.State)
		in.PostalCode = strings.TrimSpace(addr.ZipCode)
		in.Country = strings.TrimSpace(addr.Country)
	}
	return in
}
