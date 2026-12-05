# Автоматизация (Node-RED)

Редактор автоматизации входит в пакет `iot-platform`. Юнит `iot-platform-automation` поднимает Node-RED на `127.0.0.1:1880`, платформа проксирует его на страницу **Автоматизация**. К шине редактор подключается как внешний плагин: после мастера настройки пакет сам записывает креды. Раздел [Пакет](#пакет) описывает файлы и юниты. Шина правил остаётся прежней (см. [MQTT-креды Node-RED](#mqtt-креды-node-red)).

## Руководство по интеграции

Страница **Settings** в дашборде включает раздел **Automation & Integrations** (только для администраторов), который предоставляет:

- Краткое описание шины правил
- Шаблоны MQTT-топиков для вашего аккаунта
- Кнопка быстрого копирования шаблонов топиков
- Ссылку на эту документацию

Чтобы получить шаблон MQTT-топика для вашего аккаунта:

1. Перейдите в **Settings** в дашборде
2. Прокрутите до раздела **Automation & Integrations**
3. Нажмите **Copy MQTT topic template**, чтобы получить шаблон топика для вашего аккаунта

Шаблон топика использует slug вашего аккаунта: `platform/v1/events/{account_slug}/...`

## Мультиаккаунтные топики

С мультиаккаунтным тенанси события шины правил привязаны к аккаунту. Топики событий следуют этому паттерну (`{kind}` — одно из `status`, `telemetry`, `event`, `attributes/reported`, `attributes/desired`, `rpc/result`, `ota`, `log`):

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

Команды (контракт):

```
platform/v1/commands/{account_slug}/{product_id}/{device_id}/rpc
platform/v1/commands/{account_slug}/{product_id}/{device_id}/attributes/desired
platform/v1/commands/{account_slug}/{product_id}/{device_id}/ota
```

ACL брокера разрешает внешнему плагину (например, Node-RED) **подписываться** только на события своего аккаунта: `platform/v1/events/{account_slug}/#`. Голый `platform/v1/events/#` (и любой фильтр вне поддерева аккаунта) отклоняется с `acl_deny`.

Для **публикации** ACL разрешает только `platform/v1/commands/{account_slug}/#` собственного аккаунта плагина, а платформа ищет `{product_id}/{device_id}` внутри этого аккаунта. Команды в чужой аккаунт отклоняются с `acl_deny`; старая форма без slug `platform/v1/commands/{product_id}/{device_id}/…` больше не принимается.

## Шина правил

### События (платформа → Node-RED)

Пример конверта телеметрии:

```json
{
  "ts": 1451649600512,
  "product_id": "esp32-cam",
  "device_id": "cam-001",
  "keys": { "temperature": 22.5, "humidity": 61 }
}
```

### Команды (Node-RED → платформа)

Топики с привязкой к аккаунту (slug — только собственного аккаунта плагина):

```
platform/v1/commands/{account_slug}/{product_id}/{device_id}/rpc
platform/v1/commands/{account_slug}/{product_id}/{device_id}/attributes/desired
platform/v1/commands/{account_slug}/{product_id}/{device_id}/ota
```

RPC-команда (платформа выделяет device-facing `id`):

```json
{
  "method": "reboot",
  "params": { "delayMs": 1000 },
  "timeout_ms": 30000,
  "correlation_id": "nr-flow-1"
}
```

Альтернативно — REST `POST /api/v1/devices/{id}/rpc` с Bearer-токеном.

Для **поведения каждого устройства** (LED-гирлянда, расписание и т.п.) используйте [плагины устройств](07-internal-plugins.md) вместо Node-RED-потока.

## MQTT-креды Node-RED

Подключайте Node-RED к MQTT-порту **платформы** (`MQTT_ADDR`, по умолчанию `:1883`), не к отдельному брокеру.

Отдельного MQTT-пользователя у Node-RED нет: прежние настройки `nodered_mqtt_user` / `nodered_mqtt_pass` удалены (миграция `010_drop_nodered_creds.sql`). Вместо этого зарегистрируйте **внешний плагин** (Дашборд → Settings → External Plugins или `POST /api/v1/plugins/external`) с именем напр. `nodered`, затем используйте сгенерированные `MQTT User` (`extplg_{account_slug}_{plugin_id}`) и `MQTT Password` в MQTT-нодах Node-RED. Такой клиент может подписываться на `platform/v1/events/{account_slug}/#` и публиковать в `platform/v1/commands/...`.

**Никогда** не помещайте токены устройств в потоки Node-RED.

### Создание плагина в дашборде

1. Войти в дашборд под **admin**.
2. **Settings** → блок **External Plugins** (внизу страницы).
3. Заполнить:
   - `Plugin ID` — короткое имя, напр. `nodered`
   - `Name` — отображаемое имя, напр. `Node-RED`
   - `Description` — по желанию
4. Нажать **Create plugin**.

Откроется модалка «Plugin created — save credentials!» с одноразовыми кредами (API-токен не выдаётся):

| Поле | Пример | Назначение |
|------|--------|-----------|
| Plugin ID | `nodered` | идентификатор плагина |
| MQTT User | `extplg_acme_nodered` | username для MQTT (`extplg_{account_slug}_{plugin_id}`) |
| MQTT Password | `ext_plg_…` | пароль (показывается **один раз**) |
| MQTT Broker | `192.168.1.22:1883` | адрес брокера платформы |
| Rules Bus | `platform/v1` | префикс топиков; в модалке также показаны шаблоны подписки/публикации для вашего аккаунта (шаблон публикации содержит slug — в v1.0.x уберите его, см. предупреждение выше) |

Нажать **Copy all** и сохранить креды — пароль больше не показать. Если потерял — **Regenerate MQTT** в таблице плагинов (`POST /api/v1/plugins/external/{id}/regenerate-mqtt`) выдаст новый пароль; username не меняется.

### Настройка MQTT-ноды в Node-RED

1. Дважды кликнуть по **MQTT Connection** → **Edit connection node**.
2. Вкладки `Server` / `Security`:
   - **Server**: `platform`, если оба сервиса запущены из `docker-compose.yml`, иначе хост платформы (`host.docker.internal` / LAN IP). Ноды шины Cogitor сами берут `MQTT_BROKER_HOST` и порт `1883`; тот же хост нужен здесь только для обычной ноды `mqtt`. **Port**: `1883`
   - TLS (опционально): **Port**: `8883`, включить *Enable TLS* — см. [05-mqtt-tls.md](05-mqtt-tls.md)
3. Вкладка **Security**:
   - **User ID**: `MQTT User` из шага создания (`extplg_…`)
   - **Password**: `MQTT Password` из шага создания
4. **Done** → **Deploy**.

### Разрешённые топики (ACL)

Плагин-клиент может:

- **подписываться** на события своего аккаунта: `platform/v1/events/{account_slug}/#` (slug — средняя часть MQTT-пользователя `extplg_{account_slug}_{plugin_id}`)
- **публиковать** команды устройствам своего аккаунта: `platform/v1/commands/{account_slug}/…`

| Направление | Топик |
|-------------|-------|
| события (читать) | `platform/v1/events/{account_slug}/{product}/{device}/telemetry` |
| события (читать) | `platform/v1/events/{account_slug}/{product}/{device}/status` |
| события (читать) | `platform/v1/events/{account_slug}/+/+/{kind}` или `platform/v1/events/{account_slug}/#` |
| команды (писать) | `platform/v1/commands/{account_slug}/{product}/{device}/rpc` |
| команды (писать) | `platform/v1/commands/{account_slug}/{product}/{device}/attributes/desired` |
| команды (писать) | `platform/v1/commands/{account_slug}/{product}/{device}/ota` |

Запрещено: `platform/v1/events/#`, `#`, `+`, чужие `platform/v1/events/{other_slug}/…` и `platform/v1/commands/{other_slug}/…`, форма без slug `platform/v1/commands/{product}/{device}/…`. Доступа к топикам устройств (`iot/v1/…`, `v1/…`) у плагина **нет** — только шина правил.

### Проверка

1. **Deploy** в Node-RED — на MQTT-ноде должен появиться зелёный статус `connect`.
2. Дашборд → **Транспорт** → **MQTT**: в таблице *Connected clients* видна строка с kind = `plugin` и username `extplg_{account_slug}_{plugin_id}`; статус плагина в Settings → External Plugins становится `online`.

### Устранение проблем

| Симптом | Причина | Решение |
|---------|---------|---------|
| `not authorized` в логе Node-RED | неверный `MQTT User` / `MQTT Password` | взять креды заново; если потерял — **Regenerate MQTT** |
| `auth_fail … external plugin bad password` | пароль не совпадает с хешем | **Regenerate MQTT** и обновить ноду |
| `acl_deny` на подписку | фильтр `platform/v1/events/#`, `#`, `+` или чужой slug | подписываться на `platform/v1/events/{account_slug}/#` (или уже) |
| `acl_deny` на публикацию | топик вне `platform/v1/commands/{account_slug}/` (без slug или чужой slug) | публиковать под `platform/v1/commands/{account_slug}/{product}/{device}/…` |
| `command … unknown device` в MQTT-логе | в аккаунте плагина нет такого `{product}/{device}` | проверить ID продукта/устройства в дашборде этого аккаунта |
| `:1883` не проходит, порт занят | другой брокер (Mosquitto/RabbitMQ/WinNAT) | остановить или сменить `MQTT_ADDR` |

## Пример потока

`deploy/nodered/flows.json` открывает вкладку **Cogitor**: нода `iot event` уже подписана на телеметрию всего аккаунта и соединена с debug. Рядом в палитре **Cogitor** лежат `iot rpc`, `iot desired` и `iot ota`. Общая config-нода `iot bus` подключается сама: хост `MQTT_BROKER_HOST`, порт `MQTT_BROKER_PORT`, пользователь и пароль `IOT_MQTT_USER` / `IOT_MQTT_PASS` (креды внешнего плагина, не токен устройства), slug `ACCOUNT_SLUG`. Топики собираются как `platform/v1/events/{ACCOUNT_SLUG}/…` и `platform/v1/commands/{ACCOUNT_SLUG}/…`.

Стандартные ноды Node-RED остаются на месте. В function-ноде шина доступна как `global.get("cogitor").accountSlug` и `global.get("cogitor").rulesBus`. Установка чужих нод — Palette Manager, каталог данных аккаунта не меняется.

Пакет ставит ноды в `/opt/iot-platform/etc/automation/nodes` и один раз копирует поток в `/opt/iot-platform/lib/automation/flows.json`. Повторная установка этот поток не затирает.

Редактор — это страница дашборда **Автоматизация**. Пакет поднимает Node-RED на `127.0.0.1:1880`, а юнит платформы задаёт `NODERED_UPSTREAM=http://127.0.0.1:1880`. Платформа проксирует этот адрес на тот же origin, путь `/automation/ui`, и оболочка показывает редактор на всю область страницы. Браузер порт 1880 не открывает. Прокси пускает запрос по подписанной cookie вошедшей сессии. `editor.css` красит редактор в поверхности Cogitor и убирает заголовок Node-RED. Nginx перед платформой должен прокидывать `Upgrade` / `Connection` на `/` (или хотя бы на `/automation/ui`) — иначе редактор пишет **Lost connection to server, reconnecting…**. Пример сайта в [12-deploy-vds.md](12-deploy-vds.md) это делает.

## Пакет

`make deb` кладёт редактор в `iot-platform_<version>_amd64.deb`. В пакете свой Node.js 20 и Node-RED 4.0.9 в `/opt/iot-platform/automation`, системный пакет `nodejs` на сервере не нужен. После `dpkg -i` пакет включает `iot-platform` и `iot-platform-automation`.

| Что | Где |
|-----|-----|
| Рантайм | `/opt/iot-platform/automation` |
| Настройки, ноды, шаблон потока | `/opt/iot-platform/etc/automation` |
| Потоки, credentials, ноды из Palette Manager | `/opt/iot-platform/lib/automation` |
| Доступ к шине | `/opt/iot-platform/etc/automation.env` |
| Юнит редактора | `iot-platform-automation.service` |
| Лог | `/var/log/iot-platform/automation.log` |

Редактор слушает только `127.0.0.1:1880`. После мастера настройки платформа регистрирует внешний плагин `nodered` на первый активный аккаунт и записывает `automation.env`: хост брокера `127.0.0.1`, порт MQTT, slug, пользователь `extplg_{slug}_nodered` и пароль. Юнит редактора ждёт эту запись и стартует. Готовый файл платформа не перезаписывает. Чтобы выдать новый пароль, удалите строку `IOT_MQTT_PASS` и перезапустите `iot-platform`, затем `iot-platform-automation`.

Один установленный редактор обслуживает первый аккаунт.

Локальный `docker compose --profile nodered` остаётся для разработки и описан в [13-deploy-docker.md](13-deploy-docker.md). Установка и настройка продукта идут через пакет.

Переменные `NODERED_MQTT_USER` и `NODERED_MQTT_PASSWORD` удалены. Платформа их не читает, а настройки `nodered_mqtt_user` / `nodered_mqtt_pass` сняты миграцией `010_drop_nodered_creds.sql`. Редактор подключается как внешний плагин, креды пишет сам пакет.

---

## HA / Cluster mode (RabbitMQ)

> **(план, не реализовано — см. [17-ha-architecture.md](17-ha-architecture.md))**
>
> Всё, что ниже в этом разделе, — проектное описание будущего cluster mode. В текущем коде (v1.0.x) нет ни cluster mode, ни RabbitMQ/AMQP-транспорта: Node-RED и другие внешние плагины подключаются **только** к встроенному MQTT-брокеру, как описано выше. В английской версии документа этого раздела нет.

> **Только для cluster mode (v2.x).** Если платформа работает в single mode — этот раздел не применяется, см. секцию «MQTT-креды Node-RED» выше.

В cluster mode платформа **не предоставляет MQTT-доступ для external plugins** — только AMQP через RabbitMQ (порт 5672). Это значит, что в Node-RED нужно заменить **MQTT-ноды** на **AMQP-ноды**. Логика flow остаётся той же — меняется только transport.

### Отличия от single mode

| Аспект | Single mode | Cluster mode |
|--------|-------------|--------------|
| Брокер | Встроенный `mochi-mqtt` платформы | RabbitMQ (обязательный middleware) |
| Node-RED ноды | `mqtt in` / `mqtt out` | `amqp in` / `amqp out` |
| Палетт | `node-red-contrib-mqtt-broker` (встроен) | `node-red-contrib-amqp` (установить) |
| Подключение | `mqtt://platform:1883` | `amqp://rabbitmq:5672` |
| Subscribe events | Topic: `platform/v1/events/{slug}/{product}/{device}/#` | Exchange `iot.external` (topic) + routing key `events.{slug}.#` |
| Publish commands | Topic: `platform/v1/commands/{slug}/{product}/{device}/rpc` | Exchange `iot.commands` (topic) + routing key `commands.{slug}.{product}.{device}.{kind}` |
| Credentials | `extplg_{slug}_{id}` (username) + пароль | `extplg_{slug}_{id}` (username) + **тот же** пароль |

**Credentials (`extplg_*`) не меняются** — те же, что использовались для MQTT. Не нужно создавать новый plugin в дашборде. Пароль общий между MQTT (single) и AMQP (cluster) — это одна учётка плагина, разный только transport.

### Что установить

В Node-RED:

1. **Меню → Manage palette → Install** → `node-red-contrib-amqp` (или `@iiot-rabbitmq/amqp`).
2. Перезапустить Node-RED, чтобы палетт зарегистрировался (Deploy → перезапуск контейнера `docker compose restart nodered`).

### Пример flow: подписка на события

**Было (single mode, MQTT):**

```json
{
  "type": "mqtt in",
  "name": "Subscribe events",
  "topic": "platform/v1/events/{account_slug}/+/+/+",
  "qos": "0",
  "broker": "platform-broker"
}
```

**Стало (cluster mode, AMQP):**

```json
{
  "type": "amqp in",
  "name": "Subscribe events",
  "broker": "rabbitmq-broker",
  "exchange": "iot.external",
  "exchangeType": "topic",
  "routingKey": "events.{account_slug}.#"
}
```

`{account_slug}` подставляется реальный slug (например, `acme`, `factory-1`).

### Пример flow: публикация RPC-команды

**Было (single mode, MQTT):**

```json
{
  "type": "mqtt out",
  "name": "Publish RPC",
  "topic": "platform/v1/commands/{account_slug}/{product_id}/{device_id}/rpc",
  "qos": "0",
  "retain": "false",
  "broker": "platform-broker"
}
```

**Стало (cluster mode, AMQP):**

```json
{
  "type": "amqp out",
  "name": "Publish RPC",
  "broker": "rabbitmq-broker",
  "exchange": "iot.commands",
  "exchangeType": "topic",
  "routingKey": "commands.{account_slug}.{product_id}.{device_id}.rpc"
}
```

### Конфигурация AMQP broker ноды

В Node-RED создать config-ноду типа `amqp-broker`:

| Поле | Значение |
|------|----------|
| **Name** | `rabbitmq-broker` (любое, как в нодах выше) |
| **Host** | `rabbitmq` (в docker-compose) или `<rabbitmq-host>` (bare-metal) |
| **Port** | `5672` |
| **Username** | `extplg_<account_slug>_<plugin_id>` (из дашборда, поле «MQTT User») |
| **Password** | сохранённый пароль из дашборда (тот же, что для MQTT) |
| **VHost** | `/` (по умолчанию) |
| **Use TLS** | включить, если RabbitMQ за TLS (порт 5671) |

### Mapping топиков (single → cluster)

| Single mode MQTT topic | Cluster mode AMQP exchange + routing key |
|------------------------|-------------------------------------------|
| `platform/v1/events/{slug}/{product}/{device}/telemetry` | exchange `iot.external`, routing key `events.{slug}.{product}.{device}.telemetry` |
| `platform/v1/events/{slug}/{product}/{device}/status` | exchange `iot.external`, routing key `events.{slug}.{product}.{device}.status` |
| `platform/v1/events/{slug}/{product}/{device}/rpc/result` | exchange `iot.external`, routing key `events.{slug}.{product}.{device}.rpc.result` |
| `platform/v1/events/{slug}/{product}/{device}/ota` | exchange `iot.external`, routing key `events.{slug}.{product}.{device}.ota` |
| `platform/v1/events/#` (subscribe all) | exchange `iot.external`, routing key `events.{slug}.#` |
| `platform/v1/commands/{slug}/{product}/{device}/rpc` | exchange `iot.commands`, routing key `commands.{slug}.{product}.{device}.rpc` |
| `platform/v1/commands/{slug}/{product}/{device}/attributes/desired` | exchange `iot.commands`, routing key `commands.{slug}.{product}.{device}.attributes.desired` |
| `platform/v1/commands/{slug}/{product}/{device}/ota` | exchange `iot.commands`, routing key `commands.{slug}.{product}.{device}.ota` |

**Важно про точки vs слэши:** AMQP routing key использует **точку** как разделитель, не слэш. `events.acme.esp32-cam.cam-001.telemetry`, не `events/acme/esp32-cam/cam-001/telemetry`.

### Пошаговый migration guide (single → cluster)

1. **Остановить Node-RED** (или работать параллельно с двумя flow'ами во время миграции).
2. **Установить палетт** `node-red-contrib-amqp` через Manage palette.
3. **Экспортировать текущий flow** (Ctrl+A → Ctrl+E → сохранить JSON в файл).
4. **Заменить ноды**:
   - `mqtt in` → `amqp in`
   - `mqtt out` → `amqp out`
   - `mqtt-broker` (config) → `amqp-broker` (config)
5. **Обновить топики** по mapping-таблице выше (MQTT topic → AMQP exchange + routing key).
6. **Создать `amqp-broker` config-ноду** с кредами `extplg_*` (теми же, что для MQTT).
7. **Import flow** в Node-RED (Ctrl+I → вставить JSON), **Deploy**.
8. **Проверить**:
   - На `amqp in` ноде — статус `connect` (зелёный).
   - Вкладка `Debug` показывает входящие события.
   - В дашборде Settings → External Plugins статус плагина `online`.

### Развёртывание Node-RED в cluster mode

В `docker-compose.yml` для cluster mode сервис `nodered` должен:
- иметь сетевой доступ к RabbitMQ (link на `rabbitmq` или `networks: [cluster_net]`)
- **НЕ** зависеть от `platform:1883` для MQTT (в cluster mode этот порт не работает для external plugins)

```yaml
services:
  nodered:
    image: nodered/node-red:latest
    networks:
      - cluster_net   # общая сеть с rabbitmq
    # ... volumes, entrypoint — те же

  rabbitmq:
    image: rabbitmq:3-management
    # ... с включённым MQTT plugin
```

### Устранение проблем

| Симптом | Причина | Решение |
|---------|---------|---------|
| `access refused` / `NOT_ALLOWED` в логе Node-RED | неверный `extplg_*` username или пароль | взять креды заново из дашборда; если потерял — **Regenerate MQTT** (пароль общий между MQTT и AMQP) |
| `connection refused` на `5672` | Node-RED не видит RabbitMQ | проверить `networks` в docker-compose, доступность `rabbitmq:5672` |
| Routing key не доходит до flow | exchange или routing key не совпадают | проверить `iot.external` / `iot.commands` (topic exchange), маску `events.{slug}.#` |
| События приходят с `events.{slug}.#`, но не с `events.{slug}.{product}.#` | routing key не совпадает | проверить формат routing key (точка, не слэш) |
| Node-RED получает события, но не публикует команды | exchange `iot.commands` не настроен как topic | RabbitMQ по умолчанию `iot.commands` уже topic; см. `deploy/rabbitmq/definitions.json` |
| Payload приходит как `Buffer`, а не `Object` | AMQP нода не парсит JSON автоматически | в `amqp in` ноде: отметить `msg.payload` как parsed, либо добавить `JSON.parse` ноду перед обработкой |

### Связанные документы

- [17-ha-architecture.md → §2.5.1 Node-RED: переход с MQTT на AMQP](17-ha-architecture.md#251-node-red-переход-с-mqtt-на-amqp) — краткая сводка
- [17-ha-architecture.md → §2.5 External Plugins (только AMQP)](17-ha-architecture.md#25-external-plugins-только-amqp) — общая модель
- [17-ha-architecture.md → §4 External Plugin SDK](17-ha-architecture.md#4-external-plugin-sdk) — программный SDK (не для Node-RED, но для понимания модели)
