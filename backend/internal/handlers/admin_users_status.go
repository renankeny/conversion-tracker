package handlers

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"
	"github.com/redis/go-redis/v9"

	"github.com/renankeny/conversion-tracker/backend/internal/auth"
	"github.com/renankeny/conversion-tracker/backend/internal/cache"
	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/wshub"
)

func (h *AdminUsers) SetAccessDeps(g *cache.AccessGuard, rdb *redis.Client) {
	h.accessGuard = g
	h.rdb = rdb
}

// SetStatus pausa ou reativa imediatamente o acesso de um usuário ao painel.
func (h *AdminUsers) SetStatus(w http.ResponseWriter, r *http.Request) {
	id, err := strconv.ParseInt(chi.URLParam(r, "id"), 10, 64)
	if err != nil {
		writeError(w, http.StatusBadRequest, "invalid id")
		return
	}

	c, ok := auth.ClaimsFrom(r.Context())
	if !ok {
		writeError(w, http.StatusUnauthorized, "unauthenticated")
		return
	}
	if !auth.CanManageUsers(r.Context()) {
		writeError(w, http.StatusForbidden, "você não tem permissão para pausar ou reativar usuários")
		return
	}
	if id == c.UserID {
		writeError(w, http.StatusBadRequest, "você não pode pausar sua própria conta de acesso")
		return
	}

	var in struct {
		Enabled bool   `json:"enabled"`
		Reason  string `json:"reason"`
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		writeError(w, http.StatusBadRequest, "invalid json")
		return
	}

	targetRole, targetParentID, err := h.users.GetRoleAndParent(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusNotFound, "usuário não encontrado")
		return
	}
	if targetRole == "superadmin" || targetRole == "owner" {
		writeError(w, http.StatusForbidden, "o administrador principal não pode ser pausado")
		return
	}
	if !c.IsOwner() {
		if targetRole == "admin" {
			writeError(w, http.StatusForbidden, "você não tem permissão para pausar este usuário")
			return
		}
		if targetParentID == nil || *targetParentID != c.UserID {
			writeError(w, http.StatusForbidden, "você só pode pausar usuários criados por você")
			return
		}
	}

	updatedOk, err := h.users.SetEnabled(r.Context(), id, in.Enabled, in.Reason)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao atualizar status do usuário: "+err.Error())
		return
	}
	if !updatedOk {
		writeError(w, http.StatusNotFound, "usuário não encontrado")
		return
	}

	rec, err := h.users.FindByID(r.Context(), id)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "erro ao carregar usuário atualizado")
		return
	}
	if h.accessGuard != nil {
		h.accessGuard.SetUserEnabled(r.Context(), rec.ID, rec.Enabled, rec.Name, rec.PauseReason)
	}
	if !rec.Enabled && h.rdb != nil {
		wshub.PublishToUser(r.Context(), h.rdb, rec.ID, "access_suspended", domain.NewUserSuspendedInfo(rec.PauseReason))
	}
	writeJSON(w, http.StatusOK, recordToAdminUserView(*rec))
}
