package engine

import (
	"net"
	"testing"

	mdns "github.com/miekg/dns"
)

func TestProbeFakeIP(t *testing.T) {
	for _, tc := range []struct {
		name, udp, tcp string
		want           bool
	}{
		{"healthy", "198.18.0.1", "198.18.0.1", true},
		{"tcp only", "", "198.18.0.1", false},
		{"udp only", "198.18.0.1", "", false},
		{"wrong tcp", "198.18.0.1", "192.0.2.1", false},
		{"wrong udp", "192.0.2.1", "198.18.0.1", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ln, err := net.Listen("tcp4", "127.0.0.1:0")
			if err != nil {
				t.Fatal(err)
			}
			defer ln.Close()
			addr := ln.Addr().String()
			pc, err := net.ListenPacket("udp4", addr)
			if err != nil {
				t.Fatal(err)
			}
			defer pc.Close()
			serve := func(s *mdns.Server, ip string) {
				if ip == "" {
					return
				}
				s.Handler = mdns.HandlerFunc(func(w mdns.ResponseWriter, req *mdns.Msg) {
					msg := new(mdns.Msg)
					msg.SetReply(req)
					msg.Authoritative = true
					msg.Answer = []mdns.RR{&mdns.A{Hdr: mdns.RR_Header{Name: req.Question[0].Name, Rrtype: mdns.TypeA, Class: mdns.ClassINET}, A: net.ParseIP(ip).To4()}}
					_ = w.WriteMsg(msg)
				})
				ready := make(chan struct{})
				s.NotifyStartedFunc = func() { close(ready) }
				go func() { _ = s.ActivateAndServe() }()
				<-ready
				t.Cleanup(func() { _ = s.Shutdown() })
			}
			serve(&mdns.Server{Listener: ln}, tc.tcp)
			serve(&mdns.Server{PacketConn: pc}, tc.udp)
			if got := probeFakeIP(addr); got != tc.want {
				t.Fatalf("got %v, want %v", got, tc.want)
			}
		})
	}
}
