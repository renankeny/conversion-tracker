package handlers

import (
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type appmaxProduct struct {
	ID   any    `json:"id"`
	SKU  string `json:"sku"`
	Name string `json:"name"`
}

type appmaxData struct {
	ID                any    `json:"id"`
	OrderID           any    `json:"order_id"`
	UpsellOrderID     any    `json:"upsell_order_id"`
	Status            string `json:"status"`
	StatusCode        any    `json:"status_code"`
	Total             any    `json:"total"`
	Subtotal          any    `json:"subtotal"`
	TotalAmount       any    `json:"total_amount"`
	FullPaymentAmount any    `json:"full_payment_amount"`
	Payment           struct {
		Amount any `json:"amount"`
	} `json:"payment"`
	Customer struct {
		Name        string `json:"name"`
		Firstname   string `json:"firstname"`
		Lastname    string `json:"lastname"`
		Email       string `json:"email"`
		Telephone   string `json:"telephone"`
		Phone       string `json:"phone"`
		PhoneNumber string `json:"phone_number"`
		City        string `json:"city"`
		State       string `json:"state"`
		Postcode    string `json:"postcode"`
		Country     string `json:"country"`
	} `json:"customer"`
	// Campos achatados do "Modelo com Dois Níveis" da Appmax
	CustomerFirstname string `json:"customer_firstname"`
	CustomerLastname  string `json:"customer_lastname"`
	CustomerEmail     string `json:"customer_email"`
	CustomerTelephone string `json:"customer_telephone"`

	Products []appmaxProduct `json:"products"`
	Items    []appmaxProduct `json:"items"`
	Bundles  []struct {
		Products []appmaxProduct `json:"products"`
	} `json:"bundles"`
	Tracking map[string]any `json:"tracking"`
	Meta     map[string]any `json:"meta"`
	UTM      map[string]any `json:"utm"`
}

// appmaxPayload suporta Modelo Padrão ({event, data}), Modelo Plano e API v4.
type appmaxPayload struct {
	Event       string     `json:"event"`
	Token       string     `json:"token"`
	AccessToken string     `json:"access_token"`
	Data        appmaxData `json:"data"`
	appmaxData
}

// Appmax processa o webhook /webhooks/appmax (Apphooks e API v4).
// Valida header oficial Signature (HMAC-SHA256) e fallback de token.
func (h *Webhooks) Appmax(w http.ResponseWriter, r *http.Request) {
	rawBody, _ := readWebhookBody(r)
	var p appmaxPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	d := p.Data
	if anyString(d.ID) == "" && anyString(d.OrderID) == "" && d.Customer.Email == "" && d.CustomerEmail == "" {
		d = p.appmaxData
	}

	eventName := resolveAppmaxEventName(p.Event, d.Status)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: " + util.FirstNonEmpty(p.Event, d.Status),
		})
		return
	}

	accID := ExtractAccountID(r)
	hmacHeader := util.FirstNonEmpty(r.Header.Get("Signature"), r.Header.Get("X-Appmax-Signature"))
	if !h.validateHMACOrToken(r.Context(), r, accID, "appmax", rawBody, hmacHeader, "", p.Token, p.AccessToken) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildAppmaxPurchaseInput(d, p.Event, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveAppmaxEventName(rawEvent, rawStatus string) string {
	ev := strings.ToLower(strings.TrimSpace(rawEvent))
	st := strings.ToLower(strings.TrimSpace(rawStatus))

	// chargeback_vencido significa que o lojista ganhou a disputa (não é estorno)
	if st == "chargeback_vencido" || ev == "chargeback_vencido" || st == "cancelado" || st == "canceled" || st == "recusado" || st == "refused" {
		return ""
	}
	switch ev {
	case "orderpaid", "orderpaidbypix", "orderapproved", "orderintegrated", "orderupsell",
		"order.paid", "order_paid", "order.approved", "order_approved", "payment.approved":
		return domain.EventPurchase
	case "orderpixcreated", "pixcreated", "orderbilletcreated", "billetcreated":
		return domain.EventAddPaymentInfo
	case "orderrefund", "order.refunded", "refund.processed":
		return domain.EventRefund
	case "orderchargeback":
		return domain.EventChargeback
	}
	switch st {
	case "aprovado", "integrado", "pago", "paid", "approved":
		return domain.EventPurchase
	case "pendente", "pending", "waiting_payment":
		return domain.EventAddPaymentInfo
	case "chargeback_em_tratativa", "chargeback_em_disputa", "chargeback_perdido":
		return domain.EventChargeback
	}
	return detectRefundOrChargeback(ev, st)
}

func buildAppmaxPurchaseInput(d appmaxData, rawEvent, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first := strings.TrimSpace(util.FirstNonEmpty(d.Customer.Firstname, d.CustomerFirstname))
	last := strings.TrimSpace(util.FirstNonEmpty(d.Customer.Lastname, d.CustomerLastname))
	if first == "" && last == "" {
		first, last = util.SplitFullName(d.Customer.Name)
	}

	// API v4 usa centavos em total_amount/full_payment_amount/payment.amount; Apphooks v3 usa reais em total/subtotal
	value := util.ParseMoneyCents(d.TotalAmount)
	for _, cand := range []any{d.FullPaymentAmount, d.Payment.Amount} {
		if value == 0 {
			value = util.ParseMoneyCents(cand)
		}
	}
	if value == 0 {
		value = util.ParseMoneyAny(d.Total)
	}
	if value == 0 {
		value = util.ParseMoneyAny(d.Subtotal)
	}

	prods := append([]appmaxProduct(nil), d.Products...)
	prods = append(prods, d.Items...)
	for _, b := range d.Bundles {
		prods = append(prods, b.Products...)
	}
	ids, names := make([]string, 0, len(prods)), make([]string, 0, len(prods))
	for _, pr := range prods {
		if id := util.FirstNonEmpty(anyString(pr.ID), pr.SKU); id != "" {
			ids = append(ids, id)
		}
		if nm := strings.TrimSpace(pr.Name); nm != "" {
			names = append(names, nm)
		}
	}

	utmMaps := []map[string]any{d.UTM, d.Meta, d.Tracking}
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
		util.ExtractUserIDFromMap(d.UTM),
		util.ExtractUserIDFromMap(d.Meta),
		util.ExtractUserIDFromMap(d.Tracking),
		util.ExtractUserIDDeep(raw),
	)

	isUpsell := strings.EqualFold(strings.TrimSpace(rawEvent), "OrderUpsell") || anyString(d.UpsellOrderID) != ""
	return purchaseInput{
		GatewayName:       "appmax",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(anyString(d.OrderID), anyString(d.ID)),
		Value:             value,
		Currency:          "BRL",
		FirstName:         first,
		LastName:          last,
		Email:             util.FirstNonEmpty(d.Customer.Email, d.CustomerEmail),
		Phone:             util.FirstNonEmpty(d.Customer.Telephone, d.Customer.Phone, d.Customer.PhoneNumber, d.CustomerTelephone),
		ProductID:         strings.Join(ids, ","),
		ProductName:       strings.Join(names, ","),
		IsUpsell:          isUpsell,
		City:              strings.TrimSpace(d.Customer.City),
		State:             strings.TrimSpace(d.Customer.State),
		PostalCode:        strings.TrimSpace(d.Customer.Postcode),
		Country:           strings.TrimSpace(d.Customer.Country),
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
