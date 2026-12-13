package diag

import (
	"testing"

	"github.com/tmaykov/openwrt-hybrid-failover/internal/channels"
	"github.com/tmaykov/openwrt-hybrid-failover/internal/uci"
)

func TestChannelLabelPrefersChannelNames(t *testing.T) {
	link := "vless://uuid@1.2.3.4:443?security=reality#x"
	pkg, err := uci.Parse("config section 'main'\n\tlist channel_names '" + channels.ID(link) + "=Латвия, Рига'\n")
	if err != nil {
		t.Fatal(err)
	}
	names := channels.Names(pkg.Section("main"))
	if got := linkLabel(names, map[string]string{}, link, "main-1-out"); got != "Латвия, Рига (main-1-out)" {
		t.Fatalf("got %q", got)
	}
	if got := linkLabel(names, map[string]string{}, "vless://other@5.6.7.8:443", "main-2-out"); got != shortProxyLabel("vless://other@5.6.7.8:443")+" (main-2-out)" {
		t.Fatalf("unnamed: %q", got)
	}
}

func TestTransportVariantDisplayNames(t *testing.T) {
	const first = "vless://uuid@192.0.2.1:443?type=tcp#Auto"
	const second = "vless://uuid@192.0.2.1:443?type=ws#Poland"
	for _, label := range []string{"Auto", "Custom"} {
		pkg, err := uci.Parse("config section 'glob'\n list channel_names '" + channels.ID(first) + "=" + label + "'\n list urltest_proxy_links '" + first + "'\n list urltest_proxy_links '" + second + "'\n")
		if err != nil {
			t.Fatal(err)
		}
		got := nativeProxyURLTestChannels("glob", pkg.Section("glob"), "", "", false, nil)
		want := label
		if label == "Auto" {
			want = "Poland"
		}
		if len(got) != 3 || got[1].Display != label+" (glob-1-out)" || got[2].Display != want+" (glob-2-out)" {
			t.Fatalf("channels: %+v", got)
		}
	}
}
