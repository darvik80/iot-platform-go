# Changelog

All notable changes to Cogitor IoT Platform are documented in this file.

## [1.12.0] - 2026-12-03

### Added
- **CoAP transport**: embedded CoAP server on UDP (`COAP_ADDR`, default `:5683`) and DTLS PSK (`COAP_DTLS_ADDR`, default `:5684`), with JSON and CBOR payloads. Devices post telemetry, attributes, events, logs, status, NTP and RPC replies; downlinks are pushed with Observe (RFC 7641) or fetched by polling for sleepy devices. Configuration: `COAP_ENABLED`, `COAP_IDLE_TIMEOUT_SEC`, `COAP_PUBLIC_PORT`, `COAP_DTLS_PUBLIC_PORT`. See [CoAP protocol](docs/en/18-coap.md).
- **Transport page**: one navigation item with **MQTT** and **CoAP** tabs (`/transport?tab=mqtt|coap`). `/mqtt` and `/coap` redirect to the matching tab. The CoAP tab shows listener status, active devices and CoAP events.
- **DTLS PSK credentials**: the credentials dialog, `create_device` and `rotate_device_token` (MCP) return a DTLS block (PSK identity, key, ports, `coaps` URI).
- **MCP tools**: `get_coap_status`, `list_events`, `list_logs`, `list_firmware`, `start_ota`, `list_ota_jobs`, `cancel_ota`. All are account-scoped; write tools require operator or admin and are audited.
- **Device list**: server-side paging and sortable columns; filters for product, device group, status, transport, tag and last seen; bulk enable and disable; transport badges. `GET /api/v1/devices` accepts `limit`, `offset`, `sort`, `dir`, `group_id`, `transport`, `tag`, `stale_secs` and returns `X-Total-Count`.
- **Audit log**: `from`/`to` range, free-text search (`q`), "load more" and CSV export of loaded rows. `GET /api/v1/audit-log` accepts `offset`, `user_id`, `from`, `to`, `q` and returns `X-Total-Count`.
- **Failed sign-in auditing**: `login_failed` and `login_blocked` entries in the audit log. Passwords are never stored.
- **Light theme**: switch between Dark, Light and Auto (system) in the user menu, or toggle Dark/Light from the top bar. Preference is persisted in `localStorage` without flash on reload.
- **Docs**: CoAP connection section and Transport monitoring in the in-app documentation; CoAP diagnostics in the README; refreshed architecture diagram and dashboard screenshots.
- **Applets tab**: shown on the device page when the device reports `features: ["applets"]`. Lists applets with state, RAM and references; start, stop, restart and remove; details with manifest metadata, autostart and editable properties (`applet-config` `set`). Install and update of `.app` and `.json` files over RPC in 192-byte chunks, with progress and cancel. Operator console (`cmd`) with allowed commands only. Read-only when the device is offline or the role is viewer.
- **Per-component log files**: `LOG_DIR` writes `web.log` (HTTP access), `mqtt.log` (broker) and `platform.log` (everything else) next to stdout. Each file rotates at 50 MiB and keeps 5 backups.
- **Device groups**: the page lists member devices for each group, and product and tag groups resolve their members.
- **Mobile tables**: data tables render as cards below 768 px, with each cell labelled by its column header.

### Changed
- **Navigation**: sidebar items are grouped under visual section headings with icons (`Devices`, `Monitoring`, `Administration`); `Docs` moved to the top bar next to the theme toggle and user menu; page-header docs links were removed for consistency.
- **Account page**: `Users` is merged into **Account** (`/settings/account`) with `Members`, `Invitations` and `Integrations` tabs, account info shown as summary cards above the tabs, `/users` redirecting to `/settings/account?tab=members`, and a direct Account link in the top-right user menu.
- **Device page**: the MQTT and CoAP endpoint rows in the connection card are replaced by a link to Settings, which lists the broker, WebSocket, CoAP and DTLS endpoints. The CoAP observers list is no longer shown on the device page; it stays on Transport → CoAP.
- **Settings**: the header shows platform, connectivity and sign-in settings as cards instead of a monospace dump.
- **Events**: date-range filter, "load older" and a refresh that merges new rows instead of replacing the list.
- **Transport tabs**: both panels stay mounted and a hidden panel does not poll, so switching tabs no longer flashes empty values.
- **Database**: migration `009_perf_indexes.sql` replaces the single device status index with `(product_pk, status)`, drops a redundant audit index and adds indexes for retention deletes, account feeds, monitoring ranges, credential history and OTA lookups.
- **Access log**: HTTP requests are logged as structured records with `method`, `path`, `status`, `ms`, `ip` and `req_id` (text or JSON, per `LOG_FORMAT`).
- **Events**: the `Type / module` column is labelled `Module`.
- **Device page**: the `Metrics+` tab is removed. Monitoring dashboards cover the same data; the `/devices/{id}/dashboard` API is unchanged.
- **Product page**: the `Reset to ESP presets` button is renamed `Reset to Presets`.

### Security
- **MQTT device ACL**: short-topic style devices are limited to their own topics; the ACL is narrower than in 1.11.0.
- **Dev JWT secret**: the platform refuses to start outside setup mode with the public development `JWT_SECRET` default. Set a real secret before upgrading.
- **Event and log scoping**: event and log account filters use each row's own `account_id`.
- **Access log secrets**: the access log records only the URL path. Query strings, including WebSocket `?token=`, are not written, and the firmware download token in `/ota/fw/{token}` is masked as `***`. Earlier builds wrote the full request URI.

### Fixed
- **Mobile layout**: fixed horizontal overflow across narrow viewports (`min-width: 0` on main flex column, responsive wrappers on all Docs, Device Groups, Device Detail and Setup tables, horizontally scrollable `.nav-tabs`, wrapping page headers and plugin rows, 2-up mobile filter selects, symmetric mobile avatar button).
- **Audit log**: an empty filter result was returned as `null`, which crashed the Audit Log page when filtering by `login_blocked`. It now returns `[]`, and the client treats a non-array response as empty.
- **Backend writes**: best-effort database writes log their failures instead of failing silently.
- **Device lookups**: refreshing one device's broker and token mapping no longer rescans every device.
- **Tests**: temporary directory cleanup retries on Windows, where SQLite can keep files locked.
- **Retention**: the hourly cleanup failed on `ingest_dedup` with `no such column: id` on every run, so deduplication rows were never removed. Rows are now deleted by their composite key.
- **Device groups**: product and tag groups showed no member devices.

### Upgrade notes
- Set `JWT_SECRET` (or `AUTH_JWT_SECRET`) before starting 1.12.0; the platform will not start with the public development default.
- CoAP is enabled by default: UDP `:5683` and DTLS `:5684` are opened. Restrict them with a firewall, or set `COAP_ENABLED=false`, if the platform should not accept CoAP.
- Migration `009_perf_indexes.sql` runs on startup.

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
