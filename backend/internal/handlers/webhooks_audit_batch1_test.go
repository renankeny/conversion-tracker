package handlers

import (
	"bytes"
	"net/http/httptest"
	"testing"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

func TestMonetizzeWebhook_TipoEventoNotTipoPostback(t *testing.T) {
	// Produtor (tipoPostback=2) com venda Aguardando Pagamento (tipoEvento=1) NAO pode virar Purchase
	form := "chave_unica=k1&tipoPostback[codigo]=2&tipoPostback[descricao]=Produtor&tipoEvento[codigo]=1&tipoEvento[descricao]=Aguardando+pagamento&venda[codigo]=9001&venda[valor]=197.00"
	var p monetizzePayload
	if _, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(form)), &p); err != nil {
		t.Fatal(err)
	}
	if got := resolveMonetizzeEventName(p); got != domain.EventAddPaymentInfo {
		t.Fatalf("produtor waiting_payment = %q, want AddPaymentInfo", got)
	}

	// Solicitacao de Reembolso (9) e Oculto (8) e Completa (6) devem ser ignorados; Devolvida (4) = Refund
	p.TipoEvento.Codigo = "9"
	p.TipoEvento.Descricao = "Solicitacao de Reembolso"
	if got := resolveMonetizzeEventName(p); got != "" {
		t.Fatalf("tipoEvento 9 = %q, want ignored", got)
	}
	p.TipoEvento.Codigo = "4"
	p.TipoEvento.Descricao = "Devolvida"
	if got := resolveMonetizzeEventName(p); got != domain.EventRefund {
		t.Fatalf("tipoEvento 4 = %q, want Refund", got)
	}
	p.TipoEvento.Codigo = "2"
	p.TipoEvento.Descricao = "Finalizada"
	if got := resolveMonetizzeEventName(p); got != domain.EventPurchase {
		t.Fatalf("tipoEvento 2 = %q, want Purchase", got)
	}
}

func TestPerfectPayWebhook_RefundChargebackAndUpsell(t *testing.T) {
	if got := resolvePerfectPayEventName("7", "refunded"); got != domain.EventRefund {
		t.Fatalf("enum 7 = %q, want Refund", got)
	}
	if got := resolvePerfectPayEventName("9", "charged_back"); got != domain.EventChargeback {
		t.Fatalf("enum 9 = %q, want Chargeback", got)
	}
	if got := resolvePerfectPayEventName("1", "pending"); got != domain.EventAddPaymentInfo {
		t.Fatalf("enum 1 = %q, want AddPaymentInfo", got)
	}
	if got := resolvePerfectPayEventName("10", "completed"); got != "" {
		t.Fatalf("enum 10 = %q, want ignored", got)
	}

	body := `{"code":"PP9","sale_amount":147.90,"sale_status_enum":2,"payment_type_enum":6,"customer":{"full_name":"Ana Silva","email":"a@t.com","phone_extension":"55","phone_area_code":"11","phone_number":"988887777","city":"SP"},"metadata":{"utm_perfect":"utm_source=meta%7CuserIdPP112233%7C&utm_campaign=upsell1"}}`
	var p perfectPayPayload
	raw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(body)), &p)
	if err != nil {
		t.Fatal(err)
	}
	in := buildPerfectPayPurchaseInput(p, domain.EventPurchase, 1, "", raw)
	if !in.IsUpsell || in.Phone != "5511988887777" || in.ExternalID != "PP112233" || in.UTMCampaign != "upsell1" {
		t.Fatalf("unexpected perfectpay input: %+v", in)
	}
}

func TestBraipEduzzKirvanoTicto_CriticalFixes(t *testing.T) {
	// Braip: centavos inteiros -> reais + texto "Em Analise" ignorado + ASSINATURA nao marca OrderBump
	braipBody := `{"type":"ASSINATURA","trans_key":"BRP1","trans_status":"Pagamento Aprovado","trans_status_code":2,"trans_value":19700,"parent_sale":"BRP0","client_name":"Joao","client_email":"j@b.com"}`
	var bp braipPayload
	bRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(braipBody)), &bp)
	if err != nil {
		t.Fatal(err)
	}
	bin := buildBraipPurchaseInput(bp, resolveBraipEventName(bp), 1, "", bRaw)
	if bin.Value != 197 || bin.IsOrderBump {
		t.Fatalf("braip value=%v isOrderBump=%v, want 197/false", bin.Value, bin.IsOrderBump)
	}
	bp.TransStatus = "Em Análise"
	bp.TransStatusCode = 4
	if got := resolveBraipEventName(bp); got != "" {
		t.Fatalf("braip Em Analise com code 4 deveria ser ignorado, got %q", got)
	}

	// Eduzz: waiting_refund ignorado; waiting_payment -> AddPaymentInfo; data.paid + data.orderBump
	if got := resolveEduzzEventName("myeduzz.invoice_waiting_refund", "waitingRefund", ""); got != "" {
		t.Fatalf("eduzz waiting_refund = %q, want ignored", got)
	}
	if got := resolveEduzzEventName("myeduzz.invoice_waiting_payment", "waiting_payment", ""); got != domain.EventAddPaymentInfo {
		t.Fatalf("eduzz waiting_payment = %q, want AddPaymentInfo", got)
	}
	edzBody := `{"event":"myeduzz.invoice_paid","data":{"id":"ED1","status":"paid","paid":{"currency":"BRL","value":89.90},"orderBump":{"has":true,"isMainSale":false},"buyer":{"name":"Lia","email":"l@e.com","address":{"city":"BH","state":"MG"}}}}`
	var ep eduzzPayload
	eRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(edzBody)), &ep)
	if err != nil {
		t.Fatal(err)
	}
	ein := buildEduzzPurchaseInput(ep, domain.EventPurchase, 1, "", eRaw)
	if ein.Value != 89.9 || !ein.IsOrderBump || ein.City != "BH" {
		t.Fatalf("eduzz mismatch: %+v", ein)
	}

	// Kirvano: PIX_GENERATED, SUBSCRIPTION_RENEWED e total_price numerico
	if resolveKirvanoEventName("PIX_GENERATED", "PENDING") != domain.EventAddPaymentInfo || resolveKirvanoEventName("SUBSCRIPTION_RENEWED", "") != domain.EventPurchase {
		t.Fatal("kirvano event mapping failed")
	}

	// Ticto: phone com inteiros JSON + pix_created
	if ph := parseTictoPhone([]byte(`{"ddi":55,"ddd":21,"number":987654321}`)); ph != "5521987654321" {
		t.Fatalf("ticto numeric phone = %q, want 5521987654321", ph)
	}
	if resolveTictoEventName("pix_created") != domain.EventAddPaymentInfo || resolveTictoEventName("all_charges_paid") != "" {
		t.Fatal("ticto status mapping failed")
	}
}

func TestHublaAndGuru_V2CriticalFixes(t *testing.T) {
	// Hubla v2: invoice.amount.totalCents + invoice.payer + refund_request.rejected ignorado
	if resolveHublaEventName("refund_request.rejected", "", "") != "" || resolveHublaEventName("refund_request.created", "", "") != "" {
		t.Fatal("hubla refund_request rejected/created nao pode gerar Refund")
	}
	if resolveHublaEventName("invoice.created", "unpaid", "pix") != domain.EventAddPaymentInfo {
		t.Fatal("hubla invoice.created pix deveria gerar AddPaymentInfo")
	}
	hubBody := `{"type":"invoice.payment_succeeded","event":{"invoice":{"id":"inv-9","orderId":"ord-9","status":"paid","amount":{"totalCents":14900},"currency":"BRL","payer":{"firstName":"Rui","lastName":"Dias","email":"rui@h.com","phone":"+5511999990000"},"user":{"firstPaymentSession":{"ip":"1.2.3.4","utm":{"source":"fb|userIdHUB555|","campaign":"c1"}}}}}}`
	var hp hublaPayload
	hRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(hubBody)), &hp)
	if err != nil {
		t.Fatal(err)
	}
	hin := buildHublaPurchaseInput(hp, domain.EventPurchase, 1, "", "", hRaw)
	if hin.Value != 149 || hin.Email != "rui@h.com" || hin.ExternalID != "HUB555" || hin.ClientIP != "1.2.3.4" || hin.OrderID != "inv-9" {
		t.Fatalf("hubla v2 mismatch: %+v", hin)
	}

	// Guru v2: contact.phone objeto + totals em centavos + in_protest -> Chargeback + DDI no lugar certo
	if resolveGuruEventName("in_protest", "", "") != domain.EventChargeback || resolveGuruEventName("billet_printed", "", "") != domain.EventAddPaymentInfo {
		t.Fatal("guru status mapping failed")
	}
	guruV2 := `{"webhook_type":"order","id":"GR2","status":"approved","contact":{"name":"Bia","email":"bia@g.com","phone":{"local_code":"55","number":"21983491234"}},"totals":{"payment_intents":{"charged_amount":29700}},"items":[{"product":{"id":"P7","name":"Mentoria"}}]}`
	var gp guruPayload
	gRaw, err := decodeWebhookPayload(httptest.NewRequest("POST", "/", bytes.NewBufferString(guruV2)), &gp)
	if err != nil {
		t.Fatalf("guru v2 object phone decode failed: %v", err)
	}
	gin := buildGuruPurchaseInput(gp, domain.EventPurchase, 1, "", gRaw)
	if gin.Value != 297 || gin.Phone != "5521983491234" || gin.ProductID != "P7" {
		t.Fatalf("guru v2 mismatch: %+v", gin)
	}
}
