package httpserver

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/redis/go-redis/v9"

	"github.com/renankeny/conversion-tracker/backend/internal/auth"
	"github.com/renankeny/conversion-tracker/backend/internal/cache"
	"github.com/renankeny/conversion-tracker/backend/internal/domain"
	"github.com/renankeny/conversion-tracker/backend/internal/repo"
)

// AccessSuspensionMiddleware bloqueia imediatamente usuários pausados, API keys de empresas pausadas
// e acessos operacionais de não-owners a empresas pausadas, retornando payload estruturado (403).
func AccessSuspensionMiddleware(guard *cache.AccessGuard) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if guard == nil {
				next.ServeHTTP(w, r)
				return
			}
			c, ok := auth.ClaimsFrom(r.Context())
			if !ok || c == nil {
				next.ServeHTTP(w, r)
				return
			}

			path := r.URL.Path
			if strings.HasSuffix(path, "/admin/logout") {
				next.ServeHTTP(w, r)
				return
			}

			if c.IsAPIKey() {
				if st := guard.GetAccountState(r.Context(), c.AccountID); !st.Enabled {
					writeAccessSuspendedJSON(w, domain.NewAccountSuspendedInfo(c.AccountID, st.Name, st.Reason))
					return
				}
				next.ServeHTTP(w, r)
				return
			}

			if c.UserID > 0 {
				if st := guard.GetUserState(r.Context(), c.UserID); !st.Enabled {
					writeAccessSuspendedJSON(w, domain.NewUserSuspendedInfo(st.Reason))
					return
				}
			}

			if c.IsOwner() {
				next.ServeHTTP(w, r)
				return
			}

			reqAcc := resolveRequestedAccountID(r, c.AccountID)
			if reqAcc > 0 {
				if st := guard.GetAccountState(r.Context(), reqAcc); !st.Enabled {
					if !isAccountPauseExempt(r.Method, path, c.Role) {
						writeAccessSuspendedJSON(w, domain.NewAccountSuspendedInfo(reqAcc, st.Name, st.Reason))
						return
					}
				}
			}

			next.ServeHTTP(w, r)
		})
	}
}

func resolveRequestedAccountID(r *http.Request, fallback int64) int64 {
	raw := strings.TrimSpace(r.Header.Get("X-Account-ID"))
	if raw == "" {
		return fallback
	}
	if id, err := strconv.ParseInt(raw, 10, 64); err == nil && id > 0 {
		return id
	}
	return fallback
}

// isAccountPauseExempt permite consultar /admin/me, listar empresas disponíveis em GET /admin/accounts
// e permite que admin/manager gerencie suas empresas em /admin/accounts (inclusive para reativar).
func isAccountPauseExempt(method, path, role string) bool {
	if strings.HasSuffix(path, "/admin/me") {
		return true
	}
	if method == http.MethodGet && strings.HasSuffix(path, "/admin/accounts") {
		return true
	}
	if role != "admin" && role != "manager" {
		return false
	}
	return strings.Contains(path, "/admin/accounts")
}

func attachAccessGuard(rh *routeHandlers, g *cache.AccessGuard, rdb *redis.Client, pixels *repo.PixelRepo) {
	rh.accessGuard = g
	if rh.adminAccounts != nil {
		rh.adminAccounts.SetAccessDeps(g, rdb, pixels)
	}
	if rh.adminUsers != nil {
		rh.adminUsers.SetAccessDeps(g, rdb)
	}
	if rh.wsEvents != nil {
		rh.wsEvents.SetAccessGuard(g)
	}
	if rh.events != nil {
		rh.events.SetAccessGuard(g)
	}
	if rh.apiEvents != nil {
		rh.apiEvents.SetAccessGuard(g)
	}
	if rh.tracker != nil {
		rh.tracker.SetAccessGuard(g)
	}
	if rh.webhooks != nil {
		rh.webhooks.SetAccessGuard(g)
	}
	if rh.webhookEvolution != nil {
		rh.webhookEvolution.SetAccessGuard(g)
	}
	if rh.publicDashboard != nil {
		rh.publicDashboard.SetAccessGuard(g)
	}
	if rh.publicWhatsApp != nil {
		rh.publicWhatsApp.SetAccessGuard(g)
	}
	if rh.publicTrackableLinks != nil {
		rh.publicTrackableLinks.SetAccessGuard(g)
	}
}

func writeAccessSuspendedJSON(w http.ResponseWriter, info domain.AccessSuspendedInfo) {
	code := "ACCOUNT_PAUSED"
	if info.Scope == "user" {
		code = "USER_PAUSED"
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusForbidden)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error":            info.Message,
		"code":             code,
		"access_suspended": info,
	})
}
