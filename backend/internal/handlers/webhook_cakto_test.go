package handlers

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

// TestCaktoUnmarshalSingle verifica que data como objeto único (formato v1)
// é decodificado para um slice com 1 item.
func TestCaktoUnmarshalSingle(t *testing.T) {
	body := `{
		"event": "purchase_approved",
		"data": {
			"id": "abc-123",
			"status": "paid",
			"baseAmount": 347,
			"amount": 421.28,
			"utm_source": "|userIdAS2WMBB6AM|",
			"customer": {
				"name": "Felipe Devatz",
				"email": "f@dev.com",
				"phone": "5517991381882"
			},
			"offer": { "currency": "BRL" }
		}
	}`

	var p caktoPayload
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if len(p.Data) != 1 {
		t.Fatalf("expected 1 item, got %d", len(p.Data))
	}
	got := p.Data[0]
	if got.ID != "abc-123" {
		t.Errorf("ID: got %q, want abc-123", got.ID)
	}
	if got.UTMSource != "|userIdAS2WMBB6AM|" {
		t.Errorf("UTMSource: got %q", got.UTMSource)
	}
	if util.ParseMoneyAny(got.BaseAmount) != 347 {
		t.Errorf("BaseAmount: got %v, want 347", got.BaseAmount)
	}
	if got.Customer.Email != "f@dev.com" {
		t.Errorf("Email: got %q", got.Customer.Email)
	}
}

// TestCaktoUnmarshalArray verifica que data como array (formato v2 batch)
// é decodificado item a item.
func TestCaktoUnmarshalArray(t *testing.T) {
	body := `{
		"event": "purchase_approved",
		"data": [
			{
				"id": "748dcf12",
				"status": "paid",
				"baseAmount": 5,
				"utm_source": "|userIdAS2WMBB6AM|",
				"customer": { "name": "Cliente Teste", "email": "cliente@exemplo.com", "phone": "5511999998888" },
				"offer": { "currency": "BRL", "price": 5 }
			},
			{
				"id": "another",
				"status": "paid",
				"baseAmount": 10,
				"customer": { "name": "outro", "email": "o@o.com", "phone": "5511" },
				"offer": { "currency": "BRL" }
			}
		]
	}`

	var p caktoPayload
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("decode error: %v", err)
	}
	if len(p.Data) != 2 {
		t.Fatalf("expected 2 items, got %d", len(p.Data))
	}
	if p.Data[0].ID != "748dcf12" {
		t.Errorf("first.ID: got %q", p.Data[0].ID)
	}
	if p.Data[1].ID != "another" {
		t.Errorf("second.ID: got %q", p.Data[1].ID)
	}
}

// TestCaktoUnmarshalEmpty: webhook sem data devolve slice vazia, não nil-deref.
func TestCaktoUnmarshalEmpty(t *testing.T) {
	cases := map[string]string{
		"null data":  `{"event":"purchase_approved","data":null}`,
		"empty data": `{"event":"purchase_approved","data":[]}`,
		"no data":    `{"event":"purchase_approved"}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			var p caktoPayload
			if err := json.Unmarshal([]byte(body), &p); err != nil {
				t.Fatalf("decode error: %v", err)
			}
			if len(p.Data) != 0 {
				t.Errorf("expected 0 items, got %d", len(p.Data))
			}
		})
	}
}

// TestCaktoUnmarshalInvalid: JSON malformado deve retornar erro.
func TestCaktoUnmarshalInvalid(t *testing.T) {
	body := `{"event":"x","data":invalid}`
	var p caktoPayload
	if err := json.Unmarshal([]byte(body), &p); err == nil {
		t.Errorf("expected error for invalid JSON, got nil")
	} else if !strings.Contains(err.Error(), "invalid") && !strings.Contains(err.Error(), "character") {
		// Aceita variações de mensagem entre versões do encoding/json.
		// Só queremos confirmar que algum erro foi propagado.
	}
}

// TestCaktoRefundRealPayload valida o formato real de webhook de reembolso da Cakto.
func TestCaktoRefundRealPayload(t *testing.T) {
	body := `{
		"event": "refund",
		"secret": "test-secret",
		"data": {
			"id": "8f10d341-b2d0-428f-8284-a3b0db62ee18",
			"status": "refunded",
			"baseAmount": 429,
			"amount": 429.99,
			"currency": "BRL",
			"offer_type": "main",
			"refundedAt": "2026-11-25T23:16:19.399782-03:00",
			"refund_reason": "A qualidade do produto não atingiu as minhas expectativas",
			"utm_source": "direto|userIdOYXRMZSPEW|",
			"customer": { "name": "Cliente Teste", "email": "teste@exemplo.com", "phone": "5561999990000" },
			"offer": { "id": "35q3hkt", "name": "Produto Teste", "price": 429, "currency": "BRL" }
		}
	}`
	var p caktoPayload
	if err := json.Unmarshal([]byte(body), &p); err != nil {
		t.Fatalf("decode refund error: %v", err)
	}
	if len(p.Data) != 1 {
		t.Fatalf("expected 1 item, got %d", len(p.Data))
	}
	it := p.Data[0]
	if detectRefundOrChargeback(p.Event, it.Status) != "Refund" {
		t.Fatalf("expected Refund detection")
	}
	if it.OfferType != "main" || it.RefundedAt == "" || it.RefundReason == "" || util.ParseMoneyAny(it.BaseAmount) != 429 {
		t.Fatalf("unexpected parsed cakto refund fields: %+v", it)
	}
}

func TestCaktoStackedFormatsEventsAndSignature(t *testing.T) {
	// 1. Array na raiz (empilhado de múltiplos eventos) + status individual + sem vazamento de userId entre clientes
	rootArr := `[
		{"event":"purchase_approved","secret":"sec1","data":{"id":"ord-A","status":"paid","baseAmount":"197.00","utm_source":"fb|userIdCLIAAA111|","customer":{"name":"Ana","email":"ana@a.com"}}},
		{"event":"pix_gerado","secret":"sec1","data":{"id":"ord-B","status":"waiting_payment","baseAmount":97,"customer":{"name":"Beto","email":"beto@b.com"}}}
	]`
	envs, err := parseCaktoEnvelopes([]byte(rootArr))
	if err != nil || len(envs) != 2 {
		t.Fatalf("root array envs err=%v len=%d", err, len(envs))
	}
	if resolveCaktoItemEvent(&envs[0].Data[0], resolveCaktoTopEvent(envs[0].Event)) != domain.EventPurchase {
		t.Fatal("expected Purchase for item 0")
	}
	if resolveCaktoItemEvent(&envs[1].Data[0], resolveCaktoTopEvent(envs[1].Event)) != domain.EventAddPaymentInfo {
		t.Fatal("expected AddPaymentInfo for pix_gerado item 1")
	}
	if extractCaktoItemExternalID(&envs[1].Data[0]) != "" {
		t.Fatal("nao deve vazar external_id de outro cliente no modo empilhado")
	}

	// 2. Empilhado em data array com main + order_bump do mesmo comprador (herda external_id apenas via parent_order/email)
	dataArr := `{"event":"purchase_approved","data":[
		{"id":"ord-main","status":"paid","offer_type":"main","baseAmount":100,"utm_source":"ig|userIdSAMEUSER1|","customer":{"email":"same@t.com"}},
		{"id":"ord-bump","parent_order":"ord-main","status":"paid","offer_type":"order_bump","baseAmount":47,"customer":{"email":"same@t.com"}},
		{"id":"ord-other","status":"refunded","baseAmount":50,"customer":{"email":"outro@t.com"}}
	]}`
	envs2, err := parseCaktoEnvelopes([]byte(dataArr))
	if err != nil || len(envs2) != 1 || len(envs2[0].Data) != 3 {
		t.Fatalf("data array err=%v", err)
	}
	shared := collectCaktoSharedAttribution(envs2[0].Data)
	if shared["ord:ord-main"].ExternalID != "SAMEUSER1" {
		t.Fatalf("expected shared external_id SAMEUSER1, got %+v", shared)
	}
	if resolveCaktoItemEvent(&envs2[0].Data[2], resolveCaktoTopEvent(envs2[0].Event)) != domain.EventRefund {
		t.Fatal("item status=refunded dentro de data array deve virar Refund")
	}

	// 3. Assinatura oficial X-Cakto-Signature = v1=<hmac-sha256(secret, timestamp + "." + raw)>
	secret := "cakto_sec"
	ts := "1718000000"
	signed := []byte(ts + "." + dataArr)
	sig := "v1=" + util.GenerateHMACSHA256(signed, secret)
	if !matchWebhookAttemptAgainstSecret(secret, webhookAuthAttempt{rawBody: signed, hmacSHA256: stripCaktoSigPrefix(sig)}) {
		t.Fatal("assinatura oficial X-Cakto-Signature deveria validar")
	}

	// 4. subscription_renewed e eventos pendentes
	if resolveCaktoTopEvent("subscription_renewed") != domain.EventPurchase {
		t.Fatal("subscription_renewed deveria ser Purchase")
	}
	if resolveCaktoTopEvent("boleto_gerado") != domain.EventAddPaymentInfo || resolveCaktoTopEvent("purchase_refused") != "" {
		t.Fatal("boleto_gerado/purchase_refused incorretos")
	}
}
