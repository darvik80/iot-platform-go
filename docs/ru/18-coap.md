# Протокол CoAP (RFC 7252)

Cogitor IoT Platform включает встроенный **CoAP**-сервер наряду с MQTT: plain UDP (`:5683`) и DTLS PSK (`:5684`), форматы **JSON** и **CBOR**, push-доставку **Observe (RFC 7641)** и **polling** для спящих устройств.

---

## Конфигурация

| Переменная | По умолчанию | Описание |
|---|---|---|
| `COAP_ENABLED` | `true` | Включить встроенный CoAP-сервер |
| `COAP_ADDR` | `:5683` | Адрес plain UDP (пусто — отключить UDP) |
| `COAP_DTLS_ADDR` | `:5684` | Адрес CoAPS поверх DTLS PSK (пусто — отключить DTLS) |
| `COAP_IDLE_TIMEOUT_SEC` | `180` | Переводить CoAP-устройство в `offline`, если от него не было ни одного сообщения за это время. Активная подписка Observe не считается активностью: молчащее устройство уходит в `offline`, даже если подписано |
| `COAP_PUBLIC_PORT` | `0` | Публичный UDP-порт в настройках (`0` = порт прослушивания) |
| `COAP_DTLS_PUBLIC_PORT` | `0` | Публичный DTLS-порт в настройках (`0` = порт прослушивания) |

---

## Аутентификация

1. **Plain UDP (`coap://host:5683`)**:
   - Query-параметр: `?token=<access_token>` (например, `coap://host:5683/v1/t?token=<token>`)
   - ThingsBoard-совместимый путь: `/api/v1/<token>/telemetry` и `/api/v1/<token>/attributes`
2. **DTLS PSK (`coaps://host:5684`)**:
   - `PSKIdentityHint`: `<product_id>.<device_id>`
   - `PSK`, по приоритету:
     1. собственный 32-байтный ключ устройства (64 hex-символа), если для устройства включена выдача DTLS PSK (`dtls_psk` при создании или при ротации токена); ключ возвращается в учётных данных устройства
     2. `device.alink_secret` (если задан)
     3. `SHA-256(access_token)` (hex). Это значение по умолчанию, его использует текущая прошивка STM32
   - После успешного DTLS handshake передавать `?token=` в каждом запросе не нужно.

Полезные нагрузки, которые не помещаются в одну датаграмму, передаются блочно по RFC 7959. Загрузки с `Block1` сервер собирает до вызова обработчика, а ответы режутся, если запрос содержит `Block2`.

---

## Форматы payload

- **JSON** (`Content-Format: 50`, по умолчанию) — полностью совпадает со схемами MQTT (`v1/me/...`).
- **CBOR** (`Content-Format: 60`) — автоматически декодируется в JSON для внутреннего ingest-слоя. Если клиент передаёт `Accept: 60` (`application/cbor`) или отправляет запрос в CBOR, ответ также кодируется в CBOR.

---

## Справочник ресурсов

| Функция | Метод и путь | Примечание |
|---|---|---|
| Телеметрия | `POST /v1/t` | `CON` или `NON`; ответ `2.04 Changed` |
| Reported-атрибуты | `POST /v1/a` | Объединение reported-атрибутов |
| Desired-атрибуты | `GET /v1/a` | Текущие desired-атрибуты в `2.05 Content` |
| События | `POST /v1/e` | Дискретное событие устройства |
| Логи | `POST /v1/l` | Один объект или массив JSON/CBOR |
| Статус / heartbeat | `POST /v1/s` | `{"online":false,"reason":"..."}` сразу переводит в offline |
| Синхронизация времени (NTP) | `GET` или `POST /v1/ntp` | Возвращает `deviceSendTime`, `serverRecvTime`, `serverSendTime` |
| Ответ на RPC | `POST /v1/r/res` | Завершает ожидающий `InvokeRPC` (`{"id":1,"code":0,"result":{...}}`) |
| OTA версия / прогресс | `POST /v1/o/ver`, `POST /v1/o/prog` | Payload аналогичен MQTT `v1/me/o/ver` и `v1/me/o/prog` |
| Downlink: desired | `GET /v1/a/upd` | `Observe: 0` для push или обычный `GET` для polling |
| Downlink: RPC команда | `GET /v1/r/cmd` | `Observe: 0` для push или обычный `GET` для polling |
| Downlink: OTA | `GET /v1/o/upd` | `Observe: 0` для push или обычный `GET` для polling |

---

## Мониторинг

Вкладка **Транспорт → CoAP** в дашборде (`GET /api/v1/coap`): состояние сервера, активные устройства (адрес, наблюдатели, сообщения в очереди) и лента событий CoAP (ресурс, важность, детали). CoAP-сессии устройства также видны на его странице в блоке **Подключение**.

---

## Примеры (`coap-client`)

```bash
# Отправка телеметрии (JSON)
coap-client -m post -t 50 -e '{"temp":23.4,"hum":48}' \
  "coap://192.168.1.22:5683/v1/t?token=<TOKEN>"

# Получение desired-атрибутов
coap-client -m get "coap://192.168.1.22:5683/v1/a?token=<TOKEN>"

# Подписка на RPC-команды (Observe, RFC 7641)
coap-client -m get -s 60 "coap://192.168.1.22:5683/v1/r/cmd?token=<TOKEN>"

# Отправка телеметрии через DTLS PSK
coap-client -m post -t 50 -u "sensor.coap1" -k "<PSK>" -e '{"temp":23.4}' \
  "coaps://192.168.1.22:5684/v1/t"
```
