package outbound

import (
	"context"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"math/big"
	"net"
	"strings"

	utls "github.com/metacubex/utls"
	aTLS "github.com/sagernet/sing/common/tls"
)

type tlsOptions struct {
	enabled     bool
	serverName  string
	alpn        []string
	insecure    bool
	fingerprint string
	reality     bool
	publicKey   []byte
	shortID     [8]byte
	pins        [][]byte
	fragment    *fragmentOptions
}

func tlsFromFields(fields map[string]any, serverHost string) (tlsOptions, error) {
	opt := tlsOptions{serverName: serverHost}
	var err error
	if value, present := fields["finalmask"]; present {
		opt.fragment, err = parseFinalMask(value)
		if err != nil {
			return opt, err
		}
	}
	raw, _ := fields["tls"].(map[string]any)
	if raw == nil {
		if opt.fragment != nil {
			return opt, fmt.Errorf("finalmask fragment requires TLS")
		}
		return opt, nil
	}
	if v, ok := raw["enabled"].(bool); ok {
		opt.enabled = v
	}
	if sn, ok := raw["server_name"].(string); ok && sn != "" {
		opt.serverName = sn
	}
	if v, ok := raw["insecure"].(bool); ok {
		opt.insecure = v
	}
	opt.alpn = alpnFromField(raw["alpn"])
	if value, present := raw["pinned_peer_cert_sha256"]; present {
		opt.pins, err = parseCertificatePins(value)
		if err != nil {
			return opt, err
		}
		if !opt.enabled {
			return opt, fmt.Errorf("pcs certificate pin requires TLS")
		}
	}
	if opt.fragment != nil && !opt.enabled {
		return opt, fmt.Errorf("finalmask fragment requires TLS")
	}
	if utlsMap, ok := raw["utls"].(map[string]any); ok {
		if fp, ok := utlsMap["fingerprint"].(string); ok && utlsMap["enabled"] != false {
			opt.fingerprint = fp
		}
	}
	if reality, ok := raw["reality"].(map[string]any); ok {
		if en, ok := reality["enabled"].(bool); ok && en {
			opt.reality = true
			pbk, _ := reality["public_key"].(string)
			key, err := base64.RawURLEncoding.DecodeString(pbk)
			if err != nil {
				return opt, fmt.Errorf("reality public_key: %w", err)
			}
			if len(key) != 32 {
				return opt, fmt.Errorf("reality public_key: invalid length")
			}
			opt.publicKey = key
			sid, _ := reality["short_id"].(string)
			if len(sid) > hex.EncodedLen(len(opt.shortID)) {
				return opt, fmt.Errorf("reality short_id: too long")
			}
			_, err = hex.Decode(opt.shortID[:], []byte(sid))
			if err != nil {
				return opt, fmt.Errorf("reality short_id: %w", err)
			}
		}
	}
	if opt.enabled && opt.serverName == "" {
		opt.serverName = serverHost
	}
	return opt, nil
}

func buildTLSConfig(fields map[string]any, serverHost string) (aTLS.Config, error) {
	opt, err := tlsFromFields(fields, serverHost)
	if err != nil {
		return nil, err
	}
	if !opt.enabled {
		return nil, nil
	}
	if opt.reality {
		if len(opt.pins) > 0 {
			return nil, fmt.Errorf("pcs certificate pin cannot be combined with REALITY")
		}
		if strings.EqualFold(strings.TrimSpace(opt.fingerprint), "none") {
			return nil, fmt.Errorf("reality requires a uTLS fingerprint")
		}
		return newRealityConfig(opt)
	}
	if opt.fingerprint != "" && !strings.EqualFold(strings.TrimSpace(opt.fingerprint), "none") {
		return newUTLSConfig(opt)
	}
	return newSTDConfig(opt), nil
}

type stdTLSConfig struct {
	cfg      *tls.Config
	fragment *fragmentOptions
}

func newSTDConfig(opt tlsOptions) aTLS.Config {
	cfg := &tls.Config{
		ServerName:         opt.serverName,
		InsecureSkipVerify: opt.insecure,
		NextProtos:         nextProtosOrDefault(opt.alpn),
	}
	if len(opt.pins) > 0 {
		cfg.InsecureSkipVerify = true // Authentication is performed by the mandatory pin verifier.
		cfg.VerifyConnection = func(state tls.ConnectionState) error {
			return verifyCertificatePins(opt.pins, state.PeerCertificates, state.ServerName)
		}
	}
	return &stdTLSConfig{cfg: cfg, fragment: opt.fragment}
}

func (c *stdTLSConfig) ServerName() string               { return c.cfg.ServerName }
func (c *stdTLSConfig) SetServerName(serverName string)  { c.cfg.ServerName = serverName }
func (c *stdTLSConfig) NextProtos() []string             { return c.cfg.NextProtos }
func (c *stdTLSConfig) SetNextProtos(nextProto []string) { c.cfg.NextProtos = nextProto }
func (c *stdTLSConfig) Config() (*aTLS.STDConfig, error) { return c.cfg, nil }
func (c *stdTLSConfig) Client(conn net.Conn) (aTLS.Conn, error) {
	return tls.Client(wrapFragment(conn, c.fragment), c.cfg), nil
}
func (c *stdTLSConfig) Clone() aTLS.Config {
	return &stdTLSConfig{cfg: c.cfg.Clone(), fragment: c.fragment}
}

type utlsConfig struct {
	cfg      *utls.Config
	id       utls.ClientHelloID
	fragment *fragmentOptions
}

func newUTLSConfig(opt tlsOptions) (aTLS.Config, error) {
	id, err := utlsFingerprint(opt.fingerprint)
	if err != nil {
		return nil, err
	}
	cfg := &utls.Config{
		ServerName:         opt.serverName,
		InsecureSkipVerify: opt.insecure,
		NextProtos:         nextProtosOrDefault(opt.alpn),
		OmitEmptyPsk:       true,
	}
	if len(opt.pins) > 0 {
		cfg.InsecureSkipVerify = true // Authentication is performed by the mandatory pin verifier.
		cfg.VerifyConnection = func(state utls.ConnectionState) error {
			return verifyCertificatePins(opt.pins, state.PeerCertificates, state.ServerName)
		}
	}
	return &utlsConfig{cfg: cfg, id: id, fragment: opt.fragment}, nil
}

func (c *utlsConfig) ServerName() string              { return c.cfg.ServerName }
func (c *utlsConfig) SetServerName(serverName string) { c.cfg.ServerName = serverName }
func (c *utlsConfig) NextProtos() []string            { return c.cfg.NextProtos }
func (c *utlsConfig) SetNextProtos(nextProto []string) {
	c.cfg.NextProtos = nextProto
}
func (c *utlsConfig) Config() (*aTLS.STDConfig, error) {
	return nil, fmt.Errorf("utls has no std config")
}
func (c *utlsConfig) Client(conn net.Conn) (aTLS.Conn, error) {
	return &utlsConnWrap{UConn: utls.UClient(wrapFragment(conn, c.fragment), c.cfg.Clone(), c.id)}, nil
}

type utlsConnWrap struct {
	*utls.UConn
}

func (c *utlsConnWrap) NetConn() net.Conn { return c.UConn }
func (c *utlsConnWrap) ConnectionState() tls.ConnectionState {
	state := c.UConn.ConnectionState()
	return tls.ConnectionState{
		Version:                     state.Version,
		HandshakeComplete:           state.HandshakeComplete,
		DidResume:                   state.DidResume,
		CipherSuite:                 state.CipherSuite,
		NegotiatedProtocol:          state.NegotiatedProtocol,
		NegotiatedProtocolIsMutual:  state.NegotiatedProtocolIsMutual,
		ServerName:                  state.ServerName,
		PeerCertificates:            state.PeerCertificates,
		VerifiedChains:              state.VerifiedChains,
		SignedCertificateTimestamps: state.SignedCertificateTimestamps,
		OCSPResponse:                state.OCSPResponse,
		TLSUnique:                   state.TLSUnique,
	}
}
func (c *utlsConnWrap) Upstream() any { return c.UConn }

// Vision discovers the underlying TLS record buffers through sing's
// replaceable-reader/writer interfaces, as it does for the REALITY wrapper.
func (c *utlsConnWrap) ReaderReplaceable() bool { return true }
func (c *utlsConnWrap) WriterReplaceable() bool { return true }
func (c *utlsConfig) Clone() aTLS.Config {
	return &utlsConfig{cfg: c.cfg.Clone(), id: c.id, fragment: c.fragment}
}

func utlsFingerprint(name string) (utls.ClientHelloID, error) {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "chrome":
		return utls.HelloChrome_Auto, nil
	case "firefox":
		return utls.HelloFirefox_Auto, nil
	case "edge":
		return utls.HelloEdge_Auto, nil
	case "safari":
		return utls.HelloSafari_Auto, nil
	case "ios":
		return utls.HelloIOS_Auto, nil
	case "android":
		return utls.HelloAndroid_11_OkHttp, nil
	case "qq":
		return utls.HelloQQ_Auto, nil
	case "360":
		return utls.Hello360_Auto, nil
	case "chrome120":
		return utls.HelloChrome_120, nil
	case "firefox120":
		return utls.HelloFirefox_120, nil
	case "safari16":
		return utls.HelloSafari_16_0, nil
	case "chrome_psk":
		return utls.HelloChrome_100_PSK, nil
	case "chrome_psk_shuffle":
		return utls.HelloChrome_106_Shuffle, nil
	case "chrome_padding_psk_shuffle":
		return utls.HelloChrome_114_Padding_PSK_Shuf, nil
	case "chrome_pq":
		return utls.HelloChrome_115_PQ, nil
	case "chrome_pq_psk":
		return utls.HelloChrome_115_PQ_PSK, nil
	case "random":
		ids := []utls.ClientHelloID{utls.HelloChrome_Auto, utls.HelloFirefox_Auto, utls.HelloSafari_Auto, utls.HelloIOS_Auto}
		n, err := rand.Int(rand.Reader, big.NewInt(int64(len(ids))))
		if err != nil {
			return utls.ClientHelloID{}, err
		}
		return ids[n.Int64()], nil
	case "randomized", "randomizedalpn", "randomizednoalpn":
		id := utls.HelloRandomized
		switch strings.ToLower(strings.TrimSpace(name)) {
		case "randomizedalpn":
			id = utls.HelloRandomizedALPN
		case "randomizednoalpn":
			id = utls.HelloRandomizedNoALPN
		}
		seed, err := utls.NewPRNGSeed()
		if err != nil {
			return utls.ClientHelloID{}, err
		}
		weights := utls.DefaultWeights
		weights.TLSVersMax_Set_VersionTLS13 = 1
		weights.FirstKeyShare_Set_CurveP256 = 0
		id.Seed, id.Weights = seed, &weights
		return id, nil
	default:
		return utls.ClientHelloID{}, fmt.Errorf("unknown uTLS fingerprint %q", name)
	}
}

type stdConnWrapper struct {
	*tls.Conn
}

func (c *stdConnWrapper) NetConn() net.Conn { return c.Conn }
func (c *stdConnWrapper) Upstream() any     { return c.Conn }

func dialTLS(ctx context.Context, conn net.Conn, cfg aTLS.Config) (net.Conn, error) {
	if cfg == nil {
		return conn, nil
	}
	tlsConn, err := aTLS.ClientHandshake(ctx, conn, cfg)
	if err != nil {
		_ = conn.Close()
		return nil, err
	}
	return tlsConn, nil
}

func rootCAs() *x509.CertPool {
	pool, _ := x509.SystemCertPool()
	return pool
}

func nextProtosOrDefault(alpn []string) []string {
	if len(alpn) > 0 {
		return append([]string(nil), alpn...)
	}
	return []string{"h2", "http/1.1"}
}

// alpnFromField reads the alpn option, which is a list of names or one
// comma separated string depending on where it came from.
func alpnFromField(v any) []string {
	var out []string
	add := func(s string) {
		for _, p := range strings.Split(s, ",") {
			if p = strings.TrimSpace(p); p != "" {
				out = append(out, p)
			}
		}
	}
	switch t := v.(type) {
	case string:
		add(t)
	case []string:
		for _, s := range t {
			add(s)
		}
	case []any:
		for _, e := range t {
			if s, ok := e.(string); ok {
				add(s)
			}
		}
	}
	return out
}
