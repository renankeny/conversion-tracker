package httpserver

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/renankeny/conversion-tracker/backend/internal/auth"
	"github.com/renankeny/conversion-tracker/backend/internal/cache"
)

type accessSuspendedEnvelope struct {
	Code            string `json:"code"`
	Error           string `json:"error"`
	AccessSuspended struct {
		Active      bool   `json:"active"`
		Scope       string `json:"scope"`
		AccountID   int64  `json:"account_id"`
		AccountName string `json:"account_name"`
		Reason      string `json:"reason"`
		Title       string `json:"title"`
	} `json:"access_suspended"`
}

func runAccessMiddleware(t *testing.T, g *cache.AccessGuard, method, path string, claims *auth.Claims, accountHeader string) *httptest.ResponseRecorder {
	t.Helper()
	mw := AccessSuspensionMiddleware(g)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	req := httptest.NewRequest(method, path, nil)
	if accountHeader != "" {
		req.Header.Set("X-Account-ID", accountHeader)
	}
	req = req.WithContext(auth.WithClaims(req.Context(), claims))
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestAccessSuspensionMiddlewareUserPaused(t *testing.T) {
	g := cache.NewAccessGuard(nil, nil)
	g.SetUserEnabled(context.Background(), 55, false, "Joao", "Mensalidade atrasada")

	claims := &auth.Claims{UserID: 55, Role: "admin", AccountID: 2}
	rec := runAccessMiddleware(t, g, http.MethodGet, "/api/v1/admin/pixels", claims, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for paused user, got %d", rec.Code)
	}

	var body accessSuspendedEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Code != "USER_PAUSED" || !body.AccessSuspended.Active || body.AccessSuspended.Scope != "user" {
		t.Fatalf("unexpected suspended body: %+v", body)
	}
	if body.AccessSuspended.Reason != "Mensalidade atrasada" {
		t.Fatalf("expected reason to propagate, got %q", body.AccessSuspended.Reason)
	}

	logoutRec := runAccessMiddleware(t, g, http.MethodPost, "/api/v1/admin/logout", claims, "")
	if logoutRec.Code != http.StatusOK {
		t.Fatalf("expected paused user to still be able to logout, got %d", logoutRec.Code)
	}
}

func TestAccessSuspensionMiddlewareAccountPaused(t *testing.T) {
	g := cache.NewAccessGuard(nil, nil)
	g.SetAccountEnabled(context.Background(), 5, false, "Agencia XYZ", "Fatura pendente")

	empClaims := &auth.Claims{UserID: 20, Role: "employee", AccountID: 5}
	rec := runAccessMiddleware(t, g, http.MethodGet, "/api/v1/admin/pixels", empClaims, "")
	if rec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for employee in paused account, got %d", rec.Code)
	}
	var body accessSuspendedEnvelope
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode response: %v", err)
	}
	if body.Code != "ACCOUNT_PAUSED" || body.AccessSuspended.AccountID != 5 || body.AccessSuspended.AccountName != "Agencia XYZ" {
		t.Fatalf("unexpected account suspended body: %+v", body)
	}

	apiKeyClaims := &auth.Claims{TokenType: auth.TokenTypeAPIKey, AccountID: 5}
	apiRec := runAccessMiddleware(t, g, http.MethodGet, "/api/v1/mcp", apiKeyClaims, "")
	if apiRec.Code != http.StatusForbidden {
		t.Fatalf("expected 403 for API key of paused account, got %d", apiRec.Code)
	}

	ownerClaims := &auth.Claims{UserID: 1, Role: "superadmin", AccountID: 1}
	ownerRec := runAccessMiddleware(t, g, http.MethodGet, "/api/v1/admin/pixels", ownerClaims, "5")
	if ownerRec.Code != http.StatusOK {
		t.Fatalf("expected owner to bypass paused account check, got %d", ownerRec.Code)
	}
}

func TestAccessSuspensionMiddlewareManagerAndEmployeeExemptions(t *testing.T) {
	g := cache.NewAccessGuard(nil, nil)
	g.SetAccountEnabled(context.Background(), 8, false, "Cliente 8", "")

	mgrClaims := &auth.Claims{UserID: 10, Role: "manager", AccountID: 8}
	if rec := runAccessMiddleware(t, g, http.MethodPost, "/api/v1/admin/accounts/8/status", mgrClaims, "8"); rec.Code != http.StatusOK {
		t.Fatalf("expected manager to be able to reactivate account, got %d", rec.Code)
	}
	if rec := runAccessMiddleware(t, g, http.MethodGet, "/api/v1/admin/me", mgrClaims, "8"); rec.Code != http.StatusOK {
		t.Fatalf("expected manager to access /admin/me, got %d", rec.Code)
	}
	if rec := runAccessMiddleware(t, g, http.MethodGet, "/api/v1/admin/pixels", mgrClaims, "8"); rec.Code != http.StatusForbidden {
		t.Fatalf("expected manager to be blocked from operational routes on paused account, got %d", rec.Code)
	}

	empClaims := &auth.Claims{UserID: 22, Role: "employee", AccountID: 8}
	if rec := runAccessMiddleware(t, g, http.MethodGet, "/api/v1/admin/accounts", empClaims, "8"); rec.Code != http.StatusOK {
		t.Fatalf("expected employee to list available accounts, got %d", rec.Code)
	}
	if rec := runAccessMiddleware(t, g, http.MethodPost, "/api/v1/admin/accounts/8/status", empClaims, "8"); rec.Code != http.StatusForbidden {
		t.Fatalf("expected employee to be blocked from mutating paused account, got %d", rec.Code)
	}
}
