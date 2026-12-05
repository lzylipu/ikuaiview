package ikuai

import (
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

type Backend struct {
	client *Client

	// DHCP / DNAT 是配置类数据，变化很少，按 TTL 缓存，避免每次轮询都多打两个 API。
	metaMu   sync.Mutex
	metaAt   time.Time
	dhcp     []domain.DHCPServer
	forwards []domain.PortForwardRule
}

func NewBackend(client *Client) *Backend { return &Backend{client: client} }

const networkServicesTTL = 60 * time.Second

func (b *Backend) Collect() (domain.Snapshot, error) {
	snapshot := domain.Snapshot{
		CollectedAt: time.Now(),
		Interfaces:  []domain.InterfaceSnapshot{},
		Devices:     []domain.DeviceSnapshot{},
		Collection:  domain.CollectionState{Source: "ikuai_api"},
	}
	var firstError error
	recordError := func(err error) {
		if err != nil && firstError == nil {
			firstError = err
		}
	}

	if raw, err := b.client.Call("sysstat", map[string]any{"TYPE": "verinfo,cpu,memory,disk,stream,uptime"}); err != nil {
		recordError(err)
	} else {
		applySystemStat(&snapshot, raw)
	}
	// iface_stat_data 只能整体请求（爱快不支持按接口过滤），行数给足才能覆盖
	// 整月；解析时只保留 primary WAN 一个接口、最多 40 天。
	if raw, err := b.client.Call("monitor_iface", map[string]any{"TYPE": "all", "limit": wanDailyLimit}); err != nil {
		recordError(err)
	} else {
		applyInterfaces(&snapshot, raw)
		// 依赖上一步识别出的 WAN 接口名，所以必须放在 applyInterfaces 之后。
		applyIfaceStatData(&snapshot, raw)
	}
	if raw, err := b.client.Call("homepage", map[string]any{"TYPE": "all"}); err != nil {
		recordError(err)
	} else {
		applyHomepage(&snapshot, raw)
	}
	if raw, err := b.client.Call("monitor_lanip", nil); err != nil {
		recordError(err)
	} else {
		applyDevices(&snapshot, raw)
	}
	// iKuai 的 homepage/monitor_lanip 会重复列出同一台终端（同一 IP 多行），
	// 这里按 IP 合并成一行，保留累计流量最大的那条并补全名称/MAC。
	snapshot.Devices = dedupeDevices(snapshot.Devices)
	b.applyNetworkServices(&snapshot)
	if firstError != nil {
		snapshot.Collection.Stale = true
		message := firstError.Error()
		snapshot.Collection.LastError = &message
		return snapshot, firstError
	}
	return snapshot, nil
}

// CollectLive 只刷新每秒都会变的实时量：CPU / 内存 / 各接口瞬时速率。
//
// 只打两个轻量接口（sysstat 的 cpu,memory 和 monitor_iface 的 iface_stream），
// 不碰设备列表、不做首页统计、不写库，所以可以 1 秒跑一次；完整采集仍然按
// 配置的轮询间隔（默认 10 秒）走 Collect()，历史曲线也只按那个间隔落盘。
func (b *Backend) CollectLive() (domain.Snapshot, error) {
	snapshot := domain.Snapshot{CollectedAt: time.Now(), Interfaces: []domain.InterfaceSnapshot{}}
	var firstError error
	if raw, err := b.client.Call("sysstat", map[string]any{"TYPE": "cpu,memory"}); err != nil {
		firstError = err
	} else {
		root := object(raw)
		results := object(root["results"])
		if len(results) == 0 {
			results = root
		}
		if value := results["cpu"]; value != nil {
			snapshot.System.CPULoad = cpuRatio(value)
		}
		if value := object(results["memory"]); len(value) > 0 {
			applyMemory(&snapshot.System, value)
		}
	}
	if raw, err := b.client.Call("monitor_iface", map[string]any{"TYPE": "iface_stream"}); err != nil {
		if firstError == nil {
			firstError = err
		}
	} else {
		// 复用完整采集的解析逻辑，单位同样是字节/秒 ×8 → 内部 bit/s。
		applyInterfaces(&snapshot, raw)
	}
	return snapshot, firstError
}

func applySystemStat(snapshot *domain.Snapshot, raw any) {
	root := object(raw)
	results := object(root["results"])
	if len(results) == 0 {
		results = root
	}
	if value := object(results["verinfo"]); len(value) > 0 {
		snapshot.System.Version = stringField(value, "version", "verstring")
		// 完整版本串（如 "4.0.318 x64 Build202611301430"），桌面端显示这个，
		// 移动端由前端截成 "4.0.318"。
		snapshot.System.VersionFull = stringField(value, "verstring")
		if snapshot.System.VersionFull == "" {
			snapshot.System.VersionFull = snapshot.System.Version
		}
		snapshot.System.Architecture = stringField(value, "arch", "architecture")
		snapshot.System.BoardName = stringField(value, "model", "board_name")
	}
	if value := results["cpu"]; value != nil {
		snapshot.System.CPULoad = cpuRatio(value)
	}
	if value := object(results["memory"]); len(value) > 0 {
		applyMemory(&snapshot.System, value)
	}
	if value := object(results["disk"]); len(value) > 0 {
		// iKuai reports disk sizes in KiB for the selected partition.
		if total := ParseMemoryBytes(firstValueOrNil(value, "total_size", "total")); total != nil {
			snapshot.System.TotalHDD = *total
		}
		free := ParseMemoryBytes(firstValueOrNil(value, "available_size", "free_size", "available"))
		if free == nil {
			total := firstValueOrNil(value, "total_size", "total")
			used := firstValueOrNil(value, "used_size", "used")
			if totalBytes, usedBytes := ParseMemoryBytes(total), ParseMemoryBytes(used); totalBytes != nil && usedBytes != nil && *totalBytes >= *usedBytes {
				freeBytes := *totalBytes - *usedBytes
				free = &freeBytes
			}
		}
		if free != nil {
			snapshot.System.FreeHDD = *free
		}
	}
	if value := object(results["stream"]); len(value) > 0 {
		snapshot.Connections.TCP = intField(value, "tcp_connect_num", "tcp")
		snapshot.Connections.UDP = intField(value, "udp_connect_num", "udp")
		snapshot.Connections.ICMP = intField(value, "icmp_connect_num", "icmp")
	}
	if value, ok := firstValue(results, "uptime", "sys_uptime"); ok && value != nil {
		snapshot.System.UptimeSeconds = int64Field(results, "uptime", "sys_uptime")
	}
}

func applyMemory(system *domain.SystemSnapshot, memory map[string]any) {
	totalValue, _ := firstValue(memory, "total", "Total", "mem_total", "total_bytes")
	freeValue, _ := firstValue(memory, "available", "Available", "free", "Free", "mem_free", "free_bytes")
	usedValue, _ := firstValue(memory, "used", "Used", "mem_used", "usage")
	total := ParseMemoryBytes(totalValue)
	free := ParseMemoryBytes(freeValue)
	if usedRatio := ParseRatio(usedValue); usedRatio != nil && total != nil {
		used := uint64(float64(*total) * *usedRatio)
		system.MemoryUsed = used
		system.MemoryTotalRaw = *total
		if free != nil {
			system.MemoryFreeRaw = *free
			system.FreeMemory = *free
		}
		system.TotalMemory = *total
		return
	}
	used := ParseMemoryBytes(usedValue)
	if total != nil {
		system.TotalMemory = *total
		system.MemoryTotalRaw = *total
	}
	if free != nil {
		system.FreeMemory = *free
		system.MemoryFreeRaw = *free
	}
	if used != nil {
		system.MemoryUsed = *used
	} else if total != nil && free != nil && *total >= *free {
		system.MemoryUsed = *total - *free
	}
}

// ParseMemoryBytes handles both unit-suffixed strings and iKuai's plain KiB counters.
func ParseMemoryBytes(value any) *uint64 {
	if value == nil {
		return nil
	}
	if text, ok := value.(string); ok && (strings.ContainsAny(text, "KMGTBkmgtb") && !strings.Contains(text, "%")) {
		return ParseBytes(value)
	}
	parsed, ok := ParseNumber(value)
	if !ok {
		return nil
	}
	if parsed <= 0 {
		return nil
	}
	// Firmware reports memory in KiB (e.g. total 1902812 => ~1.8 GiB).
	if parsed < 1e12 {
		parsed *= 1024
	}
	result := uint64(parsed)
	return &result
}

func applyHomepage(snapshot *domain.Snapshot, raw any) {
	root := object(raw)
	results := object(root["results"])
	if len(results) == 0 {
		results = root
	}

	// wan_stat carries PPPoE detail, ISP name, line check result and dial time.
	if stat := object(results["wan_stat"]); len(stat) > 0 {
		name := stringField(stat, "interface", "parent_interface")
		for index := range snapshot.Interfaces {
			if snapshot.Interfaces[index].Name != name {
				continue
			}
			item := &snapshot.Interfaces[index]
			item.Gateway = stringField(stat, "gateway")
			item.ISP = stringField(stat, "isp")
			item.Internet = stringField(stat, "internet")
			item.LineStatus = stringField(stat, "result")
			item.LineMessage = stringField(stat, "errmsg")
			item.DialSeconds = int64Field(stat, "online_time")
			if connect := int64Field(stat, "connect_time"); connect > 0 {
				item.DialTime = time.Unix(connect, 0).Format("2006-01-02 15:04")
			}
			item.RxBytes = uint64(numberField(stat, "total"))
			dns := make([]string, 0, 2)
			for _, key := range []string{"dns1", "dns2"} {
				if value := strings.TrimSpace(stringField(stat, key)); value != "" {
					dns = append(dns, value)
				}
			}
			item.DNS = dns
			break
		}
	}

	// wan_traffic_total exposes the accumulated ISP traffic counters.
	if total := object(results["wan_traffic_total"]); len(total) > 0 {
		snapshot.Usage.TotalDownload = uint64(numberField(total, "download"))
		snapshot.Usage.TotalUpload = uint64(numberField(total, "upload"))
	}

	// homepage terminal rows carry the display name, device type and session
	// uptime for every online device.
	if terminals := slice(results["terminal"]); len(terminals) > 0 {
		applyTerminals(snapshot, terminals)
	}

	// LAN interface addresses are only exposed by snapshoot_lan.
	for _, item := range slice(results["snapshoot_lan"]) {
		row := object(item)
		name := stringField(row, "interface")
		ip := stringField(row, "ip_addr")
		if name == "" || ip == "" {
			continue
		}
		for index := range snapshot.Interfaces {
			if snapshot.Interfaces[index].Name == name && snapshot.Interfaces[index].IP == "" {
				snapshot.Interfaces[index].IP = ip
			}
		}
	}

	// wan_traffic_history 只覆盖最近 24 小时（每小时一个桶）。它算不出「本月」，
	// 只能代表今天 0 点到现在，所以这里按「今天」切一刀，作为本月的最后一天。
	if history := object(results["wan_traffic_history"]); len(history) > 0 {
		points := slice(history["points"])
		now := time.Now()
		todayStart := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, now.Location()).Unix()
		var todayDown, todayUp uint64
		for _, item := range points {
			row := object(item)
			if int64Field(row, "start_time") < todayStart {
				continue
			}
			todayDown += uint64(numberField(row, "download"))
			todayUp += uint64(numberField(row, "upload"))
		}
		if todayDown > 0 || todayUp > 0 {
			// 今天的日统计还没归档，用整点桶先顶上；明天爱快会给出完整的
			// 日行，落库时取两者较大值，不会重复累加。
			// 注意：wan_traffic_history 是所有 WAN 的合计，只有单 WAN 时才能
			// 直接记到该接口名下；多 WAN 就不写，等爱快次日归档，避免重复累加。
			wanName := ""
			wanCount := 0
			for _, item := range snapshot.Interfaces {
				if !item.IsWAN || item.Name == "" {
					continue
				}
				wanCount++
				if wanCount == 1 {
					wanName = item.Name
				}
			}
			if wanCount == 1 {
				snapshot.Usage.Daily = append(snapshot.Usage.Daily, domain.DailyUsage{
					Day:       now.Format("2006-01-02"),
					Interface: wanName,
					Download:  todayDown,
					Upload:    todayUp,
				})
			}
		}
	}

	if isp := stringField(object(results["wan_stat"]), "isp"); isp != "" {
		snapshot.Usage.ISP = isp
	}

	// wan_stat.total 是爱快首页「本月数据使用情况」用的那个数：月初零点清零，
	// 跨 PPPoE 重拨不变。「本月用量」卡片直接用它，不再拿 24 小时表凑。
	if total := numberField(object(results["wan_stat"]), "total"); total > 0 {
		snapshot.Usage.MonthTotal = uint64(total)
	}
}

// dailyUsageKeepDays 是本地保留的按天流量天数：一个月最多 31 天，留 40 天足够，
// 也方便月初翻页时核对上个月最后几天。
const dailyUsageKeepDays = 40

// wanDailyLimit 是向爱快请求的 iface_stat_data 行数上限。
// 爱快不支持按接口过滤，且返回顺序是从旧到新、所有接口混在一起（6 个网口 ×
// 一个月 ≈ 190 行），给少了就拿不到最近的日期，所以这里给足；真正保留的
// 只有 primary WAN 一个接口、最多 40 天。
const wanDailyLimit = "0,400"

// applyIfaceStatData 把爱快的按天接口统计（monitor_iface 的 iface_stat_data）
// 转成本月的日明细。
//
// 只取 primary WAN（如 wan1）：lan1 里混着内网互访、旁路由等流量，加上会重复
// 计算；eth* 是物理网卡，和 WAN 口是同一份流量。这些行是「每接口每天一条」
// 的独立日增量，跨重拨、跨重启都不清零，所以是算本月累计的正确原料。
func applyIfaceStatData(snapshot *domain.Snapshot, raw any) {
	root := object(raw)
	results := object(root["results"])
	if len(results) == 0 {
		results = root
	}
	rows := slice(results["iface_stat_data"])
	if len(rows) == 0 {
		return
	}
	primary := ""
	for _, item := range snapshot.Interfaces {
		if item.IsWAN && item.Name != "" {
			primary = item.Name
			break
		}
	}
	if primary == "" {
		return
	}
	// 同一接口同一天可能出现重复行，保留较大的那份。
	byKey := make(map[string]domain.DailyUsage, len(rows))
	for _, item := range rows {
		row := object(item)
		if stringField(row, "interface") != primary {
			continue
		}
		ts := int64Field(row, "timestamp")
		if ts <= 0 {
			continue
		}
		entry := domain.DailyUsage{
			Day:       time.Unix(ts, 0).Format("2006-01-02"),
			Interface: primary,
			Download:  uint64(numberField(row, "total_download", "download")),
			Upload:    uint64(numberField(row, "total_upload", "upload")),
		}
		if existing, ok := byKey[entry.Day]; ok {
			if entry.Download+entry.Upload <= existing.Download+existing.Upload {
				continue
			}
		}
		byKey[entry.Day] = entry
	}
	days := make([]string, 0, len(byKey))
	for day := range byKey {
		days = append(days, day)
	}
	// 只保留最近 dailyUsageKeepDays 天，多出来的旧日子直接丢掉。
	sort.Sort(sort.Reverse(sort.StringSlice(days)))
	if len(days) > dailyUsageKeepDays {
		days = days[:dailyUsageKeepDays]
	}
	sort.Strings(days)
	for _, day := range days {
		snapshot.Usage.Daily = append(snapshot.Usage.Daily, byKey[day])
	}
}

func numberField(row map[string]any, keys ...string) float64 {
	value, ok := firstValue(row, keys...)
	if !ok {
		return 0
	}
	parsed, ok := ParseNumber(value)
	if !ok {
		return 0
	}
	return parsed
}

func applyInterfaces(snapshot *domain.Snapshot, raw any) {
	root := object(raw)
	results := object(root["results"])
	if len(results) == 0 {
		results = root
	}
	streams := slice(results["iface_stream"])
	for _, item := range streams {
		row := object(item)
		name := stringField(row, "interface", "name")
		if name == "" {
			continue
		}
		downloadValue, _ := firstValue(row, "download", "down", "rx")
		uploadValue, _ := firstValue(row, "upload", "up", "tx")
		totalDownValue, _ := firstValue(row, "total_download", "total_down", "totaldown", "rx_total")
		totalUpValue, _ := firstValue(row, "total_upload", "total_up", "totalup", "tx_total")
		download, _ := ParseNumber(downloadValue)
		upload, _ := ParseNumber(uploadValue)
		totalDown, _ := ParseNumber(totalDownValue)
		totalUp, _ := ParseNumber(totalUpValue)
		entry := domain.InterfaceSnapshot{
			ID:      name,
			Name:    name,
			Type:    interfaceType(row, name),
			IP:      stringField(row, "ip_addr", "ip"),
			Running: true,
			// iKuai iface_stream download/upload are bytes per second; the frontend expects bit/s.
			RxBps:   uint64(download * 8),
			TxBps:   uint64(upload * 8),
			RxBytes: uint64(totalDown),
			TxBytes: uint64(totalUp),
		}
		if strings.HasPrefix(strings.ToLower(entry.Type), "pppoe") || strings.Contains(strings.ToLower(entry.Name), "wan") {
			entry.IsWAN = true
			entry.WANName = entry.Name
		}
		snapshot.Interfaces = append(snapshot.Interfaces, entry)
	}
}

// interfaceType resolves a human readable interface kind. iKuai's
// iface_stream rows do not carry a type field, so the WAN/LAN naming
// convention and the parent interface metadata are used instead.
func interfaceType(row map[string]any, name string) string {
	if value := stringField(row, "type", "internet", "parent_interface"); value != "" {
		return value
	}
	lower := strings.ToLower(name)
	switch {
	case strings.Contains(lower, "wan"):
		return "pppoe-out"
	case strings.Contains(lower, "lan"):
		return "ether"
	default:
		return "ether"
	}
}

func applyDevices(snapshot *domain.Snapshot, raw any) {
	root := object(raw)
	results := object(root["results"])
	if len(results) == 0 {
		results = root
	}
	rows := slice(results["data"])
	if len(rows) == 0 {
		rows = slice(root["data"])
	}
	seen := make(map[string]bool, len(rows))
	for _, item := range rows {
		row := object(item)
		ip := stringField(row, "ip_addr", "ip")
		if ip == "" || seen[ip] {
			continue
		}
		seen[ip] = true
		downloadValue, _ := firstValue(row, "download", "down", "rx")
		uploadValue, _ := firstValue(row, "upload", "up", "tx")
		totalDownValue, _ := firstValue(row, "total_down", "totaldown", "rx_total")
		totalUpValue, _ := firstValue(row, "total_up", "totalup", "tx_total")
		download, _ := ParseNumber(downloadValue)
		upload, _ := ParseNumber(uploadValue)
		totalDown, _ := ParseNumber(totalDownValue)
		totalUp, _ := ParseNumber(totalUpValue)
		snapshot.Devices = append(snapshot.Devices, domain.DeviceSnapshot{
			IP:          ip,
			MAC:         stringField(row, "mac", "mac_addr"),
			Name:        stringField(row, "termname", "comment", "hostname"),
			DeviceType:  stringField(row, "client_type", "client_vendor"),
			RxBps:       uint64(download * 8),
			TxBps:       uint64(upload * 8),
			RxBytes:     uint64(totalDown),
			TxBytes:     uint64(totalUp),
			Connections: intField(row, "connect_num", "connections"),
			Online:      true,
		})
	}
}

// applyTerminals enriches the device list with iKuai's terminal metadata.
func applyTerminals(snapshot *domain.Snapshot, terminals []any) {
	byMAC := make(map[string]int, len(snapshot.Devices))
	byIP := make(map[string]int, len(snapshot.Devices))
	for index, item := range snapshot.Devices {
		byMAC[strings.ToLower(item.MAC)] = index
		byIP[item.IP] = index
	}
	for _, entry := range terminals {
		row := object(entry)
		mac := strings.ToLower(stringField(row, "mac", "mac_addr"))
		ip := stringField(row, "ip_addr", "ip")
		name := stringField(row, "comment", "termname")
		kind := stringField(row, "devtype", "systype")
		seconds := int64Field(row, "online_time")
		// 先按 IP 匹配：PVE/LXC 上的容器常常共用同一个网桥 MAC，
		// 只按 MAC 匹配会把多台终端的信息串到同一行。
		index, found := byIP[ip]
		if (!found || ip == "") && mac != "" {
			index, found = byMAC[mac]
		}
		if !found {
			if ip == "" {
				continue
			}
			snapshot.Devices = append(snapshot.Devices, domain.DeviceSnapshot{
				IP: ip, MAC: mac, Name: name, DeviceType: kind,
				ConnectedSeconds: seconds, Online: true,
			})
			if _, exists := byMAC[mac]; !exists && mac != "" {
				byMAC[mac] = len(snapshot.Devices) - 1
			}
			byIP[ip] = len(snapshot.Devices) - 1
			continue
		}
		item := &snapshot.Devices[index]
		if name != "" {
			item.Name = name
		}
		if kind != "" {
			item.DeviceType = kind
		}
		if seconds > 0 {
			item.ConnectedSeconds = seconds
		}
	}
}

// dedupeDevices merges repeated rows for the same IP address.
func dedupeDevices(devices []domain.DeviceSnapshot) []domain.DeviceSnapshot {
	if len(devices) < 2 {
		return devices
	}
	index := make(map[string]int, len(devices))
	merged := make([]domain.DeviceSnapshot, 0, len(devices))
	for _, item := range devices {
		key := strings.TrimSpace(item.IP)
		if key == "" {
			key = "mac:" + strings.ToLower(strings.TrimSpace(item.MAC))
		}
		position, found := index[key]
		if !found {
			index[key] = len(merged)
			merged = append(merged, item)
			continue
		}
		current := &merged[position]
		if item.RxBytes+item.TxBytes > current.RxBytes+current.TxBytes {
			keepName, keepMAC := current.Name, current.MAC
			*current = item
			if current.Name == "" {
				current.Name = keepName
			}
			if current.MAC == "" {
				current.MAC = keepMAC
			}
			continue
		}
		if current.Name == "" {
			current.Name = item.Name
		}
		if current.MAC == "" {
			current.MAC = item.MAC
		}
		if current.DeviceType == "" {
			current.DeviceType = item.DeviceType
		}
	}
	return merged
}

func cpuRatio(value any) float64 {
	items := slice(value)
	if items == nil {
		if objectValue := object(value); len(objectValue) > 0 {
			items = make([]any, 0, len(objectValue))
			for _, nested := range objectValue {
				items = append(items, nested)
			}
		}
	}
	if len(items) == 0 {
		return 0
	}
	var total float64
	count := 0
	for _, item := range items {
		if parsed := ParseRatio(item); parsed != nil {
			total += *parsed
			count++
		}
	}
	if count == 0 {
		return 0
	}
	return total / float64(count)
}

func object(value any) map[string]any {
	if typed, ok := value.(map[string]any); ok {
		return typed
	}
	return map[string]any{}
}

func slice(value any) []any {
	if typed, ok := value.([]any); ok {
		return typed
	}
	return nil
}

func stringField(object map[string]any, keys ...string) string {
	value, ok := firstValue(object, keys...)
	if !ok {
		return ""
	}
	return strings.TrimSpace(fmtValue(value))
}

func intField(object map[string]any, keys ...string) int {
	value, ok := firstValue(object, keys...)
	if !ok {
		return 0
	}
	parsed, ok := ParseNumber(value)
	if !ok {
		return 0
	}
	return int(parsed)
}

func int64Field(object map[string]any, keys ...string) int64 {
	value, ok := firstValue(object, keys...)
	if !ok {
		return 0
	}
	parsed, ok := ParseNumber(value)
	if !ok {
		return 0
	}
	return int64(parsed)
}

// SystemIdentity extracts the firmware version and model from a sysstat
// verinfo payload. It accepts both the raw Results object and an envelope.
func SystemIdentity(raw any) (version, model string) {
	root := object(raw)
	results := object(root["results"])
	if len(results) == 0 {
		results = root
	}
	verinfo := object(results["verinfo"])
	return stringField(verinfo, "version", "verstring"), stringField(verinfo, "modelname", "model")
}
