-- 008_audit_log_indexes.sql — Composite indexes for scoped and filtered audit_log queries

CREATE INDEX IF NOT EXISTS idx_audit_log_account_created
    ON audit_log(account_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_log_account_action_created
    ON audit_log(account_id, action, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_audit_log_account_entity_created
    ON audit_log(account_id, entity_type, created_at DESC);
