-- 009_perf_indexes.sql — indexes for retention, account-wide feeds and per-device lookups.
-- Every statement is idempotent (IF [NOT] EXISTS) so it is safe on SQLite and Postgres.

-- Retention deletes rows older than a cutoff by time alone. These tables had
-- no index on their time column, so every retention batch scanned the table.
CREATE INDEX IF NOT EXISTS idx_telemetry_samples_ts ON telemetry_samples(ts);
CREATE INDEX IF NOT EXISTS idx_events_ts ON events(ts);
CREATE INDEX IF NOT EXISTS idx_ingest_dedup_seen ON ingest_dedup(seen_at);

-- Account-wide feeds (no device filter). Events are ordered by device time (ts);
-- logs by ingest order (id), because device clocks are often not synced.
CREATE INDEX IF NOT EXISTS idx_events_account_ts ON events(account_id, ts DESC);
CREATE INDEX IF NOT EXISTS idx_device_logs_account_id ON device_logs(account_id, id DESC);

-- Monitoring range queries filter account, device and key, then time.
CREATE INDEX IF NOT EXISTS idx_telemetry_account_device_key_ts ON telemetry_samples(account_id, device_pk, key, ts);

-- Credential history: revoking the previous credentials looks up by device.
CREATE INDEX IF NOT EXISTS idx_device_credentials_device ON device_credentials(device_pk, revoked_at);

-- Pending and running OTA jobs are looked up per device.
CREATE INDEX IF NOT EXISTS idx_ota_jobs_device_status ON ota_jobs(device_pk, status);

-- Device status is always filtered within a product (or account). The single
-- column index on status has low selectivity and is replaced by a composite one.
CREATE INDEX IF NOT EXISTS idx_devices_product_status ON devices(product_pk, status);
DROP INDEX IF EXISTS idx_devices_status;

-- idx_audit_log_account(account_id) is a prefix of idx_audit_log_account_created
-- (account_id, created_at DESC) from migration 008, so it adds nothing.
DROP INDEX IF EXISTS idx_audit_log_account;
