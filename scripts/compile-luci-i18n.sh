#!/usr/bin/env bash
# Compile Hybrid Failover and Curfew LuCI catalogs (requires po2lmo from OpenWrt luci-base).
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
PO2LMO="${PO2LMO:-}"
CACHE="$ROOT_DIR/.cache/luci-po2lmo"

if [[ -z "$PO2LMO" ]]; then
	if command -v po2lmo >/dev/null 2>&1; then
		PO2LMO="$(command -v po2lmo)"
	elif [[ -x "$CACHE/repo/modules/luci-base/src/po2lmo" ]]; then
		PO2LMO="$CACHE/repo/modules/luci-base/src/po2lmo"
	else
		echo "Building po2lmo from openwrt/luci (one-time)…" >&2
		mkdir -p "$CACHE"
		git clone --depth 1 --filter=blob:none --sparse https://github.com/openwrt/luci.git "$CACHE/repo"
		(
			cd "$CACHE/repo"
			git sparse-checkout set modules/luci-base/src
			make -C modules/luci-base/src po2lmo
		)
		PO2LMO="$CACHE/repo/modules/luci-base/src/po2lmo"
	fi
fi

compile_one() {
	local project="$1" name="$2" lang="$3"
	local po="$ROOT_DIR/$project/po/$lang/$name.po"
	local lmo="$ROOT_DIR/$project/i18n/$name.$lang.lmo"
	mkdir -p "$ROOT_DIR/$project/i18n"
	"$PO2LMO" "$po" "$lmo"
	if [[ -s "$lmo" ]]; then
		echo "wrote $lmo"
	elif [[ "$lang" != ru ]]; then
		echo "Empty catalog: $po" >&2
		exit 1
	fi
}

for lang in en zh-cn; do
	compile_one luci hybrid-failover "$lang"
	compile_one luci-curfew curfew "$lang"
done
compile_one luci hybrid-failover ru
