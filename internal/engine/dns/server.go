package dns

import (
	"context"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"syscall"
	"time"

	mdns "github.com/miekg/dns"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
)

const defaultListenAddr = plan.DNSListenAddr
const defaultListenPort = plan.DNSListenPort

type Plan struct {
	RewriteTTL int
	Bootstrap  string
	// UpstreamVia is how upstream queries travel: auto, wan or tunnel.
	UpstreamVia   string
	RejectHTTPS   bool
	FakeIPDomains []string
	ListenAddr    string
	ListenPort    int
}

type Resolver interface {
	ResolveFakeIP(domain string) (string, bool)
}

type Server struct {
	mu       sync.Mutex
	plan     Plan
	resolver Resolver
	upstream UpstreamDialer
	udp      *mdns.Server
	tcp      *mdns.Server
	cancel   context.CancelFunc
}

func NewServer(plan Plan, resolver Resolver) *Server {
	if plan.ListenAddr == "" {
		plan.ListenAddr = defaultListenAddr
	}
	if plan.ListenPort == 0 {
		plan.ListenPort = defaultListenPort
	}
	return &Server{plan: plan, resolver: resolver}
}

func (s *Server) Start(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.udp != nil {
		return nil
	}
	addr := net.JoinHostPort(s.plan.ListenAddr, fmt.Sprintf("%d", s.plan.ListenPort))
	window := bindRetryWindow
	if s.plan.ListenPort == plan.ManualDNSPort {
		// Optional compatibility listener. Never wait on the system resolver.
		window = 0
	}
	udpConn, tcpLn, err := listenFor(addr, window)
	if err != nil {
		return err
	}
	mux := mdns.NewServeMux()
	mux.HandleFunc(".", s.handle)
	_, cancel := context.WithCancel(ctx)
	s.udp = &mdns.Server{Net: "udp", Handler: mux, PacketConn: udpConn}
	s.tcp = &mdns.Server{Net: "tcp", Handler: mux, Listener: tcpLn}
	s.cancel = cancel
	go func() { _ = s.udp.ActivateAndServe() }()
	go func() { _ = s.tcp.ActivateAndServe() }()
	// Engine.Runtime.Stop calls Stop; do not also Stop from ctx.Done (re-entrant
	// Shutdown under the same mutex can stall forever and freeze sync/watchdog).
	return waitForListen(addr, 3*time.Second)
}

// bindRetryWindow bounds how long listenWithRetry keeps trying while the
// address is still in use.
var bindRetryWindow = 5 * time.Second

// listenWithRetry opens the DNS listeners, retrying for a few seconds while the
// address is still in use.
//
// Stop can return while the previous sockets are still closing: it force-closes
// them after a timeout and does not wait for the kernel to release the port. A
// hard failure on the first attempt therefore turns a momentary overlap with
// our own previous instance into a restart loop that never recovers, which is
// what "dns udp listen: address already in use" repeating every 30s was.
//
// A different owner (dnsmasq holding the FakeIP address) still fails, just
// after the retry window rather than immediately.
func listenWithRetry(addr string) (net.PacketConn, net.Listener, error) {
	return listenFor(addr, bindRetryWindow)
}

func listenFor(addr string, window time.Duration) (net.PacketConn, net.Listener, error) {
	deadline := time.Now().Add(window)
	for {
		udpConn, err := net.ListenPacket("udp", addr)
		if err == nil {
			tcpLn, tcpErr := net.Listen("tcp", addr)
			if tcpErr == nil {
				return udpConn, tcpLn, nil
			}
			_ = udpConn.Close()
			err = fmt.Errorf("dns tcp listen: %w", tcpErr)
		} else {
			err = fmt.Errorf("dns udp listen: %w", err)
		}
		if !errors.Is(err, syscall.EADDRINUSE) || !time.Now().Before(deadline) {
			return nil, nil, err
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func waitForListen(addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	var lastErr error
	for time.Now().Before(deadline) {
		if conn, err := net.DialTimeout("tcp", addr, 200*time.Millisecond); err == nil {
			_ = conn.Close()
			return nil
		} else {
			lastErr = err
		}
		time.Sleep(50 * time.Millisecond)
	}
	if lastErr != nil {
		return fmt.Errorf("listen on %s did not become ready: %w", addr, lastErr)
	}
	return fmt.Errorf("listen on %s did not become ready", addr)
}

func (s *Server) Stop() error {
	s.mu.Lock()
	udp := s.udp
	tcp := s.tcp
	cancel := s.cancel
	s.udp = nil
	s.tcp = nil
	s.cancel = nil
	s.mu.Unlock()

	if cancel != nil {
		cancel()
	}
	if udp == nil && tcp == nil {
		return nil
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		if udp != nil {
			_ = udp.Shutdown()
		}
		if tcp != nil {
			_ = tcp.Shutdown()
		}
	}()
	select {
	case <-done:
		return nil
	case <-time.After(2 * time.Second):
		// Shutdown can block on miekg/dns; release ports so Apply/Run can retry.
		if udp != nil && udp.PacketConn != nil {
			_ = udp.PacketConn.Close()
		}
		if tcp != nil && tcp.Listener != nil {
			_ = tcp.Listener.Close()
		}
		select {
		case <-done:
		case <-time.After(500 * time.Millisecond):
		}
		return fmt.Errorf("dns: shutdown timeout")
	}
}

func (s *Server) handle(w mdns.ResponseWriter, r *mdns.Msg) {
	msg := new(mdns.Msg)
	msg.SetReply(r)
	msg.Authoritative = true
	if len(r.Question) == 0 {
		_ = w.WriteMsg(msg)
		return
	}
	q := r.Question[0]
	if q.Qtype == mdns.TypeHTTPS && s.plan.RejectHTTPS {
		msg.Rcode = mdns.RcodeRefused
		_ = w.WriteMsg(msg)
		return
	}
	// FakeIP / upstream A answers only for A queries. For AAAA return NODATA so clients use IPv4.
	if q.Qtype == mdns.TypeAAAA {
		_ = w.WriteMsg(msg)
		return
	}
	if q.Qtype != mdns.TypeA && q.Qtype != mdns.TypeANY {
		_ = w.WriteMsg(msg)
		return
	}
	name := strings.TrimSuffix(q.Name, ".")
	if ip, ok := s.resolve(name); ok {
		rr := &mdns.A{
			Hdr: mdns.RR_Header{
				Name:   q.Name,
				Rrtype: mdns.TypeA,
				Class:  mdns.ClassINET,
				Ttl:    uint32(s.plan.RewriteTTL),
			},
			A: net.ParseIP(ip).To4(),
		}
		msg.Answer = append(msg.Answer, rr)
	} else if ip, err := s.upstreamLookup(name); err == nil {
		rr := &mdns.A{
			Hdr: mdns.RR_Header{
				Name:   q.Name,
				Rrtype: mdns.TypeA,
				Class:  mdns.ClassINET,
				Ttl:    60,
			},
			A: ip.To4(),
		}
		msg.Answer = append(msg.Answer, rr)
	} else {
		msg.Rcode = mdns.RcodeNameError
	}
	_ = w.WriteMsg(msg)
}

func (s *Server) resolve(name string) (string, bool) {
	if s.resolver == nil {
		return "", false
	}
	if sr, ok := s.resolver.(interface{ ShouldFakeIP(string) bool }); ok {
		if !sr.ShouldFakeIP(name) {
			return "", false
		}
	} else {
		for _, d := range s.plan.FakeIPDomains {
			if strings.EqualFold(name, d) {
				return s.resolver.ResolveFakeIP(name)
			}
		}
		return "", false
	}
	return s.resolver.ResolveFakeIP(name)
}

func mdnsMsg(name string) *mdns.Msg {
	m := new(mdns.Msg)
	m.SetQuestion(mdns.Fqdn(name), mdns.TypeA)
	return m
}

// bindRetryForTest shortens the retry window and returns a function restoring
// it. Only used by tests.
func bindRetryForTest(d time.Duration) func() {
	prev := bindRetryWindow
	bindRetryWindow = d
	return func() { bindRetryWindow = prev }
}
