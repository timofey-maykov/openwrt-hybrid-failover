#!/usr/bin/env bash
# Build OpenWrt 25.12+ compatible .apk (Alpine Package Keeper / apk-tools v3).
# Uses `apk mkpkg` from apk-tools 3.x (Alpine edge or OpenWrt SDK host tools).
set -euo pipefail

APK_DOCKER_IMAGE="${APK_DOCKER_IMAGE:-alpine:edge}"

_apk_bin() {
	if [[ -n "${APK_BIN:-}" && -x "${APK_BIN}" ]]; then
		echo "${APK_BIN}"
		return 0
	fi
	if command -v apk >/dev/null 2>&1 && apk mkpkg 2>&1 | grep -q "required info field"; then
		command -v apk
		return 0
	fi
	return 1
}

# 1.0.5-1 -> 1.0.5-r1 (OpenWrt APK version schema)
to_apk_version() {
	local v="$1"
	if [[ "$v" =~ -r[0-9]+$ ]]; then
		echo "$v"
	elif [[ "$v" =~ ^(.+)-([0-9]+)$ ]]; then
		echo "${BASH_REMATCH[1]}-r${BASH_REMATCH[2]}"
	else
		echo "$v"
	fi
}

_apk_arch() {
	case "$1" in
		all) echo "noarch" ;;
		*) echo "$1" ;;
	esac
}

# _write_apk_post_install writes the maintainer script of a package. apk runs
# post-install on a first install and post-upgrade on an upgrade, never both,
# so the same body is written for both. With a fourth argument "upgrade" the
# script says so in PKG_UPGRADE, the way the stock OpenWrt packages do: the
# postinst of the package can then tell an upgrade apart, and default_postinst
# does not enable again what the user has disabled.
_write_apk_post_install() {
	local postinst="${1:-}"
	local dest="$2"
	local pkg_name="$3"
	local upgrade="${4:-}"

	{
		echo '#!/bin/sh'
		[[ "$upgrade" == "upgrade" ]] && echo 'export PKG_UPGRADE=1'
		echo '[ "${IPKG_NO_SCRIPT}" = "1" ] && exit 0'
		echo '[ -s "${IPKG_INSTROOT}/lib/functions.sh" ] && . "${IPKG_INSTROOT}/lib/functions.sh"'
		echo "export root=\"\${IPKG_INSTROOT}\""
		echo "export pkgname=\"${pkg_name}\""
		# Packages up to 1.7.72 were built with the files owned by the CI user,
		# which the router shows as nobody: rpcd then refused to restart our
		# services (rc init wants a root-owned init script) and anything running
		# as nobody could rewrite binaries that run as root. A kept conffile
		# (the bot token) is not replaced by an upgrade, so fix ownership here.
		cat <<'FIXOWN'
if [ -z "${IPKG_INSTROOT}" ]; then
	for l in "/lib/apk/packages/${pkgname}.list" "/lib/apk/packages/${pkgname}.conffiles"; do
		[ -f "$l" ] || continue
		while IFS= read -r f; do
			[ -e "$f" ] && chown -h root:root "$f" 2>/dev/null
			d="${f%/*}"
			case "$d" in */hybrid-failover|*/hybrid-failover/*) chown root:root "$d" 2>/dev/null ;; esac
		done <"$l"
	done
fi
FIXOWN
		if [[ -f "$postinst" ]]; then
			sed '/^#!/d' "$postinst"
		fi
		echo '[ -s "${IPKG_INSTROOT}/lib/functions.sh" ] && default_postinst'
	} >"$dest"
	chmod 755 "$dest"
}

_run_apk_mkpkg_native() {
	local apk_bin="$1"
	shift
	if [[ -n "${APK_SIGNING_KEY_FILE:-}" ]]; then
		[[ -r "$APK_SIGNING_KEY_FILE" ]] || {
			echo "APK signing key is not readable: $APK_SIGNING_KEY_FILE" >&2
			return 1
		}
		"$apk_bin" mkpkg --sign-key "$APK_SIGNING_KEY_FILE" "$@"
	else
		"$apk_bin" mkpkg "$@"
	fi
}

_run_apk_mkpkg_docker() {
	local idir="$1"
	local scripts_dir="$2"
	local out_dir="$3"
	local out_name="$4"
	shift 4
	local -a mkpkg_args=("$@")

	command -v docker >/dev/null 2>&1 || {
		echo "apk mkpkg not found and docker unavailable (need ${APK_DOCKER_IMAGE})" >&2
		return 1
	}

	local args_quoted=""
	local sign_arg=""
	local -a docker_args=(
		run --rm
		-v "${idir}:/pkg:ro"
		-v "${scripts_dir}:/scripts:ro"
		-v "${out_dir}:/out"
	)
	local arg
	for arg in "${mkpkg_args[@]}"; do
		args_quoted+=" $(printf '%q' "$arg")"
	done
	if [[ -n "${APK_SIGNING_KEY_FILE:-}" ]]; then
		[[ -r "$APK_SIGNING_KEY_FILE" ]] || {
			echo "APK signing key is not readable: $APK_SIGNING_KEY_FILE" >&2
			return 1
		}
		docker_args+=(-v "${APK_SIGNING_KEY_FILE}:/signing-key.pem:ro")
		sign_arg=" --sign-key /signing-key.pem"
	fi

	docker "${docker_args[@]}" \
		"${APK_DOCKER_IMAGE}" \
		sh -c "if ! apk mkpkg 2>&1 | grep -q 'required info field'; then apk add -q apk-tools || exit 1; fi; cp -a /pkg /tmp/pkg && chown -R 0:0 /tmp/pkg && apk mkpkg${sign_arg}${args_quoted} --script post-install:/scripts/post-install --script post-upgrade:/scripts/post-upgrade --files /tmp/pkg --output /out/${out_name}"
}

apk_build() {
	local pkg_root="$1"
	local out_dir="$2"
	local control="$pkg_root/CONTROL/control"

	[[ -f "$control" ]] || { echo "Missing CONTROL/control in $pkg_root" >&2; return 1; }

	local pkg_name pkg_version pkg_arch
	pkg_name="$(awk -F': ' '/^Package:/{print $2; exit}' "$control")"
	pkg_version="$(awk -F': ' '/^Version:/{print $2; exit}' "$control")"
	pkg_arch="$(awk -F': ' '/^Architecture:/{print $2; exit}' "$control")"
	local depends desc license
	depends="$(awk -F': ' '/^Depends:/{print $2; exit}' "$control")"
	desc="$(awk -F': ' '/^Description:/{print $2; exit}' "$control")"
	license="$(awk -F': ' '/^License:/{print $2; exit}' "$control")"
	license="${license:-GPL-2.0}"

	[[ -n "$pkg_name" && -n "$pkg_version" && -n "$pkg_arch" ]] || {
		echo "Invalid control file: $control" >&2
		return 1
	}

	local apk_version apk_arch out_name
	apk_version="$(to_apk_version "$pkg_version")"
	apk_arch="$(_apk_arch "$pkg_arch")"
	out_name="${pkg_name}-${apk_version}"
	if [[ "$apk_arch" != "noarch" ]]; then
		out_name="${out_name}_${pkg_arch}"
	fi
	out_name="${out_name}.apk"

	mkdir -p "$out_dir"
	local idir scripts_dir
	idir="$(mktemp -d)"
	scripts_dir="$(mktemp -d)"

	# Staging tree (no CONTROL/)
	if command -v rsync >/dev/null 2>&1; then
		rsync -a --exclude=CONTROL/ "$pkg_root/" "$idir/"
	else
		(
			cd "$pkg_root"
			tar cf - --exclude=CONTROL . | tar xf - -C "$idir"
		)
	fi

	mkdir -p "$idir/lib/apk/packages"
	(
		cd "$idir"
		find . \( -type f -o -type l \) ! -path './lib/apk/packages/*' |
			sed 's|^\./|/|' | sort
	) >"$idir/lib/apk/packages/${pkg_name}.list"

	if [[ -f "$pkg_root/CONTROL/conffiles" ]]; then
		cp "$pkg_root/CONTROL/conffiles" "$idir/lib/apk/packages/${pkg_name}.conffiles"
	fi

	_write_apk_post_install "$pkg_root/CONTROL/postinst" \
		"$scripts_dir/post-install" "$pkg_name"
	_write_apk_post_install "$pkg_root/CONTROL/postinst" \
		"$scripts_dir/post-upgrade" "$pkg_name" upgrade

	local -a mkpkg_args=(
		--info "name:${pkg_name}"
		--info "version:${apk_version}"
		--info "description:${desc:-Hybrid Failover}"
		--info "arch:${apk_arch}"
		--info "license:${license}"
		--info "origin:openwrt-hybrid-failover"
	)
	[[ -n "$depends" ]] && mkpkg_args+=(--info "depends:${depends}")

	rm -f "$out_dir/$out_name"
	if _apk_bin >/dev/null 2>&1; then
		local apk_bin
		apk_bin="$(_apk_bin)"
		# apk stores the owner the files have here; on the router it must be root.
		if [[ "$(id -u)" == 0 ]]; then
			chown -R 0:0 "$idir"
		else
			echo "warning: building ${pkg_name}.apk as $(id -un): file owners are not root, build in docker or as root" >&2
		fi
		_run_apk_mkpkg_native "$apk_bin" "${mkpkg_args[@]}" \
			--script "post-install:${scripts_dir}/post-install" \
			--script "post-upgrade:${scripts_dir}/post-upgrade" \
			--files "$idir" \
			--output "$out_dir/$out_name"
	else
		_run_apk_mkpkg_docker "$idir" "$scripts_dir" "$out_dir" "$out_name" "${mkpkg_args[@]}"
	fi

	[[ -f "$out_dir/$out_name" ]] || {
		rm -rf "$idir" "$scripts_dir"
		echo "apk mkpkg failed: $out_name" >&2
		return 1
	}
	rm -rf "$idir" "$scripts_dir"
	echo "$out_dir/$out_name"
}

if [[ "${BASH_SOURCE[0]}" == "${0}" ]]; then
	apk_build "$1" "$2"
fi
