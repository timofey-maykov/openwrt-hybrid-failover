[Home](../../README.en.md) · [Русский](../HOWTO.md) · [Installation](INSTALL.md) · [LuCI reference](LUCI.md)

# Set up Hybrid Failover

I usually start with one website and a phone on the router's Wi-Fi. That gives me one rule to check if something goes wrong. I add the other sites and devices once that works.

[Add a server or subscription](#connect) · [Back up an existing VPN](#vpn) · [Choose sites](#lists) · [Check a route](#check) · [Add a device](#clients) · [Troubleshoot](#help) · [Restore settings](#backup)

The screenshots show a test router with two channels named North and West. The addresses, device names, quota and chart data are examples. You can check a rule against `video.example`, but there's no video site at that address.

<a id="quick"></a>

## Quick setup

On a fresh install the wizard opens when you first visit **Overview**. Click **Quick setup** to open it again. To extend an existing setup use **Subscriptions** or **Routing**. The wizard replaces all Hybrid Failover settings and asks for confirmation before doing so.

1. Paste a subscription or server link, or choose an active tunnel on the router. Click **Check**. The router requests a test page through each channel without changing your settings. New AmneziaWG tunnels are checked at startup.
2. Choose services or enter sites separated by commas. The rule applies to the whole network by default. To use it only on your TV, enable **Only for selected devices** and choose the TV. Reserve its IPv4 address in DHCP.
3. Review the list and click **Save and apply**. The wizard enables the service, configures DNS and disables IPv6 on the LAN. While the service runs, selected sites require a working tunnel unless you explicitly allow direct access.

Initially, the wizard adds responding servers and deferred AmneziaWG channels. Subscriptions refresh daily. Start the 60-second watch and open the exact domain on the device shown. For multiple devices the wizard shows the first one.

If the wizard stops at the first step, check the message below the link. For example, if `nft_tproxy` is unavailable, install `kmod-nft-tproxy` for the running kernel and click **Check** again. If the `awg` command is missing, check the [AmneziaWG packages](INSTALL.md#amneziawg-31). The wizard keeps the link in the field.

In 1.8.4 the wizard could stop when `nft_socket` was missing even if traffic interception worked. If the old message mentions both modules, update Hybrid Failover and its LuCI app together, then refresh the page.

If the startup check fails, the wizard attempts to restore the previous settings. You can also click **Restore previous settings** after a successful setup or reopen the wizard to restore them until the configuration changes. The preview expires after 15 minutes.

### Amnezia Premium

**To keep your current setup**, open **Subscriptions → Add Amnezia Premium**. Paste the full `vpn://` key and check the available slots. Choose a protocol and 1 to 7 connections within the available limit. Pick a country for each connection or leave automatic selection on. Click **Add**. Each new channel uses one slot and joins the main section. Existing subscriptions, rules and update schedules stay in place.

**For a fresh setup**, use the wizard below. It replaces your current Hybrid Failover settings.

1. Open **Overview → Quick setup**, paste the entire `vpn://` key and click **Check**. The router asks Amnezia for the list of countries and the device count. This step uses no device slot.
2. Leave **Automatic by latency** selected or pick a country, then choose **VLESS** or **AmneziaWG**. If you have no [AWG packages](INSTALL.md#amneziawg-31), choose VLESS.
3. Click **Get profile and test**. The first request registers the router even if you close the wizard afterwards. A new request on this router can replace its previous profile. If all slots are in use, remove an unused device in the Amnezia app.
4. Choose sites and devices, then review the changes. Applying quick setup replaces your existing Hybrid Failover configuration. With manual selection, VLESS is tested immediately and AmneziaWG after the interface starts. Automatic selection uses temporary tunnels to compare countries.

For VLESS subscriptions added in 1.8.6 or earlier, click **Subscriptions → Refresh subscriptions** after upgrading. This restores the intermediate XHTTP server when required by the profile. You do not need to repeat quick setup.

The wizard sets up a daily refresh. **Subscriptions** shows the country, protocol and expiry date if supplied. You can change the schedule or refresh manually. A timeout on one server is a reason to try a different country. Removing the subscription from the router does not free a slot in the Amnezia app.

Each key starts with one channel. Select 1–7 connections in the wizard. Automatic selection is the default. You can choose any country manually. Those countries are excluded from automatic selection.

For one automatic channel the router samples up to five countries, for two up to six, and for seven up to eleven. It uses one requested slot for sequential tests. After one warm-up request it averages two successful HTTPS requests per tunnel. A failed sample disqualifies that country. This can take several minutes. The wizard shows the selected countries and HTTPS response times including TLS. Increasing the count under **Subscriptions** runs selection only for new connections. Each channel uses a device slot and the same protocol. The router checks channels separately and selects the fastest. Four other devices on a seven-device plan leave room for three router channels.

To resize without resetting rules, open **Subscriptions → Amnezia → Number of connections** and click **Apply**. Reducing the count removes the last channels and requests that Amnezia free their slots. Check the device list in the Amnezia app if the API was unreachable.

By default the router checks the last three tunnel tests every minute. If all three failed, it retries the tunnel and contacts Amnezia. If the gateway responds and the tunnel is still down, it requests one other country with the same protocol. Countries cycle by country code. The new country stays selected across refreshes. Attempts are at least 10 minutes apart while the router is running. Turn off **Switch Amnezia country on failure** in **Subscriptions** to keep a fixed country. This requires a running cron service and regular channel checks.

Keep the key and backups private. The router stores the key in its configuration and the device identity in `/etc/hybrid-failover/amnezia.seed`. Save that file separately before a reset. Restoring just the configuration on a clean system can use another slot. A `vpn://` export with a built-in server profile is imported locally without contacting the API.

The steps below cover manual configuration.

<a id="connect"></a>

## 1. Add a connection

After [installation](INSTALL.md), go to **Services → Hybrid Failover → Routing → Routing sections** and open `glob`. This is the main section. It holds the channels and the rules for what to send through them.

The default configuration includes `awg0` and a sample backup link. If you don't already have a VPN interface, select **Connection → Proxy channels**. Changing modes can move links into an empty list. Remove the `example.com` entry with **×** and check the list before refreshing a subscription. Keep your own channels if you're upgrading.

![Selecting multiple links in the main routing section](img/luci-routing.png)

Pick the option that matches what you have.

### A server link

Links starting with `vless://`, `ss://`, `trojan://`, `hysteria2://`, `hy2://` or `socks5://` describe individual servers. You can also import Amnezia `vpn://` links. For AmneziaWG, [check the required packages](INSTALL.md).

- For one server without a backup, choose **Single link** and paste it into **Link**.
- For several servers, choose **Multiple links, use the fastest**. Under **Channels**, paste one link per line and click **Add**.

Click **Save and apply**. Check the names and response times under **Overview → Channels**. Make sure the backup responds too.

![Two channels and their response times](img/luci-channels.png)

### A subscription

A subscription URL such as `https://demo.example/sub` lets the router fetch a list of servers. Anyone with your real URL may be able to use the subscription. Keep it out of screenshots.

1. In `glob`, select **Proxy channels → Multiple links, use the fastest** and apply. To use the servers as VPN backups, [enable backups first](#vpn).
2. Open **Subscriptions** and paste the URL into **Subscription links**. Click **+** for another row.
3. Set the **Update subscriptions** schedule or leave it on manual.
4. Click **Save and apply**, then **Update subscriptions** at the top. Check the last successful refresh time and the number of channels added. Look for them in **Overview**.

![The Demo subscription with two servers and a refresh schedule](img/luci-subscriptions.png)

Subscriptions feed the main section. Before the first successful refresh, traffic can go through your ISP if direct access is enabled. If direct access is disabled and the empty section won't apply, add a working server link manually first.

Use **Exclude servers by keyword** to skip names containing specific words. Save and refresh again. Matching ignores case. If the filter excludes every server, the router reports an error and keeps the current list. Refreshing leaves manually added links in place.

<a id="vpn"></a>

### An existing VPN interface

1. Under **Connection**, select **VPN interface** and enter the actual interface name. Keep `awg0` only if that's what your router uses.
2. Enable **Backup channels when the VPN is down**. Add links under **Channels → Backup channels** or set up a subscription.
3. Pick **When to switch** and click **Save and apply**.

| Setting | What happens |
| --- | --- |
| Only when the VPN is down | Two consecutive failures switch to a backup. Two successful checks switch back. |
| Return to the VPN as soon as it is back | Two failures switch to a backup. One success brings the VPN back into use. |
| Always use the fastest channel | A backup can win on latency even while the VPN is up. |

The table shows the default check counts. You can adjust them in advanced mode.

If playback stalls during a switch, reopen the video. New connections can take the new route while the player is still waiting on an old connection.

<a id="lists"></a>

## 2. Choose which sites to route

### Use the built-in YouTube list

Open **Routing → glob → What to route → Service lists**, select **YouTube** and click **Save and apply**. To fetch fresh domains and subnets manually, use **More → Update service lists**. The nearby **Update subscriptions** button fetches servers.

![YouTube selected in the service lists](img/luci-targets.png)

Leave **Pool (fastest channel)** if any available channel will do. To use a particular server, select it in the YouTube row under **Services and channels**.

### Make a list for your own site

Open **Services and channels → + Custom list**. I named mine `Video`, entered `video.example` in **Domains** and chose `North` under **Channel**. Use your real domain without `https://` or a path. Subdomains match as well.

![The custom list reopened with the pencil button](img/luci-list.png)

Check any pending edits in the table before clicking **OK**. They apply along with the list. Use the pencil to edit it later.

### Decide what to do if a server goes down

Set **Channel** and **If the channel is down**, then apply your changes. Check the **Now** column.

![Video pinned to North and Music pinned to West](img/luci-services.png)

| Setting | What happens to Video if North fails |
| --- | --- |
| Tunnels only | Try West. If West is down too, block access. |
| Block | Block access immediately, even if West works. |
| Use the section pool | Follow the settings in `glob`, which may allow direct access if all channels fail. |
| Connect directly | Use the ISP connection. |

I chose **Tunnels only** for Video and **Use the section pool** for Music. To prevent direct fallback for the rest of the section, turn off **Use a direct connection if all channels are down** and review individual list overrides.

These rules depend on the running service intercepting traffic. Turning off Hybrid Failover stops interception altogether.

<a id="check"></a>

## 3. Check the route

**See which rule matches.** Go to **Overview → Check a domain route**, enter `video.example` or your own domain and click **Check**. Here the rule picks North, allows only tunnels on failure and rules out direct access.

![The predicted route for video.example](img/luci-route.png)

**See where a connection went.** The prediction covers TCP without device rules. Enter the exact hostname of a live site, click **Watch for 60 s** and open a fresh connection from a phone or computer behind the router.

The counter includes new connections from all devices to that exact hostname. Watching `www.youtube.com` can show the page request while the video comes from a separate host under `googlevideo.com`. Watch that full hostname separately. An app reusing an existing connection can also leave the counter at zero.

To isolate a TV's requests, close the same site on other devices while testing. Starting a watch for another hostname replaces the previous one.

<a id="clients"></a>

## 4. Add a device rule if needed

Skip this if everyone uses the same rules. Reserve the device's address in DHCP first so another device won't inherit its rule later.

Open **Clients → Add a device from the network**, pick the device and select `glob`.

- **All traffic through the tunnel** also sends traffic outside the ordinary lists through the section.
- **Route all traffic through Hybrid Failover and apply service lists** lets the rules decide, including for connections by IP. That's the option shown below.

Click **Apply** and look under **In effect now**.

![List-based routing for TV-Demo](img/luci-clients.png)

<a id="help"></a>

## How do I save the current channel metrics?

1. Open **Overview → Tools → Prometheus metrics**.
2. Click **Refresh** when the problem occurs. To see just one channel, enter its ID in the search box.
3. Click **Copy** or **Download .prom**. Clear the search first if you need the full file.

[See screenshots and learn how to read the values](LUCI.md#metrics).

To track a server over time, [import the Grafana dashboard](LUCI.md#grafana). To keep measuring a server without sending traffic through it, [exclude it from selection](LUCI.md#exclude).

## Troubleshooting

Start with **Diagnostics → Full check**. It takes up to a minute and leaves settings alone.

![Engine, interception and DNS checks on the test router](img/luci-diagnostics.png)

| Symptom | What to check |
| --- | --- |
| A refresh succeeded but there are no channels | Check the main section, multiple-link mode or VPN backups and the number of filtered servers. |
| A channel responds but a site won't open | Check the exact hostname, **Now** and the device rule. Latency measures the test URL. |
| The page loads but playback stalls | Compare the time of the stall with the channel chart. Check the video host and try a new connection. |
| DNS passes but the phone can't open sites | The check queries the engine directly. Check the phone's DNS server and dnsmasq forwarding. [How DNS works](OVERVIEW.md). |
| Old controls remain after an upgrade | Reload without cache and check the installed versions on the update page. |

When [reporting a problem](https://github.com/timofey-maykov/openwrt-hybrid-failover/issues), include the OpenWrt and service versions, device type, time and time zone, steps and check results. Remove links, keys, addresses, device names and IDs from logs and screenshots. Keep configuration files and backups private.

<a id="backup"></a>

## Back up and restore

Before experimenting, click **Diagnostics → Download backup**. This saves `/etc/config/hybrid-failover` only. Back up the bot and the rest of OpenWrt separately. Keep the archive private as it contains connection links.

**Save on the router** stores `/tmp/hybrid-failover-uci-backup.tar.gz` until reboot. If your copy is on a computer, transfer it to `/tmp` on the router first. Under **Restore from backup**, enter the path on the router and click **Restore**. This replaces your current configuration. Reopen **Routing**, review the restored settings and apply them.

To pause the service, clear **Hybrid Failover enabled** under **Routing → General settings → Basic** and apply. If you pointed DNS at `127.0.0.42#16053` manually, restore a working DNS server first. The service restores automatically managed settings itself.

## Next steps

- [Compare two channels on the charts](LUCI.md#charts) to see whether a stall coincided with a switch.
- [Enable Telegram alerts](../../bot/README.en.md) and check the channel with `/status`.
- [Upgrade from LuCI](LUCI.md#update) and confirm the installed version.
- [Check settings over SSH](CLI.md) if the web interface is unavailable.
