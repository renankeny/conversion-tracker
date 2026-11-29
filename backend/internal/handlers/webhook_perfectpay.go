package handlers

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// perfectPayPayload reflete o JSON oficial de webhooks da PerfectPay.
type perfectPayPayload struct {
	Token            string `json:"token"`
	Code             string `json:"code"`
	SaleAmount       any    `json:"sale_amount"`
	Currency         string `json:"currency"`
	SaleStatusEnum   any    `json:"sale_status_enum"`
	SaleStatusDetail string `json:"sale_status_detail"`
	PaymentTypeEnum  any    `json:"payment_type_enum"`
	Product          struct {
		Code string `json:"code"`
		Name string `json:"name"`
	} `json:"product"`
	Plan struct {
		Code string `json:"code"`
		Name string `json:"name"`
	} `json:"plan"`
	Customer struct {
		FullName       string `json:"full_name"`
		Email          string `json:"email"`
		PhoneExtension string `json:"phone_extension"`
		PhoneAreaCode  string `json:"phone_area_code"`
		PhoneNumber    string `json:"phone_number"`
		PhoneFormated  string `json:"phone_formated"`
		Phone          string `json:"phone"`
		ZipCode        string `json:"zip_code"`
		City           string `json:"city"`
		State          string `json:"state"`
		Country        string `json:"country"`
	} `json:"customer"`
	Metadata map[string]any `json:"metadata"`
}

// PerfectPay processa o webhook /webhooks/perfectpay.
// Tabela oficial: 1=pending, 2=approved, 4=in_mediation, 7=refunded, 9=charged_back, 10=completed.
func (h *Webhooks) PerfectPay(w http.ResponseWriter, r *http.Request) {
	var p perfectPayPayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	eventName := resolvePerfectPayEventName(anyString(p.SaleStatusEnum), p.SaleStatusDetail)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + util.FirstNonEmpty(p.SaleStatusDetail, anyString(p.SaleStatusEnum)),
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "perfectpay", p.Token) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildPerfectPayPurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolvePerfectPayEventName(rawEnum, rawDetail string) string {
	stEnum := strings.TrimSpace(rawEnum)
	stDetail := strings.ToLower(strings.TrimSpace(rawDetail))
	switch stEnum {
	case "2":
		return domain.EventPurchase
	case "1":
		return domain.EventAddPaymentInfo
	case "7":
		return domain.EventRefund
	case "4", "9":
		return domain.EventChargeback
	case "3", "5", "6", "8", "10", "11", "12", "13", "16":
		return ""
	}
	switch stDetail {
	case "approved", "aprovado", "paid":
		return domain.EventPurchase
	case "pending", "aguardando pagamento":
		return domain.EventAddPaymentInfo
	case "completed", "canceled", "cancelled", "expired", "rejected", "abandoned":
		return ""
	case "in_mediation", "mediation":
		return domain.EventChargeback
	}
	return detectRefundOrChargeback(stDetail)
}

func buildPerfectPayPurchaseInput(p perfectPayPayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.Customer.FullName)
	phone := util.FirstNonEmpty(
		joinPhoneDDD(p.Customer.PhoneExtension, p.Customer.PhoneAreaCode, p.Customer.PhoneNumber),
		p.Customer.PhoneFormated,
		p.Customer.Phone,
	)

	m := p.Metadata
	utmSrc := util.FirstNonEmpty(anyString(m["utm_source"]), anyString(m["src"]))
	utmMed, utmCamp := anyString(m["utm_medium"]), anyString(m["utm_campaign"])
	utmCont, utmTerm := anyString(m["utm_content"]), anyString(m["utm_term"])
	gclid, ttclid := anyString(m["gclid"]), anyString(m["ttclid"])
	if up := strings.TrimPrefix(anyString(m["utm_perfect"]), "?"); up != "" {
		if q, err := url.ParseQuery(up); err == nil {
			utmSrc = util.FirstNonEmpty(utmSrc, q.Get("utm_source"), q.Get("src"))
			utmMed = util.FirstNonEmpty(utmMed, q.Get("utm_medium"))
			utmCamp = util.FirstNonEmpty(utmCamp, q.Get("utm_campaign"))
			utmCont = util.FirstNonEmpty(utmCont, q.Get("utm_content"))
			utmTerm = util.FirstNonEmpty(utmTerm, q.Get("utm_term"))
			gclid = util.FirstNonEmpty(gclid, q.Get("gclid"))
			ttclid = util.FirstNonEmpty(ttclid, q.Get("ttclid"))
		}
	}

	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromMap(m),
		util.ExtractUserIDFromUTM(utmSrc),
		util.ExtractUserIDDeep(raw),
	)

	return purchaseInput{
		GatewayName:       "perfectpay",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           p.Code,
		Value:             util.ParseMoneyAny(p.SaleAmount),
		Currency:          util.FirstNonEmpty(strings.TrimSpace(p.Currency), "BRL"),
		FirstName:         first,
		LastName:          last,
		Email:             p.Customer.Email,
		Phone:             phone,
		ProductID:         util.FirstNonEmpty(p.Product.Code, p.Plan.Code),
		ProductName:       util.FirstNonEmpty(p.Product.Name, p.Plan.Name),
		IsUpsell:          strings.TrimSpace(anyString(p.PaymentTypeEnum)) == "6",
		City:              strings.TrimSpace(p.Customer.City),
		State:             strings.TrimSpace(p.Customer.State),
		PostalCode:        strings.TrimSpace(p.Customer.ZipCode),
		Country:           strings.TrimSpace(p.Customer.Country),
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
