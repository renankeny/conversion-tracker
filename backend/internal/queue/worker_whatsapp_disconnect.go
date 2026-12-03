package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/hibiken/asynq"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/evolution"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
	"github.com/renankeny/conversion-tracker/backend/internal/wshub"
)

// isPermanentConnectFailure distingue logout/banimento definitivo de falhas transitórias de socket.
func isPermanentConnectFailure(raw json.RawMessage) (permanent bool, loggedOut bool) {
	if len(raw) == 0 {
		return false, false
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return false, false
	}
	var rawReason string
	for _, k := range []string{"reason", "Reason", "code", "status"} {
		if v, ok := payload[k]; ok && v != nil {
			rawReason = strings.ToLower(strings.TrimSpace(fmt.Sprintf("%v", v)))
			if rawReason != "" {
				break
			}
		}
	}
	switch {
	case rawReason == "401" || strings.Contains(rawReason, "loggedout") || strings.Contains(rawReason, "logged_out") || strings.Contains(rawReason, "maindevicegone"):
		return true, true
	case rawReason == "403" || rawReason == "406" || strings.Contains(rawReason, "banned") || strings.Contains(rawReason, "forbidden") || strings.Contains(rawReason, "outdated"):
		return true, false
	default:
		return false, false
	}
}

func applyConfirmedWhatsAppDisconnect(ctx context.Context, deps Deps, inst *domain.WhatsAppInstance, event string, resetSession bool) {
	clearPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID)
	wasOpen := strings.EqualFold(inst.ConnectionStatus, "OPEN")
	status := "DISCONNECTED"
	if resetSession {
		status = "CLOSED"
	}
	if deps.WhatsApp != nil {
		if resetSession {
			_ = deps.WhatsApp.ResetInstanceSession(ctx, inst.ID, status)
		} else {
			_ = deps.WhatsApp.UpdateInstanceStatus(ctx, inst.ID, status)
		}
	}
	inst.ConnectionStatus = status
	wshub.PublishCustom(ctx, deps.Redis, inst.AccountID, "whatsapp_status", map[string]any{
		"instance_id": inst.ID,
		"status":      status,
		"event":       event,
	})
	if wasOpen {
		notifyWhatsAppStateChange(deps, inst, false)
	}
}

// handleEvolutionDisconnectSignal aplica janela de confirmação em quedas da Evolution Go.
// Nota: a Evolution Go emite evento sintético "LoggedOut" (reason: "Logged out") durante
// toda reconexão interna (ReconnectClient / killChan), por isso LoggedOut também passa pela
// janela de confirmação ao vivo antes de marcar a instância como desconectada.
func handleEvolutionDisconnectSignal(ctx context.Context, deps Deps, inst *domain.WhatsAppInstance, event string, raw json.RawMessage) {
	switch event {
	case "TemporaryBan":
		applyConfirmedWhatsAppDisconnect(ctx, deps, inst, event, false)
		return
	case "ConnectFailure":
		if perm, loggedOut := isPermanentConnectFailure(raw); perm {
			applyConfirmedWhatsAppDisconnect(ctx, deps, inst, event, loggedOut)
			return
		}
	}

	if strings.EqualFold(inst.ConnectionStatus, "CLOSED") || strings.EqualFold(inst.ConnectionStatus, "DISCONNECTED") {
		return
	}

	pendingToken := time.Now().UnixNano()
	if deps.Enqueuer != nil {
		if !markPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID, pendingToken) {
			return
		}
		err := deps.Enqueuer.EnqueueWhatsAppDisconnectCheck(ctx, WhatsAppVerifyDisconnectPayload{
			AccountID:       inst.AccountID,
			InstanceID:      inst.ID,
			Event:           event,
			TriggeredAtUnix: pendingToken,
		}, whatsappDisconnectGracePeriod)
		if err == nil {
			slog.Debug("whatsapp disconnect queued for confirmation", "instance_id", inst.ID, "event", event)
			return
		}
		clearPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID)
		slog.Warn("whatsapp disconnect check enqueue failed, probing inline", "instance_id", inst.ID, "err", err)
	}

	_ = verifyAndConfirmEvolutionDisconnect(ctx, deps, inst, event, 0, true)
}

func makeWhatsAppVerifyDisconnectHandler(deps Deps) func(context.Context, *asynq.Task) error {
	return func(ctx context.Context, t *asynq.Task) error {
		var payload WhatsAppVerifyDisconnectPayload
		if err := json.Unmarshal(t.Payload(), &payload); err != nil {
			return fmt.Errorf("unmarshal whatsapp verify disconnect: %w", err)
		}
		if !matchesPendingWhatsAppDisconnect(ctx, deps.Redis, payload.InstanceID, payload.TriggeredAtUnix) {
			return nil
		}
		if deps.WhatsApp == nil {
			clearPendingWhatsAppDisconnect(ctx, deps.Redis, payload.InstanceID)
			return nil
		}
		inst, err := deps.WhatsApp.GetInstanceByIDUnscoped(ctx, payload.InstanceID)
		if err != nil {
			return fmt.Errorf("load whatsapp instance %d: %w", payload.InstanceID, err)
		}
		if inst == nil || !inst.Enabled || strings.EqualFold(inst.ConnectionStatus, "CLOSED") || strings.EqualFold(inst.ConnectionStatus, "DISCONNECTED") {
			clearPendingWhatsAppDisconnect(ctx, deps.Redis, payload.InstanceID)
			return nil
		}
		retryCount, _ := asynq.GetRetryCount(ctx)
		maxRetry, hasMax := asynq.GetMaxRetry(ctx)
		allowRetry := !hasMax || retryCount < maxRetry
		if inst.IsWAHA() {
			return verifyAndConfirmWAHADisconnect(ctx, deps, inst, payload.Event, payload.TriggeredAtUnix, !allowRetry)
		}
		return verifyAndConfirmEvolutionDisconnect(ctx, deps, inst, payload.Event, payload.TriggeredAtUnix, !allowRetry)
	}
}

func isEvolutionProbeConnected(st *evolution.StatusData, info *evolution.InstanceInfo) bool {
	if st == nil || !st.Connected {
		return false
	}
	return st.LoggedIn || (info != nil && info.Connected)
}

func verifyAndConfirmEvolutionDisconnect(ctx context.Context, deps Deps, inst *domain.WhatsAppInstance, event string, pendingToken int64, confirmOnNetErr bool) error {
	if inst.ServerURL == "" || inst.InstanceToken == "" {
		if pendingToken > 0 && !matchesPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID, pendingToken) {
			return nil
		}
		applyConfirmedWhatsAppDisconnect(ctx, deps, inst, event, false)
		return nil
	}
	cli := evolution.NewClient(inst.ServerURL, inst.ServerAPIKey)
	st, err := cli.GetStatus(ctx, inst.InstanceToken)
	if err != nil {
		if !confirmOnNetErr {
			return fmt.Errorf("probe evolution status %d: %w", inst.ID, err)
		}
		if pendingToken > 0 && !matchesPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID, pendingToken) {
			return nil
		}
		applyConfirmedWhatsAppDisconnect(ctx, deps, inst, event, false)
		return nil
	}
	target := util.FirstNonEmpty(inst.EvolutionUUID, inst.InstanceName)
	info, _ := cli.GetInfo(ctx, target)

	if !isEvolutionProbeConnected(st, info) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(evolutionVerifyRetryWait):
		}
		if st2, err2 := cli.GetStatus(ctx, inst.InstanceToken); err2 == nil && st2 != nil {
			st = st2
		}
		if info2, err2 := cli.GetInfo(ctx, target); err2 == nil && info2 != nil {
			info = info2
		}
	}

	if isEvolutionProbeConnected(st, info) {
		clearPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID)
		ownerBare := util.FirstNonEmpty(NormalizeBareJID(st.MyJID), inst.OwnerJID)
		profName := util.FirstNonEmpty(strings.TrimSpace(st.Name), inst.ProfileName)
		if deps.WhatsApp != nil {
			_ = deps.WhatsApp.UpdateInstanceOwnerAndProfile(ctx, inst.ID, "OPEN", ownerBare, profName, inst.ProfilePicURL)
		}
		return nil
	}

	if info != nil && info.IsReconnecting() && !confirmOnNetErr {
		return fmt.Errorf("evolution instance %d reconnecting, deferring confirmation", inst.ID)
	}
	if pendingToken > 0 && !matchesPendingWhatsAppDisconnect(ctx, deps.Redis, inst.ID, pendingToken) {
		return nil
	}

	infoHasJID := info != nil && strings.TrimSpace(info.JID) != ""
	permReason := info != nil && evolution.IsPermanentDisconnectReason(info.DisconnectReason)
	resetSession := info != nil && !st.LoggedIn && ((permReason) || (!infoHasJID && strings.TrimSpace(info.Qrcode) == ""))
	applyConfirmedWhatsAppDisconnect(ctx, deps, inst, event, resetSession)
	return nil
}
