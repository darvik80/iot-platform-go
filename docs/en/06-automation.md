# Automation (Node-RED)

The automation editor ships in the `iot-platform` package. The `iot-platform-automation` unit runs Node-RED on `127.0.0.1:1880`, and the platform proxies it onto the **Automation** page. The editor joins the rules bus as an external plugin: after the setup wizard the package writes the credentials itself. [Package](#package) lists the files and units. The rules bus is unchanged (see [Node-RED MQTT credentials](#node-red-mqtt-credentials)).

## Integration guide

The dashboard **Settings** page includes an **Automation & Integrations** section (admin-only) that provides:

- Brief description of the rules bus
- MQTT topic templates for your account
- Quick copy button for topic patterns
- Link to this documentation

To access the MQTT topic template for your account:

1. Navigate to **Settings** in the dashboard
2. Scroll to **Automation & Integrations** section
3. Click **Copy MQTT topic template** to get the topic pattern for your account

The topic template uses your account slug: `platform/v1/events/{account_slug}/...`

## Multi-account topics

With multi-account tenancy, rules bus events are scoped to the account. Event topics follow this pattern (`{kind}` is one of `status`, `telemetry`, `event`, `attributes/reported`, `attributes/desired`, `rpc/result`, `ota`, `log`):

```
platform/v1/events/{account_slug}/{product_id}/{device_id}/status
platform/v1/events/{account_slug}/{product_id}/{device_id}/telemetry
platform/v1/events/{account_slug}/{product_id}/{device_id}/attributes/reported
platform/v1/events/{account_slug}/{product_id}/{device_id}/attributes/desired
platform/v1/events/{account_slug}/{product_id}/{device_id}/event
platform/v1/events/{account_slug}/{product_id}/{device_id}/rpc/result
platform/v1/events/{account_slug}/{product_id}/{device_id}/ota
platform/v1/events/{account_slug}/{product_id}/{device_id}/log
```

Commands (contract):

```
platform/v1/commands/{account_slug}/{product_id}/{device_id}/rpc
platform/v1/commands/{account_slug}/{product_id}/{device_id}/attributes/desired
platform/v1/commands/{account_slug}/{product_id}/{device_id}/ota
```

The broker ACL lets an external plugin (like Node-RED) **subscribe** only to its own account's events: `platform/v1/events/{account_slug}/#`. A bare `platform/v1/events/#` (or any filter outside the account's subtree) is rejected with `acl_deny`.

For **publishing**, the ACL allows only `platform/v1/commands/{account_slug}/#` of the plugin's own account, and the platform resolves `{product_id}/{device_id}` inside that account. Commands for other accounts are rejected with `acl_deny`; the legacy slug-less form `platform/v1/commands/{product_id}/{device_id}/…` is no longer accepted.

## Rules bus

### Events (platform → Node-RED)

Example telemetry envelope:

```json
{
  "ts": 1451649600512,
  "product_id": "esp32-cam",
  "device_id": "cam-001",
  "keys": { "temperature": 22.5, "humidity": 61 }
}
```

### Commands (Node-RED → platform)

Account-scoped topics (the slug must be the plugin's own account):

```
platform/v1/commands/{account_slug}/{product_id}/{device_id}/rpc
platform/v1/commands/{account_slug}/{product_id}/{device_id}/attributes/desired
platform/v1/commands/{account_slug}/{product_id}/{device_id}/ota
```

RPC command (platform allocates device-facing `id`):

```json
{
  "method": "reboot",
  "params": { "delayMs": 1000 },
  "timeout_ms": 30000,
  "correlation_id": "nr-flow-1"
}
```

Alternatively call REST `POST /api/v1/devices/{id}/rpc` with a Bearer token.

For **per-device** behavior (LED garland, schedule, etc.) use [device plugins](07-internal-plugins.md) instead of a Node-RED flow.

## Node-RED MQTT credentials

Connect Node-RED to the **platform** MQTT port (`MQTT_ADDR`, default `:1883`), not a separate broker.

Node-RED has no dedicated MQTT user: the old `nodered_mqtt_user` / `nodered_mqtt_pass` settings were removed (migration `010_drop_nodered_creds.sql`). Instead, register an **external plugin** (Dashboard → Settings → External Plugins, or `POST /api/v1/plugins/external`) named e.g. `nodered`, then use its generated `MQTT User` (`extplg_{account_slug}_{plugin_id}`) and `MQTT Password` in Node-RED MQTT nodes. Such a client may subscribe to `platform/v1/events/{account_slug}/#` and publish to `platform/v1/commands/...`.

**Never** put device access tokens into Node-RED flows.

### Creating a plugin in the dashboard

1. Log in to the dashboard as **admin**.
2. **Settings** → **External Plugins** block (bottom of the page).
3. Fill in:
   - `Plugin ID` — short name, e.g. `nodered`
   - `Name` — display name, e.g. `Node-RED`
   - `Description` — optional
4. Click **Create plugin**.

A modal "Plugin created — save credentials!" will appear with one-time credentials (no API token is issued):

| Field | Example | Purpose |
|-------|---------|---------|
| Plugin ID | `nodered` | plugin identifier |
| MQTT User | `extplg_acme_nodered` | username for MQTT (`extplg_{account_slug}_{plugin_id}`) |
| MQTT Password | `ext_plg_…` | password (shown **once**) |
| MQTT Broker | `192.168.1.22:1883` | platform broker address |
| Rules Bus | `platform/v1` | topic prefix; the modal also shows the subscribe/publish templates for your account (the publish template includes the slug — in v1.0.x drop it, see the warning above) |

Click **Copy all** and save the credentials — the password won't be shown again. If lost — **Regenerate MQTT** in the plugins table (`POST /api/v1/plugins/external/{id}/regenerate-mqtt`) issues a new password; the username does not change.

### Configuring the MQTT node in Node-RED

1. Double-click **MQTT Connection** → **Edit connection node**.
2. Tabs `Server` / `Security`:
   - **Server**: `platform` when both services run from `docker-compose.yml`, otherwise the platform host (`host.docker.internal` / LAN IP). The Cogitor bus nodes use `MQTT_BROKER_HOST` and port `1883` themselves; set the same host here only for a stock `mqtt` node. **Port**: `1883`
   - TLS (optional): **Port**: `8883`, enable *Enable TLS* — see [05-mqtt-tls.md](05-mqtt-tls.md)
3. Tab **Security**:
   - **User ID**: `MQTT User` from the creation step (`extplg_…`)
   - **Password**: `MQTT Password` from the creation step
4. **Done** → **Deploy**.

### Allowed topics (ACL)

The plugin client can:

- **subscribe** to its own account's events: `platform/v1/events/{account_slug}/#` (the slug is the middle part of the MQTT user `extplg_{account_slug}_{plugin_id}`)
- **publish** commands to its own account's devices: `platform/v1/commands/{account_slug}/…`

| Direction | Topic |
|-----------|-------|
| events (read) | `platform/v1/events/{account_slug}/{product}/{device}/telemetry` |
| events (read) | `platform/v1/events/{account_slug}/{product}/{device}/status` |
| events (read) | `platform/v1/events/{account_slug}/+/+/{kind}` or `platform/v1/events/{account_slug}/#` |
| commands (write) | `platform/v1/commands/{account_slug}/{product}/{device}/rpc` |
| commands (write) | `platform/v1/commands/{account_slug}/{product}/{device}/attributes/desired` |
| commands (write) | `platform/v1/commands/{account_slug}/{product}/{device}/ota` |

Denied: `platform/v1/events/#`, `#`, `+`, other accounts' `platform/v1/events/{other_slug}/…` and `platform/v1/commands/{other_slug}/…`, slug-less `platform/v1/commands/{product}/{device}/…`. The plugin has **no access** to device topics (`iot/v1/…`, `v1/…`) — only the rules bus.

### Verification

1. **Deploy** in Node-RED — the MQTT node should show a green `connect` status.
2. Dashboard → **Transport** → **MQTT**: the *Connected clients* table should show a row with kind = `plugin` and username `extplg_{account_slug}_{plugin_id}`; the plugin status in Settings → External Plugins becomes `online`.

### Troubleshooting

| Symptom | Cause | Fix |
|---------|-------|-----|
| `not authorized` in Node-RED log | wrong `MQTT User` / `MQTT Password` | re-copy credentials; if lost — **Regenerate MQTT** |
| `auth_fail … external plugin bad password` | password doesn't match the hash | **Regenerate MQTT** and update the node |
| `acl_deny` on subscribe | filter is `platform/v1/events/#`, `#`, `+` or another account's slug | subscribe to `platform/v1/events/{account_slug}/#` (or narrower) |
| `acl_deny` on publish | topic outside `platform/v1/commands/{account_slug}/` (no slug or another account's slug) | publish under `platform/v1/commands/{account_slug}/{product}/{device}/…` |
| `command … unknown device` in MQTT log | no such `{product}/{device}` in the plugin's account | check product/device IDs in the dashboard of that account |
| `:1883` won't connect, port busy | another broker (Mosquitto/RabbitMQ/WinNAT) | stop it or change `MQTT_ADDR` |

## Example flow

`deploy/nodered/flows.json` opens a **Cogitor** tab: an `iot event` node is already subscribed to every device's telemetry in the account and wired to a debug node. The **Cogitor** palette also has `iot rpc`, `iot desired` and `iot ota`. The shared `iot bus` config connects on its own: host `MQTT_BROKER_HOST`, port `MQTT_BROKER_PORT`, user and password `IOT_MQTT_USER` / `IOT_MQTT_PASS` (the external plugin credentials, never a device token), slug `ACCOUNT_SLUG`. Topics are built as `platform/v1/events/{ACCOUNT_SLUG}/…` and `platform/v1/commands/{ACCOUNT_SLUG}/…`.

The stock Node-RED nodes stay in the palette. A function node can read `global.get("cogitor").accountSlug` and `global.get("cogitor").rulesBus`. Extra nodes still install through the Palette Manager into that runtime's data directory.

The package installs the nodes at `/opt/iot-platform/etc/automation/nodes` and copies the flow to `/opt/iot-platform/lib/automation/flows.json` once. A later upgrade leaves that flow in place.

The editor is the dashboard page **Automation**. The package runs Node-RED on `127.0.0.1:1880`, and the platform unit sets `NODERED_UPSTREAM=http://127.0.0.1:1880`. The platform proxies that address onto the same origin, under `/automation/ui`, and the shell shows the editor full-bleed. The browser does not open port 1880. A signed cookie from the logged-in session authorizes the proxy. `editor.css` restyles the editor to the Cogitor surfaces and hides the Node-RED title. Nginx in front of the platform must forward `Upgrade` / `Connection` on `/` (or at least on `/automation/ui`) — otherwise the editor shows **Lost connection to server, reconnecting…**. The sample site in [12-deploy-vds.md](12-deploy-vds.md) does that.

## Package

`make deb` puts the editor into `iot-platform_<version>_amd64.deb`. The package carries its own Node.js 20 and Node-RED 4.0.9 under `/opt/iot-platform/automation`, so the server does not need a `nodejs` apt package. After `dpkg -i` the package enables `iot-platform` and `iot-platform-automation`.

| Item | Location |
|------|----------|
| Runtime | `/opt/iot-platform/automation` |
| Settings, nodes, flow template | `/opt/iot-platform/etc/automation` |
| Flows, credentials, Palette Manager nodes | `/opt/iot-platform/lib/automation` |
| Bus credentials | `/opt/iot-platform/etc/automation.env` |
| Editor unit | `iot-platform-automation.service` |
| Log | `/var/log/iot-platform/automation.log` |

The editor listens only on `127.0.0.1:1880`. After the setup wizard the platform registers the external plugin `nodered` on the first active account and writes `automation.env`: broker host `127.0.0.1`, the MQTT port, the slug, user `extplg_{slug}_nodered` and the password. The editor unit waits for that file and then starts. A complete file is left untouched. To issue a new password, delete the `IOT_MQTT_PASS` line and restart `iot-platform`, then `iot-platform-automation`.

The installed editor serves the first account.

A local `docker compose --profile nodered` remains available for development and is described in [13-deploy-docker.md](13-deploy-docker.md). Product installation and configuration go through the package.

`NODERED_MQTT_USER` and `NODERED_MQTT_PASSWORD` are gone. The platform does not read them, and migration `010_drop_nodered_creds.sql` dropped `nodered_mqtt_user` / `nodered_mqtt_pass`. The editor connects as an external plugin, and the package writes the credentials.
