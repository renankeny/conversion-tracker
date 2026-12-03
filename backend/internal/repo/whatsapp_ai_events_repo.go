package repo

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

func (r *WhatsAppAIRepo) LinkChatToCRMLead(ctx context.Context, chatID, leadID int64) error {
	if chatID <= 0 || leadID <= 0 {
		return nil
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE whatsapp_chats
		SET crm_lead_id = $2, updated_at = NOW()
		WHERE id = $1 AND (crm_lead_id IS NULL OR crm_lead_id = 0)
	`, chatID, leadID)
	return err
}

const selectAIEventCols = `
	id, account_id, chat_id, crm_lead_id, tracked_user_id, event_type,
	evidence_message_id, amount, currency, ai_reason,
	crm_prev_stage_id, crm_new_stage_id, crm_prev_value,
	dispatched_event_id, deduplicated, status,
	contest_reason, contested_by_user_id, contested_at, created_at
`

func scanAIEvent(row pgx.Row, e *domain.WhatsAppAIEvent) error {
	return row.Scan(
		&e.ID, &e.AccountID, &e.ChatID, &e.CRMLeadID, &e.TrackedUserID, &e.EventType,
		&e.EvidenceMessageID, &e.Amount, &e.Currency, &e.AIReason,
		&e.CRMPrevStageID, &e.CRMNewStageID, &e.CRMPrevValue,
		&e.DispatchedEventID, &e.Deduplicated, &e.Status,
		&e.ContestReason, &e.ContestedByUserID, &e.ContestedAt, &e.CreatedAt,
	)
}

func (r *WhatsAppAIRepo) CreateAIEvent(ctx context.Context, ev *domain.WhatsAppAIEvent) (bool, error) {
	if ev.Status == "" {
		ev.Status = domain.AIEventStatusActive
	}
	err := r.pool.QueryRow(ctx, `
		INSERT INTO whatsapp_ai_events (
			account_id, chat_id, crm_lead_id, tracked_user_id, event_type,
			evidence_message_id, amount, currency, ai_reason,
			crm_prev_stage_id, crm_new_stage_id, crm_prev_value,
			dispatched_event_id, deduplicated, status
		)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15)
		ON CONFLICT (chat_id, event_type, evidence_message_id)
		WHERE status = 'active' AND evidence_message_id IS NOT NULL
		DO NOTHING
		RETURNING id, created_at
	`,
		ev.AccountID, ev.ChatID, ev.CRMLeadID, ev.TrackedUserID, ev.EventType,
		ev.EvidenceMessageID, ev.Amount, domain.NormalizeWhatsAppCurrency(ev.Currency), ev.AIReason,
		ev.CRMPrevStageID, ev.CRMNewStageID, ev.CRMPrevValue,
		ev.DispatchedEventID, ev.Deduplicated, ev.Status,
	).Scan(&ev.ID, &ev.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return true, nil
}

func (r *WhatsAppAIRepo) ListAIEventsByChat(ctx context.Context, chatID int64) ([]*domain.WhatsAppAIEvent, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT `+selectAIEventCols+`
		FROM whatsapp_ai_events
		WHERE chat_id = $1
		ORDER BY created_at ASC, id ASC
	`, chatID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]*domain.WhatsAppAIEvent, 0)
	for rows.Next() {
		var e domain.WhatsAppAIEvent
		if err := scanAIEvent(rows, &e); err != nil {
			return nil, err
		}
		out = append(out, &e)
	}
	return out, rows.Err()
}

func (r *WhatsAppAIRepo) ContestAIEvent(ctx context.Context, accountID, id, userID int64, reason string, addRule bool, authorEmail string) (*domain.WhatsAppAIEvent, error) {
	var ev domain.WhatsAppAIEvent
	row := r.pool.QueryRow(ctx, `
		UPDATE whatsapp_ai_events
		SET status = 'contested', contest_reason = $3, contested_by_user_id = NULLIF($4::bigint, 0), contested_at = NOW()
		WHERE id = $1 AND account_id = $2 AND status = 'active'
		RETURNING `+selectAIEventCols,
		id, accountID, strings.TrimSpace(reason), userID,
	)
	if err := scanAIEvent(row, &ev); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	if addRule && strings.TrimSpace(reason) != "" {
		rule := domain.AILearnedRule{
			ID: fmt.Sprintf("r_%d", ev.ID), EventType: ev.EventType,
			Rule: strings.TrimSpace(reason), AuthorEmail: authorEmail, CreatedAt: ev.CreatedAt,
		}
		if raw, merr := json.Marshal([]domain.AILearnedRule{rule}); merr == nil {
			_, _ = r.pool.Exec(ctx, `
				INSERT INTO account_ai_settings (account_id, learned_rules, updated_at)
				VALUES ($1, $2::jsonb, NOW())
				ON CONFLICT (account_id) DO UPDATE
				SET learned_rules = COALESCE(account_ai_settings.learned_rules, '[]'::jsonb) || EXCLUDED.learned_rules,
				    updated_at = NOW()
			`, accountID, raw)
		}
	}
	return &ev, nil
}

