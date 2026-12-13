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
docker run --rm -i --network none --platform linux/amd64 -v "$dir:/test:ro" \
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
OPENWRT
