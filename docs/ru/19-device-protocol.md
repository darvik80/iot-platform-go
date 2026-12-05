# Протокол обмена с устройством

[English version](../en/19-device-protocol.md)

Единый контракт прошивки с платформой: MQTT (нативный стиль `short`, основной) и CoAP. Описано поведение кода; подробности транспорта — в [04-mqtt.md](04-mqtt.md) и [18-coap.md](18-coap.md), схема метрик/атрибутов/RPC продукта — в [09-product-schema.md](09-product-schema.md).

Обозначения: **↑** — устройство → платформа, **↓** — платформа → устройство. `{product}`, `{device}` — идентификаторы продукта и устройства.

---

## 1. Идентичность устройства

| Сущность | Формат | Где используется |
|---|---|---|
| `{product}` | `[a-zA-Z0-9][a-zA-Z0-9._-]{0,62}` | Username, полный топик, PSK identity |
| `{device}` | тот же формат, уникален внутри продукта | Username, полный топик, PSK identity |
| Access token | строка, показывается один раз; в базе хранится SHA-256 | MQTT password, CoAP `?token=` |
| DTLS PSK (выделенный) | 64 hex-символа = 32 байта; выдаётся при `dtls_psk: true` (создание или `POST /api/v1/devices/{id}/token/rotate`) | CoAP DTLS |
| deviceSecret | только стиль `alink`, показывается один раз | HMAC-пароль alink, legacy PSK |
| `topic_style` | `short` (по умолчанию), `full`, `alink`, `thingsboard` | Формат топиков и аутентификации |

Ротация токена выдаёт новые учётные данные (и новый PSK, если выделенный ключ включён) и разрывает активную сессию. Отключённое устройство не проходит аутентификацию.

---

## 2. MQTT: подключение и ACL (стиль `short`)

| Параметр | Значение |
|---|---|
| Адрес | TCP `:1883`, TLS `:8883`, WebSocket `:8083` (подпротокол `mqtt`) |
| Username | `{product}.{device}` |
| Password | access token |
| Client ID | любой; устройство определяется по username |
| Версия | MQTT 3.1.1 / 5; в MQTT 5 поддерживаются алиасы топиков |
| QoS | uplink — 0 или 1; downlink всегда QoS 1 без retain (фактический QoS = min(1, QoS подписки)) |

ACL для `short`:

| Действие | Разрешено |
|---|---|
| PUBLISH | только uplink-мнемоники под `v1/me/…` или `v1/…` и свои `iot/v1/{product}/{device}/up/…` |
| SUBSCRIBE | только `v1/me/a/res`, `v1/me/a/upd`, `v1/me/r/req`, `v1/me/r/cres`, `v1/me/n/res`, `v1/me/o/upd`, `v1/me/o/can` (или ниже них) и свои `iot/v1/{product}/{device}/down/…` |
| Запрещено | wildcard-подписки `v1/me/#`, `v1/me/+`, подписка на uplink-топики, публикация в downlink-топики, топики других устройств, `$…`, шина правил |

Публикации устройства не попадают в дерево топиков брокера: устройства не видят друг друга, а флаг retain игнорируется.

---

## 3. Карта топиков и ресурсов

Полный топик: `iot/v1/{product}/{device}/` + окончание из колонки «Full». Для uplink в коротком стиле `v1/{мнемоника}` без `me` тоже принимается; downlink всегда приходит в `v1/me/…`.

| Функция | Напр. | MQTT short | MQTT full | CoAP |
|---|---|---|---|---|
| Статус | ↑ | `v1/me/s` | `up/status` | `POST /v1/s` |
| Телеметрия | ↑ | `v1/me/t` | `up/telemetry/data` | `POST /v1/t` |
| Событие | ↑ | `v1/me/e` | `up/events/post` | `POST /v1/e` |
| Логи | ↑ | `v1/me/l` | `up/logs/report` | `POST /v1/l` |
| Reported-атрибуты | ↑ | `v1/me/a` | `up/attributes/report` | `POST /v1/a` |
| Запрос атрибутов | ↑ | `v1/me/a/req` | `up/attributes/request` | — (`GET /v1/a` отдаёт только desired) |
| Ответ на запрос атрибутов | ↓ | `v1/me/a/res` | `down/attributes/response` | ответ `2.05` на `GET /v1/a` |
| Desired-атрибуты | ↓ | `v1/me/a/upd` | `down/attributes/update` | `GET /v1/a/upd` |
| RPC-вызов платформы | ↓ | `v1/me/r/req` | `down/rpc/request` | `GET /v1/r/cmd` |
| Ответ устройства на RPC | ↑ | `v1/me/r/res` | `up/rpc/response` | `POST /v1/r/res` |
| RPC от устройства | ↑ | `v1/me/r/creq` | `up/rpc/request` | — |
| Ответ на RPC от устройства | ↓ | `v1/me/r/cres` | `down/rpc/response` | — |
| NTP-запрос | ↑ | `v1/me/n/req` | `up/ntp/request` | `GET` или `POST /v1/ntp` |
| NTP-ответ | ↓ | `v1/me/n/res` | `down/ntp/response` | ответ `2.05` на `/v1/ntp` |
| Версия прошивки | ↑ | `v1/me/o/ver` | `up/ota/version` | `POST /v1/o/ver` |
| Запрос OTA | ↑ | `v1/me/o/q` | `up/ota/query` | — |
| Прогресс OTA | ↑ | `v1/me/o/p` | `up/ota/progress` | `POST /v1/o/prog` |
| Команда OTA | ↓ | `v1/me/o/upd` | `down/ota/update` | `GET /v1/o/upd` |
| Отмена OTA | ↓ | `v1/me/o/can` | `down/ota/cancel` | `GET /v1/o/upd` (тот же ресурс) |

---

## 4. Сообщения

### Статус ↑

| Payload | Эффект |
|---|---|
| `{"online": false, "reason": "sleep"}` | Сразу офлайн с указанной причиной (по умолчанию `lwt`) |
| `{"online": true}` или любой другой uplink | Онлайн |

Онлайн: установленная MQTT-сессия или любой uplink. Офлайн: разрыв сессии (причина `disconnect` или текст ошибки соединения), явный `{"online": false}`, для CoAP — таймаут простоя. **Last Will брокер публикует сам, мимо ingest: его payload не читается.** Will можно оставить, но причина офлайна всегда берётся из разрыва.

### Телеметрия ↑

| Форма | Пример | Метка времени |
|---|---|---|
| Плоский объект | `{"temperature": 23.5, "on": true}` | время приёма; ключи `ts` и `values` отбрасываются |
| Объект с `values` | `{"ts": 1710000000000, "values": {"temperature": 23.5}}` | `ts`, мс |
| Массив (batch) | `[{"ts": 1710000000000, "values": {"t": 23.5}}, {"ts": 1710000001000, "values": {"t": 23.7}}]` | `ts` каждого элемента, мс |

Типы значений: число → `value_num`, bool → `value_bool`, строка → `value_text`, объект/массив/`null` → JSON-текст. Элемент массива без `values` ничего не сохраняет. Байт-в-байт одинаковый payload от одного устройства в течение 2 с отбрасывается.

### Атрибуты

**Reported ↑** (`v1/me/a`) — плоский объект, слияние по ключам:
```json
{"firmwareVersion": "1.2.3", "features": ["applets"], "rssi": -61}
```
Строковый `firmwareVersion` обновляет поле `fw_version` устройства.

**Desired ↓** (`v1/me/a/upd`) — **только изменённые ключи** (дельта), не полное состояние:
```json
{"interval": 30}
```
Платформа сама присылает `logsEnabled` и `logLevel`, когда в карточке устройства настроен сбор логов.

**Запрос ↑** (`v1/me/a/req`) → **ответ ↓** (`v1/me/a/res`). `id` возвращается как есть (строка или число); `["*"]` — все ключи; не переданный раздел в ответ не попадает:
```json
{"id": 1, "reported": ["firmwareVersion"], "desired": ["*"]}
```
```json
{"id": 1, "reported": {"firmwareVersion": "1.2.3"}, "desired": {"interval": 30}}
```

### RPC платформа → устройство

| Шаг | Топик | Payload |
|---|---|---|
| ↓ вызов | `v1/me/r/req` | `{"id": 42, "method": "reboot", "params": {"delay": 5}}` |
| ↑ ответ | `v1/me/r/res` | `{"id": 42, "code": 0, "message": "ok", "data": {}}` |

- `id` — последовательное целое (uint32); в ответе допустимо число или строка с числом.
- `code: 0` — успех (`ok`), любой другой — `error`. Результат передаётся в `data`.
- Таймаут — 30 с (`RPC_DEFAULT_TIMEOUT_MS`, либо `timeout_ms` вызова); после него вызов получает `timeout` / `408`, поздний ответ игнорируется.
- `rpc-list` (алиас `rpc_list`) — встроенный метод: возвращает каталог методов устройства (параметр: `{type, required, default?}`); дашборд вызывает его у онлайн-устройства. Схема методов — в [09-product-schema.md](09-product-schema.md).

### RPC устройство → платформа

| Шаг | Топик | Payload |
|---|---|---|
| ↑ вызов | `v1/me/r/creq` | `{"id": "q1", "method": "issueUploadUrl", "params": {}}` |
| ↓ ответ | `v1/me/r/cres` | `{"id": "q1", "code": 0, "message": "ok", "data": {"url": "https://…/upload/{product}/{device}", "expires_in": 3600}}` |

Реализован только `issueUploadUrl`. Любой другой метод получает `{"code": 501, "message": "not implemented", "data": null}`. **У выданного URL нет обработчика на сервере** (см. [§10](#10-известные-ограничения)).

### NTP

↑ `v1/me/n/req`: `{"id": 1, "deviceSendTime": 1710000000000}` → ↓ `v1/me/n/res`:
```json
{"id": 1, "deviceSendTime": 1710000000000, "serverRecvTime": 1710000000012, "serverSendTime": 1710000000015}
```
Смещение часов: `((serverRecvTime − deviceSendTime) + (serverSendTime − deviceRecvTime)) / 2`.

### События ↑

```json
{"id": "evt-001", "ts": 1710000000000, "type": "alarm", "severity": "warning", "code": "OVERTEMP", "message": "Temperature exceeded", "data": {"t": 85.3}}
```
Все поля необязательны. По умолчанию `type` и `severity` = `info`, `ts` = время приёма. Одинаковый payload в течение 2 с отбрасывается.

### Логи ↑

Один объект или массив `{ts, level, module, code, message, context}`, все поля необязательны. `ts` в секундах переводится в мс; `0` и значения до 2020 года заменяются временем приёма. Повтор за 2 с отбрасывается только если в батче есть явный `ts`.

### OTA

| Шаг | Топик | Payload |
|---|---|---|
| ↑ версия | `v1/me/o/ver` | `{"version": "1.2.3", "module": "main"}` |
| ↑ запрос | `v1/me/o/q` | `{"version": "1.2.3", "module": "main"}` |
| ↓ команда | `v1/me/o/upd` | `{"url": "https://…/ota/fw/{token}.bin", "version": "1.3.0", "module": "main", "size": 524288, "sha256": "…", "signMethod": "sha256", "sign": "…", "force": false}` |
| ↑ прогресс | `v1/me/o/p` | `{"step": 45, "module": "main", "desc": "downloading"}` |
| ↓ отмена | `v1/me/o/can` | `{"module": "main", "reason": "…"}` |

- `module` по умолчанию `main`.
- `o/ver` обновляет `fw_version` и reported `firmwareVersion` / `otaModule`; при включённом авто-OTA (продукт и устройство) запускает задачу на последнюю прошивку модуля. **Задачу `o/ver` не закрывает.**
- `o/q` запускает задачу, если последняя прошивка модуля отличается от `version`; уже активная задача отправляется повторно.

| `step` | Статус задачи |
|---|---|
| `< 0` | `failed` |
| `0…100` | `running` |
| `≥ 101` | `done` |

Отмена с платформы ставит задаче `cancelled` (step `-4`).

---

## 5. CoAP / DTLS

| Параметр | Значение |
|---|---|
| Порты | UDP `:5683` (`COAP_ADDR`), DTLS `:5684` (`COAP_DTLS_ADDR`) |
| Форматы | JSON (`Content-Format: 50`, по умолчанию), CBOR (`60`); ответ в CBOR при `Accept: 60` или CBOR-запросе |
| Блочная передача | RFC 7959 (`Block1` / `Block2`) |
| Коды | POST → `2.04`; данные → `2.05`; `4.01` нет авторизации; `4.00` плохой payload; `4.05` не тот метод; `4.04` неизвестный путь |

**Аутентификация.** Plain UDP: `?token={access_token}` в каждом запросе или путь `/api/v1/{token}/telemetry` и `/api/v1/{token}/attributes`. DTLS: PSK identity клиента = `{product}.{device}`, hint сервера `cogitor-iot` (можно игнорировать), шифры `TLS_PSK_WITH_AES_128_CCM_8`, `TLS_PSK_WITH_AES_128_GCM_SHA256`; токен в запросах не нужен.

**Байты PSK** (поле `dtls.psk` в учётных данных всегда выглядит как 64 hex-символа):

| Устройство | Ключ для DTLS-стека |
|---|---|
| Выдан выделенный PSK (`dtls_psk`) | hex-декодированные 32 байта |
| Стиль `alink`, без выделенного PSK | ASCII-байты deviceSecret |
| Иначе (legacy) | 64 ASCII-байта hex-строки `SHA-256(access_token)` в нижнем регистре, **без** декодирования |

**Downlink.** `GET` с `Observe: 0` на `/v1/a/upd`, `/v1/r/cmd`, `/v1/o/upd` регистрирует наблюдателя: сразу приходит `2.05` с `{}`, затем уведомления. `Observe: 1` снимает подписку. Обычный `GET` (polling) отдаёт самое старое сообщение из очереди (`2.05`) или `2.04`, если очередь пуста. Команда и отмена OTA приходят в один ресурс `/v1/o/upd`: у отмены нет `url`.

| Очередь downlink | Поведение |
|---|---|
| Размер | 32 сообщения на ресурс; при переполнении выбрасывается самое старое |
| Хранение | только в памяти, теряется при перезапуске сервера |
| Когда наполняется | только пока устройство активно по CoAP: был запрос после старта сервера и не истёк таймаут простоя |
| Наблюдатель | при регистрации очередь выгружается в него; при ошибке отправки сообщение возвращается в очередь |

**Простой.** Нет запросов 180 с (`COAP_IDLE_TIMEOUT_SEC`) → офлайн (`coap_timeout`), **очереди и наблюдатели устройства удаляются**. Активный Observe активностью не считается. `POST /v1/s {"online": false}` переводит в офлайн сразу.

Нет в CoAP: запроса атрибутов (`a/req`, reported не прочитать), RPC от устройства (`r/creq`), запроса OTA (`o/q`). Ответ на RPC — тот же `{id, code, message, data}`, что в MQTT.

---

## 6. Диалекты

`alink` и `thingsboard` поддерживаются для готовых прошивок; стиль закрепляется за устройством явно и автоопределением не меняется. Топики, аутентификация и payload — в [04-mqtt.md → Стили устройств (диалекты)](04-mqtt.md#стили-устройств-диалекты).

| Диалект | Чего нет по сравнению с нативным |
|---|---|
| `alink` | статус, отчёт reported-атрибутов, RPC от устройства |
| `thingsboard` | статус, события, логи, NTP, OTA, RPC от устройства; protobuf-формы v2 RPC и `v2/fw/…` |

---

## 7. Апплеты и скрипты (RPC)

Апплеты управляются обычными RPC-вызовами (`r/req` → `r/res`, `code: 0` обязателен, таймаут 30 с на каждый вызов). Возможности устройство объявляет в reported-атрибутах:

| Reported-ключ | Значение |
|---|---|
| `features` | `applets` — вкладка «Апплеты»; `script` — редактор скриптов; `lang:lua`, `lang:wasm` — языки |
| `script` | `{"editable": true, "langs": ["lua"]}`; `editable` разрешает загрузку, `langs` (если есть) заменяет `lang:*` |
| `transport` | `{"active": "mqtt", "available": ["mqtt", "coap"]}`; наличие объекта = семейство embed (ESP32), иначе STM32 |
| `apps` | STM32: `{"name": "state"}`; embed: `{"name": {"kind", "state", "ram", "version"}}` |

| Метод / `action` | Params | Назначение |
|---|---|---|
| `applet` / `list` | — | `data.applets`: `[{name, state, ram, refs, kind, version}]` |
| `applet` / `start`, `stop`, `restart` | `name` | Управление; `message: "scheduled"` — выполнение отложено |
| `applet` / `create`, `destroy` | `name` | Builtin-апплеты embed |
| `applet` / `remove` | `name` | Удаление |
| `applet` / `info` | `name` | Манифест и метаданные |
| `applet` / `transport.set` | `transport` | Смена транспорта (embed); `408` не означает ошибку |
| `applet` / `config-set` | `name`, `config` | Конфиг embed, JSON ≤ 2048 байт |
| `applet` / `install-begin` | `name`, `file` (`app`\|`json`), `size`, `crc32` | Начало установки, файл ≤ 65536 байт |
| `applet` / `install-chunk` | `seq`, `crc32`, `data` | base64, ≤ 192 байт до кодирования (STM32) |
| `applet` / `install-end`, `install-abort` | — | Завершение / отмена установки |
| `applet` / `source-begin` | `name`, `lang`, `size`, `sha256` | Начало загрузки исходника скрипта |
| `applet` / `source-chunk` | `name`, `offset`, `data` | base64, ≤ 384 байт до кодирования; ответ `data.received` |
| `applet` / `source-commit` | `name`, `manifest` | Манифест: `name`, `title`, `version`, `kind: "script"`, `lang`, `abi` (по умолчанию `1`) |
| `applet` / `source-abort` | `name` | Отмена загрузки |
| `applet` / `source-get` | `name`, `offset`, `max: 384` | Ответ: `lang`, `size`, `sha256`, `offset`, `length`, `eof`, `content` (base64), `manifest` (при `offset: 0`) |
| `applet-config` / `get` | `name` | STM32; сохранение в UI доступно, только если в ответе есть объект `config` |
| `applet-config` / `set` | `name`, `config`, `autostart?` | STM32, JSON ≤ 127 байт |
| `cmd` | `line` | Консоль; ответ `data.text`. UI шлёт только `PING`, `APPS`, `LS flash`, `LS flash apps`, `LS sd`, `BOOT` |

CRC-32 — IEEE 802.3, 8 hex-символов. Имя апплета: `^[a-z0-9_-]{1,15}$`, не `iot`. Имена `mqtt`, `coap`, `metrics`, `ota`, `led`, `lua`, `wasm`, `iot` зарезервированы: скрипт с таким именем не создаётся и не редактируется.

---

## 8. Шина правил — не для устройств

Топики `platform/v1/events/{account}/…` и `platform/v1/commands/{account}/…` предназначены для Node-RED и внешних плагинов (username `extplg_…`). ACL устройства их не пропускает. Данные устройства попадают на шину автоматически после ingest. См. [06-automation.md](06-automation.md).

---

## 9. Рекомендуемая последовательность загрузки (MQTT `short`)

1. CONNECT: `username={product}.{device}`, `password={token}`. Will не обязателен.
2. SUBSCRIBE с QoS 1 на нужные downlink-топики: `v1/me/r/req`, `v1/me/a/upd`, `v1/me/a/res`, `v1/me/o/upd`, `v1/me/o/can`, `v1/me/n/res`, `v1/me/r/cres`. Дождаться SUBACK.
3. `v1/me/n/req` → выставить часы по `v1/me/n/res`.
4. `v1/me/a` — reported-атрибуты: `firmwareVersion`, `features` и т. д.
5. `v1/me/o/ver` — текущая версия.
6. `v1/me/a/req` с `"desired": ["*"]` — применить desired, отправленные до подписки.
7. `v1/me/o/q` — получить OTA-задачу, отправленную до подписки.
8. Рабочий цикл: `t`, `e`, `l`; отвечать на каждый `r/req` в течение 30 с.
9. OTA: скачать `url`, проверить `sha256`, слать `o/p` с `step` 0…100; после запуска нового образа — `o/ver` и `o/p` с `step: 101`. Ошибка — `step < 0`. Команду с версией, равной текущей, игнорировать.

---

## 10. Известные ограничения

| Проблема | Последствие | Что делать |
|---|---|---|
| Дедупликация 2 с | Одинаковые телеметрия или событие за 2 с теряются | Добавлять `ts` или счётчик |
| `ts` в плоской телеметрии | Игнорируется, берётся время приёма | Использовать `{ts, values}` |
| Downlink до SUBSCRIBE | Short-downlink доставляется только сессии с подпиской. При выходе в онлайн платформа сразу шлёт ожидающие OTA и `logsEnabled` / `logLevel` — до подписки они теряются, а OTA-задача остаётся `running` | Шаги 6–7 §9 |
| QoS подписки 0 | Downlink приходит с QoS 0 | Подписываться с QoS 1 |
| LWT | Payload Will не читается | Причина офлайна — `disconnect` |
| Retain | Игнорируется | — |
| Закрытие OTA | Только `step ≥ 101`; `o/ver` задачу не закрывает | Всегда слать финальный прогресс |
| PSK: hex или ASCII | `dtls.psk` всегда 64 hex-символа, но выделенный ключ декодируется, legacy — нет | §5, таблица PSK |
| Очередь CoAP | Только в памяти, 32 на ресурс; удаляется при перезапуске и через 180 с простоя | Опрашивать чаще таймаута простоя |
| `issueUploadUrl` | У URL `/upload/{product}/{device}` нет обработчика: запрос уходит в веб-интерфейс (`index.html`, `200`) или получает `404`, данные не сохраняются | Не использовать для загрузки |
| CoAP без `a/req`, `r/creq`, `o/q` | Reported не прочитать, OTA по запросу не запустить | Использовать MQTT или авто-OTA |
