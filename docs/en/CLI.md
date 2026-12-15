[Русский](../CLI.md)

# `hybrid-failover` commands

Run these commands over SSH on the router. For the browser workflow see the [walkthrough](HOWTO.md#check).

## Start here

```sh
hybrid-failover validate
hybrid-failover status
hybrid-failover health
hybrid-failover rpc ExplainRoute video.example
```

First validate the configuration. Check `service_disabled`, `engine_running` and `nft_ok` in `status`. A stopped engine is expected when disabled in settings. Use `health` for fresh channel probes. For a specific section use `hybrid-failover rpc Status glob` or `hybrid-failover rpc Health glob`.

`ExplainRoute` predicts a domain rule without device overrides. Replace `video.example` with your hostname. To watch new connections, run `hybrid-failover rpc ExplainRoute www.youtube.com watch` and open the page on a LAN device. Within a minute run `hybrid-failover rpc ExplainRoute www.youtube.com` without `watch` to read the counters. Another `watch` resets the observation. [Interpret the result](HOWTO.md#check).

The command tables below omit the `hybrid-failover` prefix.

## Service

| Command | What it does |
|---------|--------------|
| `start` | Prepares the plan and cron jobs. Use `/etc/init.d/hybrid-failover start` to launch the service. The monitor installs nft rules once TPROXY is listening and FakeIP passes UDP and TCP checks |
| `stop` | Removes nft rules and cron jobs. In managed mode restores dnsmasq and LAN IPv6 from backup |
| `restart` | `stop`, then `start` |
| `reload` | Re-reads UCI and updates the engine |
| `monitor` | The procd process: engine, failover controller and watchdog. Not run by hand |

Use `/etc/init.d/hybrid-failover stop` to stop the service and its monitor. The standalone `hybrid-failover stop` command leaves the procd process running. Start it with `/etc/init.d/hybrid-failover start`.

## Configuration

| Command | What it does |
|---------|--------------|
| `migrate [--dry-run]` | Brings UCI up to the current schema, see [OVERVIEW.md](OVERVIEW.md#schema-migration). Prints `migration: no changes` when there is nothing to do |
| `validate [--dry-run] [--uci PATH]` | Checks URIs, `urltest_check_interval` / `urltest_idle_timeout` pairs, `list_route` bindings and builds the engine plan |
| `apply [--dry-run] [--uci PATH]` | Prepares the plan and asks the monitor to update routing |
| `pending capture` | Appends `uci changes hybrid-failover` to the snapshot in `/etc/hybrid-failover/pending` |
| `pending validate` | Checks the snapshot |
| `pending apply` | Commits staged changes (or replays the snapshot) and applies them |
| `pending rollback` | Deletes the snapshot |

`--uci PATH` checks or applies another file instead of `/etc/config/hybrid-failover`. How pending works is described in [OVERVIEW.md](OVERVIEW.md#pending-config-luci-and-bot).

## Lists and subscriptions

| Command | What it does |
|---------|--------------|
| `list-update` | Downloads community lists into `/etc/hybrid-failover/rulesets/` and updates the engine if they changed |
| `subscription-refresh [--dry-run] [--merge=false]` | Fetches links from `settings.subscription_urls` and writes them to `main_section` |

`subscription-refresh --dry-run` only downloads and prints the link count. By default manually added links are kept; `--merge=false` replaces the whole list. A `--section` flag exists, but when `settings.main_section` is set (the template sets it), `main_section` wins.

## Status and checks

| Command | What it does |
|---------|--------------|
| `status` | JSON: engine, nft, fakeip, active outbound, controller |
| `health` | Same plus a live channel probe |
| `global-check` | Same as `status` |
| `check-nft` (or `check`) | The `inet hybrid_failover` table is in place |
| `check-fakeip` | DNS query to `127.0.0.42`, expects a `198.18.x.x` address. No `dig` needed |
| `check-proxy [url]` | Plain HTTP GET from the router, `https://www.gstatic.com/generate_204` by default. Checks internet access, not a channel |

The `clash_ok` field in the report is kept for compatibility and mirrors `engine_running`.

### Metrics

`hybrid-failover rpc Metrics` returns service and section metrics in the `prometheus` field. For the latest channel sample in JSON, run `ubus call hybrid-failover channel_metrics`. The [LuCI viewer](LUCI.md#metrics) formats this sample as Prometheus text and can save it as a `.prom` file.

To exclude a server, get its section and ID from `hybrid-failover rpc ListRoutes`. Replace `glob` and `19f65353` in `hybrid-failover rpc SetChannelExcluded glob 19f65353 1`. Use `0` to restore it. This saves the section's `list excluded_channels` immediately. See [fallback behavior](LUCI.md#exclude). In the global settings, `option metrics_names '1'` enables [display names for Prometheus and Grafana](LUCI.md#grafana).

## Updates

| Command | What it does |
|---------|--------------|
| `update check` | Latest GitHub release and whether an update is available |
| `update apply [--tag vX.Y.Z] [--force] [--foreground]` | Installs a release. Runs in the background by default, `--foreground` runs in the current console, `--force` allows the same or an older version |
| `update status` | Progress and log of the last update |

Details in [INSTALL.md](INSTALL.md#releases-and-updates).

## RPC

`hybrid-failover rpc <method> [arguments]` returns JSON. `rpc GlobalCheck` provides `ok` and `report`. Without `rpc`, `global-check` prints the regular status.

| Method | Purpose |
|--------|---------|
| `Status`, `Health`, `GlobalCheck`, `CheckNft`, `CheckFakeip` | Status and checks |
| `ExplainRoute <domain> [watch]` | Predict a route or watch a hostname |
| `Validate`, `Apply` | Check and apply UCI |
| `CapturePending`, `PendingValidate`, `PendingApply`, `PendingRollback` | Pending config |
| `History`, `ExportHistory`, `DelayHistory`, `Metrics` | Switch log, delay history, service and section metrics |
| `SwitchProxy` | Manual switch of a section selector |
| `DecodeURI` | Show how core parsed a link |
| `ListClients` | Effective client rules |
| `ListRoutes` | Section channels and list bindings |
| `ListUpdate`, `SubscriptionRefresh`, `SubscriptionStatus` | Lists and subscriptions |
| `DuplicateSection` | Copy a routing section |
| `BackupUCI`, `BackupDownload`, `RestoreUCI` | UCI backup |
| `UpdateCheck`, `UpdateApply`, `UpdateStatus` | Updates |

Which of them LuCI calls is listed in [luci/README.en.md](../../luci/README.en.md).

## Logs and files

```sh
logread -e hybrid-failover                     # core system log
cat /var/log/hybrid-failover/history.jsonl     # switch log
cat /tmp/hybrid-failover/update/update.log     # last update log
```
