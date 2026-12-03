package repo

import (
	"context"
	"encoding/json"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/renankeny/conversion-tracker/backend/internal/auth"
	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

// SetEnabled pausa ou reativa uma empresa e retorna o registro atualizado.
func (r *AccountRepo) SetEnabled(ctx context.Context, accountID int64, enabled bool, reason string) (*domain.Account, error) {
	const q = `UPDATE accounts
		SET enabled = $1,
		    paused_at = CASE WHEN $1 THEN NULL ELSE NOW() END,
		    pause_reason = CASE WHEN $1 THEN '' ELSE $2 END,
		    updated_at = NOW()
		WHERE id = $3
		RETURNING ` + accountColumns
	return scanAccount(r.pool.QueryRow(ctx, q, enabled, strings.TrimSpace(reason), accountID))
}

// CanManage verifica se o usuário pode administrar (editar, pausar ou reativar) a empresa,
// incluindo empresas pausadas criadas por ele mesmo ou por seus subordinados.
func (r *AccountRepo) CanManage(ctx context.Context, c *auth.Claims, accountID int64) bool {
	if c == nil || accountID <= 0 || c.IsAPIKey() || c.Role == "employee" || c.Role == "member" {
		return false
	}
	if c.IsOwner() {
		return true
	}
	if r.pool == nil {
		return c.AccountID == accountID
	}
	var ok bool
	const q = `SELECT EXISTS(
		SELECT 1 FROM accounts
		WHERE id = $1 AND (
			owner_id = $2
			OR owner_id IN (SELECT id FROM admin_users WHERE parent_id = $2)
		)
	)`
	_ = r.pool.QueryRow(ctx, q, accountID, c.UserID).Scan(&ok)
	return ok
}

// UserAccountAccessSummary resume as empresas acessíveis a um usuário no momento do login.
type UserAccountAccessSummary struct {
	FirstActiveID   int64
	ActiveCount     int
	FirstPausedID   int64
	FirstPausedName string
	FirstPausedWhy  string
	PausedCount     int
}

// SummarizeUserAccounts verifica se um usuário não-owner tem ao menos uma empresa ativa disponível.
func (r *AccountRepo) SummarizeUserAccounts(ctx context.Context, userID int64, role string) UserAccountAccessSummary {
	var out UserAccountAccessSummary
	if r == nil || r.pool == nil || userID <= 0 {
		return out
	}
	q := `SELECT id, name, enabled, COALESCE(pause_reason, '') FROM accounts
		WHERE owner_id = $1
		   OR owner_id IN (SELECT id FROM admin_users WHERE parent_id = $1)
		   OR id = (SELECT COALESCE(account_id, 0) FROM admin_users WHERE id = $1)
		   OR EXISTS (SELECT 1 FROM admin_user_accounts ua WHERE ua.user_id = $1 AND ua.account_id = accounts.id)
		ORDER BY enabled DESC, id ASC`
	if role == "employee" {
		q = `SELECT id, name, enabled, COALESCE(pause_reason, '') FROM accounts
			WHERE id = (SELECT COALESCE(account_id, 0) FROM admin_users WHERE id = $1)
			   OR EXISTS (SELECT 1 FROM admin_user_accounts ua WHERE ua.user_id = $1 AND ua.account_id = accounts.id)
			ORDER BY enabled DESC, id ASC`
	}
	rows, err := r.pool.Query(ctx, q, userID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var name, reason string
		var enabled bool
		if rows.Scan(&id, &name, &enabled, &reason) != nil {
			continue
		}
		if enabled {
			out.ActiveCount++
			if out.FirstActiveID == 0 {
				out.FirstActiveID = id
			}
			continue
		}
		out.PausedCount++
		if out.FirstPausedID == 0 {
			out.FirstPausedID = id
			out.FirstPausedName = name
			out.FirstPausedWhy = reason
		}
	}
	return out
}

// UpdateEventLabelOverrides atualiza apenas os nomes customizados de eventos
// da conta (cards/funil da dashboard). Cada empresa tem os seus próprios.
func (r *AccountRepo) UpdateEventLabelOverrides(ctx context.Context, accountID int64, overrides map[string]string) error {
	if overrides == nil {
		overrides = map[string]string{}
	}
	raw, err := json.Marshal(overrides)
	if err != nil {
		return err
	}
	const q = `UPDATE accounts SET event_label_overrides = $1, updated_at = NOW() WHERE id = $2 RETURNING id`
	var id int64
	err = r.pool.QueryRow(ctx, q, raw, accountID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// UpdateEventsFilter atualiza (substitui) o filtro de eventos da página de
// Eventos pra um contexto específico (pixelKey = nome do pixel, ou "" pra
// "Todos os Pixels"). Usa jsonb_set em vez de reescrever o mapa inteiro —
// não afeta os filtros já salvos de outros pixels da mesma conta.
func (r *AccountRepo) UpdateEventsFilter(ctx context.Context, accountID int64, pixelKey string, events []string) error {
	if events == nil {
		events = []string{}
	}
	raw, err := json.Marshal(events)
	if err != nil {
		return err
	}
	const q = `UPDATE accounts
		SET events_filter = jsonb_set(COALESCE(events_filter, '{}'::jsonb), ARRAY[$1::text], $2::jsonb, true),
		    updated_at = NOW()
		WHERE id = $3 RETURNING id`
	var id int64
	err = r.pool.QueryRow(ctx, q, pixelKey, raw, accountID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// UpdateRetention atualiza apenas as colunas de retenção. Use NULL pra
// resetar pro default global; 0 pra desabilitar; N>0 pra N dias.
func (r *AccountRepo) UpdateRetention(ctx context.Context, accountID int64, sentDays, countersDays *int) error {
	const q = `UPDATE accounts SET sent_events_retention_days = $1, event_counters_retention_days = $2, updated_at = NOW()
	           WHERE id = $3 RETURNING id`
	var id int64
	err := r.pool.QueryRow(ctx, q, sentDays, countersDays, accountID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	return err
}

// AccountRetention é o que ListRetentions devolve. Mesma forma que
// maintenance.PerAccountRetention pra facilitar adapters no scheduler de prune.
type AccountRetention struct {
	AccountID                  int64
	SentEventsRetentionDays    *int
	EventCountersRetentionDays *int
}

// ListRetentions devolve as contas habilitadas + seus overrides de retenção.
// Usada pelo scheduler de prune.
func (r *AccountRepo) ListRetentions(ctx context.Context) ([]AccountRetention, error) {
	const q = `SELECT id, sent_events_retention_days, event_counters_retention_days FROM accounts WHERE enabled = TRUE`
	rows, err := r.pool.Query(ctx, q)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccountRetention
	for rows.Next() {
		var ar AccountRetention
		if err := rows.Scan(&ar.AccountID, &ar.SentEventsRetentionDays, &ar.EventCountersRetentionDays); err != nil {
			return nil, err
		}
		out = append(out, ar)
	}
	return out, rows.Err()
}

