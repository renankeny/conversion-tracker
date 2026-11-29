package handlers

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"testing"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

func TestKiwifyWebhook_OfficialEventsCurrencyAndHMAC(t *testing.T) {
	body := `{
		"order_id": "kwf-001",
		"order_status": "paid",
		"webhook_event_type": "order_approved",
		"type": "order_bump",
		"Product": {"product_id": "prod-1", "product_name": "Mentoria Pro"},
		"Customer": {
			"full_name": "Ana Clara Lima",
			"email": "ana@teste.com",
			"mobile": "+5511999991111",
			"ip": "187.10.20.30",
			"city": "Sao Paulo",
			"state": "SP",
			"zipcode": "01310-100",
			"country": "BR"
		},
		"Commissions": {
			"charge_amount": 19700,
			"charge_currency": "USD"
		},
		"TrackingParameters": {
			"utm_source": "facebook%7CuserIdKIW9988776%7C",
			"utm_campaign": "camp_escala"
		}
	}`

	var p kiwifyPayload
	dec := json.NewDecoder(bytes.NewReader([]byte(body)))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("decode kiwify: %v", err)
	}
	ord := resolveKiwifyOrder(p)
	ev := resolveKiwifyEventName(ord.WebhookEventType, ord.OrderStatus)
	if ev != domain.EventPurchase {
		t.Fatalf("event = %q, want Purchase", ev)
	}
	in := buildKiwifyPurchaseInput(ord, ev, 7, "", []byte(body))
	if in.OrderID != "kwf-001" || in.Value != 197 || in.Currency != "USD" || in.ExternalID != "KIW9988776" {
		t.Fatalf("unexpected core fields: %+v", in)
	}
	if in.FirstName != "Ana" || in.LastName != "Lima" || !in.IsOrderBump || in.ClientIP != "187.10.20.30" || in.City != "Sao Paulo" || in.UTMCampaign != "camp_escala" {
		t.Fatalf("unexpected enrichment fields: %+v", in)
	}

	// Assinatura HMAC-SHA1 sobre raw body via ?signature=
	secret := "kiwify_tok_123"
	sig := util.GenerateHMACSHA1([]byte(body), secret)
	if !matchWebhookAttemptAgainstSecret(secret, webhookAuthAttempt{rawBody: []byte(body), hmacSHA1: sig}) {
		t.Fatal("HMAC-SHA1 Kiwify deveria ser aceito")
	}
	if matchWebhookAttemptAgainstSecret(secret, webhookAuthAttempt{rawBody: []byte(body), hmacSHA1: "0000000000000000000000000000000000000000"}) {
		t.Fatal("HMAC-SHA1 invalido nao deveria passar")
	}

	// Eventos oficiais adicionais: subscription_renewed, pix_created, billet_created, order_refunded, chargeback
	if got := resolveKiwifyEventName("subscription_renewed", "paid"); got != domain.EventPurchase {
		t.Errorf("subscription_renewed = %q, want Purchase", got)
	}
	if got := resolveKiwifyEventName("pix_created", "waiting_payment"); got != domain.EventAddPaymentInfo {
		t.Errorf("pix_created = %q, want AddPaymentInfo", got)
	}
	if got := resolveKiwifyEventName("billet_created", "waiting_payment"); got != domain.EventAddPaymentInfo {
		t.Errorf("billet_created = %q, want AddPaymentInfo", got)
	}
	if got := resolveKiwifyEventName("order_refunded", "refunded"); got != domain.EventRefund {
		t.Errorf("order_refunded = %q, want Refund", got)
	}
	if got := resolveKiwifyEventName("chargeback", "chargedback"); got != domain.EventChargeback {
		t.Errorf("chargeback = %q, want Chargeback", got)
	}

	// Fallback de valor na raiz (amount) e envelope legado {order: {...}}
	pixBody := `{"order":{"order_id":"kwf-pix","webhook_event_type":"pix_created","order_status":"waiting_payment","amount":9700,"Customer":{"full_name":"Joao","email":"j@t.com"}}}`
	var p2 kiwifyPayload
	dec2 := json.NewDecoder(bytes.NewReader([]byte(pixBody)))
	dec2.UseNumber()
	if err := dec2.Decode(&p2); err != nil {
		t.Fatalf("decode kiwify pix: %v", err)
	}
	ord2 := resolveKiwifyOrder(p2)
	in2 := buildKiwifyPurchaseInput(ord2, resolveKiwifyEventName(ord2.WebhookEventType, ord2.OrderStatus), 7, "", []byte(pixBody))
	if in2.EventName != domain.EventAddPaymentInfo || in2.Value != 97 || in2.OrderID != "kwf-pix" {
		t.Fatalf("unexpected pix input: %+v", in2)
	}
}

func TestHotmartWebhook_V2PhoneStringXcodEventsAndHottok(t *testing.T) {
	// Payload real v2.0.0 com data.buyer.phone como string, xcod com %7C e price.value string
	body := `{
		"id": "evt-hot-1",
		"creation_date": 1718025600000,
		"event": "PURCHASE_APPROVED",
		"version": "2.0.0",
		"data": {
			"product": {"id": 123456, "name": "Curso Completo"},
			"buyer": {
				"email": "marcos@teste.com",
				"name": "Marcos Pereira",
				"checkout_phone_code": "11",
				"phone": "988887777",
				"address": {
					"city": "Campinas",
					"state": "SP",
					"zipcode": "13010-000",
					"country_iso": "BR"
				}
			},
			"purchase": {
				"transaction": "HP1234567890",
				"status": "APPROVED",
				"origin": {"xcod": "meta%7CuserIdHOT5544332%7C"},
				"order_bump": {"is_order_bump": true},
				"price": {"value": "297.50", "currency_value": "BRL"}
			}
		}
	}`

	var p hotmartPayload
	dec := json.NewDecoder(bytes.NewReader([]byte(body)))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("decode hotmart v2 string phone failed: %v", err)
	}
	ev := resolveHotmartEventName(p.Event)
	if ev != domain.EventPurchase {
		t.Fatalf("event = %q, want Purchase", ev)
	}
	in := buildHotmartPurchaseInput(p, ev, 9, "", []byte(body))
	if in.OrderID != "HP1234567890" || in.Value != 297.5 || in.Currency != "BRL" || in.ExternalID != "HOT5544332" {
		t.Fatalf("unexpected hotmart core: %+v", in)
	}
	if in.Phone != "11988887777" || in.City != "Campinas" || in.State != "SP" || in.Country != "BR" || !in.IsOrderBump {
		t.Fatalf("unexpected hotmart enrichment: %+v", in)
	}

	// Valida header oficial X-HOTMART-HOTTOK
	req := httptest.NewRequest("POST", "/api/v1/webhooks/hotmart?acc=9", bytes.NewBufferString(body))
	req.Header.Set("X-HOTMART-HOTTOK", "my_secret_hottok")
	cands := collectRequestTokenCandidates(req, nil)
	if !matchWebhookAttemptAgainstSecret("my_secret_hottok", webhookAuthAttempt{candidates: cands}) {
		t.Fatal("header X-HOTMART-HOTTOK deveria autenticar")
	}

	// Eventos v2.0.0: Pix/Boleto pendente, estorno com timestamp, ignorados
	if got := resolveHotmartEventName("PURCHASE_BILLET_PRINTED"); got != domain.EventAddPaymentInfo {
		t.Errorf("PURCHASE_BILLET_PRINTED = %q, want AddPaymentInfo", got)
	}
	if got := resolveHotmartEventName("PURCHASE_COMPLETE"); got != "" {
		t.Errorf("PURCHASE_COMPLETE deveria ser ignorado, got %q", got)
	}
	if got := resolveHotmartEventName("PURCHASE_CANCELED"); got != "" {
		t.Errorf("PURCHASE_CANCELED deveria ser ignorado, got %q", got)
	}
	if got := resolveHotmartEventName("PURCHASE_PROTEST"); got != domain.EventChargeback {
		t.Errorf("PURCHASE_PROTEST = %q, want Chargeback", got)
	}
	refIn := buildHotmartPurchaseInput(p, resolveHotmartEventName("PURCHASE_REFUNDED"), 9, "", []byte(body))
	if refIn.EventName != domain.EventRefund || refIn.RefundedAtISO == "" {
		t.Fatalf("expected Refund with RefundedAtISO, got %+v", refIn)
	}
}
