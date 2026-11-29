package handlers

import (
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// lastlinkNode agrupa campos de pedido/cliente/produto aceitos na raiz e em Data.
type lastlinkNode struct {
	Buyer struct {
		Name        string `json:"Name"`
		Email       string `json:"Email"`
		PhoneNumber string `json:"PhoneNumber"`
		Phone       string `json:"Phone"`
	} `json:"Buyer"`
	Customer struct {
		Name  string `json:"Name"`
		Email string `json:"Email"`
		Phone string `json:"Phone"`
	} `json:"Customer"`
	Purchase struct {
		PaymentID     string `json:"PaymentId"`
		TransactionID string `json:"TransactionId"`
		ID            string `json:"Id"`
		Price         any    `json:"Price"`
		OriginalPrice any    `json:"OriginalPrice"`
		Amount        any    `json:"Amount"`
		Currency      string `json:"Currency"`
	} `json:"Purchase"`
	Order struct {
		ID          string `json:"Id"`
		Status      string `json:"Status"`
		Amount      any    `json:"Amount"`
		TotalAmount any    `json:"TotalAmount"`
		FullPrice   any    `json:"FullPrice"`
		Currency    string `json:"Currency"`
	} `json:"Order"`
	Product struct {
		ID   any    `json:"Id"`
		Name string `json:"Name"`
	} `json:"Product"`
	Offer struct {
		ID   any    `json:"Id"`
		Name string `json:"Name"`
	} `json:"Offer"`
	Products []struct {
		ID    any    `json:"Id"`
		Name  string `json:"Name"`
		Price any    `json:"Price"`
	} `json:"Products"`
	Utm              map[string]any `json:"Utm"`
	Tracking         map[string]any `json:"Tracking"`
	CustomParameters map[string]any `json:"CustomParameters"`
}

// lastlinkPayload suporta PascalCase (.NET padrão Lastlink com Data) e chaves na raiz.
type lastlinkPayload struct {
	ID     string `json:"Id"`
	Event  string `json:"Event"`
	Status string `json:"Status"`
	Token  string `json:"Token"`
	IsTest bool   `json:"IsTest"`
	Data   lastlinkNode
	lastlinkNode
}

// Lastlink processa o webhook /webhooks/lastlink.
func (h *Webhooks) Lastlink(w http.ResponseWriter, r *http.Request) {
	var p lastlinkPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	if p.IsTest {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento de teste ignorado (IsTest=true)",
		})
		return
	}

	st := util.FirstNonEmpty(p.Status, p.Data.Order.Status, p.Order.Status)
	eventName := resolveLastlinkEventName(p.Event, st)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: " + util.FirstNonEmpty(p.Event, st),
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "lastlink", p.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildLastlinkPurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveLastlinkEventName(rawEvent, rawStatus string) string {
	ev := strings.ToLower(strings.TrimSpace(rawEvent))
	st := strings.ToLower(strings.TrimSpace(rawStatus))

	switch ev {
	case "purchase_order_confirmed", "recurrent_payment":
		return domain.EventPurchase
	case "purchase_request_confirmed":
		return domain.EventAddPaymentInfo
	case "purchase_request_canceled", "abandoned_cart":
		return ""
	case "":
		if st == "paid" || st == "approved" {
			return domain.EventPurchase
		}
		if st == "waiting_payment" || st == "pending" {
			return domain.EventAddPaymentInfo
		}
	}
	return detectRefundOrChargeback(ev, st)
}

func parseLastlinkMoney(v any) float64 {
	if v == nil {
		return 0
	}
	if m, ok := v.(map[string]any); ok {
		for _, k := range []string{"Value", "value", "Amount", "amount"} {
			if val := util.ParseMoneyAny(m[k]); val > 0 {
				return val
			}
		}
		return 0
	}
	return util.ParseMoneyAny(v)
}

func buildLastlinkPurchaseInput(p lastlinkPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	name := util.FirstNonEmpty(p.Data.Buyer.Name, p.Buyer.Name, p.Data.Customer.Name, p.Customer.Name)
	first, last := util.SplitFullName(name)
	email := util.FirstNonEmpty(p.Data.Buyer.Email, p.Buyer.Email, p.Data.Customer.Email, p.Customer.Email)
	phone := util.FirstNonEmpty(
		p.Data.Buyer.PhoneNumber, p.Data.Buyer.Phone,
		p.Buyer.PhoneNumber, p.Buyer.Phone,
		p.Data.Customer.Phone, p.Customer.Phone,
	)

	cands := []any{
		p.Data.Purchase.Price, p.Data.Purchase.OriginalPrice, p.Data.Purchase.Amount,
		p.Purchase.Price, p.Purchase.OriginalPrice, p.Purchase.Amount,
		p.Data.Order.TotalAmount, p.Data.Order.Amount, p.Data.Order.FullPrice,
		p.Order.TotalAmount, p.Order.Amount, p.Order.FullPrice,
	}
	var value float64
	for _, c := range cands {
		if value = parseLastlinkMoney(c); value > 0 {
			break
		}
	}

	prods := p.Data.Products
	if len(prods) == 0 {
		prods = p.Products
	}
	ids, names := make([]string, 0, len(prods)), make([]string, 0, len(prods))
	for _, pr := range prods {
		if id := anyString(pr.ID); id != "" {
			ids = append(ids, id)
		}
		if nm := strings.TrimSpace(pr.Name); nm != "" {
			names = append(names, nm)
		}
		if value == 0 {
			value = parseLastlinkMoney(pr.Price)
		}
	}
	prodID := util.FirstNonEmpty(strings.Join(ids, ","), anyString(p.Data.Product.ID), anyString(p.Product.ID), anyString(p.Data.Offer.ID), anyString(p.Offer.ID))
	prodName := util.FirstNonEmpty(strings.Join(names, ","), p.Data.Product.Name, p.Product.Name, p.Data.Offer.Name, p.Offer.Name)

	utmMaps := []map[string]any{p.Data.Utm, p.Utm, p.Data.Tracking, p.Tracking, p.Data.CustomParameters, p.CustomParameters}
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
	var externalID string
	for _, m := range utmMaps {
		if externalID = util.ExtractUserIDFromMap(m); externalID != "" {
			break
		}
	}
	externalID = util.FirstNonEmpty(externalID, util.ExtractUserIDDeep(raw))

	orderID := util.FirstNonEmpty(
		p.Data.Purchase.PaymentID, p.Data.Purchase.TransactionID, p.Data.Purchase.ID,
		p.Purchase.PaymentID, p.Purchase.TransactionID, p.Purchase.ID,
		p.Data.Order.ID, p.Order.ID, p.ID,
	)
	return purchaseInput{
		GatewayName:       "lastlink",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           orderID,
		Value:             value,
		Currency:          util.FirstNonEmpty(p.Data.Purchase.Currency, p.Purchase.Currency, p.Data.Order.Currency, p.Order.Currency, "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             email,
		Phone:             phone,
		ProductID:         prodID,
		ProductName:       prodName,
		UTMSource:         pick("UtmSource", "utm_source", "source", "src"),
		UTMMedium:         pick("UtmMedium", "utm_medium", "medium"),
		UTMCampaign:       pick("UtmCampaign", "utm_campaign", "campaign"),
		UTMContent:        pick("UtmContent", "utm_content", "content"),
		UTMTerm:           pick("UtmTerm", "utm_term", "term"),
		GCLID:             pick("gclid", "Gclid"),
		TTClid:            pick("ttclid", "Ttclid"),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
	}
}
