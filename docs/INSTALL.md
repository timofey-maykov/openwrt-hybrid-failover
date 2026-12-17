[English](en/INSTALL.md)

# Установка на OpenWrt

## Перед установкой

Сделайте резервную копию OpenWrt и сохраните её на компьютере. Для первой установки подключитесь к роутеру из локальной сети. Во время установки LuCI и DNS могут ненадолго перестать отвечать.

- При обычном запуске сервис настраивает dnsmasq и по умолчанию отключает IPv6 в LAN. Если DNS настраивали сами, посмотрите [как работает ручной режим](OVERVIEW.md#dns-через-1270042).
- Миграция останавливает и отключает отдельный sing-box. На системах с opkg она также удаляет этот пакет. Сохраните его конфигурацию, если он у вас работает.
- Проверьте свободное место командой `df -h /overlay /tmp`. При нехватке места [установщик может снять старый пакет](#мало-места-на-overlay) до установки нового.

## Установка по SSH

Выполните на роутере. В этом примере ставим сервис и LuCI без бота.

```sh
wget -O /tmp/hf-install.sh https://raw.githubusercontent.com/timofey-maykov/openwrt-hybrid-failover/main/scripts/install-on-router.sh &&
  HF_MODE=core ash /tmp/hf-install.sh
```

Скрипт сам определяет менеджер пакетов (`apk` или `opkg`) и архитектуру из `/etc/openwrt_release`, скачивает подходящие файлы и ставит их. Потом он чистит кэш LuCI и перезапускает `rpcd` и `uhttpd`. В режимах `full` и `core` он ещё выполняет `hybrid-failover migrate`, включает и запускает службу `hybrid-failover` и проверяет конфиг через `hybrid-failover validate`. Отдельно запускать `migrate` и `start` после скрипта не нужно.

Внешний пакет sing-box не нужен. Движок встроен в `hybrid-failover-core`.

### Режимы установки

| `HF_MODE` | Что устанавливается |
|-----------|---------------------|
| `full` (по умолчанию) | `hybrid-failover-core`, `luci-i18n-hybrid-failover`, `luci-app-hybrid-failover`, `hybrid-failover-bot` |
| `core` | то же без бота |
| `bot` | только `hybrid-failover-bot` |

Чтобы установить всё сразу, замените `HF_MODE=core` на `HF_MODE=full`. Если уже поставили сервис и LuCI, можно добавить только бота командой `HF_MODE=bot ash /tmp/hf-install.sh`, пока скрипт лежит в `/tmp`. Вкладка **Telegram** появится после установки бота и перезагрузки страницы.

Ни один режим не ставит `curfew` и `luci-app-curfew`, их ставят вручную, см. [CURFEW.md](CURFEW.md).

### Переменные окружения

| Переменная | Когда нужна |
| --- | --- |
| `HF_VERSION` | По умолчанию `latest`. Для конкретного релиза укажите его тег вместе с `v` и проверьте ревизию пакетов. |
| `HF_PKG_RELEASE` | Ревизия из имени файла. Для `-2` или `-r2` задайте `2`. По умолчанию `1`. |
| `HF_REPO`, `HF_BRANCH` | Другой репозиторий или ветка с файлом `VERSION` на случай, если API GitHub не отвечает. |
| `HF_DIST_DIR` | Каталог с локальной сборкой. По умолчанию `/tmp/hf-dist`. |
| `HF_LOW_SPACE_KB`, `HF_FORCE_REINSTALL` | Порог свободного места (45000 КБ) и принудительное снятие пакета перед установкой (`1`). |
| `HF_TOKEN`, `HF_ADMIN_IDS` | Токен попадёт в JSON, а ID только в подсказку установщика. Удобнее заполнить оба поля в LuCI. |

Если в `HF_DIST_DIR` есть подкаталог `ipk/` или `apk/` под текущий менеджер пакетов, скрипт ставит пакеты оттуда и в GitHub не ходит.

### После установки

1. Откройте **Сервисы → Hybrid Failover → Маршрутизация**. В новой установке замените пример `awg0` и тестовую ссылку на свои данные.
2. [Добавьте подключение и выберите первый сайт](HOWTO.md#connect). Проверьте канал в **Обзоре**, затем откройте сайт с устройства за роутером.
3. Если сервис не запустился, после исправления настроек выполните `hybrid-failover validate`. Если ошибок нет, запустите `/etc/init.d/hybrid-failover restart` и откройте **Диагностика → Полная проверка**.
4. Бот после установки выключен. [Включите его отдельно](../bot/README.md), если нужны уведомления.

## Ручная установка пакетов

Пакеты можно скачать из релиза или собрать на ПК:

```sh
./scripts/build-packages.sh
```

По умолчанию собираются и `.ipk`, и `.apk` в `dist/ipk/` и `dist/apk/`. Подробности сборки в [packages/README.md](../packages/README.md).

Архитектуру роутера покажет команда:

```sh
. /etc/openwrt_release && echo "$DISTRIB_ARCH"
```

Создайте на роутере пустой каталог `/tmp/hf-install`. Скопируйте туда из [одного релиза](https://github.com/timofey-maykov/openwrt-hybrid-failover/releases) только core для вашей архитектуры и два общих пакета LuCI. По желанию добавьте бота для той же архитектуры. Сверьте контрольные суммы с `manifest.json`. Выполните только блок для своего менеджера пакетов. Для ручной установки проверьте также [зависимости](#зависимости).

### OpenWrt 24.x (opkg, `.ipk`)

```sh
opkg update &&
  opkg install /tmp/hf-install/hybrid-failover-core_*.ipk /tmp/hf-install/luci-i18n-hybrid-failover_*.ipk /tmp/hf-install/luci-app-hybrid-failover_*.ipk
# opkg install /tmp/hf-install/hybrid-failover-bot_*.ipk
```

### OpenWrt 25.12+ (apk, `.apk`)

С 25.12 вместо opkg используется apk (Alpine Package Keeper). Имена файлов строятся как `пакет-версия-rN_arch.apk`, у пакетов без архитектуры суффикса нет.

```sh
apk update &&
  apk add --allow-untrusted /tmp/hf-install/hybrid-failover-core-*.apk /tmp/hf-install/luci-i18n-hybrid-failover-*.apk /tmp/hf-install/luci-app-hybrid-failover-*.apk
# apk add --allow-untrusted /tmp/hf-install/hybrid-failover-bot-*.apk
```

Пакеты не подписаны ключом OpenWrt, поэтому нужен `--allow-untrusted`.

### Первый запуск после ручной установки

Скрипт `postinst` пакета core создаёт `/etc/hybrid-failover/pending` и выполняет `migrate`. Службу нужно включить и запустить самому:

```sh
/etc/init.d/hybrid-failover enable
/etc/init.d/hybrid-failover start
```

`hybrid-failover migrate` доводит UCI до текущей схемы. Он импортирует старый конфиг, если своего ещё нет, выключает старый init-скрипт, переводит `engine_mode` на `native` и предупреждает о конфликтующих скриптах. Внешний sing-box он останавливает и выключает, а на opkg ещё и удаляет пакет. Команду можно запускать повторно, при отсутствии изменений она пишет `migration: no changes`. С `--dry-run` она только показывает план.

## Установка с ПК по SSH

Замените `192.0.2.1` на адрес роутера. Для обычной установки из локальной сборки нужна только первая команда. Вторая команда для разработки **перезаписывает настройки бота**.

```sh
./scripts/install-from-local-dist.sh 192.0.2.1   # копирует dist/ipk и dist/apk в /tmp/hf-dist и запускает установщик
# ./scripts/deploy-telegram-bot.sh 192.0.2.1       # только бинарник бота и его конфиги, для разработки
```

Оба скрипта запускаются из корня репозитория. Пользователь SSH по умолчанию `root`, другой задаётся через `ROUTER_USER`.

`install-from-local-dist.sh` учитывает `HF_MODE`. Он создаёт на роутере оба каталога, `ipk/` и `apk/`, поэтому собирайте пакеты под формат роутера (по умолчанию собираются оба), иначе установщик найдёт пустой каталог и остановится.

`deploy-telegram-bot.sh` нужен только для разработки:

- если `bot/hybrid-failover-bot` уже собран, скрипт берёт его без пересборки, иначе собирает под `mipsle` (softfloat) без номера версии. Для других архитектур соберите бинарник сами;
- он перезаписывает `/etc/hybrid-failover-bot.json` и `/etc/config/hybrid-failover-bot` файлами из репозитория. В последнем `enabled '0'`, поэтому бот не стартует, пока вы не включите его и не впишете токен.

## Зависимости

| Пакет | Depends |
|-------|---------|
| `hybrid-failover-core` | `ca-bundle`, `uci`, `procd` |
| `hybrid-failover-bot` | `libc`, `procd`, `ca-bundle`, `uci`, `hybrid-failover-core` |
| `luci-app-hybrid-failover` | `luci-base`, `luci-compat`, `luci-i18n-hybrid-failover`, `hybrid-failover-core` |
| `luci-i18n-hybrid-failover` | `luci-base` |

Установщик дополнительно ставит из фидов OpenWrt `curl`, `ca-bundle`, `wget` (только на opkg, на apk пакет `wget` собран без SSL) и модуль ядра `kmod-nft-tproxy`. Для правил Hybrid Failover достаточно TPROXY, пакет `kmod-nft-socket` не нужен. Остальные зависимости менеджер пакетов подтягивает сам. Внешний sing-box, `jq`, `python3` и `bind-dig` не нужны.

## AmneziaWG 3.1

Для [Amnezia Premium](HOWTO.md#amnezia-premium) через VLESS пакеты AWG не нужны. Для AmneziaWG отдельно установите `amneziawg-tools` и модуль под ваше ядро. Если ядро не может создать интерфейс AWG, Hybrid Failover попробует запустить установленный `amneziawg-go` с `kmod-tun`. Эти пакеты в релиз не входят. Для профилей с `RandomTrailers` или `HeaderProtectionKey` проверьте версии инструментов и модуля.

| Пакет | Требование |
|-------|------------|
| `kmod-amneziawg` | 3.1 или новее, vermagic совпадает с ядром роутера |
| `amneziawg-tools` | 3.1 или новее, в `awg set --help` есть `random-trailers` |

Сборка должна соответствовать `DISTRIB_RELEASE` и версии ядра (`opkg info kernel` или `apk info kernel`). Готовые пакеты можно взять в релизах [2Grey/awg-openwrt](https://github.com/2Grey/awg-openwrt), теги там называются по версии OpenWrt, например `v24.10.6`. Выбирайте файлы под свою цель и архитектуру, например `ramips/mt7621` и `mipsel_24kc`.

Для `amneziawg-tools` нужен пакет, который предоставляет `ip`. Если у вас только BusyBox, установите `ip-tiny` или `ip-full`.

Handshake и поля URI описаны в [OVERVIEW.md](OVERVIEW.md#amnezia-awg2-awg2).

## Релизы и обновление

Тег `v*` запускает [workflow сборки](../.github/workflows/release.yml). Он собирает `.ipk` и `.apk` для всех архитектур и публикует их в [Releases](https://github.com/timofey-maykov/openwrt-hybrid-failover/releases) вместе с `manifest.json`, где записаны sha256 и размер каждого файла. Пуши в `main` только проверяют, что пакеты собираются.

Установленную систему можно обновить с роутера:

```sh
hybrid-failover update check     # последний релиз на GitHub и есть ли обновление
hybrid-failover update apply     # поставить последний релиз, работает в фоне
hybrid-failover update status    # ход и журнал последнего обновления
```

`apply` скачивает `hybrid-failover-core`, `luci-i18n-hybrid-failover` и `luci-app-hybrid-failover`, а также `hybrid-failover-bot`, `curfew` и `luci-app-curfew`, если они уже стоят. Каждый файл сверяется с `manifest.json`. После установки выполняются `migrate` и перезапуск `rpcd`, `hybrid-failover` и бота. Журнал пишется в `/tmp/hybrid-failover/update/update.log`. `--foreground` запускает обновление в текущей консоли, `--tag vX.Y.Z` ставит конкретный релиз, `--force` разрешает ту же или более старую версию. Переменная `HF_REPO` меняет репозиторий.

В LuCI то же самое на вкладке **Обновление**, см. [LUCI.md](LUCI.md#обновление).

## Мало места на overlay

Core со встроенным engine занимает несколько мегабайт, внешний sing-box (около 40 МиБ) больше не ставится. Бинарники в релизах сжаты UPX, сборка описана в [packages/README.md](../packages/README.md). Community-списки лежат в `/etc/hybrid-failover/rulesets/` и тоже занимают overlay, их объём зависит от выбранных `community_lists`.

Проверьте `df -h /overlay /tmp`. При свободном месте меньше `HF_LOW_SPACE_KB` (по умолчанию 45000 КБ) установщик может остановить службу и снять старый пакет до установки нового. Если установка прервётся, может понадобиться ручная установка. Заранее сохраните конфигурацию и скачайте пакеты своей версии на компьютер.

Начните с режима `core`. Проверьте размер списков в `/etc/hybrid-failover/rulesets/` и оставьте только нужные сервисы в настройках. Если памяти всё равно мало, рассмотрите extroot.
