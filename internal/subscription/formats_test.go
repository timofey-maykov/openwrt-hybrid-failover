package subscription

import (
	"encoding/base64"
	"net/url"
	"strings"
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uri"
)

func TestSubscriptionBase64VariantsAndBOM(t *testing.T) {
	raw := "hy2://password@192.0.2.20:443#Тест 🚀\nvless://11111111-1111-4111-8111-111111111111@192.0.2.21:443?security=tls#Test"
	for _, enc := range []*base64.Encoding{base64.StdEncoding, base64.RawStdEncoding, base64.URLEncoding, base64.RawURLEncoding} {
		b := enc.EncodeToString([]byte(raw))
		b = "\ufeff \n" + b[:12] + " \r\n" + b[12:] + "\n"
		entries, err := parseSubscription([]byte(b))
		if err != nil || len(entries) != 2 {
			t.Fatalf("entries=%d error=%v", len(entries), err)
		}
	}
}

func TestStructuredVLESSPreservesRealityAndTransport(t *testing.T) {
	for name, body := range map[string]string{
		"singbox": `{"outbounds":[{"type":"direct","tag":"direct"},{"type":"vless","tag":"Test","server":"2001:db8::1","server_port":443,"uuid":"11111111-1111-4111-8111-111111111111","tls":{"enabled":true,"server_name":"example.com","reality":{"enabled":true,"public_key":"TEST-PUBLIC-KEY","short_id":"abcd"},"utls":{"enabled":true,"fingerprint":"chrome"}},"transport":{"type":"grpc","service_name":"service"}}]}`,
		"xray":    `[{"remarks":"Test","outbounds":[{"protocol":"freedom"},{"protocol":"vless","settings":{"vnext":[{"address":"2001:db8::1","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111","encryption":"none"}]}]},"streamSettings":{"network":"grpc","security":"reality","realitySettings":{"serverName":"example.com","publicKey":"TEST-PUBLIC-KEY","shortId":"abcd","fingerprint":"chrome"},"grpcSettings":{"serviceName":"service"}}}]}]`,
		"clash":   "mixed-port: 7890\nproxies:\n  - name: Test\n    type: vless\n    server: 2001:db8::1\n    port: 443\n    uuid: 11111111-1111-4111-8111-111111111111\n    tls: true\n    servername: example.com\n    client-fingerprint: chrome\n    reality-opts:\n      public-key: TEST-PUBLIC-KEY\n      short-id: abcd\n    network: grpc\n    grpc-opts:\n      grpc-service-name: service\n",
	} {
		t.Run(name, func(t *testing.T) {
			entries, err := parseSubscription([]byte(body))
			if err != nil || len(entries) != 1 {
				t.Fatalf("entries=%d error=%v", len(entries), err)
			}
			link, _ := url.Parse(entries[0])
			q := link.Query()
			for key, want := range map[string]string{"security": "reality", "pbk": "TEST-PUBLIC-KEY", "sid": "abcd", "sni": "example.com", "fp": "chrome", "type": "grpc", "serviceName": "service"} {
				if q.Get(key) != want {
					t.Errorf("%s lost: %q", key, q.Get(key))
				}
			}
			if link.Hostname() != "2001:db8::1" || link.Port() != "443" || link.Fragment != "Test" {
				t.Fatal("lost IPv6 endpoint or server name")
			}
			if _, err := uri.ParseProxy(entries[0], "test", false); err != nil {
				t.Fatalf("native parser rejected converted server: %v", err)
			}
		})
	}
}

func TestStructuredSecretsAreEscapedAndTLSRetained(t *testing.T) {
	for _, body := range []string{
		`{"outbounds":[{"type":"trojan","tag":"Node & 1","server":"192.0.2.20","server_port":443,"password":"a:@/?#%&","tls":{"enabled":true,"server_name":"example.com","alpn":["h2","http/1.1"]},"transport":{"type":"ws","path":"/a?b=1&c=2","headers":{"Host":"example.com"}}}]}`,
		"proxies:\n - name: Node & 1\n   type: trojan\n   server: 192.0.2.20\n   port: 443\n   password: 'a:@/?#%&'\n   sni: example.com\n   alpn: [h2, http/1.1]\n   network: ws\n   ws-opts:\n     path: '/a?b=1&c=2'\n     headers: {Host: example.com}\n",
	} {
		entries, err := parseSubscription([]byte(body))
		if err != nil || len(entries) != 1 {
			t.Fatalf("entries=%d error=%v", len(entries), err)
		}
		p, err := uri.ParseProxy(entries[0], "test", false)
		if err != nil {
			t.Fatal(err)
		}
		if p.Fields["password"] != "a:@/?#%&" {
			t.Fatal("credential changed during conversion")
		}
		tls := object(p.Fields["tls"])
		if !enabled(tls["enabled"]) || enabled(tls["insecure"]) {
			t.Fatal("TLS verification changed")
		}
		tr := object(p.Fields["transport"])
		if textValue(tr, "path") != "/a?b=1&c=2" {
			t.Fatal("transport path changed")
		}
	}
}

func TestUnsupportedSecurityFeaturesAreNotSilentlyRemoved(t *testing.T) {
	for _, body := range []string{
		`{"outbounds":[{"type":"vless","server":"192.0.2.20","server_port":443,"uuid":"test","tls":{"enabled":true,"certificate_public_key_sha256":["pin"]}}]}`,
		`{"outbounds":[{"type":"vless","server":"192.0.2.20","server_port":443,"uuid":"test","transport":{"type":"ws","headers":{"Authorization":"SECRET"}}}]}`,
		`{"outbounds":[{"type":"vless","server":"192.0.2.20","server_port":443,"uuid":"test","transport":{"type":"xhttp","mode":"invalid"}}]}`,
		`{"outbounds":[{"type":"shadowsocks","server":"192.0.2.20","server_port":443,"method":"aes-128-gcm","password":"secret","tls":{"enabled":true}}]}`,
	} {
		entries, err := parseSubscription([]byte(body))
		if err != nil {
			t.Fatal(err)
		}
		if len(entries) != 0 {
			t.Fatal("unsupported option was silently removed")
		}
	}
	if _, err := parseSubscription([]byte(`{"outbounds": [SECRET`)); err == nil || strings.Contains(err.Error(), "SECRET") {
		t.Fatal("invalid JSON error must not echo credentials")
	}
}

func TestXrayDoesNotDiscardChainedProxyOrAuthorization(t *testing.T) {
	for _, extra := range []string{`"proxySettings":{"tag":"hop"},`, `"streamSettings":{"network":"xhttp","xhttpSettings":{"host":"example.com","headers":{"Authorization":"SECRET"}}},`} {
		body := `{"outbounds":[{` + extra + `"protocol":"vless","settings":{"vnext":[{"address":"192.0.2.1","port":443,"users":[{"id":"11111111-1111-4111-8111-111111111111"}]}]}}]}`
		entries, err := parseSubscription([]byte(body))
		if err != nil || len(entries) != 0 {
			t.Fatalf("unsupported proxy constraint discarded: entries=%d error=%v", len(entries), err)
		}
	}
}

func TestStructuredXHTTP3(t *testing.T) {
	for name, body := range map[string]string{
		"singbox": `{"outbounds":[{"type":"vless","server":"192.0.2.20","server_port":8443,"uuid":"11111111-1111-4111-8111-111111111111","tls":{"enabled":true,"server_name":"tls.example.com","alpn":["h3"]},"transport":{"type":"xhttp","path":"/x?token=test","mode":"stream-one","headers":{"Host":"cdn.example.com"}}}]}`,
		"xray":    `{"outbounds":[{"protocol":"vless","settings":{"vnext":[{"address":"192.0.2.20","port":8443,"users":[{"id":"11111111-1111-4111-8111-111111111111"}]}]},"streamSettings":{"network":"xhttp","security":"tls","tlsSettings":{"serverName":"tls.example.com","alpn":["h3"]},"xhttpSettings":{"host":"cdn.example.com","path":"/x?token=test","mode":"stream-one"}}}]}`,
		"clash":   "proxies:\n - type: vless\n   server: 192.0.2.20\n   port: 8443\n   uuid: 11111111-1111-4111-8111-111111111111\n   tls: true\n   servername: tls.example.com\n   alpn: [h3]\n   network: xhttp\n   xhttp-opts:\n     host: cdn.example.com\n     path: '/x?token=test'\n     mode: stream-one\n",
	} {
		for _, mode := range []string{"auto", "stream-one", "stream-up", "packet-up"} {
			t.Run(name+"/"+mode, func(t *testing.T) {
				entries, err := parseSubscription([]byte(strings.ReplaceAll(body, "stream-one", mode)))
				if err != nil || len(entries) != 1 {
					t.Fatalf("entries=%d err=%v", len(entries), err)
				}
				link, err := url.Parse(entries[0])
				if err != nil {
					t.Fatal(err)
				}
				for key, want := range map[string]string{"type": "xhttp", "security": "tls", "alpn": "h3", "mode": mode, "host": "cdn.example.com", "sni": "tls.example.com", "path": "/x?token=test"} {
					if got := link.Query().Get(key); got != want {
						t.Errorf("%s=%q want %q", key, got, want)
					}
				}
			})
		}
	}
}

func TestXrayRealityXHTTPAliases(t *testing.T) {
	body := `{"protocol":"vless","settings":{"address":"192.0.2.20","port":443,"id":"11111111-1111-4111-8111-111111111111","encryption":"none"},"streamSettings":{"network":"xhttp","security":"reality","realitySettings":{"serverName":"reality.example","password":"test-key","shortId":"01ab","fingerprint":"firefox"},"splithttpSettings":{"host":"http.example","path":"/test","mode":"stream-one","extra":{}}}}`
	entries, err := parseSubscription([]byte(body))
	if err != nil || len(entries) != 1 {
		t.Fatalf("import: %v, %d entries", err, len(entries))
	}
	parsed, err := url.Parse(entries[0])
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{"security": "reality", "type": "xhttp", "fp": "firefox", "pbk": "test-key", "sid": "01ab", "sni": "reality.example", "host": "http.example", "mode": "stream-one", "path": "/test"} {
		if parsed.Query().Get(k) != v {
			t.Errorf("lost %s", k)
		}
	}
}

func TestProfileTitlesBeforeDedupAndFiltering(t *testing.T) {
	const node = `{"protocol":"vless","tag":"proxy","settings":{"address":"192.0.2.1","port":443,"id":"11111111-1111-4111-8111-111111111111"}}`
	ru := strings.Replace(node, "192.0.2.1", "192.0.2.2", 1)
	lte := strings.Replace(node, "192.0.2.1", "192.0.2.3", 1)
	variant := strings.Replace(node, `"settings"`, `"streamSettings":{"network":"ws","wsSettings":{"path":"/alt"}},"settings"`, 1)
	group := `{"remarks":"Автовыбор","outbounds":[` + node + "," + ru + "," + lte + "," + variant + `]}`
	profiles := `{"remarks":"🇳🇱 Нидерланды #1","outbounds":[{"protocol":"freedom"},` + node + `]},
		{"remarks":"Россия","outbounds":[` + ru + `]},
		{"remarks":"ЛТЕ","outbounds":[` + lte + `]}`
	for _, body := range []string{"[" + group + "," + profiles + "]", "[" + profiles + "," + group + "]"} {
		res, err := NewFetcher().Fetch([]string{serve(t, body)})
		if err != nil {
			t.Fatal(err)
		}
		links, excluded := FilterLinks(res.Links, []string{"россия", "лте"})
		if len(links) != 2 || excluded != 2 || res.Sources[0].Servers != 4 || links[0].Name != "🇳🇱 Нидерланды #1" || links[1].Name != "Автовыбор · proxy · 4" {
			t.Fatalf("links=%+v excluded=%d", links, excluded)
		}
		if !strings.Contains(links[1].URI, "type=ws") || channels.LinkName(links[0].URI) != links[0].Name {
			t.Fatalf("wrong URI or fragment: %+v", links)
		}
	}
}

func TestPoolOnlyLabels(t *testing.T) {
	body := `{"remarks":"Auto","outbounds":[
		{"type":"direct"},
		{"type":"trojan","server":"192.0.2.1","server_port":443,"password":"test","tag":"DE"},
		{"type":"trojan","server":"192.0.2.2","server_port":443,"password":"test","remarks":"Poland"},
		{"type":"trojan","server":"192.0.2.3","server_port":443,"password":"test"},
		{"type":"trojan","server":"192.0.2.4","server_port":443,"password":"test"}
	]}`
	entries, err := parseSubscription([]byte(body))
	if err != nil || len(entries) != 4 {
		t.Fatalf("entries=%d err=%v", len(entries), err)
	}
	for i, want := range []string{"Auto · DE", "Poland", "Auto · 3", "Auto · 4"} {
		if got := channels.LinkName(entries[i]); got != want {
			t.Fatalf("name %d = %q, want %q", i, got, want)
		}
	}
}

func TestCountryBalancerWithSharedFallback(t *testing.T) {
	const a = `{"protocol":"vless","tag":"main-a","settings":{"address":"192.0.2.1","port":443,"id":"11111111-1111-4111-8111-111111111111"}}`
	b := strings.NewReplacer("main-a", "main-b", "192.0.2.1", "192.0.2.2").Replace(a)
	backup := strings.NewReplacer("main-a", "backup-1", "192.0.2.1", "192.0.2.3").Replace(a)
	profile := func(name, nodes string) string {
		return `{"remarks":"` + name + `","inbounds":[{"protocol":"socks","tag":"client"},{"protocol":"dokodemo-door","tag":"loop"}],
		"routing":{"rules":[{"inboundTag":["loop"],"balancerTag":"reserve"},{"inboundTag":["client"],"balancerTag":"primary"}],
		"balancers":[{"tag":"reserve","selector":["backup-"]},{"tag":"primary","selector":["main-"]}]},
		"outbounds":[` + nodes + `]}`
	}
	group := profile("Auto", a+","+b)
	de := profile("Germany", backup+","+a)
	nl := profile("Netherlands", b+","+backup)
	for _, body := range []string{"[" + group + "," + de + "," + nl + "]", "[" + nl + "," + de + "," + group + "]"} {
		res, err := NewFetcher().Fetch([]string{serve(t, body)})
		if err != nil {
			t.Fatal(err)
		}
		got := map[string]string{}
		for _, link := range res.Links {
			u, _ := url.Parse(link.URI)
			got[u.Hostname()] = link.Name
		}
		if len(res.Links) != 3 || got["192.0.2.1"] != "Germany" || got["192.0.2.2"] != "Netherlands" || got["192.0.2.3"] != "backup-1" {
			t.Fatalf("names: %v", got)
		}
	}
}
