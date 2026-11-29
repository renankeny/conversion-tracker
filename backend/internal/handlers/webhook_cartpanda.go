package handlers

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type cartpandaAddress struct {
	FirstName   string `json:"first_name"`
	LastName    string `json:"last_name"`
	Phone       string `json:"phone"`
	City        string `json:"city"`
	Province    string `json:"province"`
	State       string `json:"state"`
	Country     string `json:"country"`
	CountryCode string `json:"country_code"`
	Zip         string `json:"zip"`
}

type cartpandaOrder struct {
	ID              any    `json:"id"`
	Number          any    `json:"number"`
	OrderNumber     any    `json:"order_number"`
	Token           string `json:"token"`
	Status          string `json:"status"`
	PaymentStatus   string `json:"payment_status"`
	FinancialStatus string `json:"financial_status"`
	Currency        string `json:"currency"`
	TotalPrice      any    `json:"total_price"`
	SubtotalPrice   any    `json:"subtotal_price"`
	LandingSite     string `json:"landing_site"`
	OrderStatusURL  string `json:"order_status_url"`
	Customer        struct {
		FirstName string `json:"first_name"`
		LastName  string `json:"last_name"`
		Name      string `json:"name"`
		Email     string `json:"email"`
		Phone     string `json:"phone"`
	} `json:"customer"`
	ShippingAddress   *cartpandaAddress `json:"shipping_address"`
	BillingAddress    *cartpandaAddress `json:"billing_address"`
	LineItems         []struct {
		ProductID any    `json:"product_id"`
		VariantID any    `json:"variant_id"`
		Title     string `json:"title"`
		Name      string `json:"name"`
	} `json:"line_items"`
	ConversionSummary map[string]any `json:"conversion_summary"`
}

type cartpandaDataEnvelope struct {
	Order             cartpandaOrder `json:"order"`
	ConversionSummary map[string]any `json:"conversion_summary"`
	cartpandaOrder
}

// cartpandaPayload suporta os envelopes oficiais da Cartpanda:
// {event, data: {order: {...}}}, {event, data: {...}}, {event, order: {...}} e pedido na raiz.
type cartpandaPayload struct {
	Event             string                `json:"event"`
	Order             cartpandaOrder        `json:"order"`
	Data              cartpandaDataEnvelope `json:"data"`
	ConversionSummary map[string]any        `json:"conversion_summary"`
	cartpandaOrder
}

// Cartpanda processa o webhook /webhooks/cartpanda.
func (h *Webhooks) Cartpanda(w http.ResponseWriter, r *http.Request) {
	rawBody, _ := readWebhookBody(r)
	var p cartpandaPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	ord, conv := resolveCartpandaOrder(p)
	ev := strings.ToLower(strings.TrimSpace(p.Event))
	finSt := strings.ToLower(strings.TrimSpace(util.FirstNonEmpty(ord.PaymentStatus, ord.FinancialStatus, ord.Status)))
	eventName := resolveCartpandaEventName(ev, finSt)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: " + util.FirstNonEmpty(p.Event, finSt),
		})
		return
	}

	accID := ExtractAccountID(r)
	hmacHeader := util.FirstNonEmpty(
		r.Header.Get("X-Cartpanda-Hmac-Sha256"),
		r.Header.Get("X-Cartpanda-Signature"),
		r.Header.Get("X-Shop-Hmac-Sha256"),
	)
	if !h.validateHMACOrToken(r.Context(), r, accID, "cartpanda", rawBody, hmacHeader, "", ord.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildCartpandaPurchaseInput(ord, conv, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveCartpandaOrder(p cartpandaPayload) (cartpandaOrder, map[string]any) {
	ord := p.Data.Order
	if anyString(ord.ID) == "" && anyString(ord.OrderNumber) == "" && anyString(ord.Number) == "" {
		if anyString(p.Data.cartpandaOrder.ID) != "" || anyString(p.Data.cartpandaOrder.OrderNumber) != "" || anyString(p.Data.cartpandaOrder.Number) != "" {
			ord = p.Data.cartpandaOrder
		} else if anyString(p.Order.ID) != "" || anyString(p.Order.OrderNumber) != "" || anyString(p.Order.Number) != "" {
			ord = p.Order
		} else {
			ord = p.cartpandaOrder
		}
	}
	conv := ord.ConversionSummary
	if len(conv) == 0 {
		conv = p.Data.ConversionSummary
	}
	if len(conv) == 0 {
		conv = p.ConversionSummary
	}
	return ord, conv
}

func resolveCartpandaEventName(ev, finSt string) string {
	switch ev {
	case "order.paid", "order_paid":
		return domain.EventPurchase
	case "order.created", "order_created":
		if finSt == "paid" || finSt == "approved" || finSt == "completed" {
			return domain.EventPurchase
		}
		if finSt == "" || finSt == "pending" || finSt == "waiting_payment" || finSt == "unpaid" || finSt == "created" || finSt == "authorized" {
			return domain.EventAddPaymentInfo
		}
	}
	if rev := detectRefundOrChargeback(ev, finSt); rev != "" {
		return rev
	}
	if finSt == "paid" || finSt == "approved" || finSt == "completed" {
		return domain.EventPurchase
	}
	return ""
}

func buildCartpandaPurchaseInput(ord cartpandaOrder, conv map[string]any, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	addr := ord.ShippingAddress
	if addr == nil {
		addr = ord.BillingAddress
	}
	first := strings.TrimSpace(ord.Customer.FirstName)
	last := strings.TrimSpace(ord.Customer.LastName)
	if first == "" && last == "" {
		first, last = util.SplitFullName(ord.Customer.Name)
	}
	if first == "" && addr != nil {
		first, last = strings.TrimSpace(addr.FirstName), strings.TrimSpace(addr.LastName)
	}

	val := util.ParseMoneyAny(ord.TotalPrice)
	if val == 0 {
		val = util.ParseMoneyAny(ord.SubtotalPrice)
	}

	ids, names := make([]string, 0, len(ord.LineItems)), make([]string, 0, len(ord.LineItems))
	for _, li := range ord.LineItems {
		if id := util.FirstNonEmpty(anyString(li.ProductID), anyString(li.VariantID)); id != "" {
			ids = append(ids, id)
		}
		if nm := util.FirstNonEmpty(strings.TrimSpace(li.Title), strings.TrimSpace(li.Name)); nm != "" {
			names = append(names, nm)
		}
	}

	utmSrc, utmMed, utmCamp, utmCont, utmTerm, gclid, ttclid := extractCartpandaAttribution(conv, ord.LandingSite)
	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(conv),
		util.ExtractUserIDFromUTM(ord.LandingSite),
		util.ExtractUserIDDeep(raw),
	)

	in := purchaseInput{
		GatewayName:       "cartpanda",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(anyString(ord.ID), anyString(ord.OrderNumber), anyString(ord.Number)),
		Value:             val,
		Currency:          util.FirstNonEmpty(ord.Currency, "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             ord.Customer.Email,
		Phone:             ord.Customer.Phone,
		ProductID:         strings.Join(ids, ","),
		ProductName:       strings.Join(names, ","),
		SourceURL:         util.FirstNonEmpty(strings.TrimSpace(ord.OrderStatusURL), strings.TrimSpace(ord.LandingSite)),
		UTMSource:         utmSrc,
		UTMMedium:         utmMed,
		UTMCampaign:       utmCamp,
		UTMContent:        utmCont,
		UTMTerm:           utmTerm,
		GCLID:             gclid,
		TTClid:            ttclid,
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
	}
	if addr != nil {
		if in.Phone == "" {
			in.Phone = strings.TrimSpace(addr.Phone)
		}
		in.City = strings.TrimSpace(addr.City)
		in.State = util.FirstNonEmpty(strings.TrimSpace(addr.State), strings.TrimSpace(addr.Province))
		in.Country = util.FirstNonEmpty(strings.TrimSpace(addr.CountryCode), strings.TrimSpace(addr.Country))
		in.PostalCode = strings.TrimSpace(addr.Zip)
	}
	return in
}

func extractCartpandaAttribution(conv map[string]any, landingSite string) (src, med, camp, cont, term, gclid, ttclid string) {
	if conv != nil {
		src = util.FirstNonEmpty(anyString(conv["utm_source"]), anyString(conv["source"]))
		med = util.FirstNonEmpty(anyString(conv["utm_medium"]), anyString(conv["medium"]))
		camp = util.FirstNonEmpty(anyString(conv["utm_campaign"]), anyString(conv["campaign"]))
		cont = util.FirstNonEmpty(anyString(conv["utm_content"]), anyString(conv["content"]))
		term = util.FirstNonEmpty(anyString(conv["utm_term"]), anyString(conv["term"]))
		gclid = anyString(conv["gclid"])
		ttclid = anyString(conv["ttclid"])
	}
	if u, err := url.Parse(strings.TrimSpace(landingSite)); err == nil && u != nil {
		q := u.Query()
		src = util.FirstNonEmpty(src, strings.TrimSpace(q.Get("utm_source")))
		med = util.FirstNonEmpty(med, strings.TrimSpace(q.Get("utm_medium")))
		camp = util.FirstNonEmpty(camp, strings.TrimSpace(q.Get("utm_campaign")))
		cont = util.FirstNonEmpty(cont, strings.TrimSpace(q.Get("utm_content")))
		term = util.FirstNonEmpty(term, strings.TrimSpace(q.Get("utm_term")))
		gclid = util.FirstNonEmpty(gclid, strings.TrimSpace(q.Get("gclid")))
		ttclid = util.FirstNonEmpty(ttclid, strings.TrimSpace(q.Get("ttclid")))
	}
	return
}
