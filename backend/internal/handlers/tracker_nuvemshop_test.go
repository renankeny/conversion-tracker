package handlers

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

func TestNuvemshopTemplates_ValidJSAndWhitelabel(t *testing.T) {
	th, err := NewTracker(nil, "https://painel.exemplo.com.br/api/v1")
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}

	pixPending := true
	pixel := &domain.Pixel{
		ID:               99,
		Name:             "minha-loja-nuvem",
		PublicToken:      "11223344556677889900aabbccddeeff",
		PixelIDs:         []string{"8534744949903960"},
		TikTokPixelIDs:   []string{"CR9NUVEM12345678"},
		GA4MeasurementID: "G-VGDQEMTTKC",
		Enabled:          true,
		UpdatedAt:        time.Now().UTC(),
		TrackerConfig: domain.TrackerConfig{
			ProductCurrency:       "BRL",
			AutoFormScraping:      true,
			WhatsAppProtocol:      true,
			WhatsAppLead:          true,
			WhatsAppLeadEvent:     "Lead",
			NuvemshopPixAsPending: &pixPending,
		},
	}

	apiURL := "https://painel.exemplo.com.br/api/v1"
	var loaderBuf bytes.Buffer
	if err := th.nuvemLoaderTpl.Execute(&loaderBuf, map[string]any{
		"PixelName":   safeSlug(pixel.Name),
		"APIURL":      apiURL,
		"GeneratedAt": time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("execute nuvemLoaderTpl: %v", err)
	}

	trackerJS, err := th.renderNuvemshopTemplate(th.nuvemTrackerTpl, pixel, apiURL, nil)
	if err != nil {
		t.Fatalf("render nuvemTrackerTpl: %v", err)
	}

	for _, mustHave := range []string{
		apiURL,
		"8534744949903960",
		"CR9NUVEM12345678",
		"G-VGDQEMTTKC",
		"nuvemshop_pix_as_pending",
	} {
		if !strings.Contains(trackerJS, mustHave) {
			t.Errorf("rendered nuvemshop-tracker.js missing %q", mustHave)
		}
	}

	for _, forbidden := range []string{"TrackFind", "Renan Keny", "muitafome.com.br", "planoperfeitoads"} {
		if strings.Contains(trackerJS, forbidden) || strings.Contains(loaderBuf.String(), forbidden) {
			t.Errorf("nuvemshop script contains forbidden string %q", forbidden)
		}
	}

	if nodePath, err := exec.LookPath("node"); err == nil {
		tmpDir := t.TempDir()
		loaderFile := filepath.Join(tmpDir, "nuvemshop-loader.js")
		trackerFile := filepath.Join(tmpDir, "nuvemshop-tracker.js")
		_ = os.WriteFile(loaderFile, loaderBuf.Bytes(), 0600)
		_ = os.WriteFile(trackerFile, []byte(trackerJS), 0600)
		for _, f := range []string{loaderFile, trackerFile} {
			if out, err := exec.Command(nodePath, "--check", f).CombinedOutput(); err != nil {
				t.Fatalf("syntax error in %s: %v\n%s", filepath.Base(f), err, string(out))
			}
		}
	}
}

func TestBuildNuvemshopGTMContainer_ValidExportV2(t *testing.T) {
	snippet := buildNuvemshopLoaderSnippet("https://app.marca.com/api/v1", &domain.Pixel{Name: "loja-nuvem", PublicToken: "tok99"}, "MinhaMarca")
	container := buildNuvemshopGTMContainer("MinhaMarca", "loja-nuvem", snippet)
	raw, err := json.Marshal(container)
	if err != nil {
		t.Fatalf("marshal container: %v", err)
	}
	s := string(raw)
	for _, want := range []string{`"exportFormatVersion":2`, `"usageContext":["WEB"]`, `nuvemshop-loader.js?pixel=tok99`, `"firingTriggerId":["2147479553"]`} {
		if !strings.Contains(s, want) {
			t.Fatalf("container json missing %s: %s", want, s)
		}
	}
	if strings.Contains(s, "trackfind") || strings.Contains(s, "TrackFind") {
		t.Fatalf("container leaked non-whitelabel branding: %s", s)
	}
}

func TestNuvemshopTracker_RealDataLayerAndLSFlow(t *testing.T) {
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
		ID: 12, Name: "loja-nuvem", PublicToken: "tok12", Enabled: true,
		TrackerConfig: domain.TrackerConfig{ProductCurrency: "BRL", NuvemshopPixAsPending: &pixPending},
	}
	trackerJS, err := th.renderNuvemshopTemplate(th.nuvemTrackerTpl, pixel, "https://painel.exemplo.com.br/api/v1", nil)
	if err != nil {
		t.Fatalf("render nuvemTrackerTpl: %v", err)
	}
	harness := `
const sent = [], store = {}, ss = {};
global.window = global;
global.location = { href: "https://www.loja.com.br/checkout/v3/success/9001", hostname: "www.loja.com.br", pathname: "/checkout/v3/success/9001", hash: "", search: "", protocol: "https:" };
global.navigator = { webdriver: false };
global.localStorage = { getItem: k => store[k] || null, setItem: (k, v) => { store[k] = String(v); } };
global.sessionStorage = { getItem: k => ss[k] || null, setItem: (k, v) => { ss[k] = String(v); } };
global.document = {
  cookie: "", referrer: "", body: { innerText: "" }, head: { appendChild() {} }, documentElement: { appendChild() {} },
  createElement: () => ({}), getElementsByTagName: () => [], querySelectorAll: () => [], querySelector: () => null,
  addEventListener() {}
};
global.addEventListener = () => {};
global.setInterval = () => 1;
global.fetch = (_u, opts) => { sent.push(JSON.parse(opts.body)); return Promise.resolve({ json: () => Promise.resolve({}) }); };
global.dataLayer = [];
global.LS = {
  cart: {
    contact: { email: "Maria@Teste.com", phone: "(11) 98765-4321" },
    shippingAddress: { first_name: "Maria", last_name: "Silva", city: "São Paulo", state: "SP", zipcode: "01310-100" }
  },
  order: { id: "9001", payment_status: "pending", payment_name: "Pix - Nuvem Pago" }
};
` + trackerJS + `
const item = { item_id: "SKU-1", item_name: "Vestido Floral", price: 149.9, quantity: 1 };
dataLayer.push({ event: "view_item", ecommerce: { currency: "BRL", value: 149.9, items: [item] } });
dataLayer.push({ event: "add_to_cart", ecommerce: { currency: "BRL", value: 149.9, items: [item] } });
dataLayer.push({ event: "begin_checkout", ecommerce: { currency: "BRL", value: 149.9, items: [item] } });
dataLayer.push({ event: "add_shipping_info", ecommerce: { currency: "BRL", value: 149.9, shipping_tier: "SEDEX", items: [item] } });
dataLayer.push({ event: "add_payment_info", ecommerce: { currency: "BRL", value: 149.9, payment_type: "pix", items: [item] } });
dataLayer.push({ event: "purchase", ecommerce: { transaction_id: "9001", currency: "BRL", value: 164.9, items: [item] } });
global.LS.order = { id: "9001", payment_status: "paid", payment_name: "Pix - Nuvem Pago" };
dataLayer.push({ event: "purchase", ecommerce: { transaction_id: "9001", currency: "BRL", value: 164.9, items: [item] } });
global.LS.order = { id: "9002", payment_status: "authorized", payment_name: "Cartão de Crédito" };
dataLayer.push({ event: "purchase", ecommerce: { transaction_id: "9002", currency: "BRL", value: 199.9, payment_type: "credit_card", items: [item] } });
process.stdout.write(JSON.stringify(sent.filter(e => e.eventType !== "Init" && e.eventType !== "PageView")));
`
	f := filepath.Join(t.TempDir(), "nuvem_flow.js")
	_ = os.WriteFile(f, []byte(harness), 0600)
	out, err := exec.Command(nodePath, f).CombinedOutput()
	if err != nil {
		t.Fatalf("node nuvem flow failed: %v\n%s", err, string(out))
	}
	var got []struct {
		EventType  string  `json:"eventType"`
		EventID    string  `json:"eventId"`
		OrderID    string  `json:"order_id"`
		ContentID  string  `json:"contentId"`
		Price      float64 `json:"price"`
		Email      string  `json:"email"`
		Phone      string  `json:"phone"`
		FirstName  string  `json:"first_name"`
		LastName   string  `json:"last_name"`
		PostalCode string  `json:"postal_code"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal output: %v\nraw=%s", err, string(out))
	}
	wantTypes := []string{"ViewContent", "AddToCart", "InitiateCheckout", "AddShippingInfo", "AddPaymentInfo", "AddPaymentInfo", "Purchase", "Purchase"}
	if len(got) != len(wantTypes) {
		t.Fatalf("got %d events (%+v), want %d (%v)", len(got), got, len(wantTypes), wantTypes)
	}
	for i, wt := range wantTypes {
		if got[i].EventType != wt {
			t.Fatalf("event[%d] = %+v, want eventType=%s", i, got[i], wt)
		}
	}
	if got[2].Email != "maria@teste.com" || got[2].Phone != "5511987654321" || got[2].FirstName != "maria" || got[2].LastName != "silva" || got[2].PostalCode != "01310100" {
		t.Fatalf("LS PII not extracted properly: %+v", got[2])
	}
	if got[5].EventID != "nuvem_pix_9001" || got[5].OrderID != "9001" || got[5].Price != 164.9 {
		t.Fatalf("pending Pix purchase should map to AddPaymentInfo nuvem_pix_9001: %+v", got[5])
	}
	if got[6].EventID != "9001" || got[6].OrderID != "9001" || got[6].Price != 164.9 {
		t.Fatalf("paid Pix purchase should map to Purchase 9001: %+v", got[6])
	}
	if got[7].EventID != "9002" || got[7].OrderID != "9002" || got[7].Price != 199.9 {
		t.Fatalf("credit card purchase should map to Purchase 9002: %+v", got[7])
	}
}
