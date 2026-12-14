[Русский](README.md)

# OpenWrt packages

For a normal installation, see [installing on a router](../docs/en/INSTALL.md). This guide covers building packages from source and finding the output.

The packages are built on a PC or in CI without the OpenWrt SDK. You need Go and tar, plus apk-tools 3.x or Docker for `.apk`.

```sh
chmod +x scripts/build-packages.sh scripts/lib/*.sh
./scripts/build-packages.sh
```

The script cross-compiles `hybrid-failover` (core) and `hybrid-failover-bot` for each architecture, lays the files out into packages and writes `dist/manifest.json` with the sha256 and size of every package. `hybrid-failover update` relies on that manifest later.

## Build variables

| Variable | Default | Effect |
|----------|---------|--------|
| `HF_PKG_FORMAT` | `both` | `ipk`, `apk` or `both` |
| `HF_UPX` | `auto` | `auto` compresses binaries with UPX when `upx` is in PATH. `1` requires UPX, `0` turns it off |
| `HF_BUILD_SET` | `full` | `full` builds everything, `core` builds the core and the bot without the Hybrid Failover LuCI. `curfew` and `luci-app-curfew` are built in both modes |
| `HF_BUILD_ARCHS_OVERRIDE` | | space separated architectures, for example `"x86_64"` |
| `PKG_RELEASE` | `1` | package revision (`-1` in ipk, `-r1` in apk) |
| `DIST_DIR` | `dist` | output directory |
| `APK_DOCKER_IMAGE` | `alpine:edge` | image used for `apk mkpkg` when the host has no suitable `apk` |

The version comes from the `VERSION` file at the repository root. CI (`.github/workflows/release.yml`) builds with `HF_UPX=1`, and UPX makes the binaries about 60% smaller.

## Output

| Directory | Format | OpenWrt |
|-----------|--------|---------|
| `dist/ipk/` | `.ipk` (opkg) | 24.x |
| `dist/apk/` | `.apk` (apk-tools 3) | 25.12+ |
| `dist/binaries/<arch>/` | bare binaries | |

Supported architectures are `aarch64_cortex-a53`, `aarch64_cortex-a72`, `aarch64_cortex-a73`, `aarch64_generic`, `arm_cortex-a7`, `mipsel_24kc`, `mips_24kc` and `x86_64`.

### File names

| opkg (24.x) | apk (25.12+) |
|-------------|--------------|
| `hybrid-failover-core_X.Y.Z-1_aarch64_cortex-a53.ipk` | `hybrid-failover-core-X.Y.Z-r1_aarch64_cortex-a53.apk` |
| `luci-app-hybrid-failover_X.Y.Z-1_all.ipk` | `luci-app-hybrid-failover-X.Y.Z-r1.apk` |

The apk version follows the [OpenWrt scheme](https://git.openwrt.org/?p=openwrt/openwrt.git;a=commit;h=e8725a932e16eaf6ec51add8c084d959cbe32ff2), with the revision written as `-rN`. Architecture independent packages (`all` in ipk, `noarch` in apk) have no arch suffix in the apk file name.

## Contents

| Package | Architecture | Contents |
|---------|--------------|----------|
| `hybrid-failover-core` | per target | `/usr/sbin/hybrid-failover` with the built-in engine, init.d, `/etc/config/hybrid-failover`, `/etc/sysctl.d/20-hybrid-failover.conf`, hotplug `/etc/hotplug.d/net/30-hybrid-failover-docker` |
| `hybrid-failover-bot` | per target | `/usr/bin/hybrid-failover-bot`, init.d, UCI `hybrid-failover-bot`, `/etc/hybrid-failover-bot.json` |
| `luci-app-hybrid-failover` | all | LuCI pages for overview, routing, clients, diagnostics, Telegram and update |
| `luci-i18n-hybrid-failover` | all | LuCI translations |
| `curfew` | all | night bandwidth limits for selected LAN devices (tc), see [docs/en/CURFEW.md](../docs/en/CURFEW.md) |
| `luci-app-curfew` | all | LuCI for curfew |

No external sing-box is needed, the engine is built into the core. `kmod-amneziawg` and `amneziawg-tools` are not included. For AmneziaWG 3.1 see [docs/en/INSTALL.md](../docs/en/INSTALL.md#amneziawg-31).

Conffiles survive package upgrades: `/etc/config/hybrid-failover` and `/etc/hybrid-failover/dnsmasq-dhcp.bak` for the core, `/etc/config/hybrid-failover-bot` and `/etc/hybrid-failover-bot.json` for the bot, `/etc/config/curfew` and `/etc/dnsmasq.d/curfew.conf` for curfew. The core postinst creates `/etc/hybrid-failover/pending`, runs `hybrid-failover migrate`, applies the sysctl settings and restarts the running service on upgrade. The bot postinst sets mode `600` on its configs and enables the init script, but the bot only starts with `hybrid-failover-bot.main.enabled=1`. On upgrade a running bot is restarted.

## Installing on the router

Installing from releases and from a PC is covered in [docs/en/INSTALL.md](../docs/en/INSTALL.md). Freshly built packages are installed with `./scripts/install-from-local-dist.sh <router ip>`.

## OpenWrt SDK

The Makefiles in `hybrid-failover-core/`, `hybrid-failover-bot/` and `luci-app-hybrid-failover-bot/` are kept for building inside an OpenWrt tree, but they lag behind `build-packages.sh`. The version is hardcoded as `1.0.0`, the core Makefile installs only the binary, the init script and the hotplug script, the bot Makefile does not depend on `hybrid-failover-core`, and `luci-app-hybrid-failover-bot` describes the old standalone bot page that releases no longer ship. The binaries are built outside the SDK either way. Run `scripts/build-packages.sh` first, then put the bot binary into `packages/hybrid-failover-bot/binaries/<ARCH>/`. The core Makefile reads its binary from `dist/binaries/<ARCH>/`.

## Repository layout

| Component | Location |
| --- | --- |
| Commands and routing engine | [core](../core/) and [internal](../internal/) |
| Web interface and bot | [luci](../luci/README.en.md) and [bot](../bot/README.en.md) |
| Default configuration and startup scripts | [openwrt](../openwrt/) |
| Scheduled rate limits | [curfew](../curfew/) and [luci-curfew](../luci-curfew/) |
| Builds and releases | [scripts](../scripts/), [packages](./), [packaging](../packaging/) and [release workflow](../.github/workflows/release.yml) |
| Examples and guides | [examples](../examples/) and [docs](../docs/en/HOWTO.md) |
