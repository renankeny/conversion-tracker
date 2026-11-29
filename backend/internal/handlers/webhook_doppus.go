package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// doppusPayload reflete o JSON de webhooks da Doppus.
type doppusPayload struct {
	ID              any             `json:"id"`
	Event           string          `json:"event"`
	TransactionCode string          `json:"transaction_code"`
	Token           string          `json:"token"`
	StatusRaw       json.RawMessage `json:"status"`
	Customer        struct {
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
	Transaction struct {
		TotalValue any    `json:"total_value"`
		SaleValue  any    `json:"sale_value"`
		Status     string `json:"status"`
	} `json:"transaction"`
	Items []struct {
		ItemCode    string `json:"item_code"`
		ItemName    string `json:"item_name"`
		Code        string `json:"code"`
		Name        string `json:"name"`
		Description string `json:"description"`
		ItemValue   any    `json:"item_value"`
		SaleValue   any    `json:"sale_value"`
		Price       any    `json:"price"`
	} `json:"items"`
	UTM      map[string]any `json:"utm"`
	Tracking map[string]any `json:"tracking"`
}

func parseDoppusStatus(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		Code   any    `json:"code"`
		Status string `json:"status"`
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if dec.Decode(&obj) == nil {
		return util.FirstNonEmpty(anyString(obj.Code), strings.TrimSpace(obj.Status))
	}
	return ""
}

// Doppus processa o webhook /webhooks/doppus.
func (h *Webhooks) Doppus(w http.ResponseWriter, r *http.Request) {
	var p doppusPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	st := util.FirstNonEmpty(parseDoppusStatus(p.StatusRaw), p.Transaction.Status)
	value := resolveDoppusValue(p)
	eventName := resolveDoppusEventName(p.Event, st, p.TransactionCode, value)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + util.FirstNonEmpty(st, p.Event),
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "doppus", p.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildDoppusPurchaseInput(p, eventName, value, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveDoppusValue(p doppusPayload) float64 {
	value := util.ParseMoneyAny(p.Transaction.TotalValue)
	if value == 0 {
		value = util.ParseMoneyAny(p.Transaction.SaleValue)
	}
	if value == 0 && len(p.Items) > 0 {
		for _, cand := range []any{p.Items[0].ItemValue, p.Items[0].SaleValue, p.Items[0].Price} {
			if value = util.ParseMoneyAny(cand); value > 0 {
				break
			}
		}
	}
	return value
}

func resolveDoppusEventName(rawEvent, rawStatus, txCode string, value float64) string {
	ev := strings.ToLower(strings.TrimSpace(rawEvent))
	st := strings.ToLower(strings.TrimSpace(rawStatus))

	switch st {
	case "approved", "completed", "complete", "paid", "aprovado":
		return domain.EventPurchase
	case "waiting", "waiting_payment", "pending":
		return domain.EventAddPaymentInfo
	case "reversed":
		return domain.EventRefund
	case "contested", "claimed":
		return domain.EventChargeback
	case "canceled", "cancelled", "refused", "expired":
		return ""
	}
	if ev == "purchase_approved" || ev == "sale_approved" || (st == "" && ev == "" && txCode != "" && value > 0) {
		return domain.EventPurchase
	}
	return detectRefundOrChargeback(ev, st)
}

func buildDoppusPurchaseInput(p doppusPayload, eventName string, value float64, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.Customer.Name)

	ids, names := make([]string, 0, len(p.Items)), make([]string, 0, len(p.Items))
	for _, it := range p.Items {
		if id := util.FirstNonEmpty(it.ItemCode, it.Code); id != "" {
			ids = append(ids, id)
		}
		if nm := util.FirstNonEmpty(strings.TrimSpace(it.ItemName), strings.TrimSpace(it.Name), strings.TrimSpace(it.Description)); nm != "" {
			names = append(names, nm)
		}
	}

	utmMaps := []map[string]any{p.UTM, p.Tracking}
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
		util.ExtractUserIDFromMap(p.UTM),
		util.ExtractUserIDFromMap(p.Tracking),
		util.ExtractUserIDDeep(raw),
	)

	in := purchaseInput{
		GatewayName:       "doppus",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(p.TransactionCode, anyString(p.ID)),
		Value:             value,
		Currency:          "BRL",
		FirstName:         first,
		LastName:          last,
		Email:             p.Customer.Email,
		Phone:             p.Customer.Phone,
		ProductID:         strings.Join(ids, ","),
		ProductName:       strings.Join(names, ","),
		ClientIP:          pick("ip_address", "ip"),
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
