package ikuai

import "testing"

func TestDefaultProbeTargetsMatchLegacy(t *testing.T) {
	want := []struct{ name, host, category string }{
		{"阿里 DNS", "223.5.5.5", "dns"},
		{"Google DNS", "8.8.8.8", "dns"},
		{"GitHub", "github.com", "repo"},
		{"YouTube", "youtube.com", "cdn"},
	}
	targets := DefaultProbeTargets()
	if len(targets) != len(want) {
		t.Fatalf("got %d targets, want %d", len(targets), len(want))
	}
	for i, item := range want {
		if targets[i].Name != item.name || targets[i].Host != item.host || targets[i].Category != item.category {
			t.Errorf("target %d = %+v, want %+v", i, targets[i], item)
		}
	}
}

func TestTargetAddress(t *testing.T) {
	cases := []struct {
		in       ProbeTarget
		host     string
		port     string
		wantHost string
		wantPort string
	}{
		{ProbeTarget{Host: "223.5.5.5", Category: "dns"}, "", "", "223.5.5.5", "53"},
		{ProbeTarget{Host: "8.8.8.8", Category: "dns"}, "", "", "8.8.8.8", "53"},
		// 国际 DNS 走 TLS：端口必须是 443，否则会去连 8.8.8.8:53 直接失败。
		{ProbeTarget{Host: "8.8.8.8", Category: "dns", Mode: "tls"}, "", "", "8.8.8.8", "443"},
		{ProbeTarget{Host: "github.com", Category: "repo"}, "", "", "github.com", "443"},
		// 旧配置里带端口的写法仍要能解析，但端口不会下发到前端。
		{ProbeTarget{Host: "1.1.1.1:443", Category: "cloud"}, "", "", "1.1.1.1", "443"},
		{ProbeTarget{Host: "223.5.5.5:5353", Category: "custom"}, "", "", "223.5.5.5", "5353"},
	}
	for _, c := range cases {
		host, port := targetAddress(c.in)
		if host != c.wantHost || port != c.wantPort {
			t.Errorf("targetAddress(%q) = %q,%q want %q,%q", c.in.Host, host, port, c.wantHost, c.wantPort)
		}
	}
}

func TestHandshakeHost(t *testing.T) {
	if got := handshakeHost("youtube.com"); got != "www.youtube.com" {
		t.Errorf("youtube.com -> %q", got)
	}
	if got := handshakeHost("github.com"); got != "github.com" {
		t.Errorf("github.com -> %q", got)
	}
}

func TestProbeLatencyTargetsKeepsDisplayHostPlain(t *testing.T) {
	probes := ProbeLatencyTargets([]ProbeTarget{{Name: "GitHub", Host: "github.com:443", Category: "repo"}}, 50, 200)
	if len(probes) != 1 {
		t.Fatalf("got %d probes", len(probes))
	}
	if probes[0].Host != "github.com" {
		t.Errorf("display host = %q, want bare github.com", probes[0].Host)
	}
}
