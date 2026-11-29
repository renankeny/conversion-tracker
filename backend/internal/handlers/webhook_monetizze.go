package handlers

import (
	"net/http"
	"net/url"
	"strings"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// monetizzePayload suporta JSON e application/x-www-form-urlencoded oficial da Monetizze
// (tipoEvento[codigo], tipoPostback[codigo], venda[codigo], comprador[nome], chave_unica).
type monetizzePayload struct {
	ID           string `json:"id"`
	ChaveUnica   string `json:"chave_unica"`
	CodigoStatus any    `json:"codigo_status"`
	TipoEvento   struct {
		Codigo    any    `json:"codigo"`
		Descricao string `json:"descricao"`
		Nome      string `json:"nome"`
	} `json:"tipoEvento"`
	TipoPostback struct {
		Codigo    any    `json:"codigo"`
		Descricao string `json:"descricao"`
		Nome      string `json:"nome"`
	} `json:"tipoPostback"`
	Venda struct {
		Codigo        any    `json:"codigo"`
		Status        string `json:"status"`
		CodigoStatus  any    `json:"codigo_status"`
		Valor         any    `json:"valor"`
		ValorRecebido any    `json:"valorRecebido"`
		QueryString   string `json:"query_string"`
		SRC           string `json:"src"`
		SCK           string `json:"sck"`
		UTMSource     string `json:"utm_source"`
		UTMMedium     string `json:"utm_medium"`
		UTMCampaign   string `json:"utm_campaign"`
		UTMContent    string `json:"utm_content"`
		UTMTerm       string `json:"utm_term"`
	} `json:"venda"`
	Comprador struct {
		Nome     string `json:"nome"`
		Email    string `json:"email"`
		Telefone string `json:"telefone"`
		Celular  string `json:"celular"`
		CEP      string `json:"cep"`
		Cidade   string `json:"cidade"`
		Estado   string `json:"estado"`
		Pais     string `json:"pais"`
	} `json:"comprador"`
	Produto struct {
		Codigo any    `json:"codigo"`
		Chave  string `json:"chave"`
		Nome   string `json:"nome"`
	} `json:"produto"`
	Assinatura struct {
		Codigo any    `json:"codigo"`
		Status string `json:"status"`
	} `json:"assinatura"`
	UTMSource string `json:"utm_source"`
	SRC       string `json:"src"`
}

// Monetizze processa o postback/webhook /webhooks/monetizze.
// Classifica eventos estritamente via tipoEvento/codigo_status/venda.status
// (nunca por tipoPostback.codigo, que representa o papel Produtor/Afiliado).
func (h *Webhooks) Monetizze(w http.ResponseWriter, r *http.Request) {
	var p monetizzePayload
	jsonBytes, err := decodeWebhookPayload(r, &p)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid payload")
		return
	}

	eventName := resolveMonetizzeEventName(p)
	if eventName == "" {
		writeJSON(w, http.StatusOK, map[string]any{
			"received": true,
			"queued":   false,
			"reason":   "status ignorado: " + util.FirstNonEmpty(p.TipoEvento.Descricao, p.Venda.Status, anyString(p.TipoEvento.Codigo)),
		})
		return
	}

	accID := ExtractAccountID(r)
	if !h.ValidatePlatformToken(r.Context(), r, accID, "monetizze", p.ChaveUnica) {
		writeJSON(w, http.StatusUnauthorized, map[string]any{"reason": "invalid platform token"})
		return
	}

	in := buildMonetizzePurchaseInput(p, eventName, accID, webhookPixelQuery(r), jsonBytes)
	h.processGenericPurchase(r.Context(), w, in, fromPurchaseInput(in))
}

func resolveMonetizzeEventName(p monetizzePayload) string {
	code := strings.TrimSpace(util.FirstNonEmpty(
		anyString(p.TipoEvento.Codigo),
		anyString(p.CodigoStatus),
		anyString(p.Venda.CodigoStatus),
	))
	desc := strings.ToLower(strings.TrimSpace(util.FirstNonEmpty(
		p.TipoEvento.Descricao,
		p.TipoEvento.Nome,
		p.Venda.Status,
	)))

	switch code {
	case "2", "101":
		return domain.EventPurchase
	case "1", "104":
		return domain.EventAddPaymentInfo
	case "4":
		if detectRefundOrChargeback(desc, p.Venda.Status) == domain.EventChargeback {
			return domain.EventChargeback
		}
		return domain.EventRefund
	case "3", "5", "6", "7", "8", "9", "102", "103":
		return ""
	}

	if strings.Contains(desc, "solicit") || desc == "completa" || desc == "cancelada" || desc == "bloqueada" || strings.Contains(desc, "abandono") {
		return ""
	}
	if desc == "finalizada" || desc == "aprovada" || desc == "pago" || desc == "paid" || strings.Contains(desc, "finalizada") {
		return domain.EventPurchase
	}
	if strings.Contains(desc, "aguardando pagamento") {
		return domain.EventAddPaymentInfo
	}
	return detectRefundOrChargeback(desc, p.Venda.Status)
}

func buildMonetizzePurchaseInput(p monetizzePayload, eventName string, accID int64, pixelQuery string, raw []byte) purchaseInput {
	first, last := util.SplitFullName(p.Comprador.Nome)
	phone := util.FirstNonEmpty(p.Comprador.Celular, p.Comprador.Telefone)

	value := util.ParseMoneyAny(p.Venda.Valor)
	if value == 0 {
		value = util.ParseMoneyAny(p.Venda.ValorRecebido)
	}

	utmSrc := util.FirstNonEmpty(p.Venda.UTMSource, p.Venda.SRC, p.UTMSource, p.SRC)
	utmMed, utmCamp, utmCont, utmTerm := p.Venda.UTMMedium, p.Venda.UTMCampaign, p.Venda.UTMContent, p.Venda.UTMTerm
	var gclid, ttclid string
	if qs := strings.TrimPrefix(strings.TrimSpace(p.Venda.QueryString), "?"); qs != "" {
		if q, err := url.ParseQuery(qs); err == nil {
			utmSrc = util.FirstNonEmpty(utmSrc, q.Get("utm_source"), q.Get("src"))
			utmMed = util.FirstNonEmpty(utmMed, q.Get("utm_medium"))
			utmCamp = util.FirstNonEmpty(utmCamp, q.Get("utm_campaign"))
			utmCont = util.FirstNonEmpty(utmCont, q.Get("utm_content"))
			utmTerm = util.FirstNonEmpty(utmTerm, q.Get("utm_term"))
			gclid = q.Get("gclid")
			ttclid = q.Get("ttclid")
		}
	}

	externalID := util.FirstNonEmpty(
		util.ExtractUserIDFromAny(utmSrc, utmTerm, utmCont, utmMed, utmCamp, p.Venda.SCK, p.Venda.QueryString),
		util.ExtractUserIDDeep(raw),
	)

	return purchaseInput{
		GatewayName:       "monetizze",
		EventName:         eventName,
		ExternalID:        externalID,
		OrderID:           util.FirstNonEmpty(anyString(p.Venda.Codigo), anyString(p.Assinatura.Codigo), p.ID),
		Value:             value,
		Currency:          "BRL",
		FirstName:         first,
		LastName:          last,
		Email:             p.Comprador.Email,
		Phone:             phone,
		ProductID:         util.FirstNonEmpty(anyString(p.Produto.Codigo), p.Produto.Chave),
		ProductName:       p.Produto.Nome,
		City:              strings.TrimSpace(p.Comprador.Cidade),
		State:             strings.TrimSpace(p.Comprador.Estado),
		PostalCode:        strings.TrimSpace(p.Comprador.CEP),
		Country:           strings.TrimSpace(p.Comprador.Pais),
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
