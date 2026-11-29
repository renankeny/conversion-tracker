package handlers

import (
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type greennSale struct {
	ID              any    `json:"id"`
	TransactionCode string `json:"transaction_code"`
	Status          string `json:"status"`
	Amount          any    `json:"amount"`
	Total           any    `json:"total"`
	TotalAmount     any    `json:"total_amount"`
	Currency        string `json:"currency"`
	Type            string `json:"type"`
}

type greennClient struct {
	Name      string `json:"name"`
	Email     string `json:"email"`
	Cellphone string `json:"cellphone"`
	Phone     string `json:"phone"`
	Whatsapp  string `json:"whatsapp"`
	Zipcode   string `json:"zipcode"`
	City      string `json:"city"`
	UF        string `json:"uf"`
	State     string `json:"state"`
	Country   string `json:"country"`
}

// greennPayload suporta Webhook 2.0 da Greenn para vendas (sale) e contratos (currentSale).
type greennPayload struct {
	Type          string       `json:"type"`
	Event         string       `json:"event"`
	CurrentStatus string       `json:"currentStatus"`
	Status        string       `json:"status"`
	Token         string       `json:"token"`
	Sale          greennSale   `json:"sale"`
	CurrentSale   greennSale   `json:"currentSale"`
	Contract      struct {
		ID     any    `json:"id"`
		Status string `json:"status"`
	} `json:"contract"`
	Client  greennClient `json:"client"`
	Buyer   greennClient `json:"buyer"`
	Product struct {
		ID     any    `json:"id"`
		Name   string `json:"name"`
		Amount any    `json:"amount"`
	} `json:"product"`
	Metas     map[string]any `json:"metas"`
	SaleMetas any            `json:"saleMetas"`
	Lead      map[string]any `json:"lead"`
}

// Greenn processa o webhook /webhooks/greenn.
func (h *Webhooks) Greenn(w http.ResponseWriter, r *http.Request) {
	var p greennPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	sale := resolveGreennSale(p)
	st := strings.ToLower(strings.TrimSpace(util.FirstNonEmpty(p.CurrentStatus, sale.Status, p.Status)))
	eventName := resolveGreennEventName(p.Event, st)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + util.FirstNonEmpty(st, p.Event),
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "greenn", p.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildGreennPurchaseInput(p, sale, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveGreennSale(p greennPayload) greennSale {
	if anyString(p.Sale.ID) != "" || p.Sale.TransactionCode != "" || util.ParseMoneyAny(p.Sale.Amount) > 0 || util.ParseMoneyAny(p.Sale.Total) > 0 {
		return p.Sale
	}
	return p.CurrentSale
}

func resolveGreennEventName(rawEvent, st string) string {
	switch st {
	case "paid", "approved", "pago":
		return domain.EventPurchase
	case "waiting_payment", "pending_payment", "pending":
		return domain.EventAddPaymentInfo
	case "refused", "canceled", "cancelled", "unpaid", "trialing":
		return ""
	}
	return detectRefundOrChargeback(rawEvent, st)
}

func parseGreennMetas(raw any) map[string]any {
	out := make(map[string]any)
	switch v := raw.(type) {
	case map[string]any:
		for k, val := range v {
			out[k] = val
		}
	case []any:
		for _, elem := range v {
			m, ok := elem.(map[string]any)
			if !ok {
				continue
			}
			k := strings.TrimSpace(util.FirstNonEmpty(anyString(m["meta_key"]), anyString(m["key"])))
			val := util.FirstNonEmpty(anyString(m["meta_value"]), anyString(m["value"]))
			if k != "" && val != "" {
				out[k] = val
			}
		}
	}
	return out
}

func buildGreennPurchaseInput(p greennPayload, sale greennSale, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	cli := p.Client
	if cli.Email == "" && cli.Name == "" && cli.Cellphone == "" && cli.Phone == "" {
		cli = p.Buyer
	}
	first, last := util.SplitFullName(cli.Name)
	phone := util.FirstNonEmpty(cli.Cellphone, cli.Phone, cli.Whatsapp)

	value := util.ParseMoneyAny(sale.Amount)
	for _, cand := range []any{sale.Total, sale.TotalAmount, p.Product.Amount} {
		if value == 0 {
			value = util.ParseMoneyAny(cand)
		}
	}

	sm := parseGreennMetas(p.SaleMetas)
	utmMaps := []map[string]any{sm, p.Metas, p.Lead}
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
		util.ExtractUserIDFromMap(sm),
		util.ExtractUserIDFromMap(p.Metas),
		util.ExtractUserIDFromMap(p.Lead),
		util.ExtractUserIDDeep(raw),
	)

	saleType := strings.ToLower(sale.Type)
	return purchaseInput{
		GatewayName:       "greenn",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(sale.TransactionCode, anyString(sale.ID), anyString(p.Contract.ID)),
		Value:             value,
		Currency:          util.FirstNonEmpty(sale.Currency, "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             cli.Email,
		Phone:             phone,
		ProductID:         anyString(p.Product.ID),
		ProductName:       p.Product.Name,
		IsOrderBump:       strings.Contains(saleType, "bump"),
		IsUpsell:          strings.Contains(saleType, "upsell"),
		City:              strings.TrimSpace(cli.City),
		State:             util.FirstNonEmpty(strings.TrimSpace(cli.UF), strings.TrimSpace(cli.State)),
		PostalCode:        strings.TrimSpace(cli.Zipcode),
		Country:           strings.TrimSpace(cli.Country),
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
}
