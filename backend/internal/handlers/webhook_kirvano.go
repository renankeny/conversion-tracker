package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// kirvanoPayload reflete o JSON de webhook da Kirvano com tipagem flexível de valores.
type kirvanoPayload struct {
	Event         string `json:"event"`
	Status        string `json:"status"`
	SaleID        any    `json:"sale_id"`
	SecurityToken string `json:"security_token"`
	Token         string `json:"token"`
	TotalPrice    any    `json:"total_price"`
	Currency      string `json:"currency"`
	Fiscal        struct {
		TotalValue    any `json:"total_value"`
		OriginalValue any `json:"original_value"`
		NetValue      any `json:"net_value"`
	} `json:"fiscal"`
	Customer struct {
		Name        string `json:"name"`
		Email       string `json:"email"`
		PhoneNumber string `json:"phone_number"`
		Phone       string `json:"phone"`
		Document    string `json:"document"`
	} `json:"customer"`
	Products []struct {
		ID          any    `json:"id"`
		Name        string `json:"name"`
		OfferID     any    `json:"offer_id"`
		OfferName   string `json:"offer_name"`
		IsOrderBump bool   `json:"is_order_bump"`
	} `json:"products"`
	UTM map[string]any `json:"utm"`
}

// Kirvano processa o webhook /webhooks/kirvano.
func (h *Webhooks) Kirvano(w http.ResponseWriter, r *http.Request) {
	raw, err := readWebhookBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}
	var p kirvanoPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	eventName := resolveKirvanoEventName(p.Event, p.Status)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: event=" + p.Event + " status=" + p.Status,
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "kirvano", p.SecurityToken, p.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildKirvanoPurchaseInput(p, eventName, accID, webhookPixelQuery(r), raw)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveKirvanoEventName(rawEvent, rawStatus string) string {
	ev := strings.ToUpper(strings.TrimSpace(rawEvent))
	st := strings.ToUpper(strings.TrimSpace(rawStatus))
	switch ev {
	case "SALE_APPROVED", "PURCHASE_APPROVED", "SUBSCRIPTION_RENEWED":
		return domain.EventPurchase
	case "PIX_GENERATED", "BANK_SLIP_GENERATED", "BILLET_GENERATED":
		return domain.EventAddPaymentInfo
	case "SALE_REFUSED", "SALE_CANCELED", "ABANDONED_CART", "SUBSCRIPTION_CANCELED":
		return ""
	case "":
		if st == "APPROVED" || st == "PAID" {
			return domain.EventPurchase
		}
		if st == "PENDING" || st == "WAITING_PAYMENT" {
			return domain.EventAddPaymentInfo
		}
	}
	return detectRefundOrChargeback(ev, st)
}

func buildKirvanoPurchaseInput(p kirvanoPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.Customer.Name)
	value := util.ParseMoneyAny(p.Fiscal.TotalValue)
	for _, cand := range []any{p.TotalPrice, p.Fiscal.OriginalValue, p.Fiscal.NetValue} {
		if value == 0 {
			value = util.ParseMoneyAny(cand)
		}
	}

	ids, names := make([]string, 0, len(p.Products)), make([]string, 0, len(p.Products))
	for _, pr := range p.Products {
		if id := util.FirstNonEmpty(anyString(pr.ID), anyString(pr.OfferID)); id != "" {
			ids = append(ids, id)
		}
		if nm := util.FirstNonEmpty(strings.TrimSpace(pr.Name), strings.TrimSpace(pr.OfferName)); nm != "" {
			names = append(names, nm)
		}
	}
	isOrderBump := len(p.Products) == 1 && p.Products[0].IsOrderBump

	u := p.UTM
	return purchaseInput{
		GatewayName:       "kirvano",
		EventName:         eventName,
		ExternalID:        util.FirstNonEmpty(util.ExtractUserIDFromMap(u), util.ExtractUserIDDeep(raw)),
		OrderID:           anyString(p.SaleID),
		Value:             value,
		Currency:          util.FirstNonEmpty(strings.TrimSpace(p.Currency), "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             p.Customer.Email,
		Phone:             util.FirstNonEmpty(p.Customer.PhoneNumber, p.Customer.Phone),
		ProductID:         strings.Join(ids, ","),
		ProductName:       strings.Join(names, ","),
		IsOrderBump:       isOrderBump,
		UTMSource:         util.FirstNonEmpty(anyString(u["utm_source"]), anyString(u["source"]), anyString(u["src"])),
		UTMMedium:         util.FirstNonEmpty(anyString(u["utm_medium"]), anyString(u["medium"])),
		UTMCampaign:       util.FirstNonEmpty(anyString(u["utm_campaign"]), anyString(u["campaign"])),
		UTMContent:        util.FirstNonEmpty(anyString(u["utm_content"]), anyString(u["content"])),
		UTMTerm:           util.FirstNonEmpty(anyString(u["utm_term"]), anyString(u["term"])),
		GCLID:             anyString(u["gclid"]),
		TTClid:            anyString(u["ttclid"]),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
	}
}
