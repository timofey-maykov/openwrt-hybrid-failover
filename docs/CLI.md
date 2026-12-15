[English](en/CLI.md)

# Команды `hybrid-failover`

Команды выполняются по SSH на роутере. Если вы настраиваете сервис через браузер, те же проверки разобраны в [инструкции](HOWTO.md#check).

## С чего начать

```sh
hybrid-failover validate
hybrid-failover status
hybrid-failover health
hybrid-failover rpc ExplainRoute video.example
```

Сначала проверьте конфигурацию. В `status` посмотрите `service_disabled`, `engine_running` и `nft_ok`. Если сервис выключен в настройках, остановленный движок ожидаем. `health` заново проверит каналы. Для отдельной секции используйте `hybrid-failover rpc Status glob` или `hybrid-failover rpc Health glob`.

`ExplainRoute` показывает правило для домена без учёта конкретного устройства. Замените `video.example` на нужное имя. Для наблюдения за новыми соединениями запустите `hybrid-failover rpc ExplainRoute www.youtube.com watch` и откройте страницу с устройства в LAN. В течение минуты повторите `hybrid-failover rpc ExplainRoute www.youtube.com` без `watch`, чтобы увидеть счётчики. Повторный `watch` начнёт наблюдение заново. [Как читать результат](HOWTO.md#check).

Дальше в таблицах команды приведены без префикса `hybrid-failover`.

## Служба

| Команда | Что делает |
|---------|------------|
| `start` | Готовит план и задания cron. Запускайте службу через `/etc/init.d/hybrid-failover start`. Монитор ставит правила nft после запуска TPROXY и проверки FakeIP по UDP и TCP |
| `stop` | Снимает nft и задания cron. В автоматическом режиме возвращает настройки dnsmasq и IPv6 LAN из резервной копии |
| `restart` | `stop`, затем `start` |
| `reload` | Перечитывает UCI и обновляет engine |
| `monitor` | Процесс под procd: engine, контроллер failover и watchdog. Вручную не запускается |

Чтобы остановить службу вместе с монитором, выполните `/etc/init.d/hybrid-failover stop`. Команда `hybrid-failover stop` сама по себе не останавливает процесс под управлением procd. Для запуска используйте `/etc/init.d/hybrid-failover start`.

## Конфигурация

| Команда | Что делает |
|---------|------------|
| `migrate [--dry-run]` | Доводит UCI до текущей схемы, см. [OVERVIEW.md](OVERVIEW.md#миграция-схемы). Без изменений пишет `migration: no changes` |
| `validate [--dry-run] [--uci PATH]` | Проверяет URI, пары `urltest_check_interval` / `urltest_idle_timeout`, привязки `list_route` и собирает план engine |
| `apply [--dry-run] [--uci PATH]` | Готовит план и запрашивает обновление правил у монитора |
| `pending capture` | Дописывает `uci changes hybrid-failover` в снимок `/etc/hybrid-failover/pending` |
| `pending validate` | Проверяет снимок |
| `pending apply` | Коммитит staged-изменения (или проигрывает снимок) и применяет |
| `pending rollback` | Удаляет снимок |

`--uci PATH` проверяет или применяет другой файл вместо `/etc/config/hybrid-failover`. Как устроен pending, описано в [OVERVIEW.md](OVERVIEW.md#pending-конфиг-luci-и-бот).

## Списки и подписки

| Команда | Что делает |
|---------|------------|
| `list-update` | Скачивает community-списки в `/etc/hybrid-failover/rulesets/` и обновляет engine, если они изменились |
| `subscription-refresh [--dry-run] [--merge=false]` | Забирает ссылки из `settings.subscription_urls` и пишет их в `main_section` |

`subscription-refresh --dry-run` только скачивает и печатает число ссылок. По умолчанию ссылки, добавленные вручную, остаются, `--merge=false` заменяет список целиком. Флаг `--section` есть, но если задан `settings.main_section` (в шаблоне он задан), берётся `main_section`.

## Состояние и проверки

| Команда | Что делает |
|---------|------------|
| `status` | JSON: engine, nft, fakeip, активный outbound, контроллер |
| `health` | То же плюс живая проверка каналов |
| `global-check` | То же, что `status` |
| `check-nft` (или `check`) | Таблица `inet hybrid_failover` на месте |
| `check-fakeip` | DNS-запрос к `127.0.0.42`, ждёт адрес `198.18.x.x`. `dig` не нужен |
| `check-proxy [url]` | Обычный HTTP GET с роутера, по умолчанию на `https://www.gstatic.com/generate_204`. Проверяет выход в интернет, а не канал |

Поле `clash_ok` в отчёте осталось для совместимости и повторяет `engine_running`.

### Метрики

`hybrid-failover rpc Metrics` возвращает метрики сервиса и секций в поле `prometheus`. Чтобы получить последний замер по каналам в JSON, выполните `ubus call hybrid-failover channel_metrics`. [В LuCI](LUCI.md#metrics) этот замер можно посмотреть в формате Prometheus и скачать в файле `.prom`.

Узнайте секцию и ID сервера через `hybrid-failover rpc ListRoutes`. Подставьте их вместо `glob` и `19f65353` в команду `hybrid-failover rpc SetChannelExcluded glob 19f65353 1`. Последняя цифра `1` исключает сервер из выбора, `0` возвращает. Команда сразу сохраняет `list excluded_channels` в секции. Проверьте [правила для привязанных сервисов](LUCI.md#exclude). В общих настройках `option metrics_names '1'` включает [названия для Prometheus и Grafana](LUCI.md#grafana).

## Обновление

| Команда | Что делает |
|---------|------------|
| `update check` | Последний релиз на GitHub и есть ли обновление |
| `update apply [--tag vX.Y.Z] [--force] [--foreground]` | Ставит релиз. По умолчанию в фоне, `--foreground` в текущей консоли, `--force` разрешает ту же или более старую версию |
| `update status` | Ход и журнал последнего обновления |

Подробности в [INSTALL.md](INSTALL.md#релизы-и-обновление).

## RPC

`hybrid-failover rpc <метод> [аргументы]` возвращает JSON. `rpc GlobalCheck` возвращает `ok` и `report`. Команда `global-check` без `rpc` выводит обычный статус.

| Метод | Назначение |
|-------|------------|
| `Status`, `Health`, `GlobalCheck`, `CheckNft`, `CheckFakeip` | Состояние и проверки |
| `ExplainRoute <домен> [watch]` | Прогноз маршрута или наблюдение за доменом |
| `Validate`, `Apply` | Проверка и применение UCI |
| `CapturePending`, `PendingValidate`, `PendingApply`, `PendingRollback` | Pending-конфиг |
| `History`, `ExportHistory`, `DelayHistory`, `Metrics` | Журнал переключений, история задержек, метрики сервиса и секций |
| `SwitchProxy` | Ручное переключение selector секции |
| `DecodeURI` | Показать, как core разобрал ссылку |
| `ListClients` | Действующие правила клиентов |
| `ListRoutes` | Каналы секций и привязки списков |
| `ListUpdate`, `SubscriptionRefresh`, `SubscriptionStatus` | Списки и подписки |
| `DuplicateSection` | Копия секции маршрутизации |
| `BackupUCI`, `BackupDownload`, `RestoreUCI` | Резервная копия UCI |
| `UpdateCheck`, `UpdateApply`, `UpdateStatus` | Обновление |

Какие из них вызывает LuCI, перечислено в [luci/README.md](../luci/README.md).

## Журналы и файлы

```sh
logread -e hybrid-failover                     # системный лог core
cat /var/log/hybrid-failover/history.jsonl     # журнал переключений
cat /tmp/hybrid-failover/update/update.log     # журнал последнего обновления
```
