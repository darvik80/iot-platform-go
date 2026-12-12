# Changelog

All notable changes to Cogitor IoT Platform are documented in this file.

## [1.12.1] - 2026-12-12

Hotfix release for the platform stall observed on the 512 MB production droplet: one SQLite connection shared by REST reads, telemetry ingest, audit writes and the alert evaluator turned every dashboard refresh into queue time.

### Fixed
- **Database pool**: `DATABASE_MAX_OPEN_CONNS` / `DB_MAX_OPEN_CONNS` is now applied instead of being parsed and dropped. SQLite defaults to 4 connections (WAL readers run in parallel), PostgreSQL to 8 open / 2 idle. SQLite on `:memory:` stays pinned to one connection, where a pool would hand each caller a separate empty database.
- **Single writer on SQLite**: statements that may write (`Exec`, `Begin`) pass through an application-level writer gate, so widening the pool does not produce concurrent write attempts; SELECTs stay lock-free. A transaction releases the gate exactly once, which keeps the deferred-`Rollback`-after-`Commit` pattern used across the services from deadlocking.
- **Write durability vs. latency**: SQLite opens with `synchronous(NORMAL)`, the documented pairing for WAL. Committed transactions survive an application crash; a commit no longer fsyncs, which is what made the writer crawl on cloud disks.
- **RPC waits**: a caller-supplied `timeout_ms` is clamped to `RPC_MAX_TIMEOUT_MS` (default 300 s) instead of parking a goroutine and a `pending` row for as long as the client asks. An abandoned caller (client disconnect, HTTP write deadline) now releases the wait through its request context — the MCP bridge previously discarded it — and the call stays `pending` so a late device reply still closes it.
- **Dashboard load**: the device detail page refetched three queries on every telemetry sample, status flip, broker event and OTA progress message of *any* device in the account. Events are now filtered to the device being viewed and batched; the OTA page keeps its event-driven refresh but batches it too. Both pages fall back to polling only while the WebSocket is down.

### Added
- **Runtime profiling**: `METRICS_PPROF=true` serves `/debug/pprof/` on the scrape listener, so CPU, heap and goroutine profiles can be taken on a 512 MB host without opening another port. Off by default.

### Changed
- `HTTP_SLOW_REQUEST_MS` (default `2000`): requests at or above this latency are logged at WARN as `slow request`, so a saturated database is visible in `web.log` without a metrics scrape.
- Rules-bus fan-out and internal inline publishes are logged at DEBUG instead of INFO (~41 k lines per 32 h on the production instance). The Transport page event feed is unchanged.

## [1.12.0] - 2026-12-06

### Added
- **CoAP transport**: embedded CoAP server on UDP (`COAP_ADDR`, default `:5683`) and DTLS PSK (`COAP_DTLS_ADDR`, default `:5684`), with JSON and CBOR payloads. Devices post telemetry, attributes, events, logs, status, NTP and RPC replies; downlinks are pushed with Observe (RFC 7641) or fetched by polling for sleepy devices. Configuration: `COAP_ENABLED`, `COAP_IDLE_TIMEOUT_SEC`, `COAP_PUBLIC_PORT`, `COAP_DTLS_PUBLIC_PORT`. See [CoAP protocol](docs/en/18-coap.md).
- **Transport page**: one navigation item with **MQTT** and **CoAP** tabs (`/transport?tab=mqtt|coap`). `/mqtt` and `/coap` redirect to the matching tab. The CoAP tab shows listener status, active devices and CoAP events.
- **DTLS PSK credentials**: the credentials dialog, `create_device` and `rotate_device_token` (MCP) return a DTLS block (PSK identity, key, ports, `coaps` URI).
- **MCP tools**: `get_coap_status`, `list_events`, `list_logs`, `list_firmware`, `start_ota`, `list_ota_jobs`, `cancel_ota`. All are account-scoped; write tools require operator or admin and are audited.
- **Device list**: server-side paging and sortable columns; filters for product, device group, status, transport, tag and last seen; bulk enable and disable; transport badges. `GET /api/v1/devices` accepts `limit`, `offset`, `sort`, `dir`, `group_id`, `transport`, `tag`, `stale_secs` and returns `X-Total-Count`.
- **Audit log**: `from`/`to` range, free-text search (`q`), "load more" and CSV export of loaded rows. `GET /api/v1/audit-log` accepts `offset`, `user_id`, `from`, `to`, `q` and returns `X-Total-Count`.
- **Failed sign-in auditing**: `login_failed` and `login_blocked` entries in the audit log. Passwords are never stored.
- **Light theme**: switch between Dark, Light and Auto (system) in the user menu, or toggle Dark/Light from the top bar. Preference is persisted in `localStorage` without flash on reload.
- **Docs**: CoAP connection section, Transport monitoring and Applets in the in-app documentation; CoAP diagnostics and Applets in the README; refreshed architecture diagram and dashboard screenshots (including Applets list and console).
- **Applets tab**: shown when the device reports `features: ["applets"]`. Unified **List / Console / Install** chrome for ESP32 and STM32 (embed-framework). List shows state, RAM and references with start, stop, restart and remove; Details edits nested `manifest.properties` (objects/arrays via PluginForm) and autostart (`applet-config` `set`); Lua source editor when `manifest.ui` has panel `editor` or `lang=lua` (`source-put` / `source-get`, ≤ 16 KiB, 192-byte chunks). Install and update of `.app` / `.json` over RPC with progress and cancel. Operator console (`cmd`) accepts wire `data.text` / `data.reply` and state aliases (`running`/`stopped`, `enabled`/`disabled`). Embed devices also expose transport switch, create/destroy for builtins, and kind/language; config writes are capped (STM32 127 B, embed 2 KiB). Read-only when offline or the role is viewer.
- **Per-component log files**: `LOG_DIR` writes `web.log` (HTTP access), `mqtt.log` (broker) and `platform.log` (everything else) next to stdout. Each file rotates at 50 MiB and keeps 5 backups.
- **Device groups**: the page lists member devices for each group, and product and tag groups resolve their members.
- **Mobile tables**: data tables render as cards below 768 px, with each cell labelled by its column header.
- **DTLS PSK per device**: opt-in `dtls_psk` on device create and token rotation issues a separate 32-byte PSK (64 hex characters), returned in the credentials. Devices without it keep the token-derived key, so existing STM32 firmware is unaffected. Migration `010_dtls_psk.sql`.

### Changed
- **Automation**: the packaged / embedded Node-RED editor is removed from the platform shell. Use an external Node-RED (or other plugin) over the MQTT rules bus with **Settings → External plugins** credentials (`extplg_…`). Optional Compose profile `nodered` remains for a sidecar.
- **CoAP presence**: `COAP_IDLE_TIMEOUT_SEC` default is now `180` (was `120`). An Observe registration no longer keeps a silent device online. The device goes `offline` after 180 seconds without any message from it.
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
- **Monitoring**: tag-scoped series expand through indexed `device_tags` with hard expansion caps so widgets keep a stable color per series.

### Security
- **MQTT device ACL**: short-topic style devices are limited to their own topics; the ACL is narrower than in 1.11.0.
- **Dev JWT secret**: the platform refuses to start outside setup mode with the public development `JWT_SECRET` default. Set a real secret before upgrading.
- **Event and log scoping**: event and log account filters use each row's own `account_id`.
- **Access log secrets**: the access log records only the URL path. Query strings, including WebSocket `?token=`, are not written, and the firmware download token in `/ota/fw/{token}` is masked as `***`. Earlier builds wrote the full request URI.

### Fixed
- **MQTT TLS client certificates**: `MQTT_TLS_CA` no longer requires client certificates. Previously it turned on mutual TLS on `:8883`, and the setup wizard's **Generate** filled that field, so tokens alone stopped working right after generating certificates. Client certificates are now set with `MQTT_TLS_CLIENT_AUTH`: `none` (default), `request` (verify a certificate if one is presented) or `require` (mutual TLS). An invalid value or `require` without `MQTT_TLS_CA` stops startup.
- **MQTT TLS regeneration**: `POST /api/v1/mqtt/tls/regenerate` (platform admins) reissues the broker certificate at `MQTT_TLS_CERT`/`KEY`/`CA` after setup. The default keeps the CA and existing names; `new_ca: true` creates a new CA. Responses report `restart_required`. The CA key is needed for the default mode, so CAs created before this release must be replaced with `new_ca`. Calls are audited.
- **MQTT TLS certificate names**: the setup wizard's `generate-tls` used only the browser's host name for the certificate CN and SAN, so the broker host devices use (`BROKER_HOST_PUBLIC`) was often missing. The wizard now has a **Certificate host names** field, the certificate covers every listed name plus `localhost` and `127.0.0.1`, and the broker host saved in the wizard is added automatically. The request accepts `hosts` (a list); `host` still works. The CA private key is now saved as `ca-key.pem` (0600) so later certificates can be issued under the same CA.
- **Applet configuration on STM32**: the Save button and autostart toggle are disabled when the firmware's `applet-config` reply has no `config` object. Older firmware used to report a successful save that stored nothing. STM32 config writes are limited to 127 bytes.
- **Mobile layout**: fixed horizontal overflow across narrow viewports (`min-width: 0` on main flex column, responsive wrappers on all Docs, Device Groups, Device Detail and Setup tables, horizontally scrollable `.nav-tabs`, wrapping page headers and plugin rows, 2-up mobile filter selects, symmetric mobile avatar button).
- **Audit log**: an empty filter result was returned as `null`, which crashed the Audit Log page when filtering by `login_blocked`. It now returns `[]`, and the client treats a non-array response as empty.
- **Backend writes**: best-effort database writes log their failures instead of failing silently.
- **Device lookups**: refreshing one device's broker and token mapping no longer rescans every device.
- **Tests**: temporary directory cleanup retries on Windows, where SQLite can keep files locked.
- **Retention**: the hourly cleanup failed on `ingest_dedup` with `no such column: id` on every run, so deduplication rows were never removed. Rows are now deleted by their composite key.
- **Device groups**: product and tag groups showed no member devices.

### Upgrade notes
- MQTT mutual TLS is off unless `MQTT_TLS_CLIENT_AUTH=require` is set. If you relied on `MQTT_TLS_CA` to require client certificates, add that variable on upgrade.
- Set `JWT_SECRET` (or `AUTH_JWT_SECRET`) before starting 1.12.0; the platform will not start with the public development default.
- CoAP is enabled by default: UDP `:5683` and DTLS `:5684` are opened. Restrict them with a firewall, or set `COAP_ENABLED=false`, if the platform should not accept CoAP.
- Migration `009_perf_indexes.sql` runs on startup.
- Migration `010_dtls_psk.sql` adds `devices.dtls_psk`. Existing devices keep the token-derived DTLS key until they are created or rotated with `dtls_psk` enabled.
- If CoAP devices send less often than every 3 minutes, raise `COAP_IDLE_TIMEOUT_SEC` (the old default was 120).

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
