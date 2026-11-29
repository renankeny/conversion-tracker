package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// yampiPhone decodifica telefone Yampi nos 3 formatos reais:
// string ("11999999999"), {full_number} ou {data: {full_number, country_code, area, number}}.
type yampiPhone struct {
	Full string
}

func (p *yampiPhone) UnmarshalJSON(b []byte) error {
	b = bytes.TrimSpace(b)
	if len(b) == 0 || string(b) == "null" {
		return nil
	}
	var s string
	if json.Unmarshal(b, &s) == nil {
		p.Full = strings.TrimSpace(s)
		return nil
	}
	var obj struct {
		FullNumber  string `json:"full_number"`
		CountryCode string `json:"country_code"`
		Area        string `json:"area"`
		Number      string `json:"number"`
		Data        struct {
			FullNumber  string `json:"full_number"`
			CountryCode string `json:"country_code"`
			Area        string `json:"area"`
			Number      string `json:"number"`
		} `json:"data"`
	}
	if json.Unmarshal(b, &obj) != nil {
		return nil
	}
	p.Full = util.FirstNonEmpty(strings.TrimSpace(obj.Data.FullNumber), strings.TrimSpace(obj.FullNumber),
		strings.TrimSpace(obj.Data.CountryCode+obj.Data.Area+obj.Data.Number), strings.TrimSpace(obj.CountryCode+obj.Area+obj.Number))
	return nil
}

type yampiCustomerFields struct {
	Name  string     `json:"name"`
	Email string     `json:"email"`
	CPF   string     `json:"cpf"`
	Phone yampiPhone `json:"phone"`
}

type yampiAddressFields struct {
	City    string `json:"city"`
	State   string `json:"state"`
	UF      string `json:"uf"`
	Zipcode string `json:"zipcode"`
}

type yampiPayload struct {
	Event    string `json:"event"`
	Resource struct {
		ID              any    `json:"id"`
		Number          any    `json:"number"`
		ValueTotal      any    `json:"value_total"`
		BuyerValueTotal any    `json:"buyer_value_total"`
		Total           any    `json:"total"`
		Subtotal        any    `json:"subtotal"`
		IP              string `json:"ip"`
		UTMSource       string `json:"utm_source"`
		UTMMedium       string `json:"utm_medium"`
		UTMCampaign     string `json:"utm_campaign"`
		UTMContent      string `json:"utm_content"`
		UTMTerm         string `json:"utm_term"`
		Status          struct {
			Alias string `json:"alias"`
			Name  string `json:"name"`
			Data  struct {
				Alias string `json:"alias"`
				Name  string `json:"name"`
			} `json:"data"`
		} `json:"status"`
		Customer struct {
			Data yampiCustomerFields `json:"data"`
			yampiCustomerFields
		} `json:"customer"`
		ShippingAddress struct {
			Data yampiAddressFields `json:"data"`
			yampiAddressFields
		} `json:"shipping_address"`
		Items struct {
			Data []struct {
				ProductID any    `json:"product_id"`
				ItemSKU   string `json:"item_sku"`
				Name      string `json:"name"`
				Title     string `json:"title"`
				SKU       struct {
					Data struct {
						Title string `json:"title"`
					} `json:"data"`
				} `json:"sku"`
			} `json:"data"`
		} `json:"items"`
	} `json:"resource"`
}

// Yampi processa o webhook /webhooks/yampi.
// Suporta assinatura X-Yampi-Hmac-SHA256 (Base64 oficial Yampi e Hex),
// envelopes resource.customer.data / resource.status.data e eventos order.paid,
// order.created (pendente) e order.status.updated.
func (h *Webhooks) Yampi(w http.ResponseWriter, r *http.Request) {
	raw, err := readWebhookBody(r)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid body")
		return
	}

	var p yampiPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	statusAlias := strings.ToLower(strings.TrimSpace(util.FirstNonEmpty(
		p.Resource.Status.Data.Alias,
		p.Resource.Status.Alias,
		p.Resource.Status.Data.Name,
		p.Resource.Status.Name,
	)))
	eventName := resolveYampiEventName(p.Event, statusAlias)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: " + util.FirstNonEmpty(p.Event, statusAlias),
		})
		return
	}

	accID := ExtractAccountID(r)
	hmacHeader := r.Header.Get("X-Yampi-Hmac-SHA256")
	if !h.validateHMACOrToken(r.Context(), r, accID, "yampi", raw, hmacHeader, "") {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid hmac signature"})
		return
	}

	in := buildYampiPurchaseInput(p, eventName, accID, webhookPixelQuery(r), raw)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveYampiEventName(rawEvent, statusAlias string) string {
	ev := strings.ToLower(strings.TrimSpace(rawEvent))
	st := strings.ToLower(strings.TrimSpace(statusAlias))
	switch ev {
	case "order.paid":
		return domain.EventPurchase
	case "order.created":
		if st == "paid" || st == "approved" {
			return domain.EventPurchase
		}
		if st == "" || st == "waiting_payment" || st == "pending" || st == "in_analysis" {
			return domain.EventAddPaymentInfo
		}
	case "order.status.updated":
		if st == "paid" || st == "approved" {
			return domain.EventPurchase
		}
		if st == "waiting_payment" || st == "pending" {
			return domain.EventAddPaymentInfo
		}
	}
	return detectRefundOrChargeback(ev, st)
}

func buildYampiPurchaseInput(p yampiPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	cust := p.Resource.Customer.Data
	if cust.Email == "" && cust.Name == "" && cust.Phone.Full == "" {
		cust = p.Resource.Customer.yampiCustomerFields
	}
	addr := p.Resource.ShippingAddress.Data
	if addr.City == "" && addr.UF == "" && addr.State == "" && addr.Zipcode == "" {
		addr = p.Resource.ShippingAddress.yampiAddressFields
	}
	first, last := util.SplitFullName(cust.Name)

	value := util.ParseMoneyAny(p.Resource.ValueTotal)
	for _, cand := range []any{p.Resource.BuyerValueTotal, p.Resource.Total, p.Resource.Subtotal} {
		if value == 0 {
			value = util.ParseMoneyAny(cand)
		}
	}

	utmMap := map[string]any{"utm_source": p.Resource.UTMSource, "utm_medium": p.Resource.UTMMedium, "utm_campaign": p.Resource.UTMCampaign, "utm_content": p.Resource.UTMContent, "utm_term": p.Resource.UTMTerm}
	externalID := util.FirstNonEmpty(util.ExtractUserIDFromMap(utmMap), util.ExtractUserIDDeep(raw))

	orderID := anyString(p.Resource.ID)
	if orderID == "" || orderID == "0" {
		orderID = anyString(p.Resource.Number)
	}

	ids, names := make([]string, 0, len(p.Resource.Items.Data)), make([]string, 0, len(p.Resource.Items.Data))
	for _, it := range p.Resource.Items.Data {
		if id := util.FirstNonEmpty(anyString(it.ProductID), it.ItemSKU); id != "" {
			ids = append(ids, id)
		}
		if nm := util.FirstNonEmpty(strings.TrimSpace(it.SKU.Data.Title), strings.TrimSpace(it.Name), strings.TrimSpace(it.Title)); nm != "" {
			names = append(names, nm)
		}
	}

	return purchaseInput{
		GatewayName:       "yampi",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           orderID,
		Value:             value,
		Currency:          "BRL",
		FirstName:         first,
		LastName:          last,
		Email:             cust.Email,
		Phone:             cust.Phone.Full,
		ProductID:         strings.Join(ids, ","),
		ProductName:       strings.Join(names, ","),
		ClientIP:          strings.TrimSpace(p.Resource.IP),
		City:              strings.TrimSpace(addr.City),
		State:             util.FirstNonEmpty(strings.TrimSpace(addr.UF), strings.TrimSpace(addr.State)),
		PostalCode:        strings.TrimSpace(addr.Zipcode),
		UTMSource:         strings.TrimSpace(p.Resource.UTMSource),
		UTMMedium:         strings.TrimSpace(p.Resource.UTMMedium),
		UTMCampaign:       strings.TrimSpace(p.Resource.UTMCampaign),
		UTMContent:        strings.TrimSpace(p.Resource.UTMContent),
		UTMTerm:           strings.TrimSpace(p.Resource.UTMTerm),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
	}
}
