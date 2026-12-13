#!/usr/bin/env bash
# Reproduce #2 against real dnsmasq and UCI in a disposable OpenWrt rootfs.
# The rootfs has no procd, so the service wrapper translates the UCI upstream
# into the same --server argument as /etc/init.d/dnsmasq.
set -euo pipefail
cd "$(dirname "$0")/.."
dir=$(mktemp -d)
trap 'rm -rf "$dir"' EXIT
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -mod=readonly -tags with_utls \
    -o "$dir/hybrid-failover" ./core/cmd/hybrid-failover
docker run --rm -i --network none --cap-add NET_ADMIN --platform linux/amd64 -v "$dir:/test:ro" \
    openwrt/rootfs:x86-64-25.12.5 sh -eu <<'OPENWRT'
mkdir -p /var/run /etc/hybrid-failover
cat >/etc/config/hybrid-failover <<'CONFIG'
config settings 'settings'
 option engine_mode 'native'
 option source_network_interfaces 'mgmt'
 option disable_lan_ipv6 '0'
 option download_lists_via_proxy '1'
config section 'glob'
 option connection_type 'block'
CONFIG
printf "config interface 'mgmt'\n option device 'br-home'\n option ipaddr '192.168.88.1'\n" >/etc/config/network
cat >/etc/init.d/dnsmasq <<'SERVICE'
#!/bin/sh
set -eu
echo "$1" >> /tmp/actions
if [ "$1" = restart ] && [ -s /var/run/dnsmasq.pid ]; then
    kill "$(cat /var/run/dnsmasq.pid)"
    sleep 1
fi
upstream="$(uci -q get dhcp.@dnsmasq[0].server || true)"
set -- --no-resolv --no-hosts --bind-interfaces --listen-address=127.0.0.42 \
    --listen-address=127.0.0.1 --conf-file=/dev/null --user=root --group=root \
    --stop-dns-rebind --local-service
[ -z "$upstream" ] || set -- "$@" "--server=$upstream"
exec dnsmasq "$@"
SERVICE
chmod +x /etc/init.d/dnsmasq
uci add_list dhcp.@dnsmasq[0].notinterface=guest
uci add_list dhcp.@dnsmasq[0].server=9.9.9.9
uci commit dhcp
/etc/init.d/dnsmasq start
netstat -tulpn | grep -F 127.0.0.42:53
uci -N export dhcp >/etc/hybrid-failover/dnsmasq-dhcp.bak
uci delete dhcp.@dnsmasq[0].notinterface
uci add_list dhcp.@dnsmasq[0].notinterface=lo
uci delete dhcp.@dnsmasq[0].server
uci add_list dhcp.@dnsmasq[0].server=127.0.0.42
uci set dhcp.@dnsmasq[0].noresolv=1
uci commit dhcp
for pass in 1 2; do
    /test/hybrid-failover monitor &
    pid=$!
    sleep 4
    /test/hybrid-failover check-fakeip
    /test/hybrid-failover status >/tmp/status.json
    if grep -q '"dont_touch_dhcp": true' /tmp/status.json; then exit 1; fi
    grep -q '"fakeip_ok": true' /tmp/status.json
    test "$(uci get dhcp.@dnsmasq[0].server)" = "127.0.0.42#16053"
    test "$(uci get dhcp.@dnsmasq[0].notinterface)" = guest
    test "$(grep -c restart /tmp/actions)" -eq 1
    netstat -tulpn | grep -F 127.0.0.1:1610
    nslookup fakeip.hybrid-failover 127.0.0.1 | grep -F 198.18.
    kill "$pid"
    wait "$pid"
done
/test/hybrid-failover stop
test "$(uci get dhcp.@dnsmasq[0].server)" = 9.9.9.9
test "$(uci get dhcp.@dnsmasq[0].notinterface)" = guest
test ! -e /etc/hybrid-failover/dnsmasq-dhcp.bak
echo "DNS upgrade, forwarding, restart and restore passed"

# A failed monitor must leave LAN routing alone, including after watchdog
# and reload. Occupy the mandatory port, not the optional legacy listener.
assert_no_rules() {
    if nft list table inet hybrid_failover >/dev/null 2>&1 ||
       ip rule list | grep -q 'fwmark 0x105'; then
        echo 'stale forwarding rules' >&2
        exit 1
    fi
}
uci set hybrid-failover.settings.dont_touch_dhcp=1
uci set hybrid-failover.settings.disable_lan_ipv6=1
uci commit hybrid-failover
uci set dhcp.mgmt=dhcp
uci set dhcp.mgmt.interface=mgmt
uci set dhcp.mgmt.ra=server
uci set dhcp.mgmt.dhcpv6=server
uci commit dhcp
# Stale backups must not cause a restore over manual configuration.
uci -N export dhcp | sed s/9.9.9.9/8.8.8.8/ >/etc/hybrid-failover/dnsmasq-dhcp.bak
sha256sum /etc/config/network /etc/config/dhcp /etc/hybrid-failover/dnsmasq-dhcp.bak /tmp/actions >/tmp/original
dnsmasq --no-resolv --no-hosts --bind-interfaces --listen-address=127.0.0.42 \
    --conf-file=/dev/null --user=root --group=root --port=16053 --pid-file=/tmp/held.pid
# Cold starts must not wait for the WAN or a missing community list.
uci add_list hybrid-failover.glob.community_lists=twitter
uci commit hybrid-failover
started="$(date +%s)"
/test/hybrid-failover start
test "$(( $(date +%s) - started ))" -lt 5
assert_no_rules
uci delete hybrid-failover.glob.community_lists
uci commit hybrid-failover
/test/hybrid-failover monitor &
pid=$!
sleep 6
/test/hybrid-failover reload
sleep 6
assert_no_rules
sha256sum -c /tmp/original
kill "$(cat /tmp/held.pid)"
# Same monitor must recover when the port is released.
n=0
until /test/hybrid-failover check-nft 2>/dev/null; do
    n=$((n+1))
    test "$n" -lt 25
    sleep 1
done
/test/hybrid-failover check-fakeip
# Manual dnsmasq and a working internal resolver are independent.
/test/hybrid-failover status >/tmp/status.json
grep -q '"dont_touch_dhcp": true' /tmp/status.json
grep -q '"fakeip_ok": true' /tmp/status.json
test "$(uci get dhcp.@dnsmasq[0].server)" = 9.9.9.9
# A read-only diagnostic must not reinstall routes. The running monitor
# repairs lost policy routing on its next healthy watchdog tick.
ip route flush table hybrid_failover
if /test/hybrid-failover check-nft 2>/dev/null; then exit 1; fi
test -z "$(ip route show table hybrid_failover 2>/dev/null || true)"
sleep 12
/test/hybrid-failover check-nft
netstat -tulpn | grep -F 127.0.0.42:53 | grep dnsmasq
kill "$pid"
wait "$pid"
assert_no_rules
/test/hybrid-failover stop
sha256sum -c /tmp/original
# When the port is free, legacy manual clients keep working too.
kill "$(cat /var/run/dnsmasq.pid)"
sleep 1
/test/hybrid-failover monitor &
pid=$!
sleep 4
/test/hybrid-failover check-nft
/test/hybrid-failover check-fakeip
nslookup fakeip.hybrid-failover 127.0.0.42 | grep -F 198.18.
kill "$pid"
wait "$pid"
assert_no_rules
sha256sum -c /tmp/original
echo "Manual DNS, failed startup, watchdog, recovery and legacy port passed"
OPENWRT
