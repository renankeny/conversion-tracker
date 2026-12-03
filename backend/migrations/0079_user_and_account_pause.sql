-- =====================================================================
-- 0079: Pausa de usuários (admin_users) e empresas (accounts)
-- Permite suspender imediatamente o acesso de um usuário ou interromper
-- toda a operação de uma empresa inadimplente/pausada.
-- =====================================================================

ALTER TABLE admin_users
    ADD COLUMN IF NOT EXISTS enabled      BOOLEAN NOT NULL DEFAULT TRUE,
    ADD COLUMN IF NOT EXISTS paused_at    TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS pause_reason TEXT NOT NULL DEFAULT '';

ALTER TABLE accounts
    ADD COLUMN IF NOT EXISTS paused_at    TIMESTAMPTZ,
    ADD COLUMN IF NOT EXISTS pause_reason TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_admin_users_paused
    ON admin_users(id) WHERE enabled = FALSE;

CREATE INDEX IF NOT EXISTS idx_accounts_paused
    ON accounts(id) WHERE enabled = FALSE;
