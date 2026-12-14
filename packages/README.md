[English](README.en.md)

# Пакеты OpenWrt

Если нужно просто поставить сервис, начните с [установки на роутер](../docs/INSTALL.md). Здесь разберём, как собрать пакеты из своих исходников и где искать результат.

Пакеты собираются на ПК или в CI без OpenWrt SDK. Нужны Go и tar, для `.apk` ещё apk-tools 3.x или Docker.

```sh
chmod +x scripts/build-packages.sh scripts/lib/*.sh
./scripts/build-packages.sh
```

Скрипт кросс-компилирует `hybrid-failover` (core) и `hybrid-failover-bot` под каждую архитектуру, раскладывает файлы по пакетам и пишет `dist/manifest.json` с sha256 и размером каждого пакета. Этот манифест потом использует `hybrid-failover update`.

## Переменные сборки

| Переменная | По умолчанию | Что делает |
|------------|--------------|------------|
| `HF_PKG_FORMAT` | `both` | `ipk`, `apk` или `both` |
| `HF_UPX` | `auto` | `auto` сжимает бинарники UPX, если `upx` есть в PATH. `1` требует UPX, `0` отключает |
| `HF_BUILD_SET` | `full` | `full` собирает всё, `core` собирает core и бота без LuCI Hybrid Failover. `curfew` и `luci-app-curfew` собираются в обоих режимах |
| `HF_BUILD_ARCHS_OVERRIDE` | | список архитектур через пробел, например `"x86_64"` |
| `PKG_RELEASE` | `1` | номер ревизии пакета (`-1` в ipk, `-r1` в apk) |
| `DIST_DIR` | `dist` | куда складывать результат |
| `APK_DOCKER_IMAGE` | `alpine:edge` | образ для `apk mkpkg`, если на хосте нет подходящего `apk` |

Версия берётся из файла `VERSION` в корне репозитория. В CI (`.github/workflows/release.yml`) сборка идёт с `HF_UPX=1`, UPX уменьшает бинарники примерно на 60%.

## Результат

| Каталог | Формат | OpenWrt |
|---------|--------|---------|
| `dist/ipk/` | `.ipk` (opkg) | 24.x |
| `dist/apk/` | `.apk` (apk-tools 3) | 25.12+ |
| `dist/binaries/<arch>/` | голые бинарники | |

Поддерживаются архитектуры `aarch64_cortex-a53`, `aarch64_cortex-a72`, `aarch64_cortex-a73`, `aarch64_generic`, `arm_cortex-a7`, `mipsel_24kc`, `mips_24kc` и `x86_64`.

### Имена файлов

| opkg (24.x) | apk (25.12+) |
|-------------|--------------|
| `hybrid-failover-core_X.Y.Z-1_aarch64_cortex-a53.ipk` | `hybrid-failover-core-X.Y.Z-r1_aarch64_cortex-a53.apk` |
| `luci-app-hybrid-failover_X.Y.Z-1_all.ipk` | `luci-app-hybrid-failover-X.Y.Z-r1.apk` |

Версия в apk следует [схеме OpenWrt](https://git.openwrt.org/?p=openwrt/openwrt.git;a=commit;h=e8725a932e16eaf6ec51add8c084d959cbe32ff2), ревизия пишется как `-rN`. У пакетов без архитектуры (`all` в ipk, `noarch` в apk) суффикса архитектуры в имени apk нет.

## Состав

| Пакет | Архитектура | Содержимое |
|-------|-------------|------------|
| `hybrid-failover-core` | по цели | `/usr/sbin/hybrid-failover` со встроенным движком, init.d, `/etc/config/hybrid-failover`, `/etc/sysctl.d/20-hybrid-failover.conf`, hotplug `/etc/hotplug.d/net/30-hybrid-failover-docker` |
| `hybrid-failover-bot` | по цели | `/usr/bin/hybrid-failover-bot`, init.d, UCI `hybrid-failover-bot`, `/etc/hybrid-failover-bot.json` |
| `luci-app-hybrid-failover` | all | страницы LuCI: обзор, маршрутизация, клиенты, диагностика, Telegram, обновление |
| `luci-i18n-hybrid-failover` | all | переводы LuCI |
| `curfew` | all | ночные ограничения скорости для выбранных устройств LAN (tc), см. [docs/CURFEW.md](../docs/CURFEW.md) |
| `luci-app-curfew` | all | LuCI для curfew |

Внешний sing-box не нужен, движок встроен в core. `kmod-amneziawg` и `amneziawg-tools` в сборку не входят. Про AmneziaWG 3.1 написано в [docs/INSTALL.md](../docs/INSTALL.md#amneziawg-31).

При обновлении пакета сохраняются conffiles: `/etc/config/hybrid-failover` и `/etc/hybrid-failover/dnsmasq-dhcp.bak` у core, `/etc/config/hybrid-failover-bot` и `/etc/hybrid-failover-bot.json` у бота, `/etc/config/curfew` и `/etc/dnsmasq.d/curfew.conf` у curfew. Postinst core создаёт `/etc/hybrid-failover/pending`, запускает `hybrid-failover migrate`, применяет sysctl и при обновлении перезапускает работающую службу. Postinst бота ставит права `600` на его конфиги и включает init-скрипт, но сам бот запускается только при `hybrid-failover-bot.main.enabled=1`. При обновлении работающий бот перезапускается.

## Установка на роутере

Установка из релизов и с ПК описана в [docs/INSTALL.md](../docs/INSTALL.md). Свежесобранные пакеты ставятся командой `./scripts/install-from-local-dist.sh <ip роутера>`.

## OpenWrt SDK

Makefile в `hybrid-failover-core/`, `hybrid-failover-bot/` и `luci-app-hybrid-failover-bot/` оставлены для сборки в дереве OpenWrt, но они отстают от `build-packages.sh`. Версия в них зашита как `1.0.0`, Makefile core ставит только бинарник, init-скрипт и hotplug, в Makefile бота нет зависимости от `hybrid-failover-core`, а `luci-app-hybrid-failover-bot` описывает старую отдельную страницу бота, которой нет в релизах. Бинарники в любом случае собираются снаружи. Сначала выполните `scripts/build-packages.sh`, затем положите бота в `packages/hybrid-failover-bot/binaries/<ARCH>/`. Makefile core читает бинарник из `dist/binaries/<ARCH>/`.

## Структура репозитория

| Что ищете | Где лежит |
| --- | --- |
| Команды и движок маршрутизации | [core](../core/) и [internal](../internal/) |
| Веб-интерфейс и бот | [luci](../luci/README.md) и [bot](../bot/README.md) |
| Шаблон настроек и запуск на роутере | [openwrt](../openwrt/) |
| Ограничение скорости по расписанию | [curfew](../curfew/) и [luci-curfew](../luci-curfew/) |
| Сборка и публикация | [scripts](../scripts/), [packages](./), [packaging](../packaging/) и [workflow релиза](../.github/workflows/release.yml) |
| Примеры и инструкции | [examples](../examples/) и [docs](../docs/HOWTO.md) |
