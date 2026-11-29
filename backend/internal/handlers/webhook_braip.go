package handlers

import (
	"net/http"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// braipPayload suporta tanto o Postback JSON quanto x-www-form-urlencoded da Braip.
type braipPayload struct {
	BasicAuth       string         `json:"basic_authentication"`
	Type            string         `json:"type"`
	TransKey        string         `json:"trans_key"`
	TransCode       string         `json:"trans_code"`
	TransID         any            `json:"trans_id"`
	TransStatus     any            `json:"trans_status"`
	TransStatusCode any            `json:"trans_status_code"`
	TransStatusName string         `json:"trans_status_name"`
	TransValue      any            `json:"trans_value"`
	TransTotalValue any            `json:"trans_total_value"`
	TransCurrency   string         `json:"trans_currency"`
	SubsKey         string         `json:"subs_key"`
	SubsStatus      string         `json:"subs_status"`
	SubsStatusCode  any            `json:"subs_status_code"`
	ClientName      string         `json:"client_name"`
	ClientEmail     string         `json:"client_email"`
	ClientCel       string         `json:"client_cel"`
	ClientPhone     string         `json:"client_phone"`
	ClientCity      string         `json:"client_address_city"`
	ClientState     string         `json:"client_address_state"`
	ClientZipCode   string         `json:"client_zip_code"`
	ClientCountry   string         `json:"client_address_country"`
	ProdKey         string         `json:"prod_key"`
	ProductCode     string         `json:"product_code"`
	ProdID          any            `json:"prod_id"`
	ProdName        string         `json:"prod_name"`
	ProductName     string         `json:"product_name"`
	ParentSale      string         `json:"parent_sale"`
	Meta            map[string]any `json:"meta"`
	UTMSource       string         `json:"utm_source"`
	UTMCampaign     string         `json:"utm_campaign"`
	UTMMedium       string         `json:"utm_medium"`
	UTMContent      string         `json:"utm_content"`
	UTMTerm         string         `json:"utm_term"`
	SRC             string         `json:"src"`
	SCK             string         `json:"sck"`
}

// Braip processa o postback/webhook /webhooks/braip.
// Converte valores via ParseMoneyCents (centavos inteiros e decimais em reais) e
// prioriza texto descritivo do status antes dos códigos numéricos ambíguos.
func (h *Webhooks) Braip(w http.ResponseWriter, r *http.Request) {
	var p braipPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	eventName := resolveBraipEventName(p)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + util.FirstNonEmpty(anyString(p.TransStatus), p.TransStatusName, anyString(p.TransStatusCode), p.Type),
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "braip", p.BasicAuth) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildBraipPurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveBraipEventName(p braipPayload) string {
	tp := strings.ToUpper(strings.TrimSpace(p.Type))
	if tp == "ABANDONO" {
		return ""
	}
	stText := strings.ToLower(strings.TrimSpace(util.FirstNonEmpty(anyString(p.TransStatus), p.TransStatusName, p.SubsStatus)))
	stCode := strings.TrimSpace(util.FirstNonEmpty(anyString(p.TransStatusCode), anyString(p.SubsStatusCode)))

	if strings.Contains(stText, "anális") || strings.Contains(stText, "analis") ||
		strings.Contains(stText, "cancelad") || strings.Contains(stText, "recusad") || strings.Contains(stText, "expirad") {
		return ""
	}
	if rev := detectRefundOrChargeback(stText); rev != "" {
		return rev
	}
	if strings.Contains(stText, "aprovad") || stText == "pago" || stText == "paid" {
		return domain.EventPurchase
	}
	if strings.Contains(stText, "aguardando pagamento") || stText == "pending" || stText == "waiting_payment" {
		return domain.EventAddPaymentInfo
	}

	switch stCode {
	case "2":
		return domain.EventPurchase
	case "1":
		return domain.EventAddPaymentInfo
	case "4":
		return domain.EventChargeback
	case "5", "6":
		return domain.EventRefund
	}
	if stText == "2" {
		return domain.EventPurchase
	}
	if stText == "1" {
		return domain.EventAddPaymentInfo
	}
	return ""
}

func buildBraipPurchaseInput(p braipPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.ClientName)
	phone := util.FirstNonEmpty(p.ClientCel, p.ClientPhone)

	value := util.ParseMoneyCents(p.TransValue)
	if value == 0 {
		value = util.ParseMoneyCents(p.TransTotalValue)
	}

	m := p.Meta
	utmSrc := util.FirstNonEmpty(anyString(m["utm_source"]), anyString(m["src"]), p.UTMSource, p.SRC)
	utmMed := util.FirstNonEmpty(anyString(m["utm_medium"]), p.UTMMedium)
	utmCamp := util.FirstNonEmpty(anyString(m["utm_campaign"]), p.UTMCampaign)
	utmCont := util.FirstNonEmpty(anyString(m["utm_content"]), p.UTMContent)
	utmTerm := util.FirstNonEmpty(anyString(m["utm_term"]), p.UTMTerm)
	gclid := anyString(m["gclid"])
	ttclid := anyString(m["ttclid"])

	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(m),
		util.ExtractUserIDFromAny(utmSrc, utmTerm, utmCont, utmMed, utmCamp, p.SCK),
		util.ExtractUserIDDeep(raw),
	)

	isSub := strings.EqualFold(strings.TrimSpace(p.Type), "ASSINATURA")
	return purchaseInput{
		GatewayName:       "braip",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(p.TransKey, p.TransCode, anyString(p.TransID), p.SubsKey),
		Value:             value,
		Currency:          util.FirstNonEmpty(strings.TrimSpace(p.TransCurrency), "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             p.ClientEmail,
		Phone:             phone,
		ProductID:         util.FirstNonEmpty(p.ProdKey, p.ProductCode, anyString(p.ProdID)),
		ProductName:       util.FirstNonEmpty(p.ProdName, p.ProductName),
		IsOrderBump:       !isSub && strings.TrimSpace(p.ParentSale) != "",
		City:              strings.TrimSpace(p.ClientCity),
		State:             strings.TrimSpace(p.ClientState),
		PostalCode:        strings.TrimSpace(p.ClientZipCode),
		Country:           strings.TrimSpace(p.ClientCountry),
		UTMSource:         strings.TrimSpace(utmSrc),
		UTMMedium:         strings.TrimSpace(utmMed),
		UTMCampaign:       strings.TrimSpace(utmCamp),
		UTMContent:        strings.TrimSpace(utmCont),
		UTMTerm:           strings.TrimSpace(utmTerm),
		GCLID:             strings.TrimSpace(gclid),
		TTClid:            strings.TrimSpace(ttclid),
		AccountID:         accID,
		PixelQuery:        pixelQuery,
		AlsoSearchByEmail: true,
		RawPayload:        raw,
	}
}
