package repo

import (
	"context"
	"errors"
	"strings"

	"github.com/jackc/pgx/v5"

	"github.com/renankeny/conversion-tracker/backend/internal/domain"
)

type AIRunTelemetry struct {
	Analyzed         int
	Qualified        int
	Sales            int
	Skipped          int
	PromptTokens     int
	CachedTokens     int
	CompletionTokens int
	LastError        string
}

func (r *WhatsAppAIRepo) GetGlobalConfig(ctx context.Context) (domain.WhatsAppAIGlobalConfig, error) {
	cfg := domain.WhatsAppAIGlobalConfig{
		IntervalMinutes: domain.DefaultAIIntervalMinutes,
		DebounceMinutes: domain.DefaultAIDebounceMinutes,
	}
	if r == nil || r.pool == nil {
		return cfg, nil
	}
	var intervalMin, debounceMin int
	err := r.pool.QueryRow(ctx, `
		SELECT interval_minutes, debounce_minutes, updated_at
		FROM whatsapp_ai_global_config
		WHERE id = 1
	`).Scan(&intervalMin, &debounceMin, &cfg.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return cfg, nil
	}
	if err != nil {
		return cfg, err
	}
	cfg.IntervalMinutes = domain.NormalizeAIIntervalMinutes(intervalMin)
	cfg.DebounceMinutes = domain.NormalizeAIDebounceMinutes(debounceMin)
	return cfg, nil
}

func (r *WhatsAppAIRepo) UpsertGlobalConfig(ctx context.Context, intervalMin, debounceMin int) (domain.WhatsAppAIGlobalConfig, error) {
	normInterval := domain.NormalizeAIIntervalMinutes(intervalMin)
	normDebounce := domain.NormalizeAIDebounceMinutes(debounceMin)
	cfg := domain.WhatsAppAIGlobalConfig{
		IntervalMinutes: normInterval,
		DebounceMinutes: normDebounce,
	}
	if r == nil || r.pool == nil {
		return cfg, nil
	}
	err := r.pool.QueryRow(ctx, `
		INSERT INTO whatsapp_ai_global_config (id, interval_minutes, debounce_minutes, updated_at)
		VALUES (1, $1, $2, NOW())
		ON CONFLICT (id) DO UPDATE SET
			interval_minutes = EXCLUDED.interval_minutes,
			debounce_minutes = EXCLUDED.debounce_minutes,
			updated_at       = NOW()
		RETURNING updated_at
	`, normInterval, normDebounce).Scan(&cfg.UpdatedAt)
	return cfg, err
}

func (r *WhatsAppAIRepo) RecordRunTelemetry(ctx context.Context, accountID int64, t AIRunTelemetry) error {
	msg := strings.TrimSpace(t.LastError)
	if len(msg) > 500 {
		msg = msg[:500]
	}
	_, err := r.pool.Exec(ctx, `
		INSERT INTO account_ai_settings (
			account_id, last_run_at, last_error,
			last_analyzed_count, last_qualified_count, last_sales_count, last_skipped_count,
			last_prompt_tokens, last_cached_tokens, last_completion_tokens,
			total_prompt_tokens, total_cached_tokens, total_completion_tokens, total_skipped_chats,
			updated_at
		)
		VALUES ($1, NOW(), $2, $3, $4, $5, $6, $7, $8, $9, $7, $8, $9, $6, NOW())
		ON CONFLICT (account_id) DO UPDATE SET
			last_run_at             = NOW(),
			last_error              = EXCLUDED.last_error,
			last_analyzed_count     = EXCLUDED.last_analyzed_count,
			last_qualified_count    = EXCLUDED.last_qualified_count,
			last_sales_count        = EXCLUDED.last_sales_count,
			last_skipped_count      = EXCLUDED.last_skipped_count,
			last_prompt_tokens      = EXCLUDED.last_prompt_tokens,
			last_cached_tokens      = EXCLUDED.last_cached_tokens,
			last_completion_tokens  = EXCLUDED.last_completion_tokens,
			total_prompt_tokens     = COALESCE(account_ai_settings.total_prompt_tokens, 0) + EXCLUDED.last_prompt_tokens,
			total_cached_tokens     = COALESCE(account_ai_settings.total_cached_tokens, 0) + EXCLUDED.last_cached_tokens,
			total_completion_tokens = COALESCE(account_ai_settings.total_completion_tokens, 0) + EXCLUDED.last_completion_tokens,
			total_skipped_chats     = COALESCE(account_ai_settings.total_skipped_chats, 0) + EXCLUDED.last_skipped_count
	`, accountID, msg, t.Analyzed, t.Qualified, t.Sales, t.Skipped, t.PromptTokens, t.CachedTokens, t.CompletionTokens)
	return err
}
