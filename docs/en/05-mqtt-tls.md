# MQTT over TLS

By default, MQTT traffic between devices and the platform is **unencrypted** (port 1883). For production deployments — especially over public networks — TLS should be enabled.

The platform supports two modes:
- **Server-side TLS** (standard) — encrypts traffic, device verifies the server certificate
- **Mutual TLS** (mTLS, optional) — server additionally verifies each device's certificate (TLS listener `:8883` only). Off by default; enable with `MQTT_TLS_CLIENT_AUTH=require`

---

## Quick start

```bash
# 1. Generate certificates
make gen-mqtt-tls

# 2. Set environment variables
export MQTT_TLS_CERT=./certs/mqtt/cert.pem
export MQTT_TLS_KEY=./certs/mqtt/key.pem

# 3. Start the platform
./bin/platform
```

The TLS listener starts on `MQTT_TLS_ADDR` (default `:8883`).

Plain MQTT (`:1883`) remains available — devices without TLS continue connecting as before.

---

## Configuration

| Variable | YAML key | Default | Description |
|----------|----------|---------|-------------|
| `MQTT_TLS_ADDR` | `mqtt.tls_addr` | `:8883` | Listen address for MQTT-over-TLS |
| `MQTT_TLS_CERT` | `mqtt.tls_cert` | — | Path to server certificate (PEM) |
| `MQTT_TLS_KEY` | `mqtt.tls_key` | — | Path to server private key (PEM) |
| `MQTT_TLS_CA` | `mqtt.tls_ca` | — | Path to the CA certificate devices trust. Served at `/api/v1/mqtt/ca.pem`. Setting it does **not** enable mTLS |
| `MQTT_TLS_CLIENT_AUTH` | `mqtt.tls_client_auth` | `none` | Client certificates on `:8883`: `none` (token auth only), `request` (verify a certificate if one is presented), `require` (mutual TLS, needs `MQTT_TLS_CA`) |

TLS is enabled when **both** `MQTT_TLS_CERT` and `MQTT_TLS_KEY` are set.
Without them, only plain MQTT (`:1883`) and WebSocket (`:8083`) are available.

**Path resolution**: certificate paths may be absolute (`/etc/certs/cert.pem`) or relative.
Relative paths are resolved in order:
1. Current working directory
2. Source root (detected via `runtime.Caller` — works in `go run` / IDE)
3. Executable directory (Docker/systemd with certs next to binary)

### config.yml example

```yaml
mqtt:
  addr: ":1883"
  ws_addr: ":8083"
  tls_addr: ":8883"
  tls_cert: "/opt/iot-platform/etc/certs/mqtt/cert.pem"
  tls_key: "/opt/iot-platform/etc/certs/mqtt/key.pem"
  tls_ca: "/opt/iot-platform/etc/certs/mqtt/ca.pem"      # CA that devices trust (does not enable mTLS)
  # tls_client_auth: "require"                            # uncomment for mutual TLS
  broker_host_public: "192.168.1.22"
```

---

## Certificate generation

### Using the script (recommended)

```bash
make gen-mqtt-tls              # generates to ./certs/mqtt/
make gen-mqtt-tls DIR=certs    # custom output directory
```

This creates:
- `ca.pem` / `ca-key.pem` — self-signed CA (valid 10 years)
- `cert.pem` / `key.pem` — server certificate signed by the CA (valid 1 year)
- `client.pem` / `client-key.pem` — client certificate for mutual TLS (valid 1 year)

### Using the setup wizard

On first start the setup wizard can generate certificates via `POST /api/v1/setup/generate-tls` (`{ "hosts"?: [...], "dir"? }`). Put every name devices use to reach the broker in the wizard field **Certificate host names**, for example the `BROKER_HOST_PUBLIC` value `iot-mqtt.example.com`. The server certificate has the first name as CN and all names in the SAN, plus `localhost` and `127.0.0.1`. The broker host already saved in the wizard is added automatically. Default directory: `/opt/iot-platform/etc/certs/mqtt`. It creates only `ca.pem`, `cert.pem` (server) and `key.pem`; it does **not** create a client certificate — use `make gen-mqtt-tls` or openssl for mTLS. The CA is self-signed and is not in public trust stores: clients must trust `ca.pem` (or `GET /api/v1/mqtt/ca.pem`). The CA private key is saved as `ca-key.pem` (0600) so later server certificates can be issued under the same CA. Keep it offline: anyone who has it can sign certificates for the broker.

### Using openssl directly

```bash
# CA
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -keyout ca-key.pem -out ca.pem -days 3650 -nodes \
  -subj "/CN=Cogitor IoT CA"

# Server cert
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -keyout key.pem -out server.csr -nodes \
  -subj "/CN=iot.local"
openssl x509 -req -in server.csr -CA ca.pem -CAkey ca-key.pem \
  -CAcreateserial -out cert.pem -days 365
rm server.csr ca.srl

# Client cert (for mutual TLS)
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -keyout client-key.pem -out client.csr -nodes \
  -subj "/CN=device-client"
openssl x509 -req -in client.csr -CA ca.pem -CAkey ca-key.pem \
  -CAcreateserial -out client.pem -days 365
rm client.csr ca.srl
```

---

## Device provisioning

Device credentials are returned only by `POST /api/v1/devices` (create) and
`POST /api/v1/devices/{id}/token/rotate`. When TLS is enabled, they automatically contain the TLS port:

```json
{
  "broker_port": 8883,
  "provision": {
    "cogitor": {
      "host": "192.168.1.22",
      "port": 8883,
      "tls": true
    }
  }
}
```

### CA certificate download

### Regenerating certificates after setup

Platform admins can reissue the broker certificate without re-running the wizard:

```bash
curl -X POST https://iot.example.com/api/v1/mqtt/tls/regenerate \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"hosts":["iot-mqtt.example.com"]}'
```

- The files at `MQTT_TLS_CERT`, `MQTT_TLS_KEY` and `MQTT_TLS_CA` are replaced. They must be absolute paths. `ca-key.pem` is read from the directory of `MQTT_TLS_CA`.
- Names already on the current certificate are kept. Requested hosts and the broker host (`BROKER_HOST_PUBLIC`) are added.
- The default keeps the CA, so devices need no change. This needs `ca-key.pem`; a CA created before the key was saved must be replaced with `"new_ca": true`.
- `"new_ca": true` creates a new CA. Every device must trust the new `ca.pem` first; update the firmware before you switch.
- The response has paths, the CA SHA-256 fingerprint and `restart_required: true`. The broker reads its certificate at start, so restart the platform to apply.
- Calls are audited (`regenerate` on `mqtt_tls`).

`GET /api/v1/mqtt/ca.pem` (public, no auth) returns the file configured in `MQTT_TLS_CA`.
If `MQTT_TLS_CA` is not set, it returns `404`; in that case distribute `ca.pem` to devices yourself.

### ESP32 (standard TLS)

```cpp
#include <WiFiClientSecure.h>
#include <MQTTClient.h>

WiFiClientSecure net;
MQTTClient client(2048);

// Server CA verification
net.setCACert(ca_cert_pem);

client.begin("192.168.1.22", 8883, net);
client.connect("product.device", "product.device", token);
```

### ESP32 (mutual TLS)

```cpp
// Additionally — client cert + key
net.setCACert(ca_cert_pem);
net.setCertificate(client_cert_pem);
net.setPrivateKey(client_key_pem);

client.begin("192.168.1.22", 8883, net);
client.connect("product.device", "product.device", token);
```

The `ca_cert_pem` (and `client_cert_pem`, `client_key_pem` for mTLS) must be embedded
in the firmware as C strings or loaded from a partition.

---

## Mutual TLS

mTLS is off by default: devices authenticate with their token only. It is enabled with
`MQTT_TLS_CLIENT_AUTH`:
- `require` — every client connecting to the TLS listener (`:8883`) must present a valid certificate signed by `MQTT_TLS_CA`. Connections without one are rejected.
- `request` — a certificate is verified when the client presents one; clients without one still connect with their token.

`MQTT_TLS_CA` on its own only publishes the CA. Plain MQTT (`:1883`) and WebSocket (`:8083`) never check client certificates.

```bash
export MQTT_TLS_CERT=./certs/mqtt/cert.pem
export MQTT_TLS_KEY=./certs/mqtt/key.pem
export MQTT_TLS_CA=./certs/mqtt/ca.pem
export MQTT_TLS_CLIENT_AUTH=require    # mutual TLS; omit for token-only devices
```

Devices must be provisioned with `client.pem` + `client-key.pem` embedded in firmware.

---

## Docker deployment

The container's etc folder (`/opt/iot-platform/etc`) is a host bind mount. Put the files into
`<host etc dir>/certs/mqtt/` (`./iot/etc/certs/mqtt/` with the root `docker-compose.yml` defaults) and pass the paths —
in `platform.env` for Compose, or with `-e`:

```bash
docker run -d --name iot-platform-go \
  -p 8080:8080 -p 1883:1883 -p 8083:8083 -p 8883:8883 \
  -v "$PWD/iot/data:/opt/iot-platform/lib" \
  -v "$PWD/iot/etc:/opt/iot-platform/etc" \
  -e MQTT_TLS_CERT=/opt/iot-platform/etc/certs/mqtt/cert.pem \
  -e MQTT_TLS_KEY=/opt/iot-platform/etc/certs/mqtt/key.pem \
  darvik80/iot-platform:latest
```

The process runs as user `platform` (uid 1000), so the mounted `key.pem` must be readable by that uid.

Bare-metal / systemd: put the files in `/opt/iot-platform/etc/certs/mqtt/` and set `mqtt.tls_cert` / `mqtt.tls_key`
in `config.yml` (or the `MQTT_TLS_*` environment variables).

Don't forget to expose port 8883 if devices connect over TLS.

---

## Ports summary

| Port | Protocol | Encryption | When enabled |
|------|----------|------------|--------------|
| 1883 | MQTT TCP | none | Always |
| 8083 | MQTT WebSocket | none | On by default |
| 8883 | MQTT TCP + TLS | TLS 1.2+ | When cert+key configured |

Plain MQTT (`:1883`) remains available alongside TLS. Devices that do not support TLS
can continue connecting on the plain port.

See also: [04-mqtt.md](04-mqtt.md) — MQTT protocol, [12-deploy-vds.md](12-deploy-vds.md) — TLS via nginx.
