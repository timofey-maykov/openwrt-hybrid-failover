package ipc

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/engine/router"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/paths"
)

type query struct {
	Domain string
	Watch  bool
	Source string
}

var label = regexp.MustCompile("^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$")

func ValidHost(host string) bool {
	if len(host) > 253 || net.ParseIP(host) != nil {
		return false
	}
	for _, s := range strings.Split(host, ".") {
		if !label.MatchString(s) {
			return false
		}
	}
	return true
}

func socket() string { return filepath.Join(filepath.Dir(paths.EngineRuntimeFile), "route-info.sock") }

// Local read-only RPC. Keep the domain and counters out of the snapshot,
// status logs and persistent storage.
func ServeExplain(ctx context.Context, explain func(string, bool, string) router.Explanation) error {
	path := socket()
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		return err
	}
	if st, err := os.Lstat(path); err == nil && st.Mode()&os.ModeSocket != 0 {
		if c, e := net.DialTimeout("unix", path, time.Second); e == nil {
			c.Close()
			return fmt.Errorf("already running")
		}
		if err = os.Remove(path); err != nil {
			return err
		}
	}
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	if err = os.Chmod(path, 0600); err != nil {
		l.Close()
		return err
	}
	context.AfterFunc(ctx, func() { l.Close() })
	go func() {
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			c.SetDeadline(time.Now().Add(time.Second))
			var q query
			if json.NewDecoder(io.LimitReader(c, 1024)).Decode(&q) == nil && ValidHost(q.Domain) && validSource(q.Source) {
				_ = json.NewEncoder(c).Encode(explain(q.Domain, q.Watch, q.Source))
			}
			c.Close()
		}
	}()
	return nil
}

func validSource(s string) bool {
	ip, err := netip.ParseAddr(s)
	return s == "" || (err == nil && ip.Is4())
}

func Explain(domain string, watch bool, source string) (out router.Explanation, err error) {
	domain = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(domain), "."))
	if !ValidHost(domain) || !validSource(source) {
		return out, fmt.Errorf("invalid domain")
	}
	c, err := net.DialTimeout("unix", socket(), time.Second)
	if err != nil {
		return out, err
	}
	defer c.Close()
	c.SetDeadline(time.Now().Add(2 * time.Second))
	if err = json.NewEncoder(c).Encode(query{domain, watch, source}); err != nil {
		return out, err
	}
	err = json.NewDecoder(c).Decode(&out)
	return out, err
}
