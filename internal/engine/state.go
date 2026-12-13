package engine

import (
	"net"
	"net/netip"
	"os"
	"strconv"
	"time"

	mdns "github.com/miekg/dns"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

const runningStatePath = "/var/run/hybrid-failover/engine.running"

func markRunningState(running bool) {
	if running {
		_ = os.MkdirAll("/var/run/hybrid-failover", 0o755)
		_ = os.WriteFile(runningStatePath, []byte("1\n"), 0o644)
		return
	}
	_ = os.Remove(runningStatePath)
}

// Alive reports whether the native engine serves tproxy and DNS on expected ports.
func Alive() bool {
	return probesHealthy()
}

func probesHealthy() bool {
	return probeEngineTPROXY() && DNSReady()
}

// DNSReady verifies both transports with the engine's local test domain.
// A TCP connection alone can be a different resolver, especially at boot.
func DNSReady() bool {
	return dnsReadyAt(plan.DNSAddress(""))
}

func dnsReadyAt(addr string) bool {
	host, rawPort, err := net.SplitHostPort(addr)
	if err != nil {
		return false
	}
	port, err := strconv.Atoi(rawPort)
	if err != nil {
		return false
	}
	if comm, ok := dnsListenerOwner(host, port); ok && !isEngineComm(comm) {
		return false
	}
	return probeFakeIP(addr)
}

func probeFakeIP(addr string) bool {
	prefix := netip.MustParsePrefix(plan.FakeIPRange)
	for _, network := range []string{"udp", "tcp"} {
		q := new(mdns.Msg)
		q.SetQuestion(mdns.Fqdn(plan.FakeIPTestDomain), mdns.TypeA)
		client := mdns.Client{Net: network, Timeout: 500 * time.Millisecond}
		resp, _, err := client.Exchange(q, addr)
		if err != nil || resp.Rcode != mdns.RcodeSuccess || !resp.Authoritative || len(resp.Answer) != 1 {
			return false
		}
		a, ok := resp.Answer[0].(*mdns.A)
		if !ok {
			return false
		}
		ip, ok := netip.AddrFromSlice(a.A)
		if !ok || !prefix.Contains(ip.Unmap()) {
			return false
		}
	}
	return true
}

// TPROXY listeners do not accept plain TCP connects on 127.0.0.1:1602.
func probeEngineTPROXY() bool {
	conn, err := net.ListenUDP("udp", &net.UDPAddr{Port: plan.TPROXYPort, IP: net.IPv6zero})
	if err != nil {
		return true
	}
	_ = conn.Close()
	return false
}
