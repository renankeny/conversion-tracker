package handlers

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

func TestShopifyCustomPixel_ValidJSAndFlow(t *testing.T) {
	nodePath, err := exec.LookPath("node")
	if err != nil {
		t.Skip("node not installed")
	}
	th, err := NewTracker(nil, "https://painel.exemplo.com.br/api/v1")
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}
	pixPending := true
	pixel := &domain.Pixel{
		ID: 33, AccountID: 15, Name: "loja-shopify", PublicToken: "shptok123", Enabled: true, UpdatedAt: time.Now().UTC(),
		TrackerConfig: domain.TrackerConfig{ProductCurrency: "BRL", ShopifyPixAsPending: &pixPending},
	}
	code, err := th.renderShopifyPixel(pixel, "https://painel.exemplo.com.br/api/v1", nil)
	if err != nil {
		t.Fatalf("renderShopifyPixel: %v", err)
	}
	if !strings.Contains(code, "analytics.subscribe") || strings.Contains(code, "<script") {
		t.Fatalf("shopify pixel must be plain JS with analytics.subscribe")
	}
	for _, forbidden := range []string{"TrackFind", "Renan Keny"} {
		if strings.Contains(code, forbidden) {
			t.Fatalf("shopify pixel leaked %q", forbidden)
		}
	}
	fCheck := filepath.Join(t.TempDir(), "shopify-pixel.js")
	_ = os.WriteFile(fCheck, []byte(code), 0600)
	if out, err := exec.Command(nodePath, "--check", fCheck).CombinedOutput(); err != nil {
		t.Fatalf("syntax error in shopify-pixel.js: %v\n%s", err, string(out))
	}

	url := buildShopifyWebhookURL("https://painel.exemplo.com.br/api/v1", pixel)
	if url != "https://painel.exemplo.com.br/api/v1/webhooks/shopify?acc=15&pixel=shptok123" {
		t.Fatalf("unexpected webhook url: %q", url)
	}

	harness := `
const subs = {}, sent = [], ck = {}, ls = {}, ss = {};
global.browser = {
  cookie: { get: async k => ck[k] || "", set: async v => { const [pair] = v.split(";"); const idx = pair.indexOf("="); ck[pair.slice(0, idx)] = decodeURIComponent(pair.slice(idx + 1)); } },
  localStorage: { getItem: async k => ls[k] || "", setItem: async (k, v) => { ls[k] = String(v); } },
  sessionStorage: { getItem: async k => ss[k] || "", setItem: async (k, v) => { ss[k] = String(v); } }
};
global.init = { context: { document: { location: { href: "https://loja.myshopify.com/?fbclid=FB123&gclid=GC456" }, referrer: "https://instagram.com" } } };
global.analytics = { subscribe: (name, fn) => { subs[name] = fn; } };
global.fetch = async (_u, opts) => { sent.push(JSON.parse(opts.body)); return { ok: true }; };
` + code + `
(async () => {
  const ctx = { document: { location: { href: "https://loja.myshopify.com/products/vestido?fbclid=FB123&gclid=GC456" }, referrer: "https://instagram.com" } };
  await subs.page_viewed({ context: ctx });
  await subs.product_viewed({ context: ctx, data: { productVariant: { id: "v1", title: "P", price: { amount: 120, currencyCode: "BRL" }, product: { id: "p1", title: "Vestido" } } } });
  await subs.product_added_to_cart({ context: ctx, data: { cartLine: { quantity: 1, cost: { totalAmount: { amount: 120, currencyCode: "BRL" } }, merchandise: { id: "v1", product: { id: "p1", title: "Vestido" } } } } });
  const ckBase = {
    email: "Ana@Teste.com", phone: "11999998888", currencyCode: "BRL",
    totalPrice: { amount: 135, currencyCode: "BRL" },
    shippingAddress: { firstName: "Ana", lastName: "Costa", zip: "01310-100" },
    lineItems: [{ quantity: 1, title: "Vestido", variant: { id: "v1", price: { amount: 120 }, product: { id: "p1", title: "Vestido" } } }]
  };
  await subs.checkout_started({ context: ctx, data: { checkout: ckBase } });
  await subs.checkout_shipping_info_submitted({ context: ctx, data: { checkout: ckBase } });
  await subs.payment_info_submitted({ context: ctx, data: { checkout: ckBase } });
  await subs.checkout_completed({ context: ctx, data: { checkout: Object.assign({}, ckBase, { order: { id: "7001" }, transactions: [{ gateway: "Pagar.me Pix", paymentMethod: { type: "offsite", name: "Pix" } }] }) } });
  await subs.checkout_completed({ context: ctx, data: { checkout: Object.assign({}, ckBase, { order: { id: "7002" }, transactions: [{ gateway: "shopify_payments", paymentMethod: { type: "creditCard", name: "Visa" } }] }) } });
  process.stdout.write(JSON.stringify(sent.filter(e => e.eventType !== "Init")));
})();
`
	fFlow := filepath.Join(t.TempDir(), "shopify_flow.js")
	_ = os.WriteFile(fFlow, []byte(harness), 0600)
	out, err := exec.Command(nodePath, fFlow).CombinedOutput()
	if err != nil {
		t.Fatalf("node shopify flow failed: %v\n%s", err, string(out))
	}
	var got []struct {
		EventType  string  `json:"eventType"`
		EventID    string  `json:"eventId"`
		OrderID    string  `json:"order_id"`
		Price      float64 `json:"price"`
		Email      string  `json:"email"`
		Phone      string  `json:"phone"`
		FirstName  string  `json:"first_name"`
		PostalCode string  `json:"postal_code"`
		GCLID      string  `json:"gclid"`
		FBC        string  `json:"fbc"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal flow: %v\nraw=%s", err, string(out))
	}
	wantTypes := []string{"PageView", "ViewContent", "AddToCart", "InitiateCheckout", "AddShippingInfo", "AddPaymentInfo", "AddPaymentInfo", "Purchase"}
	if len(got) != len(wantTypes) {
		t.Fatalf("got %d events (%+v), want %d", len(got), got, len(wantTypes))
	}
	for i, wt := range wantTypes {
		if got[i].EventType != wt {
			t.Fatalf("event[%d] = %+v, want %s", i, got[i], wt)
		}
	}
	if got[6].EventID != "shopify_pix_7001" || got[6].OrderID != "7001" || got[6].Price != 135 || got[6].Email != "ana@teste.com" || got[6].Phone != "5511999998888" || got[6].GCLID != "GC456" {
		t.Fatalf("pending Pix event unexpected: %+v", got[6])
	}
	if got[7].EventID != "7002" || got[7].OrderID != "7002" || got[7].Price != 135 || !strings.Contains(got[7].FBC, "FB123") {
		t.Fatalf("credit card purchase unexpected: %+v", got[7])
	}
}

func TestShopifyWebhook_HMACAndMapping(t *testing.T) {
	if !domain.IsSupportedCheckoutPlatform("shopify") {
		t.Fatalf("shopify must be registered in supportedCheckoutPlatforms")
	}
	secret := "shpss_test_secret_123"
	body := []byte(`{"id":88001,"total_price":"199.90","currency":"BRL","financial_status":"paid","email":"joao@teste.com","landing_site":"/products/x?utm_source=facebook&utm_campaign=bf26&gclid=G99","_extra":1,"customer":{"first_name":"Joao","last_name":"Lima","phone":"11988887777"},"shipping_address":{"city":"Sao Paulo","province_code":"SP","country_code":"BR","zip":"01310-100"},"line_items":[{"product_id":55,"title":"Jaqueta"}]}`)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	sig := base64.StdEncoding.EncodeToString(mac.Sum(nil))
	if !matchWebhookAttemptAgainstSecret(secret, webhookAuthAttempt{rawBody: body, hmacSHA256: sig}) {
		t.Fatalf("expected Shopify Base64 HMAC-SHA256 to validate")
	}
	if matchWebhookAttemptAgainstSecret(secret, webhookAuthAttempt{rawBody: body, hmacSHA256: "invalid=="}) {
		t.Fatalf("invalid Shopify HMAC must be rejected")
	}

	if ev, ok := resolveShopifyEventName("orders/paid", "paid"); !ok || ev != domain.EventPurchase {
		t.Fatalf("orders/paid -> %q ok=%v, want Purchase", ev, ok)
	}
	if ev, ok := resolveShopifyEventName("orders/create", "pending"); !ok || ev != domain.EventAddPaymentInfo {
		t.Fatalf("orders/create pending -> %q ok=%v, want AddPaymentInfo", ev, ok)
	}
	if ev, ok := resolveShopifyEventName("refunds/create", "refunded"); !ok || ev != domain.EventRefund {
		t.Fatalf("refunds/create -> %q ok=%v, want Refund", ev, ok)
	}

	var p shopifyOrderPayload
	dec := json.NewDecoder(strings.NewReader(string(body)))
	dec.UseNumber()
	if err := dec.Decode(&p); err != nil {
		t.Fatalf("decode sample order: %v", err)
	}
	in := buildShopifyPurchaseInput(p, "orders/paid", domain.EventPurchase, 15, "shptok123", body)
	if in.OrderID != "88001" || in.Value != 199.9 || in.Email != "joao@teste.com" || in.UTMSource != "facebook" || in.GCLID != "G99" || in.ProductID != "55" || in.ProductName != "Jaqueta" {
		t.Fatalf("unexpected parsed Shopify purchaseInput: %+v", in)
	}
}
