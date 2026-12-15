[Русский](../LUCI.md)

# Find your way around LuCI

Open **Services → Hybrid Failover**. For a first install, follow the [two-channel example](HOWTO.md). Use this page to jump to individual settings.

The screenshots show a test build of 1.8.0 with example names and addresses. The interface follows the LuCI language. English and Simplified Chinese require `luci-i18n-hybrid-failover`.

## Tabs

| Tab | What it is for |
|-----|----------------|
| [Overview](#overview) | Check the active channel, look up a domain or switch manually |
| [Routing](#routing) | Add servers, choose sites and set up DNS |
| [Services and channels](#services-and-channels) | Pin lists to channels and choose fallbacks |
| [Subscriptions](#subscriptions) | Import servers and schedule refreshes |
| [Charts](#charts) | Compare traffic, latency and connections |
| [Diagnostics](#diagnostics) | Check the service, back up settings or restore them |
| [Clients](#clients) | Add a rule for a device |
| [Telegram](#telegram) | Set up the bot and notifications |
| [Update](#update) | Check the version and install a release |

---

## Overview

![The main section and two available channels](img/luci-overview.png)

The summary shows the current channel for the section. A site pinned to another channel can take a different route. Check its domain separately.

Next to the title is the overall status.

| Status | When |
|--------|------|
| **Engine running** | Engine and interception are running without known failures. Some channels may still be waiting for their first check |
| **Warnings** | A channel failed its check, the main VPN switched to backup, DNS failed or the core reported an error |
| **Not working** | The engine is stopped or the traffic interception rules (nftables) are missing |
| **No data** | The router state could not be read |
| **Hybrid Failover is disabled** | Turn the service back on under **Routing** and apply to resume interception |

The app follows your LuCI theme. Open [Quick setup](HOWTO.md#quick) from **Overview**.

The domain check previews the live native engine’s rule for TCP port 443 without device overrides. It shows the fallback and whether direct access is allowed.

Select **Watch for 60 s** and open the site. Counters cover new connections to that exact hostname from all devices. Check subdomains separately. Reused connections and IP addresses without a known domain do not appear. Starting a watch replaces the previous watch on this router.

**Summary** shows the active channel, availability counts and the last switch. The first five rows prioritize the active channel and service bindings. Search, sort or filter by status and source. Expand a row for its history.

In the **Route** panel, **On this channel for** shows elapsed time as `HH:MM:SS`. In **Fastest channel** mode, the first selection starts the timer. **Last switch** shows "none" until the channel changes. When URLTest switches servers, the timer restarts and the switch appears in the history.

The **Do not change dnsmasq and DHCP settings** option leaves those settings under your control. The engine still answers DNS requests and nftables still redirects port 53 from managed clients to the router. Configure your resolver to forward queries to `127.0.0.42#16053`. A green Engine DNS card only confirms that the engine answered the test query.

**Channels.** A channel table with state, channel, latency, trend and role (Main VPN, Backup, Channel, In use now). The trend is drawn from the latency history kept on the router. How many points it keeps is set by "Latency chart points" on the Routing tab. When the router has no history, the chart uses the last 40 samples the browser stored locally.

The chart shows the full history window of 10 to 200 samples, with a default of 50. Availability is the share of successful background checks in the window. Consecutive failures count as one outage. After two failures in five checks, automatic selection prefers stable channels until the affected channel passes three consecutive checks. An unstable channel remains usable as a last resort. The route panel shows why the last switch occurred.

**Switches.** Recent switches of the selected section: time, from, to, reason and latency. Reasons are in plain words, for example "main VPN stopped responding". It shows the last 15 or 50 events.

**Tools.** Run a full check, test the engine DNS or open the channel metrics. **Export history** saves the switch log as `failover-history.json`. **Clear latency history in this browser** leaves the history on the router intact.

![Checks and data in the Tools tab](img/luci-tools.png)

**Check channels now** runs only when you press it. It re-checks every channel, which is a noticeable load on small routers, so the auto refresh does not do it. Without it, latencies come from the last background check.

<a id="exclude"></a>

### How to skip a server without deleting it

In **Overview → Channels**, expand the server, click **Exclude from selection** and confirm. The change takes effect in a few seconds and may interrupt connections. Probes and subscription updates continue. The usual idle pause still applies.

![West carries traffic while North EU is still checked](img/luci-exclusion.png)

The server drops out of automatic selection, load balancing and manual switching. A service pinned to this server follows its configured fallback. Check that setting first if direct access is a concern. To restore the server, select **Show → Excluded**, expand it and click **Include in selection**. Existing pins stay in place.

The native engine tracks each server by ID within its section. Renaming or reordering it keeps the exclusion. Changing the endpoint or credentials can give it a new ID. The primary VPN interface and the last selectable server cannot be excluded. If a refresh would leave only excluded servers, the old list stays in place and the refresh reports an error.

<a id="metrics"></a>

### View Prometheus metrics in your browser

Open **Overview → Tools → Prometheus metrics**. LuCI shows the latest sample across all sections. This works without installing an exporter or opening another port.

![Prometheus metrics for two test channels](img/luci-metrics.png)

- Enter `channel_up` to see which channels are available. A value of `1` means up and `0` means down. A single failed probe can set `channel_probe_success` to `0` while the channel stays up until it reaches the failure threshold.
- Search for `probe_duration_seconds` to see latency in seconds. For example, `0.125` means 125 ms. Failed probes have no duration. A value of `1` for `probes_paused` means checks are paused due to low traffic.
- Enter a section name or channel ID to narrow the results. **Copy** and **Download .prom** use the lines on screen. Clear the search to include all metrics and the `# HELP` and `# TYPE` lines in `hybrid-failover.prom`.
- **Refresh** reads the latest sample without starting new probes. The window keeps the current sample until you refresh it. If the engine stops or the sample is over 15 seconds old, only the engine and freshness indicators remain.

For a history of readings, use **Charts** or [connect Prometheus](#prometheus).

**Download for Grafana (.json)** saves the [whole dashboard](#grafana) regardless of the search filter.

### AWG channels

For a main channel on WireGuard or AmneziaWG the handshake is the main signal and the HTTP check is secondary. With a fresh handshake and a failed HTTP check the channel counts as up with the note `wireguard handshake OK`. With no handshake, or one older than 3 minutes, the channel is down with the reason `no wireguard handshake` or `wireguard handshake stale (...)`. These reasons come from the core in English.

### Manual switch

In the **Switch manually** block pick a section and a channel and press **Switch**. After you confirm, the section is pinned to that channel. In "Fastest channel" mode you cannot switch manually, the channel is picked automatically.

With **Multiple links, use the fastest**, the HTTP test determines the channel. A recent AWG handshake alone can still leave the section on a backup.

If the page shows an error or "No data", check `/etc/init.d/hybrid-failover status` and run **Full check** on the **Diagnostics** tab.

---

## Routing

**Distribute across channels** assigns sites to available servers. A pinned service keeps its own channel.

Under **Routing → What to route → Named lists**, click **+ Custom list**. Give the list a name, enter the site and its CDN domains on separate lines, then pick a channel. To keep the list off your direct connection if the channel fails, choose the tunnels-only fallback. Add more lists and click **Save and apply** once. The same lists appear under **Services and channels**, where you can also edit subnets.

In **Channel checks**, set the number of consecutive failures from 1 to 10. With 2, an established channel stays available after one failure. The second failure marks it down. Success resets the count. Quick setup uses 2 and existing settings default to 1. The percentage reflects this threshold. Individual failed checks remain in history.

Simple mode shows the main fields. Advanced mode adds settings such as channel checks and list downloads. Switching modes only changes which fields are visible.

Two controls in the header manage configuration changes.

- **Save and apply** writes the form changes and applies them. If the connection to the router is lost after applying, LuCI restores the previous settings by itself. With no changes, the button checks the saved config and applies it again. The result appears under the header.
- **More ▾** opens a menu:
  - **Check the saved config** checks the config without applying anything.
  - **Update service lists** downloads the service lists again.
  - **Update subscriptions** downloads the channels from subscriptions again.
  - **Copy section…** creates a copy of a section under a new name (Latin letters, no spaces). The copy is written right away and the page reloads.

### General settings

The block is split into tabs.

| Tab | What is there |
|-----|---------------|
| **Basic** | "Hybrid Failover enabled", "Disable QUIC", "Disable IPv6 on LAN", "Do not change dnsmasq and DHCP settings", "Bypass devices" |
| **DNS** | "DNS protocol", "DNS server", "Bootstrap DNS", "How to reach the upstream" (WAN and the active channel at once, WAN only, or the channel only), "DNS answer TTL, s" |
| **Lists** | "Service list update interval", "Download lists through the tunnel" and through which section |
| **Clash API** | Clash API address, Yacd web panel, access from the internet, API secret |
| **Advanced** | "Main section", "Outgoing interface", "Main VPN check interval", "Webhook on switch", "Switch log lines", "Latency chart points", "Cache file" |

The Clash API tab, "Cache file" and "Outgoing interface" are left over from the old sing-box engine; the native engine does not use them.

Clear "Hybrid Failover enabled" and click "Save & Apply" to stop the engine and remove traffic interception for all sections. Check it again and apply to resume. The monitor keeps watching for changes. Boot settings stay unchanged. If you forward DNS manually to the engine, change the upstream before disabling. See [UCI.md](UCI.md).

"Bypass devices" and "Devices fully through the tunnel" (in a section) are old lists. The core reads them only while the **Clients** tab has no rules. New rules are better set there.

### Routing sections

Start with the main section, `glob`. Add another if a group of sites needs a different set of channels or settings.

![Connection settings in the main section](img/luci-routing.png)

**Connection.** The main field is "Route traffic via".

| Value | Meaning |
|-------|---------|
| **Proxy channels** | Traffic goes through proxy links. "Channel setup": several links (the fastest one is used), a single link, or sing-box outbound JSON |
| **VPN interface** | Traffic goes through a VPN interface on the router (field "VPN interface", e.g. `awg0`). With "Backup channels when the VPN is down", backup proxies are added to it |
| **Block** | The section's domains and subnets are blocked |

LuCI moves links only when the destination list is empty. If both lists contain links, save a copy before switching. Saving the form can remove the hidden list.

"When to switch" (for a VPN with backups):

| Value | How it works |
|-------|--------------|
| **Only when the VPN is down** | Traffic goes through the VPN while it answers. If the VPN is down, a backup channel takes over |
| **Return to the VPN as soon as it is back** | The same, but as soon as the VPN answers again, traffic moves back to it right away |
| **Always use the fastest channel** | There is no main channel: the VPN and the proxies compete on equal terms, traffic goes through the fastest live one. Channels do not show the "Backup" role |

**Use a direct connection if all channels are down** allows traffic to go through your ISP. A list set to **Tunnels only** still blocks direct access. [Example with both channels down](HOWTO.md#lists).

**Channels.** The "Channels" list (for the several-links mode) or "Backup channels" (for a VPN). Paste a link into the field at the bottom and press **Add**; several links can be pasted at once, one per line. vless, hysteria2, awg2, trojan, ss, socks and vpn:// work. Each channel shows its latency from the last check. Reorder by dragging or with the ↑ and ↓ arrows (tooltips "Move up" and "Move down"), ✕ deletes a channel. For backup channels, the higher a channel is, the earlier it is used. The pencil ✎ opens the link: you can edit it (**Save link**), see how the core reads it (**Decode**), or **Copy** it. The "UDP over TCP for Shadowsocks and SOCKS" flag is here too.

Set the check interval and URL. **Switch threshold, ms** controls how much faster another channel must be to trigger a switch. The built-in engine leaves existing connections open when switching channels.

**Pause checks when traffic is low.** Under **Channel checks**, set **Pause threshold, KB/s** to `50` and **Time before pausing** to `5m`. The built-in engine adds up download and upload speeds across the section every two seconds. After five minutes below 50 KB/s, it skips the next scheduled URLTest and waits. Traffic still flows through the selected channel.

Checks resume when the speed reaches 50 KB/s, a client connection fails or the channel selector changes. If every channel fails a check, the engine keeps retrying. Primary VPN monitoring runs independently. Set the threshold to `0` to keep checking at all times. This is the default.

**Channel check log** defaults to `info`. You get one message when a channel fails and one when it recovers. Select `error` for failures only or `off` to stop logging probes. You can still see the latest result and latency history in LuCI.

**What to route.** "Service lists" (picked with chip buttons), "Own domains", "Own IPs and subnets" (as a list or as text) and "Devices fully through the tunnel".

**External lists.** "Domain lists by URL", "Subnet lists by URL", "Domain files on the router", "Subnet files on the router".

**Advanced.** "Own DNS for section servers" (for a VPN), with the protocol and address of that DNS. The native engine does not use these fields.

All UCI options are described in [UCI.md](UCI.md).

---
## Subscriptions

![Sample subscription details and server filter](img/luci-subscriptions.png)

Save the URL first, then click **Update subscriptions**. The last successful refresh tells you how current the list is. Usage and quota appear if the provider supplies them. Refresh history is kept until reboot.

**Subscription status** shows what the panel reported at the last refresh: title, number of servers, expiry with days left, the reason of a failure. If the panel sent a link, **Renew or ask** appears next to it. With no subscriptions the block says where a subscription for the router can be obtained. Channels from a subscription appear in the channel list of the main section under their own names. A refresh replaces only the subscription channels; channels added by hand stay.

**Overview**, **Routing** and **Services** show the subscription number and title next to imported channels. Numbers follow the order in **Subscription status** at the last import. A connection shared by several subscriptions shows all its sources. Subscriptions can share one section. Manually added channels have no subscription label.

If a provider reports an expiry date, the **Overview** header shows a warning seven days before expiry. The warning turns red when the subscription expires. Refresh subscriptions after renewal to update the date.

After updating, refresh the subscription to import the new labels. One automatic selection profile can contain several servers. Hybrid Failover imports the supported connections individually and uses its own selection policy. If the same connection also has a separate named profile, its name takes priority. Different transport or TLS settings stay separate, so the number of channels can differ from the number of profiles in a mobile app.

## Services and channels

![Lists and their fallbacks](img/luci-services.png)

Find a service by name or a domain in a custom list. Editing a rule previews the new route and whether direct access is allowed. The shared bar counts changes and lists affected sections. Save and cancel apply to all those sections. Expand the channel cards below the table to see load or rename a channel.

Compare **Channel** and **Now**. One shows your choice, the other shows the current route. Pick a fallback under **If the channel is down**. [Compare all four options](HOWTO.md#lists).

**Distribute across channels** assigns sites to available channels based on latency. The key is usually a second-level domain or IP. Some video services, including `googlevideo.com`, use the full server name. See the [routing rules](UCI.md#config-list_route-name).

**Distribute automatically** puts lists on live channels: heavy services (video) land on different channels, faster channels get more. It needs at least two live channels. **Use the pool for all lists** removes ordinary bindings. Both bulk actions preserve Tunnels only bindings. You can adjust the result before saving. **+ Your list** creates a `user_list` with domains and subnets and lets you pick its channel right away.

Click **Save and apply** after editing the table. When adding or editing a custom list, **OK** also applies pending table edits.

## Charts

**Download CSV** exports the selected channels and visible time range. Timestamps use UTC. Rates are in bytes per second. Delay is in milliseconds, with −1 for a failed check and 0 for no measurement.

Both screenshots use simulated traffic. If a video stalled, select the time around the stall and compare traffic with latency.

![Comparing two channels](img/luci-charts.png)

Choose channels to compare. Up to three are shown by default. Switch markers help relate a change in channel to latency and traffic.
Live charts per channel: inbound and outbound traffic, open and new connections, probe latency with 300 ms and 1 s thresholds and marks for failures, and the traffic share over the period. The window goes from 5 minutes to a day, refresh from 2 to 30 seconds, or paused.

Drag over a chart to zoom in, double-click to reset. Click a channel in a legend or a tile to show only that channel on every chart, Ctrl/Cmd+click hides or shows it. Hovering shows the values of all channels at that moment on every panel at once.

The native engine writes the data every 2 seconds (last 10 minutes) and every minute (a day) into router memory, so history starts over after a reboot. Bytes of interface channels (VPN, AWG) come from the interface counters; for proxy channels the engine counts them.

The same view in dark mode.

![Charts in the dark theme](img/luci-charts-dark.png)

### Prometheus

To check the current values once, [open the metrics in LuCI](#metrics). Follow the steps below for continuous monitoring.

The LuCI package includes a collector for `prometheus-node-exporter-ucode`. If you already use this exporter, check the metrics after updating. To start from scratch on OpenWrt 25.12, run these commands on the router.

```sh
apk add prometheus-node-exporter-ucode
/etc/init.d/prometheus-node-exporter-ucode enable
/etc/init.d/prometheus-node-exporter-ucode start
wget -qO- 'http://127.0.0.1:9101/metrics?collect=hybrid_failover'
```

The default listener is local. For a separate Prometheus server, make the exporter reachable only from your monitoring network and scrape `/metrics`. The collector reads the latest sample every time Prometheus requests it. It does not run extra probes. Match the `section` and `channel` labels to the IDs in `hybrid-failover rpc ListRoutes`.

| What to plot | PromQL |
| --- | --- |
| Availability over the last hour, % of recorded samples | `100 * avg_over_time(hybrid_failover_channel_up[1h])` |
| Probe latency in ms | `1000 * hybrid_failover_channel_probe_duration_seconds` |
| Receive rate in bytes/s | `rate(hybrid_failover_channel_receive_bytes_total[5m])` |
| Active connections | `hybrid_failover_channel_active_connections` |

`channel_up` reflects the failure threshold. `channel_probe_success` shows the last individual result. Failed probes have no latency value. Check `channel_probe_timestamp_seconds` and `channel_probes_paused` to spot old measurements. If the engine stops or the sample is over 15 seconds old, `hybrid_failover_sample_fresh` is 0 and the collector omits channel metrics. A gap means no data. Use CSV for the chart history from before Prometheus started collecting.

### Channel names in Prometheus

Under **Routing → General settings → Main**, enable **Channel and subscription names in Prometheus** and save the changes. Anyone who can read the metrics will see those names. By default, `name` contains the channel ID and `subscription` is empty. When enabled, a missing display name falls back to the ID and an untitled subscription appears as its number. Subscription URLs are never exported. Turning names off affects future samples. Prometheus retains names in previously collected data.

The labels live on `hybrid_failover_channel_info`, which has a value of 1. Renaming a server keeps the original traffic counters. A channel can be up and excluded at the same time. Use `hybrid_failover_channel_excluded == 1` to find these exclusions. To display reachability with names, use

```promql
hybrid_failover_channel_up
  * on(job, instance, section, channel) group_left(name, subscription)
    hybrid_failover_channel_info
```

### Grafana

1. Check that Prometheus collects the router's metrics and add it as a data source in Grafana.
2. In **Overview → Tools → Prometheus metrics**, click **Download for Grafana (.json)** or use the [dashboard from the repository](../../grafana/dashboards/hybrid-failover.json). The file contains the layout and queries only.
3. In Grafana, open **Dashboards → New → Import**, upload the JSON and click **Import**.
4. Select **Prometheus**, **Job**, **Router** and the sections you want. Check **Engine** and **Sample** first. For traffic rates, wait for at least two scrapes.

![Grafana dashboard with two test channels](../img/grafana.png)

---

## Diagnostics

![Full check in manual DNS mode](img/luci-diagnostics.png)

Expand the full response for details. Remove private network information before sharing it.

| Button | What it checks |
|--------|----------------|
| **Full check** (in the header) | Engine, traffic interception, DNS and config at once. Takes up to a minute |
| **Individual checks → Config** | Builds the config from the settings and checks that the engine will accept it |
| **Individual checks → Traffic interception** | That the nftables rules sending traffic into the engine are in place |
| **Individual checks → Engine DNS (fake-IP)** | Whether the engine at `127.0.0.42#16053` returns a fake IP for the test domain. Client DNS forwarding is checked separately by the administrator |

The backup contains only `/etc/config/hybrid-failover` and can include keys and links. Back up Telegram and OpenWrt settings separately.

- **Download backup** sends the settings archive to the browser.
- **Save on the router** puts the archive into `/tmp/hybrid-failover-uci-backup.tar.gz`.
- **Restore from backup** (collapsed) replaces the current settings with those from a file on the router. The file must be in `/tmp`. After restoring, press **Save and apply** on the **Routing** tab so the engine rereads the settings.

[Restore a backup from your computer](HOWTO.md#backup).

---

## Clients

![Active TV rule](img/luci-clients.png)

Reserve the address in DHCP. After applying, compare the editor row with **In effect now**.

### Modes

| Mode | What happens |
|------|--------------|
| **All traffic through the tunnel** | Routes through the section ahead of ordinary lists. Blocks and strict bindings take precedence |
| **All traffic through Hybrid Failover, then by lists** | Only services from the lists go through the tunnel, but even direct access by IP is checked |
| **Bypass Hybrid Failover for DNS and traffic** | A device using router DNS can still receive a FakeIP and enter a tunnel. Check DNS on the device |
| **Always direct** | The built-in engine does not currently implement this mode. Do not rely on it to bypass rules |

[More about device modes](UCI.md#config-client_rule-name).

### Blocks on the page

| Block | What it is |
|-------|------------|
| **Rules** | The rule table: IP or subnet, device name (from DHCP leases), action, section (only for "All traffic through the tunnel"). Rows can be dragged |
| **In effect now** | Read-only: the rules as the running engine sees them. Columns Device, Action, Section |

If **In effect now** says "No device rules", there are no rules yet and every device follows the section rules. "The engine is not running" means the rules take effect once the service starts (`/etc/init.d/hybrid-failover start`).

If some rules come from the old "Bypass devices" and "Devices fully through the tunnel" fields on the Routing tab, the page says so. As soon as one rule exists here, the old fields are no longer used.

### Adding a rule

1. Press **Add a device from the network** in the header. In the dialog choose what to do with the device and, if needed, through which section. Then press **Add** next to the device. You can also do it by hand: **Add row** under the table, then type the IP.
2. Check the mode and section in the **Rules** table.
3. Press **Save & Apply** at the bottom of the page. This is the usual LuCI apply: if the connection to the router is lost, LuCI restores the previous settings. After applying, the service rereads the rules by itself.
4. Check the **In effect now** block. A row with the device and mode should appear.

### Add a device from the network

The device list comes from the router's DHCP leases. Devices that already have a rule are not shown.

If the list is empty:

- Check `/tmp/dhcp.leases` on the router.
- Make sure dnsmasq is running.
- Look at the standard LuCI page **Status → Overview**, where DHCP leases should also be listed.

---

## Telegram

![Bot form without a token or IDs](img/luci-telegram.png)

This tab configures the bot (package `hybrid-failover-bot`). It is shown only when the bot is installed. The header shows the bot state ("Bot running" or "Bot stopped", "Autostart off") and two buttons: **Restart** and **Save bot settings**.

**Bot.** "Bot token" (issued by @BotFather, **Show** reveals it), "Router name" (how the router is called in notifications and the bot panel, empty means the hostname), "Administrators" and "View only" (Telegram IDs, comma-separated).

**Notifications.** "Report channel switches" and "At most once every, s" (10 or more). The collapsed **Advanced** block has the Clash API address (needed only by old sing-box installs), the Hybrid Failover service script, the check timeout, the bot log and the action log.

The `routers` list, `allow_shell_ids` and the `watchdog_*` keys are not in the form; edit them in `/etc/hybrid-failover-bot.json` by hand.

**Save bot settings** writes the changed fields, applies them and restarts the bot. If any step fails, the draft is rolled back, the bot's working settings stay as they were, and the reason is shown under the header.

**Service.** A standard LuCI form with the **Startup** tab ("Start the bot with the router") and the **Files** tab (bot program, settings file, log). It is saved with the LuCI buttons at the bottom of the page, separately from the header button.

Bot commands are described in [bot/README.en.md](../../bot/README.en.md).

---

## When changes take effect

| Page | What happens |
|------|--------------|
| **Routing** | The **Save and apply** button in the header. Changes are applied with rollback and the service rereads the settings. With no changes the button re-applies the saved config |
| **Services and channels** | **Save and apply** saves pending rules across sections. Renaming a channel or deleting a custom list applies immediately after confirmation |
| **Subscriptions** | Save and apply changes to links and settings before refreshing subscriptions |
| **Clients** | **Save & Apply** at the bottom of the page, the service rereads the rules |
| **Telegram** | **Save bot settings** applies the settings and restarts the bot right away. Autostart is saved with the LuCI buttons at the bottom |
| **Diagnostics** | Restoring from a backup changes the settings file but does not apply it. Press **Save and apply** on the Routing tab |

---

## Update

![Test build before checking GitHub](img/luci-update.png)

Click **Check for updates**. Under **Versions**, compare the installed version with the latest GitHub release. If an update is available, review the changes and [download a backup](HOWTO.md#backup) before clicking the button with the new version number.

Once you confirm, the router downloads the packages, checks sizes and hashes against `manifest.json`, installs them and restarts the services. The bot and curfew are updated only if already installed. Leave the page open to see progress or close it and check back later. LuCI may briefly disconnect.

After the page reloads, check the installed version, engine status and active channel. A warning appears if the installed version differs from the expected release.

You can also check and upgrade over SSH.

```sh
hybrid-failover update check     # what GitHub has
hybrid-failover update apply     # install the latest release (in the background)
hybrid-failover update status    # progress and log of the last update
```

`apply --foreground` installs in the current console, `--tag vX.Y.Z` picks a specific release, `--force` allows the same or an older version.

---

## Related docs

| Document | Contents |
|----------|----------|
| [OVERVIEW.md](OVERVIEW.md) | Architecture, URIs, DNS, failover |
| [UCI.md](UCI.md) | All UCI options, including `client_rule` |
| [INSTALL.md](INSTALL.md) | Installing the packages |
| [luci/README.en.md](../../luci/README.en.md) | LuCI sources, rpcd, package build |
