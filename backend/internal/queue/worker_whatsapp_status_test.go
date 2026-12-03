package queue

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

func TestEvolutionTransientDisconnectAndSyntheticLoggedOutStayOpen(t *testing.T) {
	ctx := context.Background()
	clearPendingWhatsAppDisconnect(ctx, nil, 42)
	defer clearPendingWhatsAppDisconnect(ctx, nil, 42)

	enqueued := 0
	var capturedDelay time.Duration
	enq := &Enqueuer{
		discCheckHook: func(_ context.Context, in WhatsAppVerifyDisconnectPayload, delay time.Duration) error {
			enqueued++
			capturedDelay = delay
			if in.InstanceID != 42 || in.Event != "Disconnected" {
				t.Fatalf("unexpected payload: %+v", in)
			}
			return nil
		},
	}

	inst := &domain.WhatsAppInstance{
		ID:               42,
		AccountID:        7,
		ConnectionStatus: "OPEN",
		OwnerJID:         "5511999999999@s.whatsapp.net",
		ProfileName:      "Comercial",
		ProfilePicURL:    "https://cdn.example/pic.jpg",
		Enabled:          true,
	}
	deps := Deps{Enqueuer: enq}

	if !HandleWhatsAppLifecycleEvent(ctx, deps, inst, "Disconnected", json.RawMessage(`{}`)) {
		t.Fatal("expected Disconnected event to be handled")
	}
	if inst.ConnectionStatus != "OPEN" || enqueued != 1 || capturedDelay != whatsappDisconnectGracePeriod {
		t.Fatalf("expected 1 delayed check (%s) keeping OPEN, got status=%s count=%d delay=%s", whatsappDisconnectGracePeriod, inst.ConnectionStatus, enqueued, capturedDelay)
	}

	// Reproduz sequência real da Evolution Go: ReconnectClient fecha killChan e dispara LoggedOut sintético 1s depois.
	HandleWhatsAppLifecycleEvent(ctx, deps, inst, "LoggedOut", json.RawMessage(`{"reason":"Logged out"}`))
	if inst.ConnectionStatus != "OPEN" {
		t.Fatalf("expected synthetic LoggedOut during ReconnectClient to stay OPEN, got %s", inst.ConnectionStatus)
	}
	if enqueued != 1 {
		t.Fatalf("expected synthetic LoggedOut to reuse pending disconnect check, got %d", enqueued)
	}

	// Evento Connected limpa o marcador pendente sem alterar o estado OPEN.
	HandleWhatsAppLifecycleEvent(ctx, deps, inst, "Connected", json.RawMessage(`{"jid":"5511999999999@s.whatsapp.net"}`))
	if hasPendingWhatsAppDisconnect(ctx, nil, 42) || inst.ConnectionStatus != "OPEN" {
		t.Fatalf("expected Connected to clear pending marker and remain OPEN, got status=%s", inst.ConnectionStatus)
	}

	// LoggedOut isolado também entra na janela de confirmação em vez de derrubar imediatamente.
	enqSolo := &Enqueuer{
		discCheckHook: func(_ context.Context, in WhatsAppVerifyDisconnectPayload, delay time.Duration) error {
			enqueued++
			if in.Event != "LoggedOut" || delay != whatsappDisconnectGracePeriod {
				t.Fatalf("unexpected solo LoggedOut payload: %+v delay=%s", in, delay)
			}
			return nil
		},
	}
	HandleWhatsAppLifecycleEvent(ctx, Deps{Enqueuer: enqSolo}, inst, "LoggedOut", json.RawMessage(`{"reason":"Logged out"}`))
	if inst.ConnectionStatus != "OPEN" || enqueued != 2 || !hasPendingWhatsAppDisconnect(ctx, nil, 42) {
		t.Fatalf("expected solo LoggedOut to schedule delayed check keeping OPEN, got status=%s count=%d", inst.ConnectionStatus, enqueued)
	}
}

func TestEvolutionPermanentDisconnectsApplyImmediately(t *testing.T) {
	ctx := context.Background()
	enq := &Enqueuer{
		discCheckHook: func(_ context.Context, _ WhatsAppVerifyDisconnectPayload, _ time.Duration) error {
			t.Fatal("permanent disconnect must not schedule delayed check")
			return nil
		},
	}
	deps := Deps{Enqueuer: enq}

	instAuthFail := &domain.WhatsAppInstance{ID: 51, AccountID: 1, ConnectionStatus: "OPEN", Enabled: true}
	HandleWhatsAppLifecycleEvent(ctx, deps, instAuthFail, "ConnectFailure", json.RawMessage(`{"reason":"401"}`))
	if instAuthFail.ConnectionStatus != "CLOSED" {
		t.Fatalf("expected ConnectFailure 401 -> CLOSED, got %s", instAuthFail.ConnectionStatus)
	}

	instBan := &domain.WhatsAppInstance{ID: 52, AccountID: 1, ConnectionStatus: "OPEN", Enabled: true}
	HandleWhatsAppLifecycleEvent(ctx, deps, instBan, "TemporaryBan", json.RawMessage(`{}`))
	if instBan.ConnectionStatus != "DISCONNECTED" {
		t.Fatalf("expected TemporaryBan -> DISCONNECTED, got %s", instBan.ConnectionStatus)
	}
}

func TestPendingDisconnectTokenRejectsStaleVerifyTask(t *testing.T) {
	ctx := context.Background()
	clearPendingWhatsAppDisconnect(ctx, nil, 77)
	defer clearPendingWhatsAppDisconnect(ctx, nil, 77)

	if !markPendingWhatsAppDisconnect(ctx, nil, 77, 1001) {
		t.Fatal("expected first pending marker to succeed")
	}
	clearPendingWhatsAppDisconnect(ctx, nil, 77)
	if !markPendingWhatsAppDisconnect(ctx, nil, 77, 2002) {
		t.Fatal("expected second cycle pending marker to succeed")
	}
	if matchesPendingWhatsAppDisconnect(ctx, nil, 77, 1001) {
		t.Fatal("expected stale task token 1001 not to match active cycle 2002")
	}
	if !matchesPendingWhatsAppDisconnect(ctx, nil, 77, 2002) {
		t.Fatal("expected current task token 2002 to match")
	}
}

func TestVerifyAndConfirmEvolutionDisconnectLiveProbe(t *testing.T) {
	prevWait := evolutionVerifyRetryWait
	evolutionVerifyRetryWait = 5 * time.Millisecond
	defer func() { evolutionVerifyRetryWait = prevWait }()

	ctx := context.Background()
	online := true
	disconnectReason := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/instance/status":
			if online {
				_, _ = w.Write([]byte(`{"data":{"connected":true,"loggedIn":true,"myJid":"5511999999999@s.whatsapp.net","name":"Vendas"}}`))
			} else {
				_, _ = w.Write([]byte(`{"data":{"connected":false,"loggedIn":false}}`))
			}
		case "/instance/info/uuid-1":
			_, _ = w.Write([]byte(`{"data":{"id":"uuid-1","jid":"5511999999999@s.whatsapp.net","connected":false,"disconnect_reason":"` + disconnectReason + `"}}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	inst := &domain.WhatsAppInstance{
		ID: 99, AccountID: 1, EvolutionUUID: "uuid-1", InstanceToken: "tok_test",
		ServerURL: srv.URL, ServerAPIKey: "adm_test", ConnectionStatus: "OPEN",
		OwnerJID: "5511999999999@s.whatsapp.net", Enabled: true,
	}
	defer clearPendingWhatsAppDisconnect(ctx, nil, inst.ID)

	markPendingWhatsAppDisconnect(ctx, nil, inst.ID, 10)
	if err := verifyAndConfirmEvolutionDisconnect(ctx, Deps{}, inst, "Disconnected", 10, true); err != nil {
		t.Fatalf("unexpected error when recovered: %v", err)
	}
	if inst.ConnectionStatus != "OPEN" || hasPendingWhatsAppDisconnect(ctx, nil, inst.ID) {
		t.Fatalf("expected recovered instance to remain OPEN, got status=%s", inst.ConnectionStatus)
	}

	// Enquanto a Evolution Go sinaliza Reconnecting, adia confirmação retornando erro retentável.
	online = false
	disconnectReason = "Reconnecting"
	markPendingWhatsAppDisconnect(ctx, nil, inst.ID, 20)
	if err := verifyAndConfirmEvolutionDisconnect(ctx, Deps{}, inst, "LoggedOut", 20, false); err == nil {
		t.Fatal("expected retryable error while Evolution Go reports Reconnecting")
	}
	if inst.ConnectionStatus != "OPEN" {
		t.Fatalf("expected status to remain OPEN while reconnecting, got %s", inst.ConnectionStatus)
	}

	// Token obsoleto (ex.: Connected chegou durante o probe) aborta confirmação.
	disconnectReason = ""
	if err := verifyAndConfirmEvolutionDisconnect(ctx, Deps{}, inst, "Disconnected", 999, true); err != nil {
		t.Fatalf("unexpected error on stale token: %v", err)
	}
	if inst.ConnectionStatus != "OPEN" {
		t.Fatalf("expected stale token to abort confirmation, got %s", inst.ConnectionStatus)
	}

	// Queda real com sessão pareada intacta -> DISCONNECTED.
	if err := verifyAndConfirmEvolutionDisconnect(ctx, Deps{}, inst, "Disconnected", 20, true); err != nil {
		t.Fatalf("unexpected error when offline: %v", err)
	}
	if inst.ConnectionStatus != "DISCONNECTED" {
		t.Fatalf("expected offline paired instance -> DISCONNECTED, got %s", inst.ConnectionStatus)
	}

	// Logout definitivo (401 / LoggedOut real mesmo com JID persistido na Evolution Go) -> CLOSED.
	inst.ConnectionStatus = "OPEN"
	disconnectReason = "401"
	markPendingWhatsAppDisconnect(ctx, nil, inst.ID, 30)
	if err := verifyAndConfirmEvolutionDisconnect(ctx, Deps{}, inst, "LoggedOut", 30, true); err != nil {
		t.Fatalf("unexpected error on real logout: %v", err)
	}
	if inst.ConnectionStatus != "CLOSED" {
		t.Fatalf("expected confirmed real logout -> CLOSED, got %s", inst.ConnectionStatus)
	}
}
