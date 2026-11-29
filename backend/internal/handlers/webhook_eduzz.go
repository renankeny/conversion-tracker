package handlers

import (
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type eduzzMoney struct {
	Currency string `json:"currency"`
	Value    any    `json:"value"`
}

type eduzzAddress struct {
	City            string `json:"city"`
	CityNullable    string `json:"cityNullable"`
	State           string `json:"state"`
	StateNullable   string `json:"stateNullable"`
	Country         string `json:"country"`
	CountryNullable string `json:"countryNullable"`
	ZipCode         string `json:"zipCode"`
	ZipCodeNullable string `json:"zipCodeNullable"`
}

// eduzzPayload suporta o Developer Hub v2 (myeduzz.*) e o Postback clássico v1.
type eduzzPayload struct {
	ID    string `json:"id"`
	Event string `json:"event"`
	Data  struct {
		ID     any        `json:"id"`
		Status string     `json:"status"`
		Price  eduzzMoney `json:"price"`
		Paid   eduzzMoney `json:"paid"`
		Buyer  struct {
			Name              string        `json:"name"`
			Email             string        `json:"email"`
			CellphoneNullable string        `json:"cellphoneNullable"`
			PhoneNullable     string        `json:"phoneNullable"`
			Cellphone         string        `json:"cellphone"`
			Phone             string        `json:"phone"`
			Address           *eduzzAddress `json:"address"`
		} `json:"buyer"`
		Producer struct {
			OriginSecret string `json:"originSecret"`
		} `json:"producer"`
		Offer struct {
			NameNullable string `json:"nameNullable"`
			Name         string `json:"name"`
		} `json:"offer"`
		OrderBump struct {
			Has        bool `json:"has"`
			IsMainSale bool `json:"isMainSale"`
			MainSaleID any  `json:"mainSaleId"`
		} `json:"orderBump"`
		Items []struct {
			ProductID any        `json:"productId"`
			Name      string     `json:"name"`
			Price     eduzzMoney `json:"price"`
		} `json:"items"`
		UTMNullable     map[string]any `json:"utmNullable"`
		UTM             map[string]any `json:"utm"`
		TrackerNullable map[string]any `json:"trackerNullable"`
		Tracker         map[string]any `json:"tracker"`
	} `json:"data"`

	TransCod          any    `json:"trans_cod"`
	TransStatus       any    `json:"trans_status"`
	TransPaid         any    `json:"trans_paid"`
	TransValue        any    `json:"trans_value"`
	TransCurrency     string `json:"trans_currency"`
	CusName           string `json:"cus_name"`
	CusEmail          string `json:"cus_email"`
	CusCel            string `json:"cus_cel"`
	CusTel            string `json:"cus_tel"`
	ProCod            any    `json:"pro_cod"`
	ProName           string `json:"pro_name"`
	TrackerUTMSource  string `json:"tracker_utm_source"`
	TrackerUTMCamp    string `json:"tracker_utm_campaign"`
	TrackerUTMMedium  string `json:"tracker_utm_medium"`
	TrackerUTMContent string `json:"tracker_utm_content"`
	UTMSource         string `json:"utm_source"`
	SCK               string `json:"sck"`
	SRC               string `json:"src"`
	Origin            string `json:"origin"`
	EduzzToken        string `json:"eduzz_token"`
	APIKey            string `json:"api_key"`
}

// Eduzz processa o webhook /webhooks/eduzz (v2 Developer Hub e v1 Postback).
func (h *Webhooks) Eduzz(w http.ResponseWriter, r *http.Request) {
	rawRaw, _ := readWebhookBody(r)
	var p eduzzPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	eventName := resolveEduzzEventName(p.Event, p.Data.Status, anyString(p.TransStatus))
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "evento ignorado: " + util.FirstNonEmpty(p.Event, p.Data.Status, anyString(p.TransStatus)),
		})
		return
	}

	accID := ExtractAccountID(r)
	hmacSig := util.FirstNonEmpty(r.Header.Get("X-Signature"), r.Header.Get("x-signature"))
	if !h.validateHMACOrToken(r.Context(), r, accID, "eduzz", rawRaw, hmacSig, "", p.Data.Producer.OriginSecret, p.EduzzToken, p.APIKey, p.Origin) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildEduzzPurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveEduzzEventName(rawEv, rawV2, rawV1 string) string {
	ev := strings.ToLower(strings.TrimSpace(rawEv))
	v2 := strings.ToLower(strings.TrimSpace(rawV2))
	v1 := strings.ToLower(strings.TrimSpace(rawV1))

	// Ignora explicitamente solicitação de reembolso pendente (ainda não estornada)
	if ev == "myeduzz.invoice_waiting_refund" || v2 == "waitingrefund" || v2 == "waiting_refund" || v1 == "6" {
		return ""
	}
	if ev == "myeduzz.invoice_paid" || ev == "invoice_paid" || ev == "sun.invoice_paid" || v2 == "paid" || v1 == "3" || v1 == "paid" {
		return domain.EventPurchase
	}
	if ev == "myeduzz.invoice_waiting_payment" || ev == "myeduzz.invoice_opened" || v2 == "waiting_payment" || v2 == "waitingpayment" || v2 == "open" || v1 == "1" || v1 == "15" {
		return domain.EventAddPaymentInfo
	}
	if v1 == "7" {
		return domain.EventRefund
	}
	return detectRefundOrChargeback(ev, v2, v1)
}

func buildEduzzPurchaseInput(p eduzzPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(util.FirstNonEmpty(p.Data.Buyer.Name, p.CusName))
	phone := util.FirstNonEmpty(
		p.Data.Buyer.CellphoneNullable, p.Data.Buyer.PhoneNullable,
		p.Data.Buyer.Cellphone, p.Data.Buyer.Phone, p.CusCel, p.CusTel,
	)

	var itemPrice any
	var productID, productName string
	if len(p.Data.Items) > 0 {
		productID = anyString(p.Data.Items[0].ProductID)
		productName = p.Data.Items[0].Name
		itemPrice = p.Data.Items[0].Price.Value
	}
	value := util.ParseMoneyAny(p.Data.Paid.Value)
	for _, cand := range []any{p.Data.Price.Value, itemPrice, p.TransPaid, p.TransValue} {
		if value == 0 {
			value = util.ParseMoneyAny(cand)
		}
	}

	u1, u2 := p.Data.UTMNullable, p.Data.UTM
	utmSrc := util.FirstNonEmpty(anyString(u1["sourceNullable"]), anyString(u1["source"]), anyString(u2["source"]), anyString(u2["utm_source"]), p.TrackerUTMSource, p.UTMSource, p.SRC)
	utmMed := util.FirstNonEmpty(anyString(u1["mediumNullable"]), anyString(u1["medium"]), anyString(u2["medium"]), anyString(u2["utm_medium"]), p.TrackerUTMMedium)
	utmCamp := util.FirstNonEmpty(anyString(u1["campaignNullable"]), anyString(u1["campaign"]), anyString(u2["campaign"]), anyString(u2["utm_campaign"]), p.TrackerUTMCamp)
	utmCont := util.FirstNonEmpty(anyString(u1["contentNullable"]), anyString(u1["content"]), anyString(u2["content"]), anyString(u2["utm_content"]), p.TrackerUTMContent)
	utmTerm := util.FirstNonEmpty(anyString(u1["termNullable"]), anyString(u1["term"]), anyString(u2["term"]), anyString(u2["utm_term"]))

	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(u1), util.ExtractUserIDFromMap(u2),
		util.ExtractUserIDFromMap(p.Data.TrackerNullable), util.ExtractUserIDFromMap(p.Data.Tracker),
		util.ExtractUserIDFromAny(utmSrc, utmCamp, utmMed, utmCont, utmTerm, p.SCK, p.SRC),
		util.ExtractUserIDDeep(raw),
	)

	in := purchaseInput{
		GatewayName:       "eduzz",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(anyString(p.Data.ID), anyString(p.TransCod), p.ID),
		Value:             value,
		Currency:          util.FirstNonEmpty(p.Data.Paid.Currency, p.Data.Price.Currency, p.TransCurrency, "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             util.FirstNonEmpty(p.Data.Buyer.Email, p.CusEmail),
		Phone:             phone,
		ProductID:         util.FirstNonEmpty(productID, anyString(p.ProCod)),
		ProductName:       util.FirstNonEmpty(productName, p.Data.Offer.NameNullable, p.Data.Offer.Name, p.ProName),
		IsOrderBump:       p.Data.OrderBump.Has && !p.Data.OrderBump.IsMainSale,
		UTMSource:         strings.TrimSpace(utmSrc),
		UTMMedium:         strings.TrimSpace(utmMed),
		UTMCampaign:       strings.TrimSpace(utmCamp),
		UTMContent:        strings.TrimSpace(utmCont),
		UTMTerm:           strings.TrimSpace(utmTerm),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
	}
	if addr := p.Data.Buyer.Address; addr != nil {
		in.City = util.FirstNonEmpty(strings.TrimSpace(addr.CityNullable), strings.TrimSpace(addr.City))
		in.State = util.FirstNonEmpty(strings.TrimSpace(addr.StateNullable), strings.TrimSpace(addr.State))
		in.Country = util.FirstNonEmpty(strings.TrimSpace(addr.CountryNullable), strings.TrimSpace(addr.Country))
		in.PostalCode = util.FirstNonEmpty(strings.TrimSpace(addr.ZipCodeNullable), strings.TrimSpace(addr.ZipCode))
	}
	return in
}
