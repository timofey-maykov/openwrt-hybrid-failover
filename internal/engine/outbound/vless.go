package outbound

import (
	"context"
	"encoding/base64"
	"fmt"
	"log"
	"net"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/sagernet/sing-vmess/vless"
	M "github.com/sagernet/sing/common/metadata"
	N "github.com/sagernet/sing/common/network"
	aTLS "github.com/sagernet/sing/common/tls"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/plan"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uri"
)

type vlessHandler struct {
	tag    string
	client *vless.Client
	server M.Socksaddr
	tls    aTLS.Config
	dialer N.Dialer
	via    Handler

	transport vlessTransport
	// serverName is the name used for the TLS handshake and as the HTTP/2
	// authority of the grpc transport.
	serverName string
	// initErr is set for a link this engine cannot carry (an unknown
	// transport, Vision over ws). It is returned when the channel is used, not
	// when it is created: an error at creation stops the whole engine.
	initErr error
}

// vlessTransport is what the link says about carrying the stream: plain TCP,
// WebSocket, HTTP Upgrade, XHTTP stream-one or gRPC.
type vlessTransport struct {
	http3   bool
	http1   bool
	mode    string
	kind    string // "", "ws", "httpupgrade", "xhttp" or "grpc"
	host    string // Host header / HTTP authority
	path    string
	headers map[string]string
	grpc    grpcOptions
}

func vlessTransportFrom(fields map[string]any, flow, tlsName string) (vlessTransport, error) {
	var t vlessTransport
	raw, _ := fields["transport"].(map[string]any)
	kind, _ := raw["type"].(string)
	switch kind {
	case "", "tcp":
		return t, nil
	case "ws", "httpupgrade", "xhttp", "splithttp":
		if kind == "splithttp" {
			kind = "xhttp"
		}
		t.kind = kind
		t.path, _ = raw["path"].(string)
		t.headers = map[string]string{}
		switch h := raw["headers"].(type) {
		case map[string]string:
			for k, v := range h {
				t.headers[k] = v
			}
		case map[string]any:
			for k, v := range h {
				if sv, ok := v.(string); ok {
					t.headers[k] = sv
				}
			}
		}
		t.host = t.headers["Host"]
		if t.host == "" {
			t.host = tlsName
		}
		delete(t.headers, "Host")
		if kind == "xhttp" {
			mode, _ := raw["mode"].(string)
			mode = strings.TrimSpace(strings.ToLower(mode))
			if mode == "" {
				mode = "auto"
			}
			switch mode {
			case "auto", "stream-one", "stream-up", "packet-up":
			default:
				return t, fmt.Errorf("vless: unsupported xhttp mode %q", mode)
			}
			t.mode = mode
		}
	case "grpc":
		t.kind = "grpc"
		t.grpc.service, _ = raw["service_name"].(string)
		t.grpc.authority, _ = raw["authority"].(string)
		if v, _ := raw["idle_timeout"].(string); v != "" {
			t.grpc.idleTimeout, _ = time.ParseDuration(v)
		}
		if v, _ := raw["ping_timeout"].(string); v != "" {
			t.grpc.pingTimeout, _ = time.ParseDuration(v)
		}
	default:
		return t, fmt.Errorf("vless: transport %q is not supported by the native engine (tcp, ws, httpupgrade, xhttp and grpc are)", kind)
	}
	if flow == vless.FlowVision {
		// Vision reflects into a real TLS conn; WS/HTTP/gRPC wrap that away.
		return t, fmt.Errorf("vless: flow xtls-rprx-vision needs plain TCP(+TLS/Reality), not %s", t.kind)
	}
	return t, nil
}

func newVLESSHandler(p plan.OutboundPlan) (Handler, error) {
	ob, err := uri.ParseProxy(p.ProxyURI, p.Tag, false)
	if err != nil {
		return nil, err
	}
	server, _ := ob.Fields["server"].(string)
	port := numericField(ob.Fields["server_port"])
	if server == "" || port < 1 || port > 65535 {
		return nil, fmt.Errorf("vless: invalid server or port")
	}
	uuid, _ := ob.Fields["uuid"].(string)
	flow, _ := ob.Fields["flow"].(string)
	client, err := vless.NewClient(uuid, flow, newNopLogger())
	if err != nil {
		return nil, err
	}
	tlsCfg, err := buildTLSConfig(ob.Fields, server)
	if err != nil {
		return nil, err
	}
	name := server
	if tlsCfg != nil && tlsCfg.ServerName() != "" {
		name = tlsCfg.ServerName()
	}
	transport, initErr := vlessTransportFrom(ob.Fields, flow, name)
	if transport.kind == "xhttp" {
		opt, err := tlsFromFields(ob.Fields, server)
		if err != nil {
			return nil, err
		}
		requestedH3 := len(opt.alpn) == 1 && opt.alpn[0] == "h3"
		transport.http3 = requestedH3 && !opt.reality
		if requestedH3 && opt.reality {
			log.Printf("hybrid-failover: xhttp REALITY uses HTTP/2; ignoring alpn=h3")
		}
		transport.http1 = !opt.enabled || (!opt.reality && len(opt.alpn) == 1 && opt.alpn[0] == "http/1.1")
		if transport.mode == "auto" {
			transport.mode = "packet-up"
			if opt.reality {
				transport.mode = "stream-one"
			}
		}
		if transport.http3 {
			switch {
			case !opt.enabled:
				initErr = fmt.Errorf("vless: xhttp HTTP/3 requires TLS")
			case opt.fragment != nil:
				initErr = fmt.Errorf("vless: xhttp HTTP/3 does not support TCP TLS fragmentation")
			}
			// QUIC uses TLS 1.3 directly, not a TCP uTLS ClientHello. Preserve
			// certificate validation, SNI and certificate pins.
			tlsCfg = newSTDConfig(opt)
		}
	}
	if tlsCfg != nil {
		// The ALPN has to match the transport: a server that picks h2 for a
		// WebSocket upgrade, or http/1.1 for gRPC, answers nothing useful.
		userALPN := false
		if raw, ok := ob.Fields["tls"].(map[string]any); ok {
			userALPN = len(alpnFromField(raw["alpn"])) > 0
		}
		switch transport.kind {
		case "ws", "httpupgrade":
			if !userALPN {
				tlsCfg.SetNextProtos([]string{"http/1.1"})
			}
		case "grpc", "xhttp":
			if transport.http3 {
				tlsCfg.SetNextProtos([]string{"h3"})
			} else if transport.http1 {
				tlsCfg.SetNextProtos([]string{"http/1.1"})
			} else {
				tlsCfg.SetNextProtos([]string{"h2"})
			}
		}
	}
	// Amnezia Xray profiles may require a VLESS entry before the exit.
	// Never fall back to dialing the exit directly when the relay is invalid.
	var via Handler
	parsed, parseErr := url.Parse(p.ProxyURI)
	if parseErr != nil {
		return nil, fmt.Errorf("invalid vless URI")
	}
	if q := parsed.Query(); q.Has("hf_via") {
		raw, err := base64.RawURLEncoding.DecodeString(q.Get("hf_via"))
		hop, e := url.Parse(string(raw))
		if err != nil || e != nil || hop.Scheme != "vless" || hop.Query().Has("hf_via") || len(q["hf_via"]) != 1 || transport.kind != "" {
			return nil, fmt.Errorf("unsupported VLESS relay")
		}
		relay := p
		relay.ProxyURI = string(raw)
		via, err = newVLESSHandler(relay)
		if err != nil {
			return nil, fmt.Errorf("invalid VLESS relay: %w", err)
		}
	}
	return &vlessHandler{
		via:        via,
		tag:        p.Tag,
		client:     client,
		server:     parseSocksaddrHostPort(server, strconv.Itoa(port)),
		tls:        tlsCfg,
		dialer:     newSingDialer(p.BindIface),
		transport:  transport,
		serverName: name,
		initErr:    initErr,
	}, nil
}

func (h *vlessHandler) Tag() string { return h.tag }

// dialStream connects to the server and puts the transport the link asks for
// on top of TLS. The VLESS header goes over whatever this returns.
func (h *vlessHandler) dialStream(ctx context.Context) (net.Conn, error) {
	if h.initErr != nil {
		return nil, h.initErr
	}
	if h.transport.kind == "xhttp" && h.transport.http1 {
		return h.dialXHTTP1(ctx)
	}
	if h.transport.http3 {
		return h.dialXHTTP3(ctx)
	}
	var conn net.Conn
	var err error
	if h.via != nil {
		conn, err = h.via.DialTCP(ctx, "tcp", h.server.String())
		if err != nil {
			return nil, fmt.Errorf("VLESS relay: %w", err)
		}
	} else {
		conn, err = h.dialer.DialContext(ctx, "tcp", h.server)
	}
	if err != nil {
		return nil, err
	}
	tlsConn, err := dialTLS(ctx, conn, h.tls)
	if err != nil {
		return nil, err
	}
	switch h.transport.kind {
	case "ws":
		ws, err := newWebSocketClient(ctx, tlsConn, h.transport.host, h.transport.path, h.transport.headers)
		if err != nil {
			_ = tlsConn.Close()
			return nil, err
		}
		return ws, nil
	case "httpupgrade":
		hu, err := newHTTPUpgradeClient(ctx, tlsConn, h.transport.host, h.transport.path, h.transport.headers)
		if err != nil {
			_ = tlsConn.Close()
			return nil, err
		}
		return hu, nil
	case "xhttp":
		xh, err := h.dialXHTTP2(ctx, tlsConn)
		if err != nil {
			_ = tlsConn.Close()
			return nil, err
		}
		return xh, nil
	case "grpc":
		g, err := newGRPCClient(tlsConn, h.serverName, h.transport.grpc)
		if err != nil {
			_ = tlsConn.Close()
			return nil, err
		}
		return g, nil
	}
	return tlsConn, nil
}

func (h *vlessHandler) DialTCP(ctx context.Context, network, address string) (net.Conn, error) {
	stream, err := h.dialStream(ctx)
	if err != nil {
		return nil, err
	}
	dest := parseDestAddr(address)
	early, err := h.client.DialEarlyConn(stream, dest)
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	if _, err := early.Write(nil); err != nil {
		_ = early.Close()
		return nil, err
	}
	return early, nil
}

// DialUDP carries UDP over VLESS as XUDP, the same way xray and sing-box do.
// XUDP also is the only form servers accept together with flow
// xtls-rprx-vision. Each call opens its own connection, like the other
// handlers do for a UDP flow.
func (h *vlessHandler) DialUDP(ctx context.Context, network, address string) (net.PacketConn, error) {
	stream, err := h.dialStream(ctx)
	if err != nil {
		return nil, err
	}
	dest := parseDestAddr(address)
	pc, err := h.client.DialEarlyXUDPPacketConn(stream, dest)
	if err != nil {
		_ = stream.Close()
		return nil, err
	}
	return &boundPacketConn{conn: pc, dest: dest}, nil
}

func (h *vlessHandler) Close() error {
	if h.via != nil {
		return h.via.Close()
	}
	return nil
}
