# MQTT over TLS

По умолчанию MQTT-трафик между устройствами и платформой идёт **без шифрования** (порт 1883). Для production-развёртываний, особенно через публичные сети, необходимо включить TLS.

Платформа поддерживает два режима:
- **Серверный TLS** (стандартный) — шифрование трафика, устройство проверяет сертификат сервера
- **Взаимный TLS** (mTLS, опционально) — дополнительно сервер проверяет сертификат каждого устройства (только на TLS-слушателе `:8883`). По умолчанию выключен; включается через `MQTT_TLS_CLIENT_AUTH=require`

---

## Быстрый старт

```bash
# 1. Сгенерировать сертификаты
make gen-mqtt-tls

# 2. Установить переменные окружения
export MQTT_TLS_CERT=./certs/mqtt/cert.pem
export MQTT_TLS_KEY=./certs/mqtt/key.pem

# 3. Запустить платформу
./bin/platform
```

TLS-слушатель запускается на `MQTT_TLS_ADDR` (по умолчанию `:8883`).

Обычный MQTT (`:1883`) остаётся работать — устройства без TLS продолжают подключаться как раньше.

---

## Конфигурация

| Переменная | YAML-ключ | По умолчанию | Описание |
|-----------|-----------|-------------|----------|
| `MQTT_TLS_ADDR` | `mqtt.tls_addr` | `:8883` | Адрес слушателя MQTT-over-TLS |
| `MQTT_TLS_CERT` | `mqtt.tls_cert` | — | Путь к серверному сертификату (PEM) |
| `MQTT_TLS_KEY` | `mqtt.tls_key` | — | Путь к приватному ключу (PEM) |
| `MQTT_TLS_CA` | `mqtt.tls_ca` | — | Путь к CA-сертификату, которому доверяют устройства. Отдаётся по `/api/v1/mqtt/ca.pem`. Сам по себе **не** включает mTLS |
| `MQTT_TLS_CLIENT_AUTH` | `mqtt.tls_client_auth` | `none` | Клиентские сертификаты на `:8883`: `none` (только токен), `request` (проверять, если сертификат предъявлен), `require` (взаимный TLS, нужен `MQTT_TLS_CA`) |

TLS включён, когда установлены **оба** `MQTT_TLS_CERT` и `MQTT_TLS_KEY`.
Без них доступны только обычный MQTT (`:1883`) и WebSocket (`:8083`).

**Разрешение путей**: пути сертификатов могут быть абсолютными (`/etc/certs/cert.pem`) или относительными.
Относительные пути определяются в порядке:
1. Текущий рабочий каталог
2. Исходный каталог (через `runtime.Caller` — работает в `go run` / IDE)
3. Каталог исполняемого файла (Docker/systemd)

### Пример config.yml

```yaml
mqtt:
  addr: ":1883"
  ws_addr: ":8083"
  tls_addr: ":8883"
  tls_cert: "/opt/iot-platform/etc/certs/mqtt/cert.pem"
  tls_key: "/opt/iot-platform/etc/certs/mqtt/key.pem"
  tls_ca: "/opt/iot-platform/etc/certs/mqtt/ca.pem"      # CA, которому доверяют устройства (mTLS не включает)
  # tls_client_auth: "require"                            # раскомментировать для взаимного TLS
  broker_host_public: "192.168.1.22"
```

---

## Генерация сертификатов

### Скриптом (рекомендуется)

```bash
make gen-mqtt-tls              # генерация в ./certs/mqtt/
make gen-mqtt-tls DIR=certs    # другой каталог
```

Создаёт:
- `ca.pem` / `ca-key.pem` — самоподписанный CA (действителен 10 лет)
- `cert.pem` / `key.pem` — серверный сертификат, подписанный CA (действителен 1 год)
- `client.pem` / `client-key.pem` — клиентский сертификат для взаимного TLS (действителен 1 год)

### Мастером настройки

При первом запуске мастер настройки может сгенерировать сертификаты через `POST /api/v1/setup/generate-tls` (`{ "hosts"?: [...], "dir"? }`). В поле мастера **Certificate host names** укажите все имена, по которым устройства подключаются к брокеру, например значение `BROKER_HOST_PUBLIC` — `iot-mqtt.example.com`. У серверного сертификата CN — первое имя, а в SAN попадают все имена, плюс `localhost` и `127.0.0.1`. Имя брокера, уже сохранённое в мастере, добавляется автоматически. Каталог по умолчанию: `/opt/iot-platform/etc/certs/mqtt`. Создаются только `ca.pem`, `cert.pem` (серверный) и `key.pem`; клиентский сертификат **не** создаётся — для mTLS используйте `make gen-mqtt-tls` или openssl. CA самоподписан и не входит в публичные хранилища доверия: клиенты должны доверять `ca.pem` (или `GET /api/v1/mqtt/ca.pem`). Закрытый ключ CA сохраняется в `ca-key.pem` (0600), чтобы последующие серверные сертификаты выпускались под тем же CA. Храните его офлайн: любой, у кого он есть, может подписывать сертификаты брокера.

### Через openssl

```bash
# CA
openssl req -x509 -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -keyout ca-key.pem -out ca.pem -days 3650 -nodes \
  -subj "/CN=Cogitor IoT CA"

# Серверный сертификат
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -keyout key.pem -out server.csr -nodes \
  -subj "/CN=iot.local"
openssl x509 -req -in server.csr -CA ca.pem -CAkey ca-key.pem \
  -CAcreateserial -out cert.pem -days 365
rm server.csr ca.srl

# Клиентский сертификат (для взаимного TLS)
openssl req -newkey ec -pkeyopt ec_paramgen_curve:prime256v1 \
  -keyout client-key.pem -out client.csr -nodes \
  -subj "/CN=device-client"
openssl x509 -req -in client.csr -CA ca.pem -CAkey ca-key.pem \
  -CAcreateserial -out client.pem -days 365
rm client.csr ca.srl
```

---

## Подключение устройств

Учётные данные устройства возвращают только `POST /api/v1/devices` (создание) и `POST /api/v1/devices/{id}/token/rotate`. Когда TLS включён, в них автоматически подставляется TLS-порт:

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

### Скачивание CA-сертификата

### Перевыпуск сертификатов после установки

Платформенный админ может перевыпустить серверный сертификат брокера без повторного запуска мастера:

```bash
curl -X POST https://iot.example.com/api/v1/mqtt/tls/regenerate \
  -H "Authorization: Bearer $TOKEN" -H "Content-Type: application/json" \
  -d '{"hosts":["iot-mqtt.example.com"]}'
```

- Файлы по `MQTT_TLS_CERT`, `MQTT_TLS_KEY` и `MQTT_TLS_CA` заменяются. Пути должны быть абсолютными. `ca-key.pem` читается из каталога `MQTT_TLS_CA`.
- Имена из текущего сертификата сохраняются. Добавляются запрошенные хосты и имя брокера (`BROKER_HOST_PUBLIC`).
- По умолчанию CA сохраняется, устройствам ничего менять не нужно. Нужен `ca-key.pem`; CA, созданный до того, как ключ начали сохранять, заменяется через `"new_ca": true`.
- `"new_ca": true` создаёт новый CA. Все устройства сначала должны доверять новому `ca.pem`: обновите прошивку до переключения.
- В ответе пути, SHA-256 отпечаток CA и `restart_required: true`. Брокер читает сертификат при старте, поэтому перезапустите платформу.
- Вызовы попадают в аудит (`regenerate` над `mqtt_tls`).

`GET /api/v1/mqtt/ca.pem` (публичный, без авторизации) отдаёт файл, указанный в `MQTT_TLS_CA`.
Если `MQTT_TLS_CA` не задан, возвращается `404`; в этом случае передайте `ca.pem` на устройства самостоятельно.

### ESP32 (стандартный TLS)

```cpp
#include <WiFiClientSecure.h>
#include <MQTTClient.h>

WiFiClientSecure net;
MQTTClient client(2048);

// Проверка серверного сертификата
net.setCACert(ca_cert_pem);

client.begin("192.168.1.22", 8883, net);
client.connect("product.device", "product.device", token);
```

### ESP32 (взаимный TLS)

```cpp
// Дополнительно — клиентский сертификат + ключ
net.setCACert(ca_cert_pem);
net.setCertificate(client_cert_pem);
net.setPrivateKey(client_key_pem);

client.begin("192.168.1.22", 8883, net);
client.connect("product.device", "product.device", token);
```

`ca_cert_pem` (и `client_cert_pem`, `client_key_pem` для mTLS) должны быть встроены в прошивку как C-строки или загружены из partition.

---

## Взаимный TLS (mTLS)

mTLS по умолчанию выключен: устройства авторизуются только токеном. Включается через `MQTT_TLS_CLIENT_AUTH`:
- `require` — каждый клиент, подключающийся к TLS-слушателю (`:8883`), обязан предъявить сертификат, подписанный `MQTT_TLS_CA`. Без него подключение отклоняется.
- `request` — сертификат проверяется, если клиент его предъявил; клиенты без сертификата подключаются по токену.

Сам по себе `MQTT_TLS_CA` только публикует CA. Обычный MQTT (`:1883`) и WebSocket (`:8083`) клиентские сертификаты не проверяют.

```bash
export MQTT_TLS_CERT=./certs/mqtt/cert.pem
export MQTT_TLS_KEY=./certs/mqtt/key.pem
export MQTT_TLS_CA=./certs/mqtt/ca.pem
export MQTT_TLS_CLIENT_AUTH=require    # взаимный TLS; уберите для устройств только с токеном
```

Устройства должны быть обеспечены `client.pem` + `client-key.pem`, встроенными в прошивку.

---

## Docker-развёртывание

Папка etc контейнера (`/opt/iot-platform/etc`) — bind-монтирование с хоста. Положите файлы в `<папка etc на хосте>/certs/mqtt/` (`./iot/etc/certs/mqtt/` при настройках по умолчанию корневого `docker-compose.yml`) и передайте пути — в `platform.env` для Compose или через `-e`:

```bash
docker run -d --name iot-platform-go \
  -p 8080:8080 -p 1883:1883 -p 8083:8083 -p 8883:8883 \
  -v "$PWD/iot/data:/opt/iot-platform/lib" \
  -v "$PWD/iot/etc:/opt/iot-platform/etc" \
  -e MQTT_TLS_CERT=/opt/iot-platform/etc/certs/mqtt/cert.pem \
  -e MQTT_TLS_KEY=/opt/iot-platform/etc/certs/mqtt/key.pem \
  darvik80/iot-platform:latest
```

Процесс работает от пользователя `platform` (uid 1000), поэтому смонтированный `key.pem` должен быть доступен этому uid на чтение.

Bare-metal / systemd: положите файлы в `/opt/iot-platform/etc/certs/mqtt/` и задайте `mqtt.tls_cert` / `mqtt.tls_key` в `config.yml` (или переменные окружения `MQTT_TLS_*`).

Не забудьте открыть порт 8883 наружу, если устройства подключаются через TLS.

---

## Сводка портов

| Порт | Протокол | Шифрование | Когда включён |
|------|----------|-----------|---------------|
| 1883 | MQTT TCP | нет | Всегда |
| 8083 | MQTT WebSocket | нет | По умолчанию |
| 8883 | MQTT TCP + TLS | TLS 1.2+ | При настройке cert+key |

Обычный MQTT (`:1883`) остаётся доступным вместе с TLS. Устройства без поддержки TLS могут продолжать подключаться на обычный порт.

См. также: [04-mqtt.md](04-mqtt.md) — MQTT-протокол, [12-deploy-vds.md](12-deploy-vds.md) — TLS через nginx.
