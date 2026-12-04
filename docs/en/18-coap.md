# CoAP Protocol (RFC 7252)

Cogitor IoT Platform includes an embedded **CoAP** server alongside MQTT, supporting plain UDP (`:5683`) and DTLS PSK (`:5684`), **JSON** and **CBOR** payloads, **Observe (RFC 7641)** push downlinks, and **polling** for sleepy devices.

---

## Configuration

| Variable | Default | Description |
|---|---|---|
| `COAP_ENABLED` | `true` | Enable embedded CoAP server |
| `COAP_ADDR` | `:5683` | Plain UDP listen address (empty disables UDP) |
| `COAP_DTLS_ADDR` | `:5684` | CoAPS (DTLS PSK) listen address (empty disables DTLS) |
| `COAP_IDLE_TIMEOUT_SEC` | `180` | Mark CoAP device `offline` after this many seconds without any message from it. An active Observe registration does not count as activity, so a silent device goes offline even while observing |
| `COAP_PUBLIC_PORT` | `0` | Public UDP port announced in settings (`0` = listen port) |
| `COAP_DTLS_PUBLIC_PORT` | `0` | Public DTLS port announced in settings (`0` = listen port) |

---

## Authentication

1. **Plain UDP (`coap://host:5683`)**:
   - Query parameter: `?token=<device_access_token>` (e.g., `coap://host:5683/v1/t?token=<token>`)
   - ThingsBoard-compatible path: `/api/v1/<token>/telemetry` and `/api/v1/<token>/attributes`
2. **DTLS PSK (`coaps://host:5684`)**:
   - `PSKIdentityHint`: `<product_id>.<device_id>`
   - `PSK`, in order of precedence:
     1. the device's own 32-byte key (64 hex characters) when DTLS PSK issuing is enabled for the device (`dtls_psk` on create, or on token rotation); the key is returned in the device credentials
     2. `device.alink_secret` if configured
     3. `SHA-256(access_token)` (hex). This is the default and what existing STM32 firmware uses
   - No `?token=` query parameter is required once the DTLS handshake succeeds.

Payloads that do not fit into one datagram use CoAP block-wise transfer (RFC 7959). Uploads with `Block1` are reassembled by the server before the handler runs, and responses are sliced when the request carries `Block2`.

---

## Payload Formats

- **JSON** (`Content-Format: 50`, default) — identical schemas to MQTT (`v1/me/...`).
- **CBOR** (`Content-Format: 60`) — automatically decoded to JSON for platform ingest. If the client sends `Accept: 60` (`application/cbor`) or sends a CBOR request, responses are encoded in CBOR.

---

## Resource Reference

| Capability | Method & Path | Notes |
|---|---|---|
| Telemetry | `POST /v1/t` | `CON` or `NON`; returns `2.04 Changed` |
| Reported attributes | `POST /v1/a` | Merges reported attributes |
| Desired attributes | `GET /v1/a` | Returns current desired attributes in `2.05 Content` |
| Events | `POST /v1/e` | Discrete device incident |
| Logs | `POST /v1/l` | Single log object or JSON/CBOR array |
| Status / heartbeat | `POST /v1/s` | `{"online":false,"reason":"..."}` marks offline immediately |
| NTP time sync | `GET` or `POST /v1/ntp` | Returns `deviceSendTime`, `serverRecvTime`, `serverSendTime` |
| RPC reply | `POST /v1/r/res` | Completes pending `InvokeRPC` call (`{"id":1,"code":0,"result":{...}}`) |
| OTA version / progress | `POST /v1/o/ver`, `POST /v1/o/prog` | Same payload as MQTT `v1/me/o/ver` and `v1/me/o/prog` |
| Downlink: desired | `GET /v1/a/upd` | `Observe: 0` for push, or plain `GET` to poll queued updates |
| Downlink: RPC command | `GET /v1/r/cmd` | `Observe: 0` for push, or plain `GET` to poll queued commands |
| Downlink: OTA | `GET /v1/o/upd` | `Observe: 0` for push, or plain `GET` to poll queued OTA jobs |

---

## Monitoring

Dashboard **Transport → CoAP** tab (`GET /api/v1/coap`): listener status, active devices (remote address, observers, queued messages) and the CoAP event trail (resource, severity, details). Device-side CoAP sessions are also shown on the device page under **Connection**.

---

## Examples (`coap-client`)

```bash
# Send telemetry (JSON)
coap-client -m post -t 50 -e '{"temp":23.4,"hum":48}' \
  "coap://192.168.1.22:5683/v1/t?token=<TOKEN>"

# Fetch desired attributes
coap-client -m get "coap://192.168.1.22:5683/v1/a?token=<TOKEN>"

# Observe RPC commands (RFC 7641)
coap-client -m get -s 60 "coap://192.168.1.22:5683/v1/r/cmd?token=<TOKEN>"

# Send telemetry over DTLS PSK
coap-client -m post -t 50 -u "sensor.coap1" -k "<PSK>" -e '{"temp":23.4}' \
  "coaps://192.168.1.22:5684/v1/t"
```
