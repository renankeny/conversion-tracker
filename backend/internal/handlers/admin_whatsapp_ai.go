package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"

	"github.com/redis/go-redis/v9"

	"github.com/renankeny/conversion-tracker/backend/internal/auth"
	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
	"github.com/renankeny/conversion-tracker/backend/internal/whatsappai"
)

type AdminWhatsAppAI struct {
	ai       *repo.WhatsAppAIRepo
	users    *repo.AdminUserRepo
	analyzer *whatsappai.Analyzer
	rdb      *redis.Client
}

func NewAdminWhatsAppAI(
	ai *repo.WhatsAppAIRepo,
	users *repo.AdminUserRepo,
	analyzer *whatsappai.Analyzer,
	rdb *redis.Client,
) *AdminWhatsAppAI {
	return &AdminWhatsAppAI{ai: ai, users: users, analyzer: analyzer, rdb: rdb}
}

func (h *AdminWhatsAppAI) GetSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	accID := TenantFromContext(ctx).EffectiveAccountID(0)
	var userID int64
	if claims, ok := auth.ClaimsFrom(ctx); ok {
		userID = claims.UserID
	}

	s, err := h.ai.GetSettings(ctx, accID)
	if err != nil {
		slog.Error("get whatsapp ai settings failed", "err", err, "account_id", accID)
		writeError(w, http.StatusInternalServerError, "erro ao carregar configurações da IA")
		return
	}
	s.HasOpenAIKey = h.ai.ResolveOpenAIKey(ctx, accID, userID) != ""
	s.DefaultPrompt = whatsappai.DefaultBasePrompt
	if strings.TrimSpace(s.BasePrompt) == "" {
		s.BasePrompt = whatsappai.DefaultBasePrompt
	}
	writeJSON(w, http.StatusOK, s)
}

type updateAISettingsInput struct {
	Enabled          bool                   `json:"enabled"`
	Model            string                 `json:"model"`
	IntervalMinutes  *int                   `json:"interval_minutes"`
	DebounceMinutes  *int                   `json:"debounce_minutes"`
	QualifiedStageID *int64                 `json:"qualified_stage_id"`
	SaleStageID      *int64                 `json:"sale_stage_id"`
	BasePrompt       string                 `json:"base_prompt"`
	LearnedRules     []domain.AILearnedRule `json:"learned_rules"`
}

func (h *AdminWhatsAppAI) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	accID := TenantFromContext(ctx).EffectiveAccountID(0)
	var userID int64
	if claims, ok := auth.ClaimsFrom(ctx); ok {
		if claims.Role == "employee" {
			writeError(w, http.StatusForbidden, "apenas administradores podem alterar configurações da IA")
			return
		}
		userID = claims.UserID
	}

	var in updateAISettingsInput
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "json inválido")
		return
	}

	existing, err := h.ai.GetSettings(ctx, accID)
	if err != nil {
		slog.Error("load existing whatsapp ai settings failed", "err", err, "account_id", accID)
		writeError(w, http.StatusInternalServerError, "erro ao carregar configurações da IA")
		return
	}

	if in.IntervalMinutes != nil || in.DebounceMinutes != nil {
		nextInterval := existing.IntervalMinutes
		if in.IntervalMinutes != nil {
			nextInterval = *in.IntervalMinutes
		}
		nextDebounce := existing.DebounceMinutes
		if in.DebounceMinutes != nil {
			nextDebounce = *in.DebounceMinutes
		}
		if _, gerr := h.ai.UpsertGlobalConfig(ctx, nextInterval, nextDebounce); gerr != nil {
			slog.Error("upsert whatsapp ai global config failed", "err", gerr, "account_id", accID)
			writeError(w, http.StatusInternalServerError, "erro ao salvar frequência global da IA")
			return
		}
	}

	rules := existing.LearnedRules
	if in.LearnedRules != nil {
		rules = in.LearnedRules
	}

	var qualID, saleID *int64
	if in.QualifiedStageID != nil && *in.QualifiedStageID > 0 {
		qualID = in.QualifiedStageID
	}
	if in.SaleStageID != nil && *in.SaleStageID > 0 {
		saleID = in.SaleStageID
	}

	promptVal := strings.TrimSpace(in.BasePrompt)
	if promptVal == strings.TrimSpace(whatsappai.DefaultBasePrompt) {
		promptVal = ""
	}

	next := &domain.AccountAISettings{
		AccountID:        accID,
		Enabled:          in.Enabled,
		Model:            in.Model,
		QualifiedStageID: qualID,
		SaleStageID:      saleID,
		BasePrompt:       promptVal,
		LearnedRules:     rules,
	}
	if err := h.ai.UpsertSettings(ctx, next); err != nil {
		slog.Error("upsert whatsapp ai settings failed", "err", err, "account_id", accID)
		writeError(w, http.StatusInternalServerError, "erro ao salvar configurações da IA")
		return
	}

	saved, _ := h.ai.GetSettings(ctx, accID)
	saved.HasOpenAIKey = h.ai.ResolveOpenAIKey(ctx, accID, userID) != ""
	saved.DefaultPrompt = whatsappai.DefaultBasePrompt
	if strings.TrimSpace(saved.BasePrompt) == "" {
		saved.BasePrompt = whatsappai.DefaultBasePrompt
	}
	writeJSON(w, http.StatusOK, saved)
}

func (h *AdminWhatsAppAI) RunNow(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	accID := TenantFromContext(ctx).EffectiveAccountID(0)
	var userID int64
	if claims, ok := auth.ClaimsFrom(ctx); ok {
		if claims.Role == "employee" {
			writeError(w, http.StatusForbidden, "permissão insuficiente")
			return
		}
		userID = claims.UserID
	}
	if h.analyzer == nil {
		writeError(w, http.StatusServiceUnavailable, "analisador indisponível")
		return
	}
	sum, err := h.analyzer.AnalyzeAccount(ctx, accID, userID, true)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, sum)
}
