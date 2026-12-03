# Changelog

All notable changes to Cogitor IoT Platform are documented in this file.

## [1.11.0] - 2026-12-03

### Added
- **MQTT 5 topic aliases**: inbound and outbound topic alias support with `MQTT_TOPIC_ALIAS_MAX` configuration.
- **MCP management tools**: create, update, delete, enable/disable, and rotate tokens for devices; create, update, and delete products; dashboard CRUD and concise RPC output.
- **Per-device log collection**: `logsEnabled` and optional `logLevel` desired attributes synced on update and device reconnect, with controls on the device detail page.
- **Audit Log improvements**: record `login` (password and Google OAuth) and `logout` (`POST /api/v1/auth/logout`) events; filter `/audit-log` by `action` and `entity_type` (`type`) in API and UI; composite DB indexes (`008_audit_log_indexes.sql`).
- **Unified Events & Logs page**: merged device logs into `/events` with kind, device, and unified severity filters, refresh and auto-refresh controls; `/logs` redirects to `/events`.
- **Manual VDS deploy flag**: `deploy_vds` input for `workflow_dispatch` in `.gitea/workflows/build-deb.yml`.

### Fixed
- **Device logs**: always store incoming device logs regardless of `logsEnabled`; normalize unsynced device timestamps; order by insertion ID; surface insert errors; deduplicate only batches with explicit timestamps.
- **Audit Log**: properly scope `Platform.Audit` entries by `account_id`.
- **Monitoring UI**: stabilize legend and stat tile layouts; limit accessible data table under chart widgets to the latest 10 rows.
- **Docs**: remove ESP32-only wording — clarify that any MQTT device following the platform convention is supported.

## [1.10.2] - 2026-11-28

### Fixed
- CI: trigger GitHub release on master sync when a version tag exists and set `GH_REPO` for `gh release`.

## [1.10.1] - 2026-11-26

### Fixed
- Security dependency updates and build fixes for GitHub CI.

## [1.10.0] - 2026-11-20

### Added
- Device tags UI and navigation reorder.
- Prometheus exporter improvements.

### Changed
- Updated Go dependencies and Node 26 toolchain; moved web build back to Vite 7 (Rollup) to drop the AVX2 requirement.
- Pinned `chi` to `v5.5.0`.
