# Device messaging protocol

[Русская версия](../ru/19-device-protocol.md)

The single contract between firmware and the platform: MQTT (native `short` style, primary) and CoAP. This page describes what the code does; transport details are in [04-mqtt.md](04-mqtt.md) and [18-coap.md](18-coap.md), and the product schema for metrics, attributes and RPC methods is in [09-product-schema.md](09-product-schema.md).

Notation: **↑** device → platform, **↓** platform → device. `{product}` and `{device}` are the product and device IDs.

---

## 1. Device identity

| Item | Format | Used for |
|---|---|---|
| `{product}` | `[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}` | Username, full topic, PSK identity |
| `{device}` | same format, unique within the product | Username, full topic, PSK identity |
| Access token | string, shown once; the database stores its SHA-256 | MQTT password, CoAP `?token=` |
| DTLS PSK (dedicated) | 64 hex characters = 32 bytes; issued with `dtls_psk: true` (on create or `POST /api/v1/devices/{id}/token/rotate`) | CoAP DTLS |
| deviceSecret | `alink` style only, shown once | alink HMAC password, legacy PSK |
| `topic_style` | `short` (default), `full`, `alink`, `thingsboard` | Topic and auth format |

Rotating the token issues new credentials (and a new PSK if the dedicated key is on) and drops the active session. A disabled device fails authentication.

---

## 2. MQTT: connect and ACL (`short` style)

| Parameter | Value |
|---|---|
| Address | TCP `:1883`, TLS `:8883`, WebSocket `:8083` (subprotocol `mqtt`) |
| Username | `{product}.{device}` |
| Password | access token |
| Client ID | any; the device is identified by username |
| Version | MQTT 3.1.1 / 5; MQTT 5 topic aliases are supported |
| QoS | uplink 0 or 1; downlink always QoS 1, not retained (effective QoS = min(1, subscription QoS)) |

ACL for `short`:

| Action | Allowed |
|---|---|
| PUBLISH | only uplink mnemonics under `v1/me/…` or `v1/…`, and the device's own `iot/v1/{product}/{device}/up/…` |
| SUBSCRIBE | only `v1/me/a/res`, `v1/me/a/upd`, `v1/me/r/req`, `v1/me/r/cres`, `v1/me/n/res`, `v1/me/o/upd`, `v1/me/o/can` (or below them), and the device's own `iot/v1/{product}/{device}/down/…` |
| Denied | wildcard subscriptions `v1/me/#`, `v1/me/+`, subscribing to uplink topics, publishing to downlink topics, other devices' topics, `$…`, the rules bus |

Device publishes never enter the broker topic tree: devices cannot see each other, and the retain flag is ignored.

---

## 3. Topic and resource map

Full topic: `iot/v1/{product}/{device}/` + the tail from the "Full" column. For short-style uplinks, `v1/{mnemonic}` without `me` is also accepted; downlinks always arrive on `v1/me/…`.

| Function | Dir | MQTT short | MQTT full | CoAP |
|---|---|---|---|---|
| Status | ↑ | `v1/me/s` | `up/status` | `POST /v1/s` |
| Telemetry | ↑ | `v1/me/t` | `up/telemetry/data` | `POST /v1/t` |
| Event | ↑ | `v1/me/e` | `up/events/post` | `POST /v1/e` |
| Logs | ↑ | `v1/me/l` | `up/logs/report` | `POST /v1/l` |
| Reported attributes | ↑ | `v1/me/a` | `up/attributes/report` | `POST /v1/a` |
| Attribute request | ↑ | `v1/me/a/req` | `up/attributes/request` | — (`GET /v1/a` returns desired only) |
| Attribute response | ↓ | `v1/me/a/res` | `down/attributes/response` | `2.05` reply to `GET /v1/a` |
| Desired attributes | ↓ | `v1/me/a/upd` | `down/attributes/update` | `GET /v1/a/upd` |
| Platform RPC call | ↓ | `v1/me/r/req` | `down/rpc/request` | `GET /v1/r/cmd` |
| Device RPC reply | ↑ | `v1/me/r/res` | `up/rpc/response` | `POST /v1/r/res` |
| Device-initiated RPC | ↑ | `v1/me/r/creq` | `up/rpc/request` | — |
| Reply to device RPC | ↓ | `v1/me/r/cres` | `down/rpc/response` | — |
| NTP request | ↑ | `v1/me/n/req` | `up/ntp/request` | `GET` or `POST /v1/ntp` |
| NTP response | ↓ | `v1/me/n/res` | `down/ntp/response` | `2.05` reply to `/v1/ntp` |
| Firmware version | ↑ | `v1/me/o/ver` | `up/ota/version` | `POST /v1/o/ver` |
| OTA query | ↑ | `v1/me/o/q` | `up/ota/query` | — |
| OTA progress | ↑ | `v1/me/o/p` | `up/ota/progress` | `POST /v1/o/prog` |
| OTA update | ↓ | `v1/me/o/upd` | `down/ota/update` | `GET /v1/o/upd` |
| OTA cancel | ↓ | `v1/me/o/can` | `down/ota/cancel` | `GET /v1/o/upd` (same resource) |

---

## 4. Messages

### Status ↑

| Payload | Effect |
|---|---|
| `{"online": false, "reason": "sleep"}` | Offline immediately with that reason (default `lwt`) |
| `{"online": true}` or any other uplink | Online |

Online: an established MQTT session or any uplink. Offline: session drop (reason `disconnect` or the connection error text), an explicit `{"online": false}`, or the CoAP idle timeout. **The broker publishes the Last Will itself, bypassing ingest, so its payload is never read.** A Will is harmless, but the offline reason always comes from the disconnect.

### Telemetry ↑

| Form | Example | Timestamp |
|---|---|---|
| Flat object | `{"temperature": 23.5, "on": true}` | receive time; keys `ts` and `values` are dropped |
| Object with `values` | `{"ts": 1710000000000, "values": {"temperature": 23.5}}` | `ts`, ms |
| Array (batch) | `[{"ts": 1710000000000, "values": {"t": 23.5}}, {"ts": 1710000001000, "values": {"t": 23.7}}]` | each item's `ts`, ms |

Value types: number → `value_num`, bool → `value_bool`, string → `value_text`, object/array/`null` → JSON text. An array item without `values` stores nothing. A byte-identical payload from the same device within 2 s is dropped.

### Attributes

**Reported ↑** (`v1/me/a`): flat object, merged per key:
```json
{"firmwareVersion": "1.2.3", "features": ["applets"], "rssi": -61}
```
A string `firmwareVersion` updates the device's `fw_version`.

**Desired ↓** (`v1/me/a/upd`): **only the changed keys** (a delta), not the full state:
```json
{"interval": 30}
```
The platform itself sends `logsEnabled` and `logLevel` when log collection is configured on the device page.

**Request ↑** (`v1/me/a/req`) → **response ↓** (`v1/me/a/res`). `id` is echoed as sent (string or number); `["*"]` means all keys; a section you omit is left out of the response:
```json
{"id": 1, "reported": ["firmwareVersion"], "desired": ["*"]}
```
```json
{"id": 1, "reported": {"firmwareVersion": "1.2.3"}, "desired": {"interval": 30}}
```

### RPC platform → device

| Step | Topic | Payload |
|---|---|---|
| ↓ call | `v1/me/r/req` | `{"id": 42, "method": "reboot", "params": {"delay": 5}}` |
| ↑ reply | `v1/me/r/res` | `{"id": 42, "code": 0, "message": "ok", "data": {}}` |

- `id` is a sequential integer (uint32); the reply may carry it as a number or a numeric string.
- `code: 0` means success (`ok`); anything else is `error`. Put the result in `data`.
- Timeout is 30 s (`RPC_DEFAULT_TIMEOUT_MS`, or the call's `timeout_ms`); after it the call is marked `timeout` / `408` and a late reply is ignored.
- `rpc-list` (alias `rpc_list`) is a built-in method that returns the device's method catalog (each parameter: `{type, required, default?}`); the dashboard calls it on online devices. The method schema is in [09-product-schema.md](09-product-schema.md).

### RPC device → platform

| Step | Topic | Payload |
|---|---|---|
| ↑ call | `v1/me/r/creq` | `{"id": "q1", "method": "issueUploadUrl", "params": {}}` |
| ↓ reply | `v1/me/r/cres` | `{"id": "q1", "code": 0, "message": "ok", "data": {"url": "https://…/upload/{product}/{device}", "expires_in": 3600}}` |

Only `issueUploadUrl` is implemented. Any other method gets `{"code": 501, "message": "not implemented", "data": null}`. **The returned URL has no handler on the server** (see [§10](#10-known-gaps-and-pitfalls)).

### NTP

↑ `v1/me/n/req`: `{"id": 1, "deviceSendTime": 1710000000000}` → ↓ `v1/me/n/res`:
```json
{"id": 1, "deviceSendTime": 1710000000000, "serverRecvTime": 1710000000012, "serverSendTime": 1710000000015}
```
Clock offset: `((serverRecvTime − deviceSendTime) + (serverSendTime − deviceRecvTime)) / 2`.

### Events ↑

```json
{"id": "evt-001", "ts": 1710000000000, "type": "alarm", "severity": "warning", "code": "OVERTEMP", "message": "Temperature exceeded", "data": {"t": 85.3}}
```
All fields are optional. `type` and `severity` default to `info`, `ts` to receive time. An identical payload within 2 s is dropped.

### Logs ↑

One object or an array of `{ts, level, module, code, message, context}`; all fields are optional. A `ts` in seconds is promoted to ms; `0` and values before 2020 are replaced with receive time. A repeat within 2 s is dropped only when the batch carries an explicit `ts`.

### OTA

| Step | Topic | Payload |
|---|---|---|
| ↑ version | `v1/me/o/ver` | `{"version": "1.2.3", "module": "main"}` |
| ↑ query | `v1/me/o/q` | `{"version": "1.2.3", "module": "main"}` |
| ↓ update | `v1/me/o/upd` | `{"url": "https://…/ota/fw/{token}.bin", "version": "1.3.0", "module": "main", "size": 524288, "sha256": "…", "signMethod": "sha256", "sign": "…", "force": false}` |
| ↑ progress | `v1/me/o/p` | `{"step": 45, "module": "main", "desc": "downloading"}` |
| ↓ cancel | `v1/me/o/can` | `{"module": "main", "reason": "…"}` |

- `module` defaults to `main`.
- `o/ver` updates `fw_version` and the reported `firmwareVersion` / `otaModule`; with auto-OTA on (product and device) it starts a job for the module's latest firmware. **`o/ver` does not close a job.**
- `o/q` starts a job when the module's latest firmware differs from `version`; an already active job is sent again.

| `step` | Job status |
|---|---|
| `< 0` | `failed` |
| `0…100` | `running` |
| `≥ 101` | `done` |

A cancel from the platform sets the job to `cancelled` (step `-4`).

---

## 5. CoAP / DTLS

| Parameter | Value |
|---|---|
| Ports | UDP `:5683` (`COAP_ADDR`), DTLS `:5684` (`COAP_DTLS_ADDR`) |
| Formats | JSON (`Content-Format: 50`, default), CBOR (`60`); the reply is CBOR on `Accept: 60` or a CBOR request |
| Block-wise | RFC 7959 (`Block1` / `Block2`) |
| Codes | POST → `2.04`; data → `2.05`; `4.01` unauthorized; `4.00` bad payload; `4.05` wrong method; `4.04` unknown path |

**Authentication.** Plain UDP: `?token={access_token}` on every request, or the paths `/api/v1/{token}/telemetry` and `/api/v1/{token}/attributes`. DTLS: the client PSK identity is `{product}.{device}`, the server hint is `cogitor-iot` (safe to ignore), cipher suites `TLS_PSK_WITH_AES_128_CCM_8`, `TLS_PSK_WITH_AES_128_GCM_SHA256`; no token is needed on requests.

**PSK bytes** (the `dtls.psk` credential field always looks like 64 hex characters):

| Device | Key for the DTLS stack |
|---|---|
| Dedicated PSK issued (`dtls_psk`) | the hex-decoded 32 bytes |
| `alink` style, no dedicated PSK | the ASCII bytes of deviceSecret |
| Otherwise (legacy) | the 64 ASCII bytes of the lowercase hex `SHA-256(access_token)`, **not** decoded |

**Downlink.** `GET` with `Observe: 0` on `/v1/a/upd`, `/v1/r/cmd` or `/v1/o/upd` registers an observer: a `2.05` with `{}` arrives at once, then notifications. `Observe: 1` deregisters. A plain `GET` (polling) returns the oldest queued message (`2.05`), or `2.04` when the queue is empty. OTA update and cancel share the `/v1/o/upd` resource; a cancel has no `url`.

| Downlink queue | Behavior |
|---|---|
| Size | 32 messages per resource; on overflow the oldest is dropped |
| Storage | memory only, lost on server restart |
| When it fills | only while the device is active on CoAP: it made a request since server start and has not hit the idle timeout |
| Observer | on registration the queue is flushed to it; on a send error the message goes back to the queue |

**Idle.** No requests for 180 s (`COAP_IDLE_TIMEOUT_SEC`) → offline (`coap_timeout`), and **the device's queues and observers are deleted**. An active Observe does not count as activity. `POST /v1/s {"online": false}` goes offline at once.

Not available over CoAP: attribute request (`a/req`, reported cannot be read back), device-initiated RPC (`r/creq`), OTA query (`o/q`). The RPC reply is the same `{id, code, message, data}` as on MQTT.

---

## 6. Dialects

`alink` and `thingsboard` are supported for existing firmware; the style is pinned to the device explicitly and never auto-detected. Topics, auth and payloads are in [04-mqtt.md → Device styles (dialects)](04-mqtt.md#device-styles-dialects).

| Dialect | Missing compared with native |
|---|---|
| `alink` | status, reported-attribute report, device-initiated RPC |
| `thingsboard` | status, events, logs, NTP, OTA, device-initiated RPC; protobuf v2 RPC and `v2/fw/…` |

---

## 7. Applets and scripts (RPC)

Applets are driven by ordinary RPC calls (`r/req` → `r/res`, `code: 0` required, 30 s timeout per call). The device announces its capabilities in reported attributes:

| Reported key | Meaning |
|---|---|
| `features` | `applets` shows the Applets tab; `script` the script editor; `lang:lua`, `lang:wasm` the languages |
| `script` | `{"editable": true, "langs": ["lua"]}`; `editable` allows uploads, `langs` (when present) overrides `lang:*` |
| `transport` | `{"active": "mqtt", "available": ["mqtt", "coap"]}`; its presence marks the embed family (ESP32), otherwise STM32 |
| `apps` | STM32: `{"name": "state"}`; embed: `{"name": {"kind", "state", "ram", "version"}}` |

| Method / `action` | Params | Purpose |
|---|---|---|
| `applet` / `list` | — | `data.applets`: `[{name, state, ram, refs, kind, version}]` |
| `applet` / `start`, `stop`, `restart` | `name` | Control; `message: "scheduled"` means deferred |
| `applet` / `create`, `destroy` | `name` | embed builtin applets |
| `applet` / `remove` | `name` | Remove |
| `applet` / `info` | `name` | Manifest and metadata |
| `applet` / `transport.set` | `transport` | Switch transport (embed); `408` does not mean failure |
| `applet` / `config-set` | `name`, `config` | embed config, JSON ≤ 2048 bytes |
| `applet` / `install-begin` | `name`, `file` (`app`\|`json`), `size`, `crc32` | Start install, file ≤ 65536 bytes |
| `applet` / `install-chunk` | `seq`, `crc32`, `data` | base64, ≤ 192 bytes before encoding (STM32) |
| `applet` / `install-end`, `install-abort` | — | Finish / abort install |
| `applet` / `source-begin` | `name`, `lang`, `size`, `sha256` | Start script source upload |
| `applet` / `source-chunk` | `name`, `offset`, `data` | base64, ≤ 384 bytes before encoding; reply `data.received` |
| `applet` / `source-commit` | `name`, `manifest` | Manifest: `name`, `title`, `version`, `kind: "script"`, `lang`, `abi` (default `1`) |
| `applet` / `source-abort` | `name` | Abort upload |
| `applet` / `source-get` | `name`, `offset`, `max: 384` | Reply: `lang`, `size`, `sha256`, `offset`, `length`, `eof`, `content` (base64), `manifest` (at `offset: 0`) |
| `applet-config` / `get` | `name` | STM32; the UI allows saving only when the reply has a `config` object |
| `applet-config` / `set` | `name`, `config`, `autostart?` | STM32, JSON ≤ 127 bytes |
| `cmd` | `line` | Console; reply `data.text`. The UI sends only `PING`, `APPS`, `LS flash`, `LS flash apps`, `LS sd`, `BOOT` |

CRC-32 is IEEE 802.3, 8 hex characters. Applet name: `^[a-z0-9_-]{1,15}$`, not `iot`. The names `mqtt`, `coap`, `metrics`, `ota`, `led`, `lua`, `wasm`, `iot` are reserved: a script cannot be created or edited under them.

---

## 8. The rules bus is not for devices

The topics `platform/v1/events/{account}/…` and `platform/v1/commands/{account}/…` are for Node-RED and external plugins (username `extplg_…`). The device ACL refuses them. Device data reaches the bus automatically after ingest. See [06-automation.md](06-automation.md).

---

## 9. Recommended boot sequence (MQTT `short`)

1. CONNECT: `username={product}.{device}`, `password={token}`. A Will is optional.
2. SUBSCRIBE at QoS 1 to the downlinks you need: `v1/me/r/req`, `v1/me/a/upd`, `v1/me/a/res`, `v1/me/o/upd`, `v1/me/o/can`, `v1/me/n/res`, `v1/me/r/cres`. Wait for SUBACK.
3. `v1/me/n/req` → set the clock from `v1/me/n/res`.
4. `v1/me/a`: reported attributes such as `firmwareVersion` and `features`.
5. `v1/me/o/ver`: the current version.
6. `v1/me/a/req` with `"desired": ["*"]`: apply desired values sent before the subscription.
7. `v1/me/o/q`: pick up an OTA job sent before the subscription.
8. Main loop: `t`, `e`, `l`; answer every `r/req` within 30 s.
9. OTA: download `url`, verify `sha256`, send `o/p` with `step` 0…100; once the new image runs, send `o/ver` and `o/p` with `step: 101`. On failure send `step < 0`. Ignore an update whose version equals the running one.

---

## 10. Known gaps and pitfalls

| Issue | Effect | What to do |
|---|---|---|
| 2 s dedup | Identical telemetry or events within 2 s are lost | Add `ts` or a counter |
| `ts` in flat telemetry | Ignored; receive time is used | Use `{ts, values}` |
| Downlink before SUBSCRIBE | Short downlinks reach only sessions with a matching subscription. On going online the platform immediately sends pending OTA and `logsEnabled` / `logLevel`; before the subscription they are lost and the OTA job stays `running` | Steps 6–7 of §9 |
| Subscription at QoS 0 | Downlinks arrive at QoS 0 | Subscribe at QoS 1 |
| LWT | The Will payload is not read | The offline reason is `disconnect` |
| Retain | Ignored | — |
| Closing OTA | Only `step ≥ 101`; `o/ver` does not close the job | Always send the final progress |
| PSK hex vs ASCII | `dtls.psk` is always 64 hex characters, but a dedicated key is decoded and a legacy one is not | §5, PSK table |
| CoAP queue | Memory only, 32 per resource; dropped on restart and after 180 s idle | Poll more often than the idle timeout |
| `issueUploadUrl` | The URL `/upload/{product}/{device}` has no handler: the request falls through to the web UI (`index.html`, `200`) or gets `404`, and nothing is stored | Do not use it for uploads |
| CoAP lacks `a/req`, `r/creq`, `o/q` | Reported cannot be read back; OTA cannot be requested | Use MQTT or auto-OTA |
