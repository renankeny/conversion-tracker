package handlers

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"testing"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

func TestCartpandaWebhook_EnvelopesAndEvents(t *testing.T) {
	// 1. Envelope oficial {event, data: {order: {...}, conversion_summary: {...}}}
	rawNested := []byte(`{
		"event": "order.paid",
		"data": {
			"order": {
				"id": 12345678,
				"order_number": "1001",
				"payment_status": "paid",
				"currency": "BRL",
				"total_price": "199.90",
				"customer": {"first_name": "Carlos", "last_name": "Dias", "email": "carlos@teste.com", "phone": "+5511999990000"},
				"shipping_address": {"city": "Campinas", "state": "SP", "country_code": "BR", "zip": "13010-000"},
				"line_items": [{"product_id": 222, "title": "Camisa"}, {"product_id": 333, "title": "Calca"}]
			},
			"conversion_summary": {"source": "facebook", "medium": "cpc", "campaign": "scale", "gclid": "GC1"}
		}
	}`)
	var p cartpandaPayload
	dec := json.NewDecoder(bytes.NewReader(rawNested))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("decode nested cartpanda: %v", err)
	}
	ord, conv := resolveCartpandaOrder(p)
	ev := resolveCartpandaEventName(p.Event, ord.PaymentStatus)
	if ev != domain.EventPurchase {
		t.Fatalf("got event %q, want Purchase", ev)
	}
	in := buildCartpandaPurchaseInput(ord, conv, ev, 15, "tok1", rawNested)
	if in.OrderID != "12345678" || in.Value != 199.9 || in.Email != "carlos@teste.com" || in.ProductID != "222,333" || in.ProductName != "Camisa,Calca" || in.UTMSource != "facebook" || in.City != "Campinas" || !in.AlsoSearchByEmail {
		t.Fatalf("unexpected cartpanda input: %+v", in)
	}

	// 2. Envelope {event: "order.created", data: {...}} com Pix pendente
	rawFlatData := []byte(`{"event":"order.created","data":{"id":"987654","status":"pending","total_price":"89.50","customer":{"email":"pix@teste.com"}}}`)
	var p2 cartpandaPayload
	dec2 := json.NewDecoder(bytes.NewReader(rawFlatData))
	dec2.UseNumber()
	if err := dec2.Decode(&p2); err != nil {
		t.Fatalf("decode flat data cartpanda: %v", err)
	}
	ord2, _ := resolveCartpandaOrder(p2)
	if got := resolveCartpandaEventName(p2.Event, ord2.Status); got != domain.EventAddPaymentInfo {
		t.Fatalf("order.created pending -> %q, want AddPaymentInfo", got)
	}
	if got := resolveCartpandaEventName("order.refunded", "refunded"); got != domain.EventRefund {
		t.Fatalf("order.refunded -> %q, want Refund", got)
	}

	// 3. HMAC Hex (X-Cartpanda-Signature / X-Cartpanda-Hmac-Sha256)
	secret := "cp_secret_xyz"
	hexSig := util.GenerateHMACSHA256(rawNested, secret)
	if !matchWebhookAttemptAgainstSecret(secret, webhookAuthAttempt{rawBody: rawNested, hmacSHA256: hexSig}) {
		t.Fatalf("expected Cartpanda HMAC hex to pass")
	}
}

func TestYampiWebhook_FractalDataEnvelopesAndHMAC(t *testing.T) {
	// Payload real oficial Yampi com resource.customer.data, phone.data.full_number, status.data e shipping_address.data
	raw := []byte(`{
		"event": "order.status.updated",
		"resource": {
			"id": 987654,
			"number": 1023,
			"value_total": 150.00,
			"ip": "187.10.20.30",
			"utm_source": "facebook|userIdABC1234567|",
			"utm_campaign": "camp_yampi",
			"status": {"data": {"id": 3, "name": "Pagamento aprovado", "alias": "paid"}},
			"customer": {
				"data": {
					"name": "Fernanda Souza",
					"email": "fe@teste.com",
					"phone": {"data": {"country_code": "55", "area": "11", "number": "998887766", "full_number": "5511998887766"}}
				}
			},
			"shipping_address": {"data": {"city": "Curitiba", "uf": "PR", "zipcode": "80010-000"}},
			"items": {"data": [{"product_id": 123, "name": "Tenis Runner"}, {"product_id": 456, "sku": {"data": {"title": "Meia Sport"}}}]}
		}
	}`)
	var p yampiPayload
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("decode yampi: %v", err)
	}
	ev := resolveYampiEventName(p.Event, p.Resource.Status.Data.Alias)
	if ev != domain.EventPurchase {
		t.Fatalf("order.status.updated paid -> %q, want Purchase", ev)
	}
	in := buildYampiPurchaseInput(p, ev, 15, "tok1", raw)
	if in.OrderID != "987654" || in.Value != 150 || in.FirstName != "Fernanda" || in.LastName != "Souza" || in.Email != "fe@teste.com" || in.Phone != "5511998887766" || in.ExternalID != "ABC1234567" || in.ProductID != "123,456" || in.ProductName != "Tenis Runner,Meia Sport" || in.City != "Curitiba" || in.State != "PR" || !in.AlsoSearchByEmail {
		t.Fatalf("unexpected yampi input: %+v", in)
	}

	// Formato alternativo com phone string direta e order.created pendente
	rawPending := []byte(`{"event":"order.created","resource":{"id":555,"total":"99.90","status":{"data":{"alias":"waiting_payment"}},"customer":{"data":{"name":"Lucas","email":"l@t.com","phone":"11911112222"}}}}`)
	var p2 yampiPayload
	dec2 := json.NewDecoder(bytes.NewReader(rawPending))
	dec2.UseNumber()
	if err := dec2.Decode(&p2); err != nil {
		t.Fatalf("decode yampi pending: %v", err)
	}
	ev2 := resolveYampiEventName(p2.Event, p2.Resource.Status.Data.Alias)
	if ev2 != domain.EventAddPaymentInfo {
		t.Fatalf("order.created waiting_payment -> %q, want AddPaymentInfo", ev2)
	}
	in2 := buildYampiPurchaseInput(p2, ev2, 15, "tok1", rawPending)
	if in2.Phone != "11911112222" || in2.Value != 99.9 {
		t.Fatalf("yampi pending phone/value failed: %+v", in2)
	}

	// Validação HMAC Base64 oficial Yampi (X-Yampi-Hmac-SHA256)
	secret := "ymp_sec_456"
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(raw)
	b64 := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !matchWebhookAttemptAgainstSecret(secret, webhookAuthAttempt{rawBody: raw, hmacSHA256: b64}) {
		t.Fatalf("expected Yampi Base64 HMAC to pass")
	}
}
