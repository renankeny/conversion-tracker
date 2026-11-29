package handlers

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

func TestTrayTemplates_ValidJSAndUnderGTMLimit(t *testing.T) {
	th, err := NewTracker(nil, "https://painel.exemplo.com.br/api/v1")
	if err != nil {
		t.Fatalf("NewTracker failed: %v", err)
	}

	pixPending := true
	pixel := &domain.Pixel{
		ID:               42,
		Name:             "minha-loja-tray-principal",
		PublicToken:      "abcdef0123456789abcdef0123456789",
		PixelIDs:         []string{"1948965815976394", "9876543210987654"},
		TikTokPixelIDs:   []string{"CR9ABC1234567890", "CR9XYZ9876543210"},
		GA4MeasurementID: "G-TRAY123456",
		Enabled:          true,
		UpdatedAt:        time.Now().UTC(),
		TrackerConfig: domain.TrackerConfig{
			ProductCurrency:   "BRL",
			AutoFormScraping:  true,
			WhatsAppProtocol:  true,
			WhatsAppLead:      true,
			WhatsAppLeadEvent: "Lead",
			TrayPixAsPending:  &pixPending,
			// Simula pixel com dezenas de page_rules para provar que NÃO inflam o GTM
			PageRules: []domain.PageRule{
				{Page: "/promo-gigante-1", Event: "Lead"},
				{Page: "/promo-gigante-2", Event: "InitiateCheckout"},
			},
		},
	}

	apiURL := "https://painel.exemplo.com.br/api/v1"
	var loaderBuf bytes.Buffer
	if err := th.trayLoaderTpl.Execute(&loaderBuf, map[string]any{
		"PixelName":   safeSlug(pixel.Name),
		"APIURL":      apiURL,
		"GeneratedAt": time.Now().UTC().Format(time.RFC3339),
	}); err != nil {
		t.Fatalf("execute trayLoaderTpl: %v", err)
	}

	trackerJS, err := th.renderTrayTemplate(th.trayTrackerTpl, pixel, apiURL, nil)
	if err != nil {
		t.Fatalf("render trayTrackerTpl: %v", err)
	}
	gtmJS, err := th.renderTrayTemplate(th.trayTrackerGTMTpl, pixel, apiURL, nil)
	if err != nil {
		t.Fatalf("render trayTrackerGTMTpl: %v", err)
	}

	if len(gtmJS) >= trayGTMCharLimit {
		t.Fatalf("rendered tray-tracker-gtm.js = %d chars, must be < %d", len(gtmJS), trayGTMCharLimit)
	}

	for _, mustHave := range []string{
		apiURL,
		"1948965815976394",
		"9876543210987654",
		"CR9ABC1234567890",
		"G-TRAY123456",
		"tray_pix_as_pending",
	} {
		if !strings.Contains(gtmJS, mustHave) {
			t.Errorf("rendered tray-tracker-gtm.js missing %q", mustHave)
		}
	}

	for _, forbidden := range []string{"TrackFind", "Renan Keny", "trackfind_hack"} {
		if strings.Contains(trackerJS, forbidden) || strings.Contains(gtmJS, forbidden) || strings.Contains(loaderBuf.String(), forbidden) {
			t.Errorf("tray script contains non-whitelabel string %q", forbidden)
		}
	}

	if nodePath, err := exec.LookPath("node"); err == nil {
		tmpDir := t.TempDir()
		loaderFile := filepath.Join(tmpDir, "tray-loader.js")
		trackerFile := filepath.Join(tmpDir, "tray-tracker.js")
		gtmFile := filepath.Join(tmpDir, "tray-gtm.js")
		_ = os.WriteFile(loaderFile, loaderBuf.Bytes(), 0600)
		_ = os.WriteFile(trackerFile, []byte(trackerJS), 0600)
		// GTM Custom JS Variable é uma função anônima; envolve em () para validar sintaxe JS no Node.
		_ = os.WriteFile(gtmFile, []byte("("+gtmJS+")"), 0600)

		for _, f := range []string{loaderFile, trackerFile, gtmFile} {
			if out, err := exec.Command(nodePath, "--check", f).CombinedOutput(); err != nil {
				t.Fatalf("syntax error in %s: %v\n%s", filepath.Base(f), err, string(out))
			}
		}
	}
}

func TestResolveTrayAPIURL_NoLocalhostLeak(t *testing.T) {
	req := httptest.NewRequest(http.MethodGet, "http://api:8080/api/v1/tray-tracker-gtm.js", nil)
	req.Header.Set("X-Forwarded-Host", "app.minhaplataforma.com.br")
	req.Header.Set("X-Forwarded-Proto", "https")

	got := resolveTrayAPIURL(req, "http://localhost:8080/api/v1")
	if got != "https://app.minhaplataforma.com.br/api/v1" {
		t.Fatalf("got %q, want https://app.minhaplataforma.com.br/api/v1", got)
	}

	localReq := httptest.NewRequest(http.MethodGet, "http://localhost:8080/api/v1/tray-tracker-gtm.js", nil)
	gotFb := resolveTrayAPIURL(localReq, "https://api.whitelabel.io")
	if gotFb != "https://api.whitelabel.io/api/v1" {
		t.Fatalf("got %q, want https://api.whitelabel.io/api/v1", gotFb)
	}
}

func TestBuildTrayGTMContainer_ValidExportV2(t *testing.T) {
	container := buildTrayGTMContainer("MinhaMarca", "loja-x", "<script></script>", "function(){return true;}")
	raw, err := json.Marshal(container)
	if err != nil {
		t.Fatalf("marshal container: %v", err)
	}
	s := string(raw)
	for _, want := range []string{`"exportFormatVersion":2`, `"trk_tray_init"`, `"{{tray}}"`, `"checkout|commercesuite"`, `"PAGE_URL"`, `"firingTriggerId":["1"]`} {
		if !strings.Contains(s, want) {
			t.Fatalf("container json missing %s: %s", want, s)
		}
	}
	if strings.Contains(s, "trackfind") || strings.Contains(s, "TrackFind") {
		t.Fatalf("container leaked non-whitelabel branding: %s", s)
	}
}

func TestTrayTracker_RealDataLayerFlow(t *testing.T) {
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
		ID: 7, Name: "maniademah", PublicToken: "tok123", Enabled: true,
		TrackerConfig: domain.TrackerConfig{ProductCurrency: "BRL", TrayPixAsPending: &pixPending},
	}
	trackerJS, err := th.renderTrayTemplate(th.trayTrackerTpl, pixel, "https://painel.exemplo.com.br/api/v1", nil)
	if err != nil {
		t.Fatalf("render trayTrackerTpl: %v", err)
	}
	harness := `
const sent = [], store = {}, ss = {};
global.window = global;
global.location = { href: "https://www.loja.com.br/checkout#principal", hostname: "www.loja.com.br", pathname: "/checkout", hash: "#principal", search: "", protocol: "https:" };
global.navigator = { webdriver: false };
global.localStorage = { getItem: k => store[k] || null, setItem: (k, v) => { store[k] = String(v); } };
global.sessionStorage = { getItem: k => ss[k] || null, setItem: (k, v) => { ss[k] = String(v); } };
global.document = {
  cookie: "", referrer: "", body: {}, head: { appendChild() {} }, documentElement: { appendChild() {} },
  createElement: () => ({}), getElementsByTagName: () => [], querySelectorAll: () => [], querySelector: () => null,
  addEventListener() {}
};
global.addEventListener = () => {};
global.setInterval = () => 1;
global.fetch = (_u, opts) => { sent.push(JSON.parse(opts.body)); return Promise.resolve({ json: () => Promise.resolve({}) }); };
global.dataLayer = [];
` + trackerJS + `
const prod = { id: "953", name: "camiseta", price: "5.00", quantity: "1" };
dataLayer.push({ event: "view_item", pageCategory: "Produto", idProduct: "953", nameProduct: "camiseta", priceSell: "5.00" });
dataLayer.push({ event: "gtm.dom", pageCategory: "Produto", idProduct: "953", nameProduct: "camiseta", priceSell: "5.00" });
dataLayer.push({ event: "cart", pageCategory: "Carrinho", eventAction: "calcular_frete", ecommerce: { checkout: { products: [prod] } } });
dataLayer.push({ event: "checkout", pageCategory: "EasyCheckout_Identification", ecommerce: { checkout: { actionField: { step: 1 }, products: [prod] } } });
dataLayer.push({ event: "checkout", pageCategory: "EasyCheckout_OrderConfirmation", ecommerce: { checkout: { actionField: { step: 2 } } } });
dataLayer.push({ event: "checkout", pageCategory: "EasyCheckout_OrderConfirmation", ecommerce: null });
dataLayer.push({ event: "checkout", pageCategory: "EasyCheckout_OrderConfirmation", ecommerce: { checkout: { actionField: { step: 4 } } } });
dataLayer.push({ event: "checkout", pageCategory: "EasyCheckout_OrderConfirmation", ecommerce: { checkout: { actionField: { step: 3 } } } });
dataLayer.push({ event: "checkout", pageCategory: "EasyCheckout_OrderConfirmation", email: "cli@teste.com", visitorDemographicInfo: { zipCode: "19600046" }, ecommerce: { checkout: { actionField: { step: 5 } } } });
dataLayer.push({ event: "checkout", pageCategory: "EasyCheckout_OrderConfirmation", ecommerce: { checkout: { actionField: { step: 6, option: "Pix - Vindi" } } } });
dataLayer.push({ event: "purchase", pageCategory: "EasyCheckout_OrderPlaced", ecommerce: { checkout: { actionField: { step: 6, option: "Pix - Vindi" } }, purchase: { actionField: { id: "199", revenue: 9.99 }, products: [prod] } } });
dataLayer.push({ event: "GAevent", pageCategory: "EasyCheckout_OrderPlaced", eventLabel: "copiar_codigo_barras", ecommerce: { checkout: { actionField: { step: 6, option: "Pix - Vindi" } }, purchase: { actionField: { id: "199", revenue: 9.99 }, products: [prod] } } });
dataLayer.push({ event: "pix_payment_confirmed", pageCategory: "EasyCheckout_PixPaymentConfirmation", ecommerce: { checkout: { actionField: { step: 7, option: "Pix - Vindi" } } } });
process.stdout.write(JSON.stringify(sent.filter(e => e.eventType !== "Init" && e.eventType !== "PageView")));
`
	f := filepath.Join(t.TempDir(), "flow.js")
	_ = os.WriteFile(f, []byte(harness), 0600)
	out, err := exec.Command(nodePath, f).CombinedOutput()
	if err != nil {
		t.Fatalf("node flow failed: %v\n%s", err, string(out))
	}
	var got []struct {
		EventType string  `json:"eventType"`
		EventID   string  `json:"eventId"`
		OrderID   string  `json:"order_id"`
		ContentID string  `json:"contentId"`
		Price     float64 `json:"price"`
		Email     string  `json:"email"`
	}
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatalf("unmarshal flow output: %v\nraw=%s", err, string(out))
	}
	wantTypes := []string{"ViewContent", "AddToCart", "InitiateCheckout", "AddShippingInfo", "AddPaymentInfo", "AddPaymentInfo", "Purchase"}
	if len(got) != len(wantTypes) {
		t.Fatalf("got %d events (%+v), want %d (%v)", len(got), got, len(wantTypes), wantTypes)
	}
	for i, wt := range wantTypes {
		if got[i].EventType != wt {
			t.Fatalf("event[%d] = %+v, want eventType=%s", i, got[i], wt)
		}
	}
	if got[3].Price != 5 || got[3].ContentID != "953" {
		t.Fatalf("AddShippingInfo did not inherit cart: %+v", got[3])
	}
	if got[4].Price != 5 || got[4].OrderID != "" || got[4].Email != "cli@teste.com" {
		t.Fatalf("step 5 AddPaymentInfo unexpected: %+v", got[4])
	}
	if got[5].EventID != "tray_pix_199" || got[5].OrderID != "199" || got[5].Price != 9.99 {
		t.Fatalf("Pix generated AddPaymentInfo unexpected: %+v", got[5])
	}
	if got[6].EventID != "199" || got[6].OrderID != "199" || got[6].Price != 9.99 || got[6].ContentID != "953" {
		t.Fatalf("pix_payment_confirmed fallback Purchase unexpected: %+v", got[6])
	}
}
