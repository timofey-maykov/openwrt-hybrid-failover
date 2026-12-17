[Русский](../INSTALL.md)

# Installing on OpenWrt

## Before you install

Save an OpenWrt backup to your computer. Connect from the LAN for the first install. LuCI and DNS may briefly stop responding.

- By default the service sets up dnsmasq and disables IPv6 on the LAN. For custom DNS, [read about manual forwarding](OVERVIEW.md).
- Migration stops and disables standalone sing-box. On opkg systems it also removes the package. Save its configuration if you use it.
- Check free space with `df -h /overlay /tmp`. When [space is low](#low-space-on-overlay), the installer may remove the previous package first.

## Install over SSH

Run this on the router to install the service and LuCI without the bot.

```sh
wget -O /tmp/hf-install.sh https://raw.githubusercontent.com/timofey-maykov/openwrt-hybrid-failover/main/scripts/install-on-router.sh &&
  HF_MODE=core ash /tmp/hf-install.sh
```

The script picks the package manager (`apk` or `opkg`) and reads the architecture from `/etc/openwrt_release`, then downloads and installs the matching files. Afterwards it clears the LuCI cache and restarts `rpcd` and `uhttpd`. In `full` and `core` modes it also runs `hybrid-failover migrate`, enables and starts the `hybrid-failover` service and checks the config with `hybrid-failover validate`. There is no need to run `migrate` or `start` yourself after the script.

No external sing-box package is needed. The engine is built into `hybrid-failover-core`.

### Install modes

| `HF_MODE` | What gets installed |
|-----------|---------------------|
| `full` (default) | `hybrid-failover-core`, `luci-i18n-hybrid-failover`, `luci-app-hybrid-failover`, `hybrid-failover-bot` |
| `core` | the same without the bot |
| `bot` | `hybrid-failover-bot` only |

For everything at once, use `HF_MODE=full` instead. If the service and LuCI are already installed, run `HF_MODE=bot ash /tmp/hf-install.sh` while the script is still in `/tmp`. Reload LuCI after installing the bot to see **Telegram**.

No mode installs `curfew` and `luci-app-curfew`; install them by hand, see [CURFEW.md](CURFEW.md).

### Environment variables

| Variable | Purpose |
| --- | --- |
| `HF_VERSION` | Defaults to `latest`. For a specific release, use its full tag including `v` and check the package revision. |
| `HF_PKG_RELEASE` | Revision from the filename. Use `2` for `-2` or `-r2`. Defaults to `1`. |
| `HF_REPO`, `HF_BRANCH` | Alternate repository or branch for the `VERSION` fallback if the GitHub API is unavailable. |
| `HF_DIST_DIR` | Local build directory, defaults to `/tmp/hf-dist`. |
| `HF_LOW_SPACE_KB`, `HF_FORCE_REINSTALL` | Free space threshold (45000 KB) and forced removal before reinstall (`1`). |
| `HF_TOKEN`, `HF_ADMIN_IDS` | The installer writes the token to JSON but only logs a reminder for IDs. You can enter both in LuCI. |

If `HF_DIST_DIR` has an `ipk/` or `apk/` subdirectory for the current package manager, the script installs from there and does not contact GitHub.

### After installing

1. Open **Services → Hybrid Failover → Routing**. On a fresh install, replace the sample `awg0` and test link with your own settings.
2. [Add a connection and select your first site](HOWTO.md#connect). Check the channel in **Overview**, then open the site on a LAN device.
3. If the service failed to start, correct the settings and run `hybrid-failover validate`. If it passes, run `/etc/init.d/hybrid-failover restart` and open **Diagnostics → Full check**.
4. The bot starts disabled. [Enable it separately](../../bot/README.en.md) if you want alerts.

## Installing packages by hand

Download the packages from a release or build them on a PC:

```sh
./scripts/build-packages.sh
```

By default this builds both `.ipk` and `.apk` into `dist/ipk/` and `dist/apk/`. Build details are in [packages/README.en.md](../../packages/README.en.md).

To see the router architecture:

```sh
. /etc/openwrt_release && echo "$DISTRIB_ARCH"
```

Create an empty `/tmp/hf-install` directory on the router. From [one release](https://github.com/timofey-maykov/openwrt-hybrid-failover/releases), copy only the core for your architecture and both common LuCI packages there. Optionally add the matching bot package. Check file hashes against `manifest.json`. Run only the block for your package manager and check the [dependencies](#dependencies).

### OpenWrt 24.x (opkg, `.ipk`)

```sh
opkg update &&
  opkg install /tmp/hf-install/hybrid-failover-core_*.ipk /tmp/hf-install/luci-i18n-hybrid-failover_*.ipk /tmp/hf-install/luci-app-hybrid-failover_*.ipk
# opkg install /tmp/hf-install/hybrid-failover-bot_*.ipk
```

### OpenWrt 25.12+ (apk, `.apk`)

Since 25.12 OpenWrt uses apk (Alpine Package Keeper) instead of opkg. File names follow `package-version-rN_arch.apk`, and architecture independent packages have no arch suffix.

```sh
apk update &&
  apk add --allow-untrusted /tmp/hf-install/hybrid-failover-core-*.apk /tmp/hf-install/luci-i18n-hybrid-failover-*.apk /tmp/hf-install/luci-app-hybrid-failover-*.apk
# apk add --allow-untrusted /tmp/hf-install/hybrid-failover-bot-*.apk
```

The packages are not signed with the OpenWrt key, hence `--allow-untrusted`.

### First start after a manual install

The core package's `postinst` creates `/etc/hybrid-failover/pending` and runs `migrate`. Enable and start the service yourself:

```sh
/etc/init.d/hybrid-failover enable
/etc/init.d/hybrid-failover start
```

`hybrid-failover migrate` brings UCI up to the current schema. It imports the legacy config if there is no config of its own yet, disables the legacy init script, switches `engine_mode` to `native` and warns about conflicting scripts. An external sing-box gets stopped and disabled, and on opkg its package is removed as well. The command is safe to run again and prints `migration: no changes` when there is nothing to do. With `--dry-run` it only shows the plan.

## Installing from a PC over SSH

Replace `192.0.2.1` with the router address. For a normal install from a local build use only the first command. The second is for development and **overwrites the bot configuration**.

```sh
./scripts/install-from-local-dist.sh 192.0.2.1   # copies dist/ipk and dist/apk to /tmp/hf-dist and runs the installer
# ./scripts/deploy-telegram-bot.sh 192.0.2.1       # bot binary and its config files only, for development
```

Run both scripts from the repository root. The SSH user is `root` unless `ROUTER_USER` says otherwise.

`install-from-local-dist.sh` honours `HF_MODE`. It creates both `ipk/` and `apk/` on the router, so build packages for the router's format (both are built by default), otherwise the installer finds an empty directory and stops.

`deploy-telegram-bot.sh` is for development only:

- if `bot/hybrid-failover-bot` is already built it is reused without rebuilding, otherwise it is built for `mipsle` (softfloat) without a version number. For other architectures build the binary yourself;
- it overwrites `/etc/hybrid-failover-bot.json` and `/etc/config/hybrid-failover-bot` with the repository files. The latter has `enabled '0'`, so the bot does not start until you enable it and add the token.

## Dependencies

| Package | Depends |
|---------|---------|
| `hybrid-failover-core` | `ca-bundle`, `uci`, `procd` |
| `hybrid-failover-bot` | `libc`, `procd`, `ca-bundle`, `uci`, `hybrid-failover-core` |
| `luci-app-hybrid-failover` | `luci-base`, `luci-compat`, `luci-i18n-hybrid-failover`, `hybrid-failover-core` |
| `luci-i18n-hybrid-failover` | `luci-base` |

The installer also installs from the OpenWrt feeds `curl`, `ca-bundle`, `wget` (opkg only, the apk `wget` package is built without SSL) and the `kmod-nft-tproxy` kernel module. Hybrid Failover needs TPROXY support and works without `kmod-nft-socket`. The package manager pulls in the other dependencies on its own. No external sing-box, `jq`, `python3` or `bind-dig` is needed.

## AmneziaWG 3.1

For [Amnezia Premium](HOWTO.md#amnezia-premium) over VLESS, no AWG packages are required. For AmneziaWG, install `amneziawg-tools` and a compatible kernel module separately. If the kernel cannot create an AWG interface, Hybrid Failover can also use an installed `amneziawg-go` with `kmod-tun`. These packages are not bundled. For profiles with `RandomTrailers` or `HeaderProtectionKey`, use compatible tools and a backend supporting the profile.

| Package | Requirement |
|---------|-------------|
| `kmod-amneziawg` | 3.1 or newer, vermagic matches the router kernel |
| `amneziawg-tools` | 3.1 or newer, `awg set --help` mentions `random-trailers` |

The build must match `DISTRIB_RELEASE` and the kernel version (`opkg info kernel` or `apk info kernel`). Ready packages are available in the [2Grey/awg-openwrt](https://github.com/2Grey/awg-openwrt) releases, tagged by OpenWrt version such as `v24.10.6`. Pick the files for your target and architecture, for example `ramips/mt7621` and `mipsel_24kc`.

`amneziawg-tools` needs a package providing `ip`. If you only have BusyBox, install `ip-tiny` or `ip-full`.

The handshake and URI fields are described in [OVERVIEW.md](OVERVIEW.md).

## Releases and updates

A `v*` tag triggers the [build workflow](../../.github/workflows/release.yml). It builds `.ipk` and `.apk` for every architecture and publishes them to [Releases](https://github.com/timofey-maykov/openwrt-hybrid-failover/releases) together with `manifest.json`, which records the sha256 and size of each file. Pushes to `main` only check that the packages build.

An installed system can update itself from the router:

```sh
hybrid-failover update check     # latest release on GitHub and whether it is newer
hybrid-failover update apply     # install the latest release in the background
hybrid-failover update status    # progress and log of the last update
```

`apply` downloads `hybrid-failover-core`, `luci-i18n-hybrid-failover` and `luci-app-hybrid-failover`, plus `hybrid-failover-bot`, `curfew` and `luci-app-curfew` if they are already installed. Every file is checked against `manifest.json`. After installing it runs `migrate` and restarts `rpcd`, `hybrid-failover` and the bot. The log goes to `/tmp/hybrid-failover/update/update.log`. `--foreground` runs the update in the current console, `--tag vX.Y.Z` installs a specific release, `--force` allows the same or an older version. The `HF_REPO` variable points it at another repository.

In LuCI the same thing lives on the **Update** tab, see [LUCI.md](LUCI.md).

## Low space on overlay

The core with its built-in engine takes a few megabytes; the external sing-box (about 40 MiB) is no longer installed. Release binaries are compressed with UPX, the build is described in [packages/README.en.md](../../packages/README.en.md). Community lists live in `/etc/hybrid-failover/rulesets/` and also use overlay space, depending on the chosen `community_lists`.

Check `df -h /overlay /tmp`. Below `HF_LOW_SPACE_KB` (45000 KB by default), the installer may stop the service and remove the old package first. If interrupted, you may need to install manually. Save the configuration and matching packages to your computer in advance.

Start with `core`. Check the size of `/etc/hybrid-failover/rulesets/` and keep only the service lists you use. If space is still tight, consider extroot.
