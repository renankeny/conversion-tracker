package handlers

import (
	"net/http"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

func writeAccessSuspended(w http.ResponseWriter, info domain.AccessSuspendedInfo) {
	code := "ACCOUNT_PAUSED"
	if info.Scope == "user" {
		code = "USER_PAUSED"
	}
	writeJSON(w, http.StatusForbidden, map[string]any{
		"error":            info.Message,
		"code":             code,
		"access_suspended": info,
	})
}
