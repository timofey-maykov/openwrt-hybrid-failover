package cmd

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/binary"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"syscall"
	"testing"
)

func TestSetupAmneziaAPIKey(t *testing.T) {
	for doc, want := range map[string]string{
		`{"api_config":{},"auth_data":{"token":"dummy"}}`: "amnezia_api",
		`{"api_config":{},"containers":[]}`:               "unsupported_export",
		`{"containers":[{"container":"other"}]}`:          "unsupported_export",
	} {
		var buf bytes.Buffer
		buf.Write(binary.BigEndian.AppendUint32(nil, uint32(len(doc))))
		w := zlib.NewWriter(&buf)
		if _, err := w.Write([]byte(doc)); err != nil {
			t.Fatal(err)
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		for _, enc := range []*base64.Encoding{base64.URLEncoding, base64.RawURLEncoding} {
			link := "vpn://" + enc.EncodeToString(buf.Bytes())
			p, code := setupSource(context.Background(), setupInput{Link: link})
			if code != want || p.URL != "" || (want == "amnezia_api" && len(p.Result.Links) != 0) {
				t.Fatalf("got %q, want %q and no subscription URL", code, want)
			}
		}
	}
}

func TestSetupSystem(t *testing.T) {
	for _, tc := range []struct {
		name                              string
		missing                           []string
		tables, loaded, loadable, builtin bool
		want                              []string
	}{
		{"Beam WRT without socket", nil, true, true, false, false, nil},
		{"loadable", nil, true, false, true, false, nil},
		{"built in", []string{"modprobe"}, true, false, false, true, nil},
		{"no TPROXY", nil, true, false, false, false, []string{"nft_tproxy"}},
		{"no tables", nil, false, false, false, false, []string{"nft_tables"}},
		{"missing commands", []string{"ip", "crontab", "nft"}, false, false, false, false, []string{"missing_ip", "missing_crontab", "missing_nft"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := checkSetupSystem(func(path string) bool { return !slices.Contains(tc.missing, path) }, func(mod string) bool {
				if mod != "nft_tproxy" || !tc.tables {
					t.Fatalf("unexpected check %s", mod)
				}
				return tc.loaded
			}, func(name string, args ...string) bool {
				switch {
				case name == "nft" && slices.Equal(args, []string{"list", "tables"}) && !slices.Contains(tc.missing, "nft"):
					return tc.tables
				case !tc.loaded && name == "modprobe" && !slices.Contains(tc.missing, name) && slices.Equal(args, []string{"nft_tproxy"}):
					return tc.loadable
				case !tc.loaded && !tc.loadable && name == "nft" && len(args) == 2 && args[0] == "-c" && strings.Contains(args[1], "tcp tproxy") && strings.Contains(args[1], "udp tproxy"):
					return tc.builtin
				default:
					t.Fatalf("unexpected command %s %v", name, args)
					return false
				}
			})
			if !slices.Equal(got, tc.want) {
				t.Fatalf("got %v want %v", got, tc.want)
			}
		})
	}
}

func TestSetupHTTPResponseCodes(t *testing.T) {
	for status, want := range map[int]string{401: "denied", 403: "denied", 404: "not_found", 410: "not_found", 429: "rate_limit", 503: "provider", 200: "empty"} {
		t.Run(want, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(status)
				fmt.Fprint(w, "private 403 token")
			}))
			defer srv.Close()
			_, code := setupSource(context.Background(), setupInput{Link: srv.URL + "/401-private"})
			if code != want {
				t.Errorf("HTTP %d got %q want %q", status, code, want)
			}
		})
	}
}

func TestSetupProbeCodes(t *testing.T) {
	for err, want := range map[error]string{
		fmt.Errorf("dial: %w", syscall.ECONNREFUSED): "refused",
		&net.DNSError{Name: "private"}:               "lookup",
		context.DeadlineExceeded:                     "probe_timeout",
		errors.New("TLS: secret"):                    "probe_tls",
		errors.New("HTTP status 503"):                "probe_http",
		errors.New("unrecognized secret"):            "offline",
	} {
		if got := setupProbeError(err); got != want {
			t.Errorf("got %s want %s", got, want)
		}
	}
	for _, link := range []string{"VPN://Private", "vpn://Private", "amneziawg://Private", "awg2://bad"} {
		if _, code := setupSource(context.Background(), setupInput{Link: link}); code != "amnezia" {
			t.Errorf("got %q", code)
		}
	}
}

func TestSetupStartupIssue(t *testing.T) {
	for log, want := range map[string]string{
		"section glob peer glob-1: create amneziawg: device type not supported": "awg_interface",
		"awg setconf: need amneziawg-tools and kmod-amneziawg 3.1+: private":    "awg_version",
		"awg setconf: private": "awg_config",
		"address add: invalid": "awg_address",
		"unrelated output":     "",
	} {
		if got := setupStartupIssue(log); got != want {
			t.Errorf("got %q want %q", got, want)
		}
	}
}
