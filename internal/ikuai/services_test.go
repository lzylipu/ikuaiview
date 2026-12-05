package ikuai

import "testing"

func TestParseDHCP(t *testing.T) {
	raw := map[string]any{
		"results": map[string]any{
			"total": 1,
			"data": []any{
				map[string]any{
					"interface": "lan1", "addr_pool": "192.168.1.150-192.168.1.200",
					"available": float64(51), "lease": float64(120),
					"enabled": "yes", "gateway": "192.168.1.1",
				},
			},
		},
	}
	servers := parseDHCP(raw)
	if len(servers) != 1 {
		t.Fatalf("expected 1 dhcp server, got %d", len(servers))
	}
	server := servers[0]
	if server.Pool != "192.168.1.150-192.168.1.200" || server.Available != 51 || !server.Enabled {
		t.Fatalf("unexpected dhcp server: %+v", server)
	}
	if server.Interface != "lan1" || server.Lease != 120 {
		t.Fatalf("interface/lease not parsed: %+v", server)
	}
}

func TestParseDHCPIgnoresPoolsWithoutRange(t *testing.T) {
	raw := map[string]any{"results": map[string]any{"data": []any{map[string]any{"interface": "lan2"}}}}
	if servers := parseDHCP(raw); len(servers) != 0 {
		t.Fatalf("expected no servers, got %+v", servers)
	}
}

func TestParsePortForwards(t *testing.T) {
	raw := map[string]any{
		"results": map[string]any{
			"total": 2,
			"data": []any{
				map[string]any{
					"id": float64(1), "tagname": "Lucky", "lan_addr": "192.168.1.3",
					"lan_port": "99", "wan_port": "99", "protocol": "tcp",
					"interface": "wan1", "enabled": "yes",
				},
				map[string]any{
					"id": float64(2), "tagname": "IPsec-IKE", "lan_addr": "192.168.1.3",
					"lan_port": "500", "wan_port": "500", "protocol": "udp",
					"interface": "wan1", "enabled": "no",
				},
			},
		},
	}
	rules := parsePortForwards(raw)
	if len(rules) != 2 {
		t.Fatalf("expected 2 rules, got %d", len(rules))
	}
	if rules[0].Name != "Lucky" || rules[0].Proto != "tcp" || !rules[0].Enabled {
		t.Fatalf("unexpected first rule: %+v", rules[0])
	}
	if rules[1].Enabled {
		t.Fatalf("rule with enabled=no must be disabled: %+v", rules[1])
	}
	if rules[1].WANPort != "500" || rules[1].LANPort != "500" {
		t.Fatalf("ports not parsed: %+v", rules[1])
	}
}
