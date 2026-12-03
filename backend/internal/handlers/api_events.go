package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/redis/go-redis/v9"

	"github.com/renankeny/conversion-tracker/backend/internal/cache"
	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/geoip"
	"github.com/renankeny/conversion-tracker/backend/internal/queue"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
	"github.com/renankeny/conversion-tracker/backend/internal/util"
)

type APIEvents struct {
	apiKeys    *repo.APIKeyRepo
	pixels     *repo.PixelRepo
	users      *repo.UserRepo
	sentEvents *repo.SentEventRepo
	geo        *geoip.Lookup
	queue      *queue.Enqueuer
	urls       *util.URLMapper
	crmRepo     *repo.CRMRepo
	accessGuard *cache.AccessGuard
	rdb         *redis.Client
}

func NewAPIEvents(
	ak *repo.APIKeyRepo,
	p *repo.PixelRepo,
	u *repo.UserRepo,
	s *repo.SentEventRepo,
	g *geoip.Lookup,
	q *queue.Enqueuer,
	urls *util.URLMapper,
	crm *repo.CRMRepo,
) *APIEvents {
	return &APIEvents{
		apiKeys:    ak,
		pixels:     p,
		users:      u,
		sentEvents: s,
		geo:        g,
		queue:      q,
		urls:       urls,
		crmRepo:    crm,
	}
}

func (h *APIEvents) SetRedis(rdb *redis.Client) { h.rdb = rdb }
func (h *APIEvents) SetAccessGuard(g *cache.AccessGuard) { h.accessGuard = g }

var errAPIKeyScopeForbidden = errors.New("API key sem permissão de escrita no módulo de eventos")

func (h *APIEvents) authActiveAccount(w http.ResponseWriter, r *http.Request) (int64, bool) {
	accountID, err := h.authenticate(r)
	if err != nil {
		if errors.Is(err, errAPIKeyScopeForbidden) {
			writeError(w, http.StatusForbidden, err.Error())
			return 0, false
		}
		writeError(w, http.StatusUnauthorized, "invalid or missing API key")
		return 0, false
	}
	if h.accessGuard != nil {
		if st := h.accessGuard.GetAccountState(r.Context(), accountID); !st.Enabled {
			writeAccessSuspended(w, domain.NewAccountSuspendedInfo(accountID, st.Name, st.Reason))
			return 0, false
		}
	}
	return accountID, true
}

// SendEvent recebe um único evento via API autenticada.
// POST /api/v1/send-event
func (h *APIEvents) SendEvent(w http.ResponseWriter, r *http.Request) {
	accountID, ok := h.authActiveAccount(w, r)
	if !ok {
		return
	}

	var req apiEventRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	result, httpStatus, errMsg := h.processEvent(r.Context(), req, accountID, r)
	if errMsg != "" {
		writeError(w, httpStatus, errMsg)
		return
	}

	writeJSON(w, httpStatus, result)
}

// SendEventsBatch recebe múltiplos eventos em lote.
// POST /api/v1/send-events-batch
func (h *APIEvents) SendEventsBatch(w http.ResponseWriter, r *http.Request) {
	accountID, ok := h.authActiveAccount(w, r)
	if !ok {
		return
	}

	var req apiBatchRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	if len(req.Events) == 0 {
		writeError(w, http.StatusBadRequest, "events array cannot be empty")
		return
	}

	if len(req.Events) > 100 {
		writeError(w, http.StatusBadRequest, "maximum 100 events per batch")
		return
	}

	results := make([]map[string]any, 0, len(req.Events))
	successCount := 0
	failureCount := 0

	for i, event := range req.Events {
		result, _, errMsg := h.processEvent(r.Context(), event, accountID, r)
		eventResult := map[string]any{"index": i}

		if errMsg != "" {
			eventResult["success"] = false
			eventResult["error"] = errMsg
			failureCount++
			results = append(results, eventResult)
			continue
		}
		eventResult["success"] = true
		eventResult["event_id"] = result["event_id"]
		eventResult["queued"] = result["queued"]
		successCount++
		results = append(results, eventResult)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"total":    len(req.Events),
		"success":  successCount,
		"failures": failureCount,
		"results":  results,
	})
}

// authenticate valida a API Key (`X-API-Key` ou `Authorization: Bearer trk_...`) e retorna accountID.
func (h *APIEvents) authenticate(r *http.Request) (accountID int64, err error) {
	apiKey := strings.TrimSpace(r.Header.Get("X-API-Key"))
	if apiKey == "" {
		authHeader := strings.TrimSpace(r.Header.Get("Authorization"))
		if len(authHeader) >= 7 && strings.EqualFold(authHeader[:7], "Bearer ") {
			apiKey = strings.TrimSpace(authHeader[7:])
		}
	}
	if apiKey == "" {
		return 0, errors.New("missing X-API-Key header")
	}

	key, err := h.apiKeys.FindActiveByPlaintext(r.Context(), apiKey)
	if err != nil {
		if errors.Is(err, repo.ErrNotFound) {
			return 0, errors.New("invalid API key")
		}
		slog.Error("find api key", "err", err)
		return 0, errors.New("auth error")
	}

	if !key.IsActive() {
		return 0, errors.New("API key revoked")
	}
	if key.ReadOnly || !key.HasScope(domain.APIScopeEvents) {
		return 0, errAPIKeyScopeForbidden
	}

	_ = h.apiKeys.TouchLastUsed(r.Context(), key.ID)
	return key.AccountID, nil
}
