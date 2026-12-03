package repo

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

type AIChatCandidate struct {
	ChatID                int64
	AccountID             int64
	InstanceID            int64
	PixelID               int64
	Currency              string
	TrackedUserID         int64
	CRMLeadID             *int64
	Phone                 string
	CtwaClid              string
	PageID                string
	AIQualified           bool
	AIQualifiedMsgID      int64
	AIQualifiedSummary    string
	AILastAnalyzedMsgID   int64
	NewestMsgID           int64
	LastMessageTime       time.Time
	TotalInboundCount     int
	NewMsgCount           int
	HasNewReceiptMedia    bool
	HasRecentPendingMedia bool
	HasRecentSale         bool
}

func (r *WhatsAppAIRepo) ListCandidateChats(ctx context.Context, accountID int64, limit int) ([]AIChatCandidate, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := r.pool.Query(ctx, `
		SELECT
			c.id, i.account_id, c.instance_id, i.pixel_id, COALESCE(i.currency, 'BRL'),
			c.tracked_user_id, c.crm_lead_id, c.phone, c.ctwa_clid, c.page_id,
			c.ai_qualified, COALESCE(c.ai_qualified_msg_id, 0), COALESCE(c.ai_qualified_summary, ''),
			c.ai_last_analyzed_msg_id,
			(SELECT COALESCE(MAX(m.id), 0) FROM whatsapp_messages m WHERE m.chat_id = c.id) AS newest_msg_id,
			c.last_message_time,
			COALESCE(c.inbound_messages, 0),
			(SELECT COUNT(*) FROM whatsapp_messages mn WHERE mn.chat_id = c.id AND mn.id > c.ai_last_analyzed_msg_id) AS new_msg_count,
			EXISTS (
				SELECT 1 FROM whatsapp_messages rm
				WHERE rm.chat_id = c.id
				  AND rm.id > c.ai_last_analyzed_msg_id
				  AND rm.message_type IN ('image', 'document')
				  AND rm.media_status = 'ready'
			) AS has_new_receipt_media,
			EXISTS (
				SELECT 1 FROM whatsapp_messages pm
				WHERE pm.chat_id = c.id
				  AND pm.id > c.ai_last_analyzed_msg_id
				  AND pm.message_type IN ('audio', 'image', 'document')
				  AND pm.media_status = 'pending'
				  AND pm.created_at > NOW() - INTERVAL '15 minutes'
			) AS has_pending_media,
			EXISTS (
				SELECT 1 FROM whatsapp_ai_events se
				WHERE se.chat_id = c.id
				  AND se.event_type = 'purchase'
				  AND se.status = 'active'
				  AND se.created_at > NOW() - INTERVAL '24 hours'
			) AS has_recent_sale
		FROM whatsapp_chats c
		JOIN whatsapp_instances i ON c.instance_id = i.id
		WHERE COALESCE(c.account_id, i.account_id) = $1
		  AND i.account_id = $1
		  AND i.enabled = TRUE
		  AND c.tracked_user_id IS NOT NULL
		  AND EXISTS (
		    SELECT 1 FROM whatsapp_messages m2
		    WHERE m2.chat_id = c.id AND m2.id > c.ai_last_analyzed_msg_id
		  )
		ORDER BY c.last_message_time DESC
		LIMIT $2
	`, accountID, limit)
	if err != nil {
		return nil, fmt.Errorf("list ai candidate chats: %w", err)
	}
	defer rows.Close()

	var out []AIChatCandidate
	for rows.Next() {
		var item AIChatCandidate
		if err := rows.Scan(
			&item.ChatID, &item.AccountID, &item.InstanceID, &item.PixelID, &item.Currency,
			&item.TrackedUserID, &item.CRMLeadID, &item.Phone, &item.CtwaClid, &item.PageID,
			&item.AIQualified, &item.AIQualifiedMsgID, &item.AIQualifiedSummary,
			&item.AILastAnalyzedMsgID, &item.NewestMsgID, &item.LastMessageTime,
			&item.TotalInboundCount, &item.NewMsgCount, &item.HasNewReceiptMedia,
			&item.HasRecentPendingMedia, &item.HasRecentSale,
		); err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	return out, rows.Err()
}

// ListChatMessagesForAI carrega uma janela enxuta de mensagens.
// Quando minMsgID > 0 (lead já qualificado), ignora tudo que ocorreu antes da qualificação
// e traz apenas as mensagens novas (id > lastAnalyzedMsgID) mais até contextBefore mensagens de apoio.
func (r *WhatsAppAIRepo) ListChatMessagesForAI(
	ctx context.Context,
	chatID, minMsgID, lastAnalyzedMsgID int64,
	contextBefore, maxTotal int,
) ([]*domain.WhatsAppMessage, error) {
	if maxTotal <= 0 || maxTotal > 50 {
		maxTotal = 25
	}
	if contextBefore < 0 || contextBefore > 10 {
		contextBefore = 4
	}
	if minMsgID > 0 && lastAnalyzedMsgID > 0 {
		return r.listWindowedPostQualMessages(ctx, chatID, minMsgID, lastAnalyzedMsgID, contextBefore, maxTotal)
	}
	rows, err := r.pool.Query(ctx, `
		SELECT * FROM (
			SELECT `+selectMessageColumns+`
			FROM whatsapp_messages m
			WHERE m.chat_id = $1 AND m.id >= $2
			ORDER BY m.timestamp DESC, m.id DESC
			LIMIT $3
		) sub
		ORDER BY sub.timestamp ASC, sub.id ASC
	`, chatID, minMsgID, maxTotal)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanWhatsAppMessageRows(rows)
}

func (r *WhatsAppAIRepo) listWindowedPostQualMessages(
	ctx context.Context,
	chatID, minMsgID, lastAnalyzedMsgID int64,
	contextBefore, maxNew int,
) ([]*domain.WhatsAppMessage, error) {
	rows, err := r.pool.Query(ctx, `
		SELECT * FROM (
			(
				SELECT `+selectMessageColumns+`
				FROM whatsapp_messages m
				WHERE m.chat_id = $1 AND m.id >= $2 AND m.id <= $3
				ORDER BY m.id DESC
				LIMIT $4
			)
			UNION ALL
			(
				SELECT `+selectMessageColumns+`
				FROM whatsapp_messages m
				WHERE m.chat_id = $1 AND m.id > $3
				ORDER BY m.id DESC
				LIMIT $5
			)
		) sub
		ORDER BY sub.timestamp ASC, sub.id ASC
	`, chatID, minMsgID, lastAnalyzedMsgID, contextBefore, maxNew)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	return scanWhatsAppMessageRows(rows)
}

func scanWhatsAppMessageRows(rows interface {
	Next() bool
	Scan(...any) error
	Err() error
}) ([]*domain.WhatsAppMessage, error) {
	var out []*domain.WhatsAppMessage
	for rows.Next() {
		var m domain.WhatsAppMessage
		if err := scanWhatsAppMessage(rows, &m); err != nil {
			return nil, err
		}
		out = append(out, &m)
	}
	return out, rows.Err()
}

func (r *WhatsAppAIRepo) UpdateChatAICursor(
	ctx context.Context,
	chatID, lastMsgID int64,
	markQualified bool,
	qualMsgID int64,
	qualSummary string,
) error {
	summary := strings.TrimSpace(qualSummary)
	if len(summary) > 240 {
		summary = summary[:240]
	}
	_, err := r.pool.Exec(ctx, `
		UPDATE whatsapp_chats
		SET ai_last_analyzed_msg_id = GREATEST(ai_last_analyzed_msg_id, $2),
		    ai_qualified = ai_qualified OR $3,
		    ai_qualified_msg_id = CASE WHEN $4 > 0 THEN GREATEST(COALESCE(ai_qualified_msg_id, 0), $4) ELSE COALESCE(ai_qualified_msg_id, 0) END,
		    ai_qualified_summary = CASE WHEN $5 <> '' THEN $5 ELSE COALESCE(ai_qualified_summary, '') END,
		    ai_last_analyzed_at = NOW()
		WHERE id = $1
	`, chatID, lastMsgID, markQualified, qualMsgID, summary)
	return err
}

func (r *WhatsAppAIRepo) SetChatAIQualified(ctx context.Context, chatID int64, qualified bool) error {
	_, err := r.pool.Exec(ctx, `
		UPDATE whatsapp_chats
		SET ai_qualified = $2,
		    ai_qualified_msg_id = CASE WHEN $2 THEN ai_qualified_msg_id ELSE 0 END,
		    ai_qualified_summary = CASE WHEN $2 THEN ai_qualified_summary ELSE '' END
		WHERE id = $1
	`, chatID, qualified)
	return err
}
