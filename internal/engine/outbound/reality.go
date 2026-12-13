package outbound

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ed25519"
	"crypto/hmac"
	"crypto/sha256"
	"crypto/sha512"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"fmt"
	"net"
	"slices"
	"time"

	utls "github.com/metacubex/utls"
	aTLS "github.com/sagernet/sing/common/tls"
	"golang.org/x/crypto/hkdf"
)

type realityConfig struct {
	uClient   *utlsConfig
	publicKey []byte
	shortID   [8]byte
}

// realityECDHE is the X25519 private key Reality uses to seal SessionId.
// Chrome fingerprints that offer X25519MLKEM768 put that share first and keep
// the classical X25519 key in MlkemEcdhe (same as Xray's Reality client).
func realityECDHE(keys *utls.KeySharePrivateKeys) *ecdh.PrivateKey {
	if keys == nil {
		return nil
	}
	if keys.Ecdhe != nil {
		return keys.Ecdhe
	}
	return keys.MlkemEcdhe
}

// Some TLS 1.3 presets only offer classical X25519. Recent Xray servers
// also require the hybrid group. Build a fresh spec for each connection:
// ApplyPreset populates the key shares in place.
func realityHello(conn net.Conn, cfg *utls.Config, id utls.ClientHelloID) (*utls.UConn, error) {
	spec, err := utls.UTLSIdToSpec(id)
	if err != nil { // uTLS generates randomized profiles internally.
		return utls.UClient(conn, cfg, id), nil
	}
	var curves *utls.SupportedCurvesExtension
	var shares *utls.KeyShareExtension
	for _, ext := range spec.Extensions {
		switch x := ext.(type) {
		case *utls.SupportedCurvesExtension:
			curves = x
		case *utls.KeyShareExtension:
			shares = x
		}
	}
	if curves != nil && shares != nil {
		i := slices.IndexFunc(shares.KeyShares, func(s utls.KeyShare) bool { return s.Group == utls.X25519 })
		j := slices.Index(curves.Curves, utls.X25519)
		if i >= 0 && j >= 0 && !slices.ContainsFunc(shares.KeyShares, func(s utls.KeyShare) bool { return s.Group == utls.X25519MLKEM768 }) {
			if !slices.Contains(curves.Curves, utls.X25519MLKEM768) {
				curves.Curves = slices.Insert(curves.Curves, j, utls.X25519MLKEM768)
			}
			shares.KeyShares = slices.Insert(shares.KeyShares, i, utls.KeyShare{Group: utls.X25519MLKEM768})
		}
	}
	c := utls.UClient(conn, cfg, utls.HelloCustom)
	if err := c.ApplyPreset(&spec); err != nil {
		return nil, err
	}
	return c, nil
}

func newRealityConfig(opt tlsOptions) (aTLS.Config, error) {
	u, err := newUTLSConfig(opt)
	if err != nil {
		return nil, err
	}
	// Legacy TLS 1.2-only browser profiles cannot carry REALITY's TLS 1.3
	// authentication. Reject that channel at construction, not on every dial.
	client := u.(*utlsConfig)
	hello, err := realityHello(nil, client.cfg.Clone(), client.id)
	if err != nil {
		return nil, err
	}
	if err := hello.BuildHandshakeState(); err != nil {
		return nil, fmt.Errorf("reality fingerprint %q: %w", opt.fingerprint, err)
	}
	if realityECDHE(hello.HandshakeState.State13.KeyShareKeys) == nil {
		return nil, fmt.Errorf("reality fingerprint %q does not support TLS 1.3 with X25519", opt.fingerprint)
	}
	return &realityConfig{
		uClient:   client,
		publicKey: opt.publicKey,
		shortID:   opt.shortID,
	}, nil
}

func (e *realityConfig) ServerName() string              { return e.uClient.ServerName() }
func (e *realityConfig) SetServerName(serverName string) { e.uClient.SetServerName(serverName) }
func (e *realityConfig) NextProtos() []string            { return e.uClient.NextProtos() }
func (e *realityConfig) SetNextProtos(nextProto []string) {
	e.uClient.SetNextProtos(nextProto)
}
func (e *realityConfig) Config() (*aTLS.STDConfig, error) {
	return nil, fmt.Errorf("reality has no std config")
}
func (e *realityConfig) Client(conn net.Conn) (aTLS.Conn, error) {
	return e.ClientHandshake(context.Background(), conn)
}
func (e *realityConfig) Clone() aTLS.Config {
	return &realityConfig{
		uClient:   e.uClient.Clone().(*utlsConfig),
		publicKey: append([]byte(nil), e.publicKey...),
		shortID:   e.shortID,
	}
}

// The first three bytes carry the compatible Xray protocol version.
// Servers with minClientVer reject the old 1.8.1 value before XHTTP starts.
// Keep this in sync with the Xray version used in the interop tests.
const realityClientVersion = "\x1a\x0b\x09" // 26.11.9

func (e *realityConfig) ClientHandshake(ctx context.Context, conn net.Conn) (aTLS.Conn, error) {
	verifier := &realityVerifier{serverName: e.uClient.ServerName()}
	uConfig := e.uClient.cfg.Clone()
	uConfig.InsecureSkipVerify = true
	uConfig.SessionTicketsDisabled = true
	uConfig.VerifyPeerCertificate = verifier.VerifyPeerCertificate
	uConn, err := realityHello(wrapFragment(conn, e.uClient.fragment), uConfig, e.uClient.id)
	if err != nil {
		return nil, err
	}
	if err := uConn.BuildHandshakeState(); err != nil {
		return nil, err
	}
	// Keep X25519MLKEM768 in the ClientHello. Xray-core ≥ 26.9.8 rejects REALITY
	// handshakes that lack that key share and falls back to the decoy site, which
	// shows up here as "reality verification failed".
	if len(uConfig.NextProtos) > 0 {
		for _, extension := range uConn.Extensions {
			if alpnExtension, isALPN := extension.(*utls.ALPNExtension); isALPN {
				alpnExtension.AlpnProtocols = uConfig.NextProtos
				break
			}
		}
	}
	hello := uConn.HandshakeState.Hello
	hello.SessionId = make([]byte, 32)
	copy(hello.Raw[39:], hello.SessionId)
	copy(hello.SessionId[:3], realityClientVersion)
	// Byte 3 is reserved and stays zero.
	binary.BigEndian.PutUint32(hello.SessionId[4:8], uint32(time.Now().Unix()))
	copy(hello.SessionId[8:], e.shortID[:])
	publicKey, err := ecdh.X25519().NewPublicKey(e.publicKey)
	if err != nil {
		return nil, err
	}
	ecdhe := realityECDHE(uConn.HandshakeState.State13.KeyShareKeys)
	if ecdhe == nil {
		return nil, fmt.Errorf("reality: missing ecdhe key for fingerprint %s %s", uConn.ClientHelloID.Client, uConn.ClientHelloID.Version)
	}
	authKey, err := ecdhe.ECDH(publicKey)
	if err != nil || authKey == nil {
		return nil, fmt.Errorf("reality: ecdh failed")
	}
	verifier.authKey = authKey
	_, err = hkdf.New(sha256.New, authKey, hello.Random[:20], []byte("REALITY")).Read(authKey)
	if err != nil {
		return nil, err
	}
	aesBlock, _ := aes.NewCipher(authKey)
	aesGcmCipher, _ := cipher.NewGCM(aesBlock)
	aesGcmCipher.Seal(hello.SessionId[:0], hello.Random[20:], hello.SessionId[:16], hello.Raw)
	copy(hello.Raw[39:], hello.SessionId)
	if err := uConn.HandshakeContext(ctx); err != nil {
		return nil, err
	}
	if !verifier.verified {
		return nil, fmt.Errorf("reality verification failed")
	}
	return &realityConnWrapper{UConn: uConn}, nil
}

type realityVerifier struct {
	serverName string
	authKey    []byte
	verified   bool
}

func (c *realityVerifier) VerifyPeerCertificate(rawCerts [][]byte, verifiedChains [][]*x509.Certificate) error {
	certs := make([]*x509.Certificate, 0, len(rawCerts))
	for _, raw := range rawCerts {
		cert, err := x509.ParseCertificate(raw)
		if err != nil {
			return fmt.Errorf("reality: parse peer certificate: %w", err)
		}
		certs = append(certs, cert)
	}
	if len(certs) == 0 {
		return fmt.Errorf("reality: no peer certificate")
	}
	if pub, ok := certs[0].PublicKey.(ed25519.PublicKey); ok {
		h := hmac.New(sha512.New, c.authKey)
		h.Write(pub)
		if hmac.Equal(h.Sum(nil), certs[0].Signature) {
			c.verified = true
			return nil
		}
	}
	opts := x509.VerifyOptions{DNSName: c.serverName, Intermediates: x509.NewCertPool()}
	for _, cert := range certs[1:] {
		opts.Intermediates.AddCert(cert)
	}
	if _, err := certs[0].Verify(opts); err != nil {
		return fmt.Errorf("REALITY authentication failed, fallback certificate: %w", err)
	}
	return nil
}

type realityConnWrapper struct {
	*utls.UConn
}

func (c *realityConnWrapper) NetConn() net.Conn { return c.UConn }
func (c *realityConnWrapper) ConnectionState() tls.ConnectionState {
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
func (c *realityConnWrapper) Upstream() any { return c.UConn }

// ReaderReplaceable and WriterReplaceable let sing unwrap this connection down
// to the *utls.UConn. VLESS Vision finds the TLS connection that way (it reads
// the TLS record buffers by reflection) and refuses to start when it only sees
// the wrapper: "vision: not a valid supported TLS connection".
func (c *realityConnWrapper) ReaderReplaceable() bool { return true }
func (c *realityConnWrapper) WriterReplaceable() bool { return true }

var _ aTLS.ConfigCompat = (*realityConfig)(nil)
