package amnezia

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"testing"
)

func TestXrayDialerProxy(t *testing.T) {
	var doc map[string]any
	if err := json.Unmarshal([]byte(`{"outbounds":[
 {"protocol":"vless","tag":"exit","settings":{"vnext":[{"address":"exit.example","port":443,"users":[{"id":"id1","flow":"xtls-rprx-vision"}]}]},"streamSettings":{"security":"reality","network":"tcp","sockopt":{"dialerProxy":"entry"}}},
 {"protocol":"dns","tag":"dns"},
 {"protocol":"vless","tag":"entry","settings":{"vnext":[{"address":"entry.example","port":443,"users":[{"id":"id2"}]}]},"streamSettings":{"network":"xhttp","security":"reality","realitySettings":{"publicKey":"public","fingerprint":"qq"},"xhttpSettings":{"mode":"stream-one","path":"/x?a=b","host":"test.example"}}}
 ]}`), &doc); err != nil {
		t.Fatal(err)
	}
	raw, err := xrayConfigToURI(doc)
	if err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(raw)
	b, err := base64.RawURLEncoding.DecodeString(u.Query().Get("hf_via"))
	if err != nil {
		t.Fatal(err)
	}
	v, err := url.Parse(string(b))
	if err != nil || u.Hostname() != "exit.example" || v.Hostname() != "entry.example" || v.Query().Get("type") != "xhttp" || v.Query().Get("path") != "/x?a=b" || v.Query().Get("fp") != "qq" {
		t.Fatal("lost relay settings")
	}
	list := doc["outbounds"].([]any)
	doc["outbounds"] = list[:2]
	if _, err := xrayConfigToURI(doc); err == nil {
		t.Fatal("missing relay must not fall back to direct")
	}
	doc["outbounds"] = append(list, list[2])
	if _, err := xrayConfigToURI(doc); err == nil {
		t.Fatal("ambiguous relay")
	}
}
