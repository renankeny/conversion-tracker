package handlers

import (
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type hublaPaymentSession struct {
	IP  string         `json:"ip"`
	UTM map[string]any `json:"utm"`
}

type hublaPerson struct {
	FirstName           string              `json:"firstName"`
	LastName            string              `json:"lastName"`
	Name                string              `json:"name"`
	Email               string              `json:"email"`
	Phone               string              `json:"phone"`
	FirstPaymentSession hublaPaymentSession `json:"firstPaymentSession"`
}

type hublaAmount struct {
	TotalCents    any `json:"totalCents"`
	Total         any `json:"total"`
	SubtotalCents any `json:"subtotalCents"`
	Subtotal      any `json:"subtotal"`
}

// hublaPayload reflete o Webhook v2.0 oficial da Hubla (invoice.amount.totalCents,
// invoice.payer/user, firstPaymentSession) e o formato legado NewSale.
type hublaPayload struct {
	Type    string `json:"type"`
	Version string `json:"version"`
	Token   string `json:"token"`
	Event   struct {
		Product struct {
			ID   string `json:"id"`
			Name string `json:"name"`
		} `json:"product"`
		Products []struct {
			ID           string `json:"id"`
			Name         string `json:"name"`
			IsOrderBump  bool   `json:"isOrderBump"`
			HasOrderBump bool   `json:"hasOrderBump"`
		} `json:"products"`
		Amount  hublaAmount `json:"amount"`
		Invoice struct {
			ID                  string              `json:"id"`
			OrderID             string              `json:"orderId"`
			ParentInvoiceID     string              `json:"parentInvoiceId"`
			Status              string              `json:"status"`
			PaymentMethod       string              `json:"paymentMethod"`
			ModifiedAt          string              `json:"modifiedAt"`
			Amount              hublaAmount         `json:"amount"`
			AmountCents         any                 `json:"amountCents"`
			TotalAmountCents    any                 `json:"totalAmountCents"`
			Currency            string              `json:"currency"`
			Payer               hublaPerson         `json:"payer"`
			User                hublaPerson         `json:"user"`
			FirstPaymentSession hublaPaymentSession `json:"firstPaymentSession"`
		} `json:"invoice"`
		Payer hublaPerson    `json:"payer"`
		User  hublaPerson    `json:"user"`
		UTM   map[string]any `json:"utm"`
	} `json:"event"`
}

// Hubla processa o webhook /webhooks/hubla.
func (h *Webhooks) Hubla(w http.ResponseWriter, r *http.Request) {
	var p hublaPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	eventName := resolveHublaEventName(p.Type, p.Event.Invoice.Status, p.Event.Invoice.PaymentMethod)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: type=" + p.Type + " status=" + p.Event.Invoice.Status,
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "hubla", p.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildHublaPurchaseInput(p, eventName, accID, webhookPixelQuery(r), r.Header.Get("X-Hubla-Idempotency"), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveHublaEventName(rawType, rawStatus, rawMethod string) string {
	ev := strings.ToLower(strings.TrimSpace(rawType))
	st := strings.ToLower(strings.TrimSpace(rawStatus))
	method := strings.ToLower(strings.TrimSpace(rawMethod))

	// Evita falso reembolso em pedidos apenas solicitados, recusados ou cancelados
	switch ev {
	case "refund_request.created", "refund_request.rejected", "refund_request.canceled", "invoice.payment_failed":
		return ""
	case "invoice.payment_succeeded", "invoice.payment_paid", "newsale":
		return domain.EventPurchase
	case "invoice.refunded", "refund_request.accepted":
		return domain.EventRefund
	case "invoice.created":
		if st == "paid" {
			return domain.EventPurchase
		}
		if method == "" || method == "pix" || method == "bank_slip" || method == "boleto" || st == "unpaid" || st == "pending" {
			return domain.EventAddPaymentInfo
		}
		return ""
	case "invoice.status_updated":
		switch st {
		case "paid", "approved":
			return domain.EventPurchase
		case "unpaid", "pending", "waiting_payment":
			if method == "" || method == "pix" || method == "bank_slip" || method == "boleto" {
				return domain.EventAddPaymentInfo
			}
			return ""
		case "refunded":
			return domain.EventRefund
		case "chargeback", "chargedback", "disputed":
			return domain.EventChargeback
		default:
			return ""
		}
	case "":
		if st == "paid" {
			return domain.EventPurchase
		}
	}
	return detectRefundOrChargeback(ev, st)
}

func buildHublaPurchaseInput(p hublaPayload, eventName string, accID int64, pixelQuery, idempHeader string, raw []byte) purchaseInput {
	inv := p.Event.Invoice
	first := strings.TrimSpace(util.FirstNonEmpty(inv.Payer.FirstName, p.Event.Payer.FirstName, inv.User.FirstName, p.Event.User.FirstName))
	last := strings.TrimSpace(util.FirstNonEmpty(inv.Payer.LastName, p.Event.Payer.LastName, inv.User.LastName, p.Event.User.LastName))
	if first == "" && last == "" {
		first, last = util.SplitFullName(util.FirstNonEmpty(inv.Payer.Name, p.Event.Payer.Name, inv.User.Name, p.Event.User.Name))
	}

	value := util.ParseMoneyCents(inv.Amount.TotalCents)
	for _, cand := range []any{inv.AmountCents, inv.TotalAmountCents, p.Event.Amount.TotalCents, inv.Amount.SubtotalCents} {
		if value == 0 {
			value = util.ParseMoneyCents(cand)
		}
	}
	for _, cand := range []any{inv.Amount.Total, p.Event.Amount.Total, inv.Amount.Subtotal} {
		if value == 0 {
			value = util.ParseMoneyAny(cand)
		}
	}

	ids, names := make([]string, 0, len(p.Event.Products)+1), make([]string, 0, len(p.Event.Products)+1)
	isOrderBump := false
	if p.Event.Product.ID != "" {
		ids = append(ids, p.Event.Product.ID)
	}
	if p.Event.Product.Name != "" {
		names = append(names, p.Event.Product.Name)
	}
	for _, pr := range p.Event.Products {
		if pr.ID != "" && pr.ID != p.Event.Product.ID {
			ids = append(ids, pr.ID)
		}
		if pr.Name != "" && pr.Name != p.Event.Product.Name {
			names = append(names, pr.Name)
		}
		if pr.IsOrderBump {
			isOrderBump = true
		}
	}

	utmMaps := []map[string]any{p.Event.UTM, inv.User.FirstPaymentSession.UTM, p.Event.User.FirstPaymentSession.UTM, inv.FirstPaymentSession.UTM}
	pickUTM := func(keys ...string) string {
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

	return purchaseInput{
		GatewayName:       "hubla",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(inv.ID, inv.OrderID, idempHeader),
		Value:             value,
		Currency:          util.FirstNonEmpty(inv.Currency, "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             util.FirstNonEmpty(inv.Payer.Email, p.Event.Payer.Email, inv.User.Email, p.Event.User.Email),
		Phone:             util.FirstNonEmpty(inv.Payer.Phone, p.Event.Payer.Phone, inv.User.Phone, p.Event.User.Phone),
		ProductID:         strings.Join(ids, ","),
		ProductName:       strings.Join(names, ","),
		IsOrderBump:       isOrderBump,
		IsUpsell:          strings.TrimSpace(inv.ParentInvoiceID) != "" && !isOrderBump,
		ClientIP:          util.FirstNonEmpty(inv.User.FirstPaymentSession.IP, p.Event.User.FirstPaymentSession.IP, inv.FirstPaymentSession.IP),
		UTMSource:         pickUTM("utm_source", "source", "src"),
		UTMMedium:         pickUTM("utm_medium", "medium"),
		UTMCampaign:       pickUTM("utm_campaign", "campaign"),
		UTMContent:        pickUTM("utm_content", "content"),
		UTMTerm:           pickUTM("utm_term", "term"),
		GCLID:             pickUTM("gclid"),
		TTClid:            pickUTM("ttclid"),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RefundedAtISO:     strings.TrimSpace(inv.ModifiedAt),
		RawPayload:        raw,
	}
}
