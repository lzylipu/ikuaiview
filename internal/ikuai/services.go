package ikuai

import (
	"strings"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// applyNetworkServices attaches the DHCP pools and DNAT (端口映射) rules to the
// snapshot. Both are configuration rather than counters, so they are cached for
// networkServicesTTL and the last known value is reused when an API call fails.
func (b *Backend) applyNetworkServices(snapshot *domain.Snapshot) {
	b.metaMu.Lock()
	defer b.metaMu.Unlock()

	if b.metaAt.IsZero() || time.Since(b.metaAt) > networkServicesTTL {
		dhcp, dhcpErr := b.fetchDHCP()
		forwards, dnatErr := b.fetchPortForwards()
		if dhcpErr == nil && dnatErr == nil {
			b.dhcp = dhcp
			b.forwards = forwards
			b.metaAt = time.Now()
		} else if b.metaAt.IsZero() {
			// 第一次就失败：记录时间避免每轮都狂打接口，60 秒后再试。
			b.metaAt = time.Now()
		}
	}
	snapshot.DHCP = append([]domain.DHCPServer(nil), b.dhcp...)
	snapshot.PortForwards = append([]domain.PortForwardRule(nil), b.forwards...)
}

func (b *Backend) fetchDHCP() ([]domain.DHCPServer, error) {
	raw, err := b.client.Call("dhcp_server", map[string]any{"TYPE": "total,data", "limit": "0,200"})
	if err != nil {
		return nil, err
	}
	return parseDHCP(raw), nil
}

func (b *Backend) fetchPortForwards() ([]domain.PortForwardRule, error) {
	raw, err := b.client.Call("dnat", map[string]any{"TYPE": "total,data", "limit": "0,200"})
	if err != nil {
		return nil, err
	}
	return parsePortForwards(raw), nil
}

func parseDHCP(raw any) []domain.DHCPServer {
	rows := resultsData(raw)
	servers := make([]domain.DHCPServer, 0, len(rows))
	for _, item := range rows {
		row := object(item)
		pool := stringField(row, "addr_pool", "pool", "addrpool")
		if pool == "" {
			continue
		}
		servers = append(servers, domain.DHCPServer{
			Interface: stringField(row, "interface", "ifname"),
			Pool:      pool,
			Available: intField(row, "available", "avail", "free"),
			Lease:     intField(row, "lease", "lease_time"),
			Enabled:   strings.EqualFold(stringField(row, "enabled", "status"), "yes") || intField(row, "enabled") == 1,
			Gateway:   stringField(row, "gateway"),
		})
	}
	return servers
}

func parsePortForwards(raw any) []domain.PortForwardRule {
	rows := resultsData(raw)
	rules := make([]domain.PortForwardRule, 0, len(rows))
	for index, item := range rows {
		row := object(item)
		rule := domain.PortForwardRule{
			ID:        intField(row, "id"),
			Name:      stringField(row, "tagname", "name", "comment"),
			LANAddr:   stringField(row, "lan_addr", "lan_ip"),
			LANPort:   stringField(row, "lan_port"),
			WANPort:   stringField(row, "wan_port"),
			Proto:     strings.ToLower(stringField(row, "protocol", "proto")),
			Interface: stringField(row, "interface"),
			Enabled:   strings.EqualFold(stringField(row, "enabled", "status"), "yes") || intField(row, "enabled") == 1,
			Comment:   stringField(row, "comment"),
		}
		if rule.ID == 0 {
			rule.ID = index + 1
		}
		if rule.Name == "" {
			rule.Name = rule.LANAddr
		}
		if rule.Proto == "" {
			rule.Proto = "tcp"
		}
		rules = append(rules, rule)
	}
	return rules
}

// resultsData unwraps iKuai's {results:{data:[...]}} envelope, with fallbacks
// for the shapes returned by different firmware builds.
func resultsData(raw any) []any {
	root := object(raw)
	results := object(root["results"])
	if len(results) == 0 {
		results = root
	}
	rows := slice(results["data"])
	if len(rows) == 0 {
		rows = slice(root["data"])
	}
	return rows
}
