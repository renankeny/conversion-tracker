package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strconv"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/renankeny/conversion-tracker/backend/internal/auth"
	"github.com/renankeny/conversion-tracker/backend/internal/cache"
	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
	"github.com/renankeny/conversion-tracker/backend/internal/wshub"
)

type contestAIEventInput struct {
	Reason      string `json:"reason"`
	AddToPrompt *bool  `json:"add_to_prompt"`
}

func (h *AdminWhatsAppAI) ContestEvent(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	accID := TenantFromContext(ctx).EffectiveAccountID(0)
	eventID, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil || eventID <= 0 {
		writeError(w, http.StatusBadRequest, "id inválido")
		return
	}

	var userID int64
	authorEmail := ""
	if claims, ok := auth.ClaimsFrom(ctx); ok {
		userID = claims.UserID
		if u, uerr := h.users.FindByID(ctx, userID); uerr == nil && u != nil {
			authorEmail = u.Email
		}
	}

	var in contestAIEventInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "json inválido")
		return
	}
	reason := strings.TrimSpace(in.Reason)
	if reason == "" {
		writeError(w, http.StatusBadRequest, "informe o motivo da contestação")
		return
	}
	addRule := true
	if in.AddToPrompt != nil {
		addRule = *in.AddToPrompt
	}

	ev, err := h.ai.ContestAIEvent(ctx, accID, eventID, userID, reason, addRule, authorEmail)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			writeError(w, http.StatusNotFound, "evento de IA não encontrado ou já contestado")
			return
		}
		slog.Error("contest whatsapp ai event failed", "err", err, "account_id", accID, "event_id", eventID)
		writeError(w, http.StatusInternalServerError, "erro ao contestar evento de IA")
		return
	}

	if ev.DispatchedEventID != "" {
		h.ai.RevokeDispatchedAIEvent(ctx, accID, ev.DispatchedEventID)
	}
	if ev.EventType == domain.AIEventQualified {
		_ = h.ai.SetChatAIQualified(ctx, ev.ChatID, false)
	}
	crmReverted := false
	if ev.CRMLeadID != nil && *ev.CRMLeadID > 0 {
		crmReverted = h.ai.RevertCRMLeadStage(ctx, accID, *ev.CRMLeadID, ev.CRMNewStageID, ev.CRMPrevStageID, ev.CRMPrevValue)
	}

	if h.rdb != nil {
		cache.BumpDashboardVersion(ctx, h.rdb, accID)
		if ev.DispatchedEventID != "" {
			wshub.PublishCustom(ctx, h.rdb, accID, "events_updated", map[string]any{
				"action":   "contested",
				"event_id": ev.DispatchedEventID,
			})
		}
		wshub.PublishCustom(ctx, h.rdb, accID, "whatsapp_ai_event", map[string]any{
			"chat_id":         ev.ChatID,
			"crm_lead_id":     ev.CRMLeadID,
			"tracked_user_id": ev.TrackedUserID,
			"ai_event":        ev,
		})
		if crmReverted {
			wshub.PublishCustom(ctx, h.rdb, accID, "crm_updated", map[string]any{
				"action":  "whatsapp_ai_contested",
				"lead_id": ev.CRMLeadID,
			})
		}
	}
	writeJSON(w, http.StatusOK, ev)
}
