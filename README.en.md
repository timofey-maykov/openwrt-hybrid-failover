# Hybrid Failover for OpenWrt

[Русский](README.md) · English · [Setup guide with screenshots](docs/en/HOWTO.md) · [Latest release](https://github.com/timofey-maykov/openwrt-hybrid-failover/releases/latest)

Say you want your TV to use a VPN for YouTube and your regular internet connection for everything else. Add a server on your router, pick YouTube from the built-in lists and apply the settings. There's nothing to install on the TV.

If that server drops out, the router can switch to a second one. You decide what happens if both fail. For example, music can use your ISP directly while video waits for a tunnel to come back.

<p align="center">
  <a name="support-the-project"></a><a href="docs/support.md"><strong>💙 Support the project</strong></a><br>
  <a href="https://pay.cloudtips.ru/p/aac5d03c"><img src="docs/img/support/cloudtips.svg" height="28" alt="Donate in RUB via CloudTips"></a>
  <a href="https://web.tribute.tg/d/WnM"><img src="docs/img/support/tribute.svg" height="28" alt="Donate in EUR by card via Tribute"></a>
  <a href="docs/support.md#crypto"><img src="docs/img/support/crypto.svg" height="28" alt="Crypto · USDT, ETH, SOL, BTC"></a>
</p>

![LuCI overview with two channels and a domain route check](docs/en/img/luci-overview.png)

The screenshots come from a test router. North and West are example names. The addresses, devices, subscription details and chart data are for demonstration only.

## Get started

You'll need OpenWrt 24.x or 25.12 and a server link, a subscription or an existing VPN interface. The routing engine is built in. There's no need to install sing-box separately.

**Back up OpenWrt first.** The default setup changes DNS and disables IPv6 on the LAN. If you already run sing-box, [read the migration notes](docs/en/INSTALL.md) before installing.

Connect to the router over SSH and run both lines together to install the service and the LuCI web interface.

```sh
wget -O /tmp/hf-install.sh https://raw.githubusercontent.com/timofey-maykov/openwrt-hybrid-failover/main/scripts/install-on-router.sh &&
  HF_MODE=core ash /tmp/hf-install.sh
```

For the Telegram bot as well, use `HF_MODE=full`. The script downloads the latest published release. Screenshots and instructions on `main` may show newer features.

Open **Services → Hybrid Failover → Overview → [Quick setup](docs/en/HOWTO.md#quick)**. Paste your link, choose sites and click **Save and apply**. For manual setup or older releases, open **Routing**.

- [I have a link or a subscription](docs/en/HOWTO.md#connect)
- [I have a VPN and want a backup](docs/en/HOWTO.md#vpn)
- [I want to pin YouTube or a website to a server](docs/en/HOWTO.md#lists)
- [I want to see where a connection actually went](docs/en/HOWTO.md#check)
- [I want a rule for a single device](docs/en/HOWTO.md#clients)

## What it looks like

Here I pinned Video to North and Music to West. The **Now** column shows which channel each list is using. The rules apply on the router, so you only set them up once.

![Video and Music with different channels and fallback rules](docs/en/img/luci-services.png)

Use the built-in lists or add your own domains and subnets. Supported links include VLESS, Shadowsocks, Trojan, SOCKS, Hysteria 2 and Amnezia exports. For [Amnezia Premium](docs/en/HOWTO.md#amnezia-premium), paste the `vpn://` key into Quick setup and select a protocol and connection count (1–7). Pick countries manually or let the router compare tunnel response times. VLESS works without [AWG packages](docs/en/INSTALL.md#amneziawg-31). [PulseVPN](https://t.me/vpnpulsemain_bot?start=router) is one example of a subscription provider with AmneziaWG servers. You can also use your own servers.

## Documentation

| Task | Guide |
| --- | --- |
| Install, upgrade or install individual packages | [Installation](docs/en/INSTALL.md) |
| Set up a channel, test a site or troubleshoot a failure | [Step-by-step guide](docs/en/HOWTO.md) |
| Find a setting in the web interface | [LuCI tabs](docs/en/LUCI.md) |
| View or download channel metrics | [Prometheus metrics in LuCI](docs/en/LUCI.md#metrics) |
| Temporarily skip a server and keep checking it | [Exclude a channel](docs/en/LUCI.md#exclude) |
| Monitor channels in Grafana | [Import guide](docs/en/LUCI.md#grafana) · [Dashboard JSON](grafana/dashboards/hybrid-failover.json) |
| Receive alerts and manage routers from Telegram | [Bot setup](bot/README.en.md) |
| Understand rule order, DNS and failover | [How it works](docs/en/OVERVIEW.md) |
| Inspect the router over SSH or edit the configuration | [Commands and RPC](docs/en/CLI.md) · [UCI settings](docs/en/UCI.md) |
| Schedule device speed limits | [Optional curfew package](docs/en/CURFEW.md) |
| Build packages or work on the interface | [Build guide](packages/README.en.md) · [LuCI source](luci/README.en.md) |
