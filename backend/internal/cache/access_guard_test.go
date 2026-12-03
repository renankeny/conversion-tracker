package cache

import (
	"context"
	"testing"
)

func TestAccessGuardNilDefaultsToEnabled(t *testing.T) {
	var g *AccessGuard
	ctx := context.Background()

	if !g.IsAccountEnabled(ctx, 10) {
		t.Fatalf("expected nil guard to allow account")
	}
	if !g.IsUserEnabled(ctx, 42) {
		t.Fatalf("expected nil guard to allow user")
	}
	st := g.GetAccountState(ctx, 10)
	if !st.Enabled {
		t.Fatalf("expected nil guard account state enabled")
	}
}

func TestAccessGuardAccountPauseAndReactivate(t *testing.T) {
	g := NewAccessGuard(nil, nil)
	ctx := context.Background()

	g.SetAccountEnabled(ctx, 7, false, "Empresa Teste", "Fatura em atraso")
	if g.IsAccountEnabled(ctx, 7) {
		t.Fatalf("expected paused account to be blocked")
	}
	st := g.GetAccountState(ctx, 7)
	if st.Enabled || st.Name != "Empresa Teste" || st.Reason != "Fatura em atraso" {
		t.Fatalf("unexpected paused account state: %+v", st)
	}

	g.SetAccountEnabled(ctx, 7, true, "Empresa Teste", "")
	if !g.IsAccountEnabled(ctx, 7) {
		t.Fatalf("expected reactivated account to be allowed")
	}
	st = g.GetAccountState(ctx, 7)
	if !st.Enabled || st.Reason != "" {
		t.Fatalf("unexpected reactivated account state: %+v", st)
	}
}

func TestAccessGuardUserPauseAndInvalidate(t *testing.T) {
	g := NewAccessGuard(nil, nil)
	ctx := context.Background()

	g.SetUserEnabled(ctx, 99, false, "Joao", "Inadimplente")
	if g.IsUserEnabled(ctx, 99) {
		t.Fatalf("expected paused user to be blocked")
	}
	st := g.GetUserState(ctx, 99)
	if st.Enabled || st.Reason != "Inadimplente" {
		t.Fatalf("unexpected paused user state: %+v", st)
	}

	g.InvalidateUser(99)
	if !g.IsUserEnabled(ctx, 99) {
		t.Fatalf("expected invalidated user without pool to fall back to enabled")
	}

	g.SetAccountEnabled(ctx, 12, false, "Cliente X", "Suspenso")
	g.InvalidateAccount(12)
	if !g.IsAccountEnabled(ctx, 12) {
		t.Fatalf("expected invalidated account without pool to fall back to enabled")
	}
}
