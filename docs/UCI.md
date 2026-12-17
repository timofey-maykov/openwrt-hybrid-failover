[English](en/UCI.md)

# Опции UCI (Hybrid Failover)

Все настройки ниже относятся к `/etc/config/hybrid-failover`. Перед правками [сохраните копию](HOWTO.md#backup). В [шаблоне](../openwrt/etc/config/hybrid-failover) есть пример сервера, замените его своим.

Маршрутизацию описывают секции `config section '<имя>'`. Имя выбирается свободно, из него строятся теги outbound в engine. Для секции `glob` это `glob-out` (selector секции), `glob-urltest-out` (группа urltest), `glob-awg-out` (основной VPN-интерфейс при failover) и `glob-1-out`, `glob-2-out` и так далее для отдельных URI из списка.

Работает только native engine. Режим с внешним sing-box удалён, `hybrid-failover migrate` переводит старые установки на native. Опции, которые читал только sing-box, остались в шаблоне и в LuCI, но ни на что не влияют. Они отмечены ниже.

Общее описание в [OVERVIEW.md](OVERVIEW.md), команды в [CLI.md](CLI.md).

---

## `config settings 'settings'`

В колонке "По умолчанию" указано значение, которое берёт код, если опции нет. Если шаблон ставит другое значение, это сказано в описании.

| Опция | Тип | По умолчанию | Описание |
|--------|-----|--------------|----------|
| `engine_mode` | `native` | `native` | Любое другое значение `apply` отклоняет с просьбой запустить `migrate`. Migrate заменяет `singbox` на `native` |
| `config_schema_version` | int | `0` | Версия схемы UCI. Текущая `migrate` поднимает до `5`. В шаблоне стоит `4`, первый `migrate` после установки доводит до `5` |
| `bootstrap_dns_server` | IP | `77.88.8.8` | Сервер для запросов без FakeIP. Путь к нему задаёт `dns_upstream_via`. Используется и при прямой загрузке списков |
| `dns_upstream_via` | `auto` / `wan` / `tunnel` | `auto` | Как запросы мимо fakeip доходят до `bootstrap_dns_server`. `wan`: обычный UDP с WAN. `tunnel`: по TCP через активный канал основной секции. `auto`: оба сразу, берётся первый ответ, так что провайдер, который временами режет UDP/53, не оставляет сайты вне списков без DNS |
| `dns_rewrite_ttl` | int, секунды | `60` | TTL в ответах с FakeIP. Ответы от upstream всегда идут с TTL 60 |
| `dns_type` | `doh` / `dot` / `udp` | `doh` | Попадает в план engine, но DNS-сервер native engine его сейчас не использует |
| `dns_server` | string | `1.1.1.1` | То же, что `dns_type`. В native engine сейчас не используется |
| `disable_quic` | `0` / `1` | `0` | `1` отклоняет UDP/443 к FakeIP-адресам правилом nft и отбрасывает UDP/443 внутри tproxy. Клиенты откатываются на TCP |
| `disable_lan_ipv6` | `0` / `1` | `1` | Выключает RA и DHCPv6 на LAN и ставит `filter_aaaa` в dnsmasq. Tproxy работает только с IPv4, без этого Meta и Telegram могут идти мимо прокси по IPv6. `0` возвращает сохранённые настройки LAN |
| `enabled` | `0` / `1` | `1` | `0` останавливает движок и убирает перехват для всех секций. Монитор ждёт повторного включения. Ручные настройки DNS остаются без изменений |
| `dont_touch_dhcp` | `0` / `1` | `0` | При `0` монитор настраивает dnsmasq. При `1` он оставляет dnsmasq, DHCP и IPv6 LAN без изменений даже при остановке. Настройте пересылку на `127.0.0.42#16053` вручную. Для старых настроек движок дополнительно слушает `127.0.0.42:53`, если порт свободен |
| `source_network_interfaces` | string | авто | Имена устройств или сетей UCI через пробел, например `br-home eth1.20`. Определяет LAN для tproxy, перехвата DNS и управления IPv6. Для моста `br-*` добавляются и его порты |
| `source_docker` | `0` / `1` | `1` | Трафик Docker-мостов (`docker0` и `br-<hex>`) перехватывается как трафик LAN-клиентов, hotplug добавляет новые мосты сам. `0` выключает. Опции нет в шаблоне и в LuCI |
| `main_section` | string | `glob` | Основная секция. Её показывают `status` и `health`, в неё пишет `subscription-refresh`, через неё качаются списки, если `download_lists_via_proxy_section` пуст |
| `update_interval` | `1h` / `3h` / `12h` / `1d` / `3d` | `1d` | Период cron для `hybrid-failover list-update`. Другие значения дают ошибку. Cron ставится, только если хотя бы у одной секции есть списки |
| `download_lists_via_proxy` | `0` / `1` | `0` | `1` качает community-списки через секцию. Engine поднимает для этого HTTP-прокси на `127.0.0.1:1610`. В шаблоне стоит `1` |
| `download_lists_via_proxy_section` | string | пусто | Секция для загрузки списков. Пусто значит `main_section` |
| `webhook_url` | URL | пусто | HTTP webhook на события failover. Старое имя `failover_webhook_url` читается, если `webhook_url` пуст |
| `failover_probe_interval` | duration | `30s` | Интервал фонового контроллера failover (не интервал urltest). Значения меньше `15s` заменяются на `30s`, больше `5m` обрезаются до `5m` |
| `history_max_lines` | int | `500` | Сколько строк держать в `/var/log/hybrid-failover/history.jsonl`. Допустимо от 50 до 10000, меньше 50 значит 500 |
| `delay_history_points` | int | `50` | Точек задержки на канал в `/var/run/hybrid-failover/delay-history.json`, от 10 до 200. Нечисловое значение даёт 10 |
| `output_network_interface` | string | пусто | Читается в план engine, но native engine его не применяет |
| `amnezia_failover` | `0` / `1` | `1` | Автоматически менять страну Amnezia при повторных сбоях. Работает независимо от расписания обновления подписки. |
| `list subscription_urls` | list | - | URL подписок. `hybrid-failover subscription-refresh` или LuCI записывают ссылки в `main_section` Для Amnezia Premium мастер записывает `vpn://<ключ>#hf=de,vless` или `vpn://<ключ>#hf=nl,awg`. Не публикуйте это значение. |
| `subscription_user_agent` | string | авто | Свой User-Agent отключает автоматический подбор. Настройка общая для всех подписок |
| `subscription_hwid` | string | авто | Идентификатор устройства. Если поле пустое, вычисляется из MAC и модели роутера |
| `subscription_device_os` | string | `OpenWrt Linux` | Название ОС клиента |
| `subscription_os_version` | string | версия ядра | Версия ОС клиента |
| `subscription_device_model` | string | модель роутера | Модель устройства, которую увидит провайдер |
| `list subscription_exclude_keywords` | список | - | Исключить серверы, в названии которых встречается хотя бы одна из указанных строк. Регистр не важен. Если исключены все серверы, текущие каналы сохраняются |
| `subscription_update_interval` | `off` / `1h` / `3h` / `6h` / `12h` / `1d` | `off` | Период cron для `hybrid-failover subscription-refresh`. Задача есть только при заданном `subscription_urls`. Обновление заменяет ссылки, записанные прошлым обновлением (список в `/etc/hybrid-failover/subscription-links.json`), и не трогает ссылки, добавленные вручную. Подписка без поддерживаемых ссылок ничего не меняет. Названия серверов из подписки попадают в `channel_names` секции, названия, заданные вручную, остаются |
| `partner_url` | URL или `off` | ссылка на PulseVPN | Где взять подписку для роутера. Показывается в LuCI и в боте, когда каналов или подписок нет. `off` убирает подсказку |
| `list include_source_ips` | list | - | Устаревшее, см. `client_rule` |
| `list exclude_source_ips` | list | - | Устаревшее, см. `client_rule` |
| `list routing_excluded_ips` | list | - | Устаревшее, см. `client_rule` с `mode global_exclude` |

### Выбор LAN и восстановление IPv6

Если список не задан, служба ищет сеть `lan` или устройство `br-lan`. Если их нет, она проверяет сети зоны межсетевого экрана `lan`. Если совпадений нет, служба пропускает настройку IPv6 и выводит предупреждение. В этом случае укажите устройство в `source_network_interfaces` и перезапустите службу.

Секция DHCP может называться иначе или быть безымянной. Служба ищет её по `option interface`. Если секция или параметры RA и DHCPv6 отсутствуют, служба их не создаёт. При остановке или при `disable_lan_ipv6=0` она восстанавливает изменённые параметры из `/etc/hybrid-failover/lan-ipv6.bak`.

При ошибке запуска проверьте `logread -e hybrid-failover`. Если видите `pending edits`, проверьте `uci changes network` и `uci changes dhcp`. Сохраните нужные изменения или отмените ненужные перед повторным запуском.

### Опции без эффекта в native engine

Эти опции есть в шаблоне и в LuCI, но native engine их не использует. Их читает только код legacy sing-box и поиск адреса Clash API. У native engine нет HTTP-сервера Clash API, на `:9090` ничего не слушает.

| Опция | Шаблон | Что делала раньше |
|--------|--------|-------------------|
| `cache_path` | `/etc/sing-box/cache.db` | Файл cache sing-box. Миграция схемы v1 прописывает его, если опции нет |
| `clash_api_listen` | `127.0.0.1:9090` | Адрес Clash API sing-box |
| `service_listen_address` | пусто | Запасной адрес Clash API, если `clash_api_listen` пуст |
| `enable_yacd` | `0` | Веб-интерфейс Yacd в sing-box |
| `enable_yacd_wan_access` | `0` | Clash API на `0.0.0.0:9090` |
| `yacd_secret_key` | пусто | Bearer secret для Clash API |

---

## `config client_rule '<name>'`

Правила для отдельных клиентов LAN. Правило задаёт IP клиента и то, как обрабатывается его трафик. В LuCI это вкладка **Hybrid Failover → Клиенты**, пошагово в [LUCI.md](LUCI.md).

| Опция | Тип | Описание |
|--------|-----|----------|
| `ip` | string | IP или CIDR клиента, например `192.0.2.50`. Правило без `ip` пропускается |
| `mode` | string | Режим, см. таблицу ниже |
| `section` | string | Секция маршрутизации. Нужна только для `full_route` |

### Режимы `mode`

| Значение | Синонимы | Что происходит |
|----------|----------|----------------|
| `include` | `in` | Весь трафик клиента помечается и идёт в tproxy. Дальше его разбирают правила engine |
| `exclude` | `out` | DNS клиента не перехватывается, трафик не попадает в tproxy по подсетям. FakeIP-адреса community-доменов всё равно идут через прокси, если клиент спрашивает DNS у роутера. Консоли Xbox и PS сюда не ставьте, для них есть `subnet_bypass_ips` |
| `full_route` | `full`, `fully_routed` | Выбранная секция применяется после блокировок и строгих привязок, до обычных списков |
| `global_exclude` | `routing_excluded` | Работал только в sing-box, как исключение адресов из маршрутизации. Native engine этот режим не обрабатывает |

После изменения правил LuCI сам делает reload, из консоли нужен `hybrid-failover reload`.

Проверка через `hybrid-failover rpc ListClients` или блок «Что действует сейчас» на вкладке **Клиенты**.

### Устаревшие списки

Пока в конфиге нет ни одной секции `client_rule`, core читает старые списки.

| UCI | Режим |
|-----|-------|
| `settings.include_source_ips` | `include` |
| `settings.exclude_source_ips` | `exclude` |
| `settings.routing_excluded_ips` | `global_exclude` |
| `section.<имя>.fully_routed_ips` | `full_route` для этой секции |

`hybrid-failover migrate` (схема v2) переносит их в `client_rule`. Как только появилась хоть одна секция `client_rule`, старые списки больше не читаются. Новые правила добавляйте через `client_rule` или вкладку **Клиенты**.

---

## `config section '<name>'`

### Общие

| Опция | Тип | По умолчанию | Описание |
|--------|-----|--------------|----------|
| `connection_type` | `vpn` / `proxy` / `block` | - | Тип секции |
| `enabled` | `0` / `1` | `1` | `0` убирает секцию из плана engine. Правила nft из её `udp_routed_ips`, `subnet_bypass_ips` и подсетей при этом остаются |

### `connection_type 'vpn'`

| Опция | Тип | Описание |
|--------|-----|----------|
| `interface` | string | VPN-интерфейс, например `awg0`. Обязателен |
| `failover_vpn_enabled` | `0` / `1` | Включает резервные proxy для VPN |
| `list failover_proxy_links` | list | URI резервов. Форматы описаны в [OVERVIEW.md](OVERVIEW.md) в разделе про поддерживаемые ссылки |
| `failover_policy` | string | `outage-only` (по умолчанию), `prefer-primary` или `fastest`. `latency` и `urltest` понимаются как `fastest` |
| `failover_fail_threshold` | int | Сколько неудачных проверок VPN подряд нужно для перехода на резервы. По умолчанию 2 |
| `failover_recover_threshold` | int | Сколько удачных проверок подряд нужно для возврата на VPN. По умолчанию 1 для `prefer-primary` и 2 для остальных |

Если `failover_vpn_enabled=0` или список резервов пуст, секция получает один outbound с привязкой к `interface`.

Порядок URI в `failover_proxy_links` задаёт порядок резервов в urltest после основного VPN.

**Политики `failover_policy`**

| Значение | Поведение |
|----------|-----------|
| `outage-only` | Трафик идёт через `interface`, пока проверки проходят. После серии сбоев контроллер переключает selector на urltest по резервам. Возврат на VPN после 2 удачных проверок |
| `prefer-primary` | Как `outage-only`, но возврат после 1 удачной проверки |
| `fastest` | VPN и резервы в одном urltest, engine выбирает самый быстрый канал. Контроллер failover в переключение не вмешивается |

Контроллер работает в фоне core, проверяет каналы и переключает selector через управляющий канал engine. Clash API для этого не нужен.

### `connection_type 'proxy'`

| Опция | Тип | Описание |
|--------|-----|----------|
| `proxy_config_type` | `url` / `urltest` / `outbound` | Тип конфигурации, по умолчанию `url` |
| `proxy_string` | string | Одна ссылка, при `proxy_config_type=url` |
| `list urltest_proxy_links` | list | Список URI, при `proxy_config_type=urltest`. Несколько `awg2://` с одним `public_key` и разными IP дают один интерфейс с ротацией endpoint. Для Amnezia 3.1 нужны kmod и tools версии 3.1 или новее, иначе `RandomTrailers` ломает handshake. Не смешивайте в одном списке мёртвый AWG 2.0 и живой 3.1 |
| `outbound_json` | string | JSON outbound, при `proxy_config_type=outbound`. Native engine принимает только `"type": "socks"` (поля `server`, `server_port`) и `"type": "direct"` (поле `bind_interface`) |

### `connection_type 'block'`

Секция без outbound. Трафик, совпавший с её списками, engine отклоняет.

### Списки доменов и подсетей

Если у секции задан хотя бы один список, она работает по спискам. Engine отправляет в неё только совпавший трафик, всё остальное уходит напрямую. Секция `vpn` или `proxy` без списков забирает весь трафик, который попал в tproxy и не совпал с другими правилами.

| Опция | Тип | Описание |
|--------|-----|----------|
| `list community_lists` | list | Готовые списки [itdoginfo/allow-domains](https://github.com/itdoginfo/allow-domains), например `russia_inside`, `youtube`, `discord`, `telegram`, `meta`. Домены получают FakeIP. Для `twitter`, `meta`, `discord`, `roblox`, `telegram`, `cloudflare`, `hetzner`, `ovh`, `digitalocean` и `cloudfront` дополнительно качаются IPv4-подсети. Файлы лежат в `/etc/hybrid-failover/rulesets/` |
| `user_domain_list_type` | `disabled` / `dynamic` / `text` | Источник своих доменов |
| `list user_domains` | list | Домены при `dynamic` |
| `user_domains_text` | string | Домены при `text`, через перевод строки, пробел или запятую |
| `list local_domain_lists` | list | Пути к файлам со списками доменов на роутере |
| `user_subnet_list_type` | `disabled` / `dynamic` / `text` | Источник своих подсетей |
| `list user_subnets` | list | Подсети при `dynamic` |
| `user_subnets_text` | string | Подсети при `text`, разделители те же |
| `list local_subnet_lists` | list | Файлы с подсетями (`.lst` или JSON ruleset) |
| `list remote_domain_lists` | list | URL списков доменов. Native engine их не качает и не применяет |
| `list remote_subnet_lists` | list | URL списков подсетей в формате `.lst` |
| `list subnet_bypass_ips` | list | IP клиентов, обычно консолей. FakeIP-трафик и community-домены идут через прокси, а подсети из `hf_proxy_subnets` и Teredo остаются на WAN. IP лучше закрепить статической арендой DHCP |
| `list udp_routed_ips` | list | IP клиентов, у которых весь UDP, кроме DNS, уходит в tproxy и в эту секцию. TCP идёт напрямую. Работает для секций `vpn` и `proxy` |

Свои подсети (`user_subnets`, `user_subnets_text`, `local_subnet_lists`, `remote_subnet_lists`) попадают в набор nft `hf_proxy_subnets`, и трафик к ним уходит в tproxy. Для `user_subnets` и `user_subnets_text` native engine строит правило маршрута в секцию. Для `local_subnet_lists` и `remote_subnet_lists` правила пока нет, такой трафик engine отправляет напрямую. Подсети из `community_lists` и из `user_list` маршрутизируются в секцию как положено.

| Опция | Тип | Описание |
|--------|-----|----------|
| `list channel_names` | list | Свои названия каналов в виде `id=Название`. Id канала показывают вкладка «Сервисы и каналы», `/routes` в боте и `hybrid-failover rpc ListRoutes` |

### Если все каналы недоступны

| Опция | По умолчанию | Описание |
|--------|--------------|----------|
| `direct_when_down` | `1` | Для секций `vpn` и `proxy`. Пока ни один канал секции не проходит проверку urltest, трафик из ее списков идет напрямую через провайдера, а не обрывается. Как только какой-то канал проходит проверку, трафик возвращается в туннель. Если канал считался живым, но соединение через него не открылось, engine сразу пробует напрямую. Секция `proxy` без единой ссылки при включенной опции не ломает конфиг, а целиком идет напрямую. Привязки к каналу с `on_down tunnel` запрещают прямой выход даже при пустой подписке. `0` возвращает прежнее поведение: при мертвых каналах соединения к сайтам из списков не устанавливаются |

### Каналы секции

Каждая ссылка из `urltest_proxy_links` (или из `failover_proxy_links` у VPN с резервами) становится каналом. У VPN-секции первым каналом идет сам интерфейс, его id `vpn`. Id остальных каналов это первые 8 символов sha256 от сервера и учетных данных ссылки: для `awg2://` от публичного ключа пира, для остальных от схемы, пользователя, хоста и порта. Параметры обфускации и порядок ссылок на id не влияют, поэтому привязки переживают правку и перестановку ссылок. Две ссылки `awg2://` на один пир с разными адресами дают один канал.

## `config user_list '<name>'`

Свой именованный список доменов и подсетей. Работает как отдельный сервис: его можно привязать к своему каналу. Секция, у которой есть хотя бы один включенный `user_list`, работает по спискам.

| Опция | Тип | Описание |
|--------|-----|----------|
| `section` | string | Секция маршрутизации (`vpn` или `proxy`), к которой относится список |
| `title` | string | Название для интерфейса и бота |
| `enabled` | bool | По умолчанию `1` |
| `domains_text` | string | Домены через перевод строки, пробел, запятую или точку с запятой. Поддомены входят |
| `list domains` | list | Те же домены списком |
| `subnets_text` | string | IPv4-подсети или адреса, отдельный адрес считается `/32` |
| `list subnets` | list | То же списком |

Подсети попадают в `hf_proxy_subnets`, домены получают FakeIP. В привязках список называется `user:<name>`.

## `config list_route '<name>'`

Привязка одного или нескольких списков секции к каналу. Список без привязки идет через пул секции, то есть через выбор urltest, как раньше. Правила привязок проверяются раньше правила секции, при пересечении доменов выигрывает привязка. Если список назван в двух привязках, действует первая по порядку в файле.

| Опция | Тип | Описание |
|--------|-----|----------|
| `section` | string | Секция маршрутизации |
| `list lists` | list | Ключи списков: имя из `community_lists` (`youtube`), `user` для своих доменов и подсетей секции, `local` для `local_domain_lists`, `user:<name>` для `user_list` |
| `channel` | string | Id канала, `auto` (пул, как без привязки), `balance` (сайты делятся между живыми каналами с учётом скорости, см. LUCI.md), `direct` (без туннеля) или `block` |
| `on_down` | `pool` / `tunnel` / `direct` / `block` | Куда идут списки, пока выбранный канал не отвечает на urltest. По умолчанию `pool` |
| `enabled` | bool | По умолчанию `1` |

Для списка с конкретным каналом режим `on_down tunnel` разрешает только туннели. Сначала движок пробует закреплённый канал, затем другие доступные каналы секции. Если исходный канал удалён, список продолжает использовать оставшиеся туннели. Если нет ни одного, движок отклоняет соединение. Это правило действует на трафик, который попал в движок и совпал со списком. В Telegram можно задать его командой `/route user:work 2 tunnel`.

Канал считается упавшим, когда его последняя проверка urltest закончилась ошибкой. Пока проверки не было, канал считается живым. Если соединение через канал не открылось, engine сразу пробует следующий вариант из `on_down`, не дожидаясь проверки.

При `balance` engine делит сайты между живыми каналами секции с привязкой к сайту: все соединения к одному сайту (домен второго уровня или IP) идут через один канал, пока он жив и не сменил уровень скорости. Так сайты, которые проверяют IP сессии, не ломаются. Каналы до 1,5 раза медленнее лучшего получают полную долю сайтов, до 2,5 раза половину, медленнее новых сайтов не получают, пока есть другие. Видео-CDN (googlevideo.com, cdninstagram.com, fbcdn.net, telesco.pe, ttvnw.net, nflxvideo.net) делятся по полному имени сервера: поток видео расходится по каналам, а один ролик идет через один канал. При удалении закреплённого канала LuCI показывает предупреждение. Для обычных привязок список возвращается в пул. Режим `tunnel` сохраняет запрет на прямой выход.

Пример:

```
config user_list 'ul_work'
	option section 'main'
	option title 'Работа'
	option domains_text 'jira.example.com gitlab.example.com'
	option subnets_text '10.20.0.0/16'

config list_route 'lr_main_youtube'
	option section 'main'
	list lists 'youtube'
	option channel 'a1b2c3d4'
	option on_down 'pool'

config list_route 'lr_main_user_ul_work'
	option section 'main'
	list lists 'user:ul_work'
	option channel 'direct'
```

### Параметры urltest

Используются в VPN с резервами и в proxy с `proxy_config_type=urltest`.

| Опция | По умолчанию | Описание |
|--------|--------------|----------|
| `urltest_balance` | `0` | Поставьте `1`, чтобы делить сайты по доступным каналам. Привязка отдельного списка важнее. |
| `urltest_failure_threshold` | `1` | Сколько проверок подряд должно закончиться ошибкой, чтобы рабочий канал считался недоступным. От 1 до 10, мастер ставит 2. |
| `urltest_check_interval` | `3m` | Интервал проверки. Указывайте с единицей (`30s`, `3m`), число без единицы engine не разберёт и возьмёт `30s`. Не должен быть больше `urltest_idle_timeout`. В шаблоне стоит `30s` |
| `urltest_log_level` | `info` | Настраивается для каждой секции. `info` записывает первый сбой и восстановление каждого канала с приоритетом `daemon.info`. `error` записывает только первый сбой с приоритетом `daemon.err`. `off` отключает сообщения проверок URLTest в системном журнале. Проверки, диагностика, история задержек и выбор канала работают во всех режимах |
| `urltest_tolerance` | `50` | Допуск по задержке в мс. Узел меняется, только если новый быстрее на это значение |
| `urltest_testing_url` | `https://www.gstatic.com/generate_204` | URL для проверки |
| `urltest_idle_threshold_kbps` | `0` | Порог паузы URLTest в КБ/с (1 КБ = 1000 байт). Целое число от `0` до `1000000`. При `0` пауза выключена. Встроенный движок раз в 2 секунды суммирует приём и передачу по секции. Для VPN берёт счётчики интерфейса |
| `urltest_idle_timeout` | `5m` при включённой паузе | Сколько времени скорость должна оставаться ниже порога. Не меньше `urltest_check_interval`. Без заданного порога встроенный движок продолжает проверять каналы |
| `urltest_interrupt_exist_connections` | `0` | Попадает в план, но native engine не рвёт существующие соединения при смене узла |

### Опции секции без эффекта в native engine

| Опция | Что делала раньше |
|--------|-------------------|
| `enable_udp_over_tcp` | UDP over TCP для SS и SOCKS в sing-box. Native engine опцию читает и игнорирует |
| `domain_resolver_enabled` | Отдельный DNS для имени сервера outbound в sing-box |
| `domain_resolver_dns_type` | Тип этого DNS (`doh`, `dot`, `udp`) |
| `domain_resolver_dns_server` | Адрес этого DNS |
| `list fully_routed_ips` | Заменён на `client_rule` с `mode full_route`, читается только пока нет `client_rule` |

---

## UCI сервиса бота (`/etc/config/hybrid-failover-bot`)

Секция `config bot 'main'`. Эти опции читает init-скрипт `/etc/init.d/hybrid-failover-bot`.

| Опция | По умолчанию | Описание |
|--------|--------------|----------|
| `enabled` | `0` | `1` запускает бота |
| `binary` | `/usr/bin/hybrid-failover-bot` | Путь к бинарнику |
| `config_path` | `/etc/hybrid-failover-bot.json` | Путь к JSON-конфигу бота |
| `log_path` | `/var/log/hybrid-failover-bot.log` | Передаётся боту в `HF_BOT_LOG_PATH`, но бот эту переменную не читает. Журнал бота задаёт `log_path` в JSON-конфиге |

---

## Проверка

`hybrid-failover validate` проверяет URI в `failover_proxy_links` и `urltest_proxy_links`, пару `urltest_check_interval` / `urltest_idle_timeout` и привязки `list_route`. `apply` делает те же проверки перед применением. Остальные команды в [CLI.md](CLI.md).

---

## Пример

См. [examples/glob-uci-commands.txt](../examples/glob-uci-commands.txt) и шаблон [openwrt/etc/config/hybrid-failover](../openwrt/etc/config/hybrid-failover).
