package ikuai

import (
	"strings"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// FetchDeviceIdentities 汇总爱快里两份按 IP 索引的表：
//
//	dhcp_lease / dhcp_static  静态绑定和已登记的租约，termname 是用户起的中文名
//	arp                       LAN 侧的 ARP 表，MAC 是真实链路地址
//
// 为什么非要这份缓存：主路由看到的终端的 MAC 常常是旁路由 / PVE 网桥的 MAC
// （多台设备共用 bc:24:11:00:00:01），名字也被统一成 openwrt-lan；DHCP 租约和 ARP
// 是按 IP 一对一的，不会串。两份都按 IP 合并，MAC 以 ARP 为准、名字以租约为准。
func (b *Backend) FetchDeviceIdentities() ([]domain.DeviceIdentity, error) {
	merged := make(map[string]domain.DeviceIdentity)
	var lastErr error

	// 名字优先取租约表（用户自己起的 termname）。
	for _, function := range []string{"dhcp_lease", "dhcp_static"} {
		raw, err := b.client.Call(function, map[string]any{
			"TYPE": "total,data", "limit": "0,500",
		})
		if err != nil {
			lastErr = err
			continue
		}
		rows := parseIdentityRows(raw)
		if len(rows) == 0 {
			continue
		}
		for _, row := range rows {
			entry := merged[row.IP]
			entry.IP = row.IP
			entry.MAC = row.MAC
			entry.Name = row.Name
			entry.Hostname = row.Hostname
			merged[row.IP] = entry
		}
		break
	}

	// ARP 表补真实 MAC（以及租约里没有名字的终端名）。
	if raw, err := b.client.Call("arp", map[string]any{
		"TYPE": "total,data", "limit": "0,500",
	}); err != nil {
		lastErr = err
	} else {
		for _, row := range parseIdentityRows(raw) {
			entry := merged[row.IP]
			entry.IP = row.IP
			if row.MAC != "" {
				entry.MAC = row.MAC
			}
			if entry.Name == "" {
				entry.Name = row.Name
			}
			if entry.Hostname == "" {
				entry.Hostname = row.Hostname
			}
			merged[row.IP] = entry
		}
	}

	if len(merged) == 0 {
		return nil, lastErr
	}
	out := make([]domain.DeviceIdentity, 0, len(merged))
	for _, item := range merged {
		if item.Name == "" && item.MAC == "" {
			continue
		}
		out = append(out, item)
	}
	return out, nil
}

// parseIdentityRows turns a dhcp_lease / dhcp_static / arp payload into rows.
// 没有 IP 的行直接跳过；名字为空的行照样保留，因为 MAC 仍然有纠正价值。
func parseIdentityRows(raw any) []domain.DeviceIdentity {
	root := object(raw)
	results := object(root["results"])
	if len(results) == 0 {
		results = root
	}
	rows := slice(results["data"])
	if rows == nil {
		rows = slice(root["data"])
	}
	out := make([]domain.DeviceIdentity, 0, len(rows))
	seen := make(map[string]struct{}, len(rows))
	for _, entry := range rows {
		row := object(entry)
		ip := strings.TrimSpace(stringField(row, "ip_addr", "ip"))
		if ip == "" {
			continue
		}
		if _, dup := seen[ip]; dup {
			continue
		}
		name := stringField(row, "termname", "comment")
		hostname := stringField(row, "hostname")
		if name == "" {
			name = hostname
		}
		seen[ip] = struct{}{}
		out = append(out, domain.DeviceIdentity{
			IP:       ip,
			MAC:      strings.ToLower(stringField(row, "mac")),
			Name:     name,
			Hostname: hostname,
		})
	}
	return out
}

// ApplyDeviceIdentities overwrites the name and MAC of every device whose IP
// appears in the DHCP lease table. IP 是唯一可靠的关联键：主路由看到的 MAC
// 常常是旁路由网桥的 MAC，多条终端共用同一个，名字也会被统一成 openwrt-lan。
func ApplyDeviceIdentities(snapshot *domain.Snapshot, identities []domain.DeviceIdentity) {
	if len(identities) == 0 {
		return
	}
	byIP := make(map[string]domain.DeviceIdentity, len(identities))
	for _, item := range identities {
		if item.IP != "" {
			byIP[item.IP] = item
		}
	}
	for index := range snapshot.Devices {
		item := &snapshot.Devices[index]
		identity, found := byIP[item.IP]
		if !found {
			continue
		}
		if identity.Name != "" {
			item.Name = identity.Name
		}
		if identity.MAC != "" {
			item.MAC = identity.MAC
		}
	}
}
