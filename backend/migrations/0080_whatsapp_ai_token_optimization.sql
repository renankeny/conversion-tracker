-- =====================================================================
-- 0080_whatsapp_ai_token_optimization.sql
-- Otimização de consumo de tokens da IA de auditoria de conversas:
-- 1) Configuração global de intervalo e silêncio (debounce) entre análises
-- 2) Cursor e resumo de qualificação em whatsapp_chats (corte de contexto)
-- 3) Telemetria real de tokens (prompt, cached, completion) e chats economizados
-- =====================================================================

CREATE TABLE IF NOT EXISTS whatsapp_ai_global_config (
    id               SMALLINT PRIMARY KEY DEFAULT 1 CHECK (id = 1),
    interval_minutes INT NOT NULL DEFAULT 60,
    debounce_minutes INT NOT NULL DEFAULT 15,
    updated_at       TIMESTAMPTZ NOT NULL DEFAULT NOW()
);

INSERT INTO whatsapp_ai_global_config (id, interval_minutes, debounce_minutes)
VALUES (1, 60, 15)
ON CONFLICT (id) DO NOTHING;

ALTER TABLE whatsapp_chats
    ADD COLUMN IF NOT EXISTS ai_qualified_msg_id  BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS ai_qualified_summary TEXT NOT NULL DEFAULT '';

UPDATE whatsapp_chats c
SET ai_qualified_msg_id  = COALESCE(e.evidence_message_id, c.ai_last_analyzed_msg_id),
    ai_qualified_summary = COALESCE(e.ai_reason, '')
FROM (
    SELECT DISTINCT ON (chat_id) chat_id, evidence_message_id, ai_reason
    FROM whatsapp_ai_events
    WHERE event_type = 'qualified' AND status = 'active'
    ORDER BY chat_id, id DESC
) e
WHERE c.id = e.chat_id
  AND c.ai_qualified = TRUE
  AND c.ai_qualified_msg_id = 0;

ALTER TABLE account_ai_settings
    ADD COLUMN IF NOT EXISTS last_skipped_count      INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_prompt_tokens      INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_cached_tokens      INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS last_completion_tokens  INT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS total_prompt_tokens     BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS total_cached_tokens     BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS total_completion_tokens BIGINT NOT NULL DEFAULT 0,
    ADD COLUMN IF NOT EXISTS total_skipped_chats     BIGINT NOT NULL DEFAULT 0;
