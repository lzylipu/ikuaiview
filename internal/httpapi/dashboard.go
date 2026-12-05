package httpapi

import (
	"context"
	"net/http"
	"strings"
	"time"

	"github.com/lzylipu/ikuaiview/internal/config"
	"github.com/lzylipu/ikuaiview/internal/domain"
)

const (
	snapshotTrafficWindow = 6 * time.Hour
	snapshotTrafficBucket = 60 * 1000
	stabilityWindow       = 30 * time.Minute
)

// dashboardPayload renders the full snapshot consumed by the dashboard over
// REST (/api/status) and WebSocket (snapshot / update messages).
func (a *API) dashboardPayload(r *http.Request, withHistory bool) map[string]any {
	ctx := r.Context()
	snapshot := a.currentSnapshot()
	overrides, _ := a.store.OverrideMap(ctx)

	wans := make([]any, 0)
	wansISP := make([]any, 0)
	interfaceStatuses := make([]any, 0)
	var primary *domain.InterfaceSnapshot
	for index := range snapshot.Interfaces {
		item := snapshot.Interfaces[index]
		interfaceStatuses = append(interfaceStatuses, map[string]any{
			"name": item.Name, "type": item.Type, "running": item.Running,
			"rx_bps": item.RxBps, "tx_bps": item.TxBps, "is_wan": item.IsWAN, "wan_name": item.WANName,
		})
		if !item.IsWAN {
			continue
		}
		if primary == nil {
			primary = &snapshot.Interfaces[index]
		}
		wans = append(wans, map[string]any{
			"wan_name": item.WANName, "wan_ip": item.IP, "gateway_ip": item.Gateway,
			"online": item.Running, "download_bps": item.RxBps, "upload_bps": item.TxBps,
			"is_primary": len(wans) == 0,
		})
		wansISP = append(wansISP, map[string]any{
			"wan_name": item.WANName, "name": item.ISP, "online": item.Running,
			"download_bps": item.RxBps, "upload_bps": item.TxBps,
		})
	}

	devices := make([]any, 0, len(snapshot.Devices))
	for _, item := range snapshot.Devices {
		override := overrides[item.MAC]
		var customName, customType any
		if override.CustomName != nil {
			customName = *override.CustomName
		}
		if override.CustomType != nil {
			customType = *override.CustomType
		}
		duration := item.ConnectedSeconds
		if duration <= 0 {
			duration = 0
		}
		devices = append(devices, map[string]any{
			"mac": item.MAC, "hostname": item.Name, "ip": item.IP, "device_type": item.DeviceType,
			"signal": nil, "connected_duration": duration, "dhcp_status": defaultString(item.DHCPStatus, "bound"),
			"dhcp_expires": nil, "interface": defaultString(item.Interface, "lan1"),
			"arp_status":  defaultString(item.ARPSstatus, "reachable"),
			"custom_name": customName, "custom_type": customType,
			"download_bps": item.RxBps, "upload_bps": item.TxBps,
			"download_bytes": item.RxBytes, "upload_bytes": item.TxBytes,
			"connection_count": item.Connections,
		})
	}

	// 「本月用量」= 爱快 wan_stat.total（月初零点清零的单值，跨重拨不变）；
	// 拿不到才退回「本月下载 + 本月上传」。
	monthlyUsageGB := float64(snapshot.Usage.MonthTotal) / (1024 * 1024 * 1024)
	if monthlyUsageGB <= 0 {
		monthlyUsageGB = float64(snapshot.Usage.MonthDownload+snapshot.Usage.MonthUpload) / (1024 * 1024 * 1024)
	}
	monthlyCovered := snapshot.Usage.MonthCoveredSeconds
	if monthlyCovered <= 0 {
		// 本月已过的秒数，只用于前端展示「统计了多久」，标签固定是「本月用量」。
		now := time.Now()
		monthStart := time.Date(now.Year(), now.Month(), 1, 0, 0, 0, 0, now.Location())
		monthlyCovered = int64(now.Sub(monthStart).Seconds())
	}

	trafficPoints := a.trafficPoints(ctx, primary, snapshotTrafficWindow, snapshotTrafficBucket)
	wanTrafficPoints := make([]any, 0)
	for index := range snapshot.Interfaces {
		item := snapshot.Interfaces[index]
		if !item.IsWAN {
			continue
		}
		for _, point := range a.trafficPointsFor(ctx, item, snapshotTrafficWindow, snapshotTrafficBucket) {
			wanTrafficPoints = append(wanTrafficPoints, point)
		}
	}

	extra := map[string]any{
		"connections": map[string]any{
			"tcp": snapshot.Connections.TCP, "udp": snapshot.Connections.UDP, "icmp": snapshot.Connections.ICMP,
		},
		"homepage_wan_month_total_bytes": snapshot.Usage.MonthTotal,
	}
	if primary != nil {
		extra["dns"] = primary.DNS
		extra["link_check_status"] = primary.LineStatus
		extra["link_check_errmsg"] = primary.LineMessage
		extra["wan_dial_duration_seconds"] = primary.DialSeconds
		extra["wan_dial_time_str"] = primary.DialTime
		extra["homepage_wan_ip"] = primary.IP
		extra["homepage_wan_isp"] = primary.ISP
	}

	// 网络服务：DHCP 地址池 + 端口映射（前端按 ikuai_extra.dhcp / port_forwards 读）
	extra["dhcp"] = dhcpPayload(snapshot.DHCP)
	extra["dhcp_servers"] = snapshot.DHCP
	extra["port_forwards"] = portForwardPayload(snapshot.PortForwards)
	extra["port_forwards_total"] = len(snapshot.PortForwards)

	probes := make([]any, 0, len(snapshot.Probes))
	for _, probe := range snapshot.Probes {
		probes = append(probes, map[string]any{
			"target": probe.Target, "host": probe.Host, "latency_ms": probe.LatencyMS,
			"status": probe.Status, "category": probe.Category,
		})
	}

	online, onlineRate := a.connectionHealth(ctx, primary)
	wanDown, wanUp := wanRateTotals(snapshot.Interfaces)
	segments := []any{
		map[string]any{"color": "#22c55e", "value": onlineRate, "label": formatPercent(onlineRate)},
		map[string]any{"color": "#f59e0b", "value": 0, "label": nil},
		map[string]any{"color": "#6b7280", "value": 100 - onlineRate, "label": nil},
	}

	payload := map[string]any{
		"system": map[string]any{
			"model": snapshot.System.Model, "version": systemVersion(snapshot.System),
			"version_short": snapshot.System.Version,
			"uptime":        formatUptime(snapshot.System.UptimeSeconds), "uptime_seconds": snapshot.System.UptimeSeconds,
			"cpu_load": snapshot.System.CPULoad * 100, "free_memory": snapshot.System.FreeMemory,
			"total_memory": snapshot.System.TotalMemory, "total_hdd": snapshot.System.TotalHDD,
			"free_hdd": snapshot.System.FreeHDD, "architecture": snapshot.System.Architecture,
			"board_name": snapshot.System.BoardName,
		},
		"gateway": map[string]any{
			"wan_interface": firstWAN(snapshot.Interfaces), "wan_ip": firstWANIP(snapshot.Interfaces),
			"gateway_ip": firstWANGateway(snapshot.Interfaces), "wan_online": online,
			"ip_allocations": len(devices), "wans": wans,
		},
		"interfaces": map[string]any{
			"ethernet_count": len(snapshot.Interfaces), "wifi_count": 0,
			"connected_devices": len(devices), "wifi_online": false,
		},
		"isp": map[string]any{
			"name": snapshot.Usage.ISP, "online": online, "monthly_usage_gb": monthlyUsageGB,
			"monthly_usage_covered_seconds": monthlyCovered,
			// 兼容旧前端字段名：这两个就是「本月累计下载 / 上传」。
			"download_bps": wanDown, "upload_bps": wanUp,
			"connection_count":     snapshot.Connections.TCP + snapshot.Connections.UDP + snapshot.Connections.ICMP,
			"wans":                 wansISP,
			"total_download_bytes": snapshot.Usage.MonthDownload,
			"total_upload_bytes":   snapshot.Usage.MonthUpload,
			"month_total_bytes":    snapshot.Usage.MonthTotal,
			"month_days":           snapshot.Usage.MonthDays,
		},
		"traffic":        map[string]any{"points": trafficPoints},
		"latency_probes": probes,
		"wifi": map[string]any{
			"interface_count": 0, "client_count": len(devices), "packet_loss_pct": 0,
			"retransmit_pct": 0, "devices": devices,
		},
		"stability":          map[string]any{"online_rate": onlineRate, "segments": segments, "window_minutes": int(stabilityWindow.Minutes())},
		"interface_statuses": interfaceStatuses,
		"timestamp":          formatTimestamp(snapshot.CollectedAt),
		"wans":               wans,
		"wans_isp":           wansISP,
		"wan_traffic_points": wanTrafficPoints,
		"ikuai_extra":        extra,
	}
	if !withHistory {
		delete(payload, "wan_traffic_points")
	}
	return payload
}

// wanRateTotals 把所有 WAN 口的瞬时速率加起来。dashboardPayload 的
// isp.download_bps / upload_bps 和 /api/metrics-lite 都走这一个函数，
// 保证两个端点的口径永远一致。
func wanRateTotals(interfaces []domain.InterfaceSnapshot) (downBps, upBps uint64) {
	for _, item := range interfaces {
		if !item.IsWAN {
			continue
		}
		downBps += item.RxBps
		upBps += item.TxBps
	}
	return downBps, upBps
}

func (a *API) trafficPoints(ctx context.Context, iface *domain.InterfaceSnapshot, window time.Duration, bucket int64) []any {
	if iface == nil {
		return []any{}
	}
	return a.trafficPointsFor(ctx, *iface, window, bucket)
}

func (a *API) trafficPointsFor(ctx context.Context, iface domain.InterfaceSnapshot, window time.Duration, bucket int64) []any {
	end := time.Now().UnixMilli()
	start := end - window.Milliseconds()
	points, err := a.store.Traffic(ctx, iface.ID, start, end, bucket)
	if err != nil {
		return []any{}
	}
	result := make([]any, 0, len(points))
	for _, point := range points {
		result = append(result, map[string]any{
			"timestamp":    formatTimestamp(time.UnixMilli(point.TimestampMS)),
			"download_bps": point.DownloadBps,
			"upload_bps":   point.UploadBps,
			"wan_name":     iface.WANName,
		})
	}
	return result
}

// connectionHealth derives the ISP online rate from recorded traffic gaps.
func (a *API) connectionHealth(ctx context.Context, primary *domain.InterfaceSnapshot) (bool, float64) {
	snapshot := a.currentSnapshot()
	online := false
	for _, item := range snapshot.Interfaces {
		if item.IsWAN && item.Running {
			online = true
			break
		}
	}
	if primary == nil {
		return online, 100
	}
	end := time.Now().UnixMilli()
	start := end - stabilityWindow.Milliseconds()
	gaps, err := a.store.Gaps(ctx, primary.ID, start, end)
	if err != nil {
		return online, 100
	}
	var downMS int64
	for _, gap := range gaps {
		from := maxInt64(gap.StartedAtMS, start)
		to := minInt64(gap.EndedAtMS, end)
		if to > from {
			downMS += to - from
		}
	}
	rate := 100.0
	if stabilityWindow.Milliseconds() > 0 {
		rate = 100 * (1 - float64(downMS)/float64(stabilityWindow.Milliseconds()))
	}
	if rate < 0 {
		rate = 0
	}
	if !online {
		rate = 0
	}
	return online, round1(rate)
}

func (a *API) deviceOverride(w http.ResponseWriter, r *http.Request) {
	mac := r.URL.Path[len("/api/devices/"):]
	if r.Method != http.MethodPut {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var body struct {
		CustomName *string `json:"custom_name"`
		CustomType *string `json:"custom_type"`
	}
	if err := decodeJSON(r, &body); err != nil {
		errorEnvelope(w, http.StatusBadRequest, "invalid_override", "设备信息格式错误")
		return
	}
	if err := a.store.SetDeviceOverride(r.Context(), mac, body.CustomName, body.CustomType); err != nil {
		errorEnvelope(w, http.StatusInternalServerError, "override_failed", "保存设备信息失败")
		return
	}
	a.devices(w, r)
}

func (a *API) devices(w http.ResponseWriter, r *http.Request) {
	overrides, err := a.store.DeviceOverrides(r.Context())
	if err != nil {
		errorEnvelope(w, http.StatusInternalServerError, "override_query_failed", "读取设备信息失败")
		return
	}
	writeJSON(w, overrides)
}

// ouiLookup returns an empty vendor for every MAC. The dashboard renders the
// vendor as unknown instead of failing when no local OUI database is bundled.
func (a *API) ouiLookup(w http.ResponseWriter, r *http.Request) {
	macs := r.URL.Query().Get("macs")
	entries := make([]any, 0)
	for _, mac := range splitCSV(macs) {
		entries = append(entries, map[string]any{"mac": mac, "vendor": nil})
	}
	writeJSON(w, map[string]any{"entries": entries})
}

func (a *API) probeTargets(w http.ResponseWriter, r *http.Request) {
	settings := a.currentSettings()
	switch r.Method {
	case http.MethodPut:
		var targets []struct {
			Name      string `json:"name"`
			Host      string `json:"host"`
			Category  string `json:"category"`
			Mode      string `json:"mode"`
			Port      int    `json:"port"`
			ProbeHost string `json:"probe_host"`
		}
		if err := decodeJSON(r, &targets); err != nil {
			errorEnvelope(w, http.StatusBadRequest, "invalid_probes", "探测站点格式错误")
			return
		}
		// 旧版配置页只发 name/host/category，这里按 host 继承已有探测方式，
		// 免得改个名字就把 TLS 探测退回成被代理代答的 TCP 假值。
		known := make(map[string]config.ProbeTarget, len(settings.ProbeTargets))
		for _, existing := range settings.ProbeTargets {
			known[strings.TrimSpace(existing.Host)] = existing
		}
		updated := settings
		updated.ProbeTargets = make([]config.ProbeTarget, 0, len(targets))
		for _, target := range targets {
			host := strings.TrimSpace(target.Host)
			name := strings.TrimSpace(target.Name)
			if host == "" {
				continue
			}
			if name == "" {
				name = host
			}
			category := strings.TrimSpace(target.Category)
			if category == "" {
				category = "cloud"
			}
			entry := config.ProbeTarget{Name: name, Host: host, Category: category}
			if previous, ok := known[host]; ok {
				entry.Mode, entry.Port, entry.ProbeHost = previous.Mode, previous.Port, previous.ProbeHost
			}
			if target.Mode != "" {
				entry.Mode = target.Mode
			}
			if target.Port > 0 {
				entry.Port = target.Port
			}
			if target.ProbeHost != "" {
				entry.ProbeHost = target.ProbeHost
			}
			updated.ProbeTargets = append(updated.ProbeTargets, entry)
		}
		updated.Revision = settings.Revision + 1
		if err := config.SaveSettings(a.settingsPath, updated); err != nil {
			errorEnvelope(w, http.StatusInternalServerError, "probe_save_failed", "保存探测站点失败")
			return
		}
		if a.apply != nil {
			a.apply(updated)
		}
		writeJSON(w, probePayload(updated.ProbeTargets))
	case http.MethodPost:
		// POST /api/probes is not used; point callers at PUT.
		w.WriteHeader(http.StatusMethodNotAllowed)
	default:
		writeJSON(w, probePayload(settings.ProbeTargets))
	}
}

func (a *API) resetProbeTargets(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	settings := a.currentSettings()
	settings.ProbeTargets = config.DefaultProbeTargets()
	settings.Revision++
	if err := config.SaveSettings(a.settingsPath, settings); err != nil {
		errorEnvelope(w, http.StatusInternalServerError, "probe_save_failed", "保存探测站点失败")
		return
	}
	if a.apply != nil {
		a.apply(settings)
	}
	writeJSON(w, probePayload(settings.ProbeTargets))
}

func probePayload(targets []config.ProbeTarget) map[string]any {
	items := make([]any, 0, len(targets))
	for index, target := range targets {
		items = append(items, map[string]any{
			"id": index + 1, "name": target.Name, "host": target.Host,
			"category": target.Category, "sort_order": index,
		})
	}
	return map[string]any{"targets": items}
}

// dhcpPayload picks the primary LAN pool for the network-services card while
// keeping every pool available for the configuration page.
func dhcpPayload(servers []domain.DHCPServer) map[string]any {
	if len(servers) == 0 {
		return map[string]any{"pool": "", "available": 0}
	}
	primary := servers[0]
	for _, server := range servers {
		if server.Enabled && strings.HasPrefix(server.Interface, "lan") {
			primary = server
			break
		}
	}
	return map[string]any{
		"pool": primary.Pool, "available": primary.Available,
		"interface": primary.Interface, "lease_minutes": primary.Lease,
		"gateway": primary.Gateway, "enabled": primary.Enabled,
	}
}

func portForwardPayload(rules []domain.PortForwardRule) []any {
	items := make([]any, 0, len(rules))
	for _, rule := range rules {
		if !rule.Enabled {
			continue
		}
		items = append(items, map[string]any{
			"id": rule.ID, "name": rule.Name, "lan_addr": rule.LANAddr,
			"lan_port": rule.LANPort, "wan_port": rule.WANPort, "proto": rule.Proto,
			"interface": rule.Interface, "comment": rule.Comment,
		})
	}
	return items
}
