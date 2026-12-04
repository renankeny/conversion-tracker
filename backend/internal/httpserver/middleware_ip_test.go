package httpserver

import (
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestTrustedRealIP_CloudflareAndAntiSpoofing(t *testing.T) {
	var seenIP string
	mw := TrustedRealIP(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenIP = r.RemoteAddr
		w.WriteHeader(http.StatusOK)
	}))

	// 1. Visitante -> Cloudflare Edge (172.68.10.5) -> Nginx Docker (172.18.0.2) -> API Go (sem CF-Connecting-IP)
	req := httptest.NewRequest(http.MethodPost, "/api/v1/events", nil)
	req.RemoteAddr = "172.18.0.2:44321"
	req.Header.Set("X-Forwarded-For", "189.40.10.20, 172.68.10.5")
	mw.ServeHTTP(httptest.NewRecorder(), req)
	if seenIP != "189.40.10.20" {
		t.Fatalf("cloudflare XFF hop: got %q, want 189.40.10.20", seenIP)
	}

	// 2. Conexão direta no Nginx sem passar pela Cloudflare com CF-Connecting-IP forjado pelo atacante
	reqSpoof := httptest.NewRequest(http.MethodPost, "/api/v1/events", nil)
	reqSpoof.RemoteAddr = "172.18.0.2:44322"
	reqSpoof.Header.Set("CF-Connecting-IP", "8.8.8.8")
	reqSpoof.Header.Set("X-Forwarded-For", "200.150.10.25")
	mw.ServeHTTP(httptest.NewRecorder(), reqSpoof)
	if seenIP != "200.150.10.25" {
		t.Fatalf("spoofed CF-Connecting-IP must be ignored when XFF rightmost hop is non-Cloudflare: got %q, want 200.150.10.25", seenIP)
	}

	// 3. Conexão legítima pela Cloudflare com CF-Connecting-IP + XFF contendo edge Cloudflare
	reqCF := httptest.NewRequest(http.MethodPost, "/api/v1/events", nil)
	reqCF.RemoteAddr = "172.18.0.2:44323"
	reqCF.Header.Set("CF-Connecting-IP", "177.22.33.44")
	reqCF.Header.Set("X-Forwarded-For", "177.22.33.44, 104.16.12.34")
	mw.ServeHTTP(httptest.NewRecorder(), reqCF)
	if seenIP != "177.22.33.44" {
		t.Fatalf("legit Cloudflare request: got %q, want 177.22.33.44", seenIP)
	}

	// 4. Conexão TCP externa direta tentando forjar X-Forwarded-For
	reqDirect := httptest.NewRequest(http.MethodPost, "/api/v1/events", nil)
	reqDirect.RemoteAddr = "200.150.10.25:51234"
	reqDirect.Header.Set("X-Forwarded-For", "1.1.1.1")
	mw.ServeHTTP(httptest.NewRecorder(), reqDirect)
	if seenIP != "200.150.10.25:51234" {
		t.Fatalf("untrusted direct TCP must preserve RemoteAddr, got %q", seenIP)
	}
}
