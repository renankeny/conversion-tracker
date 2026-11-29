package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// tictoPayload reflete o JSON de webhooks v2.0 da Ticto.
type tictoPayload struct {
	Token           string `json:"token"`
	Status          string `json:"status"`
	Currency        string `json:"currency"`
	TransactionHash string `json:"transaction_hash"`
	Transaction     struct {
		Hash string `json:"hash"`
	} `json:"transaction"`
	Order struct {
		ID         any    `json:"id"`
		Hash       string `json:"hash"`
		PaidAmount any    `json:"paid_amount"`
	} `json:"order"`
	Item struct {
		ID          any    `json:"id"`
		ProductID   any    `json:"product_id"`
		Name        string `json:"name"`
		ProductName string `json:"product_name"`
		Amount      any    `json:"amount"`
		Price       any    `json:"price"`
	} `json:"item"`
	Customer struct {
		Name    string          `json:"name"`
		Email   string          `json:"email"`
		Phone   json.RawMessage `json:"phone"`
		Address *struct {
			City    string `json:"city"`
			State   string `json:"state"`
			ZipCode string `json:"zip_code"`
			Country string `json:"country"`
		} `json:"address"`
	} `json:"customer"`
	Tracking  map[string]any `json:"tracking"`
	URLParams struct {
		QueryParams map[string]any `json:"query_params"`
	} `json:"url_params"`
	QueryParams map[string]any `json:"query_params"`
}

func parseTictoPhone(raw json.RawMessage) string {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || bytes.Equal(trimmed, []byte("null")) {
		return ""
	}
	var s string
	if json.Unmarshal(trimmed, &s) == nil {
		return strings.TrimSpace(s)
	}
	var obj struct {
		DDI    any `json:"ddi"`
		DDD    any `json:"ddd"`
		Number any `json:"number"`
	}
	dec := json.NewDecoder(bytes.NewReader(trimmed))
	dec.UseNumber()
	if dec.Decode(&obj) == nil {
		return joinPhoneDDD(anyString(obj.DDI), anyString(obj.DDD), anyString(obj.Number))
	}
	return ""
}

// Ticto processa o webhook /webhooks/ticto.
func (h *Webhooks) Ticto(w http.ResponseWriter, r *http.Request) {
	var p tictoPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	eventName := resolveTictoEventName(p.Status)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + p.Status,
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "ticto", p.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildTictoPurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveTictoEventName(rawStatus string) string {
	st := strings.ToLower(strings.TrimSpace(rawStatus))
	switch st {
	case "authorized", "approved", "paid", "completed", "venda_realizada":
		return domain.EventPurchase
	case "waiting_payment", "bank_slip_created", "pix_created":
		return domain.EventAddPaymentInfo
	case "all_charges_paid", "refused", "canceled", "cancelled", "abandoned_cart":
		return ""
	default:
		return detectRefundOrChargeback(st)
	}
}

func buildTictoPurchaseInput(p tictoPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.Customer.Name)
	value := util.ParseMoneyCents(p.Order.PaidAmount)
	for _, cand := range []any{p.Item.Amount, p.Item.Price} {
		if value == 0 {
			value = util.ParseMoneyCents(cand)
		}
	}

	t1, t2, t3 := p.Tracking, p.URLParams.QueryParams, p.QueryParams
	pick := func(keys ...string) string {
		for _, m := range []map[string]any{t1, t2, t3} {
			for _, k := range keys {
				if v := anyString(m[k]); v != "" {
					return v
				}
			}
		}
		return ""
	}

	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(t1),
		util.ExtractUserIDFromMap(t2),
		util.ExtractUserIDFromMap(t3),
		util.ExtractUserIDDeep(raw),
	)

	in := purchaseInput{
		GatewayName:       "ticto",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(p.Order.Hash, p.Transaction.Hash, p.TransactionHash, anyString(p.Order.ID)),
		Value:             value,
		Currency:          util.FirstNonEmpty(strings.TrimSpace(p.Currency), "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             p.Customer.Email,
		Phone:             parseTictoPhone(p.Customer.Phone),
		ProductID:         util.FirstNonEmpty(anyString(p.Item.ProductID), anyString(p.Item.ID)),
		ProductName:       util.FirstNonEmpty(p.Item.ProductName, p.Item.Name),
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
	if addr := p.Customer.Address; addr != nil {
		in.City = strings.TrimSpace(addr.City)
		in.State = strings.TrimSpace(addr.State)
		in.PostalCode = strings.TrimSpace(addr.ZipCode)
		in.Country = strings.TrimSpace(addr.Country)
	}
	return in
}
