package domain

import "time"

type CollectionState struct {
	Source    string   `json:"source"`
	Stale     bool     `json:"stale"`
	LastError *string  `json:"last_error"`
	Sources   []string `json:"sources,omitempty"`
}

type SystemSnapshot struct {
	Model          string  `json:"model"`
	Version        string  `json:"version"`
	VersionFull    string  `json:"version_full"`
	Uptime         string  `json:"uptime"`
	UptimeSeconds  int64   `json:"uptime_seconds"`
	CPULoad        float64 `json:"cpu_load"`
	FreeMemory     uint64  `json:"free_memory"`
	TotalMemory    uint64  `json:"total_memory"`
	TotalHDD       uint64  `json:"total_hdd"`
	FreeHDD        uint64  `json:"free_hdd"`
	Architecture   string  `json:"architecture"`
	BoardName      string  `json:"board_name"`
	MemoryUsed     uint64  `json:"memory_used,omitempty"`
	MemoryTotalRaw uint64  `json:"memory_total_bytes,omitempty"`
	MemoryFreeRaw  uint64  `json:"memory_free_bytes,omitempty"`
}

type InterfaceSnapshot struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Type     string   `json:"type"`
	IP       string   `json:"ip"`
	Gateway  string   `json:"gateway,omitempty"`
	DNS      []string `json:"dns,omitempty"`
	ISP      string   `json:"isp,omitempty"`
	Internet string   `json:"internet,omitempty"`
	Running  bool     `json:"running"`
	RxBps    uint64   `json:"rx_bps"`
	TxBps    uint64   `json:"tx_bps"`
	RxBytes  uint64   `json:"rx_bytes"`
	TxBytes  uint64   `json:"tx_bytes"`
	IsWAN    bool     `json:"is_wan"`
	WANName  string   `json:"wan_name,omitempty"`
	// DialSeconds is the PPPoE session uptime reported by iKuai.
	DialSeconds int64 `json:"dial_seconds,omitempty"`
	// DialTime is the formatted PPPoE connect time.
	DialTime string `json:"dial_time,omitempty"`
	// LineStatus / LineMessage describe the WAN health check result.
	LineStatus  string `json:"line_status,omitempty"`
	LineMessage string `json:"line_message,omitempty"`
}

// UsageSnapshot carries ISP-level traffic accounting that the frontend displays.
//
// 口径约定（用户要求，2026-12）：
//   - MonthDownload / MonthUpload：本月 1 号 00:00 起累计的上传 / 下载，
//     由爱快日统计（已过完的天）+ 今天整点桶相加，并落库持久化。
//   - MonthTotal：爱快 wan_stat.total，单值、同样从月初零点起算，
//     是「本月用量」卡片的权威来源。
//   - TotalDownload / TotalUpload：wan_traffic_total，只有最近 24 小时，
//     仅作兜底参考，不再用于界面上的「本月」口径。
type UsageSnapshot struct {
	ISP                 string       `json:"isp"`
	TotalDownload       uint64       `json:"total_download_bytes"`
	TotalUpload         uint64       `json:"total_upload_bytes"`
	MonthDownload       uint64       `json:"month_download_bytes"`
	MonthUpload         uint64       `json:"month_upload_bytes"`
	MonthTotal          uint64       `json:"month_total_bytes"`
	MonthCoveredSeconds int64        `json:"month_covered_seconds"`
	MonthDays           int          `json:"month_days"`
	Daily               []DailyUsage `json:"daily,omitempty"`
}

// DailyUsage 是爱快 iface_stat_data 里的一行：某接口某一天的流量合计。
// 它按自然日归档、跨 PPPoE 重拨不变，正好用来算「本月累计」。
type DailyUsage struct {
	Day       string `json:"day"`
	Interface string `json:"interface"`
	Download  uint64 `json:"download_bytes"`
	Upload    uint64 `json:"upload_bytes"`
}

type DeviceSnapshot struct {
	IP          string `json:"ip"`
	MAC         string `json:"mac"`
	Name        string `json:"name"`
	DeviceType  string `json:"device_type"`
	RxBps       uint64 `json:"rx_bps"`
	TxBps       uint64 `json:"tx_bps"`
	RxBytes     uint64 `json:"rx_bytes"`
	TxBytes     uint64 `json:"tx_bytes"`
	Connections int    `json:"connections"`
	Online      bool   `json:"online"`
	// ConnectedSeconds is how long the terminal has been online in this session.
	ConnectedSeconds int64  `json:"connected_seconds,omitempty"`
	Interface        string `json:"interface,omitempty"`
	DHCPStatus       string `json:"dhcp_status,omitempty"`
	ARPSstatus       string `json:"arp_status,omitempty"`
}

type DeviceIdentity struct {
	IP       string `json:"ip"`
	MAC      string `json:"mac"`
	Name     string `json:"name"`
	Hostname string `json:"hostname,omitempty"`
}

type ConnectionSnapshot struct {
	TCP  int `json:"tcp"`
	UDP  int `json:"udp"`
	ICMP int `json:"icmp"`
}

// DHCPServer is one LAN DHCP pool reported by iKuai's dhcp_server API.
type DHCPServer struct {
	Interface string `json:"interface"`
	Pool      string `json:"pool"`
	Available int    `json:"available"`
	Lease     int    `json:"lease_minutes"`
	Enabled   bool   `json:"enabled"`
	Gateway   string `json:"gateway"`
}

// PortForwardRule is one DNAT (端口映射) rule from iKuai.
type PortForwardRule struct {
	ID        int    `json:"id"`
	Name      string `json:"name"`
	LANAddr   string `json:"lan_addr"`
	LANPort   string `json:"lan_port"`
	WANPort   string `json:"wan_port"`
	Proto     string `json:"proto"`
	Interface string `json:"interface"`
	Enabled   bool   `json:"enabled"`
	Comment   string `json:"comment"`
}

// LatencyProbe is a TCP connect latency measurement towards a target.
type LatencyProbe struct {
	Target    string   `json:"target"`
	Host      string   `json:"host"`
	LatencyMS *float64 `json:"latency_ms"`
	Status    string   `json:"status"`
	Category  string   `json:"category"`
}

type Snapshot struct {
	CollectedAt  time.Time           `json:"collected_at"`
	System       SystemSnapshot      `json:"system"`
	Interfaces   []InterfaceSnapshot `json:"interfaces"`
	Devices      []DeviceSnapshot    `json:"devices"`
	Connections  ConnectionSnapshot  `json:"connections"`
	Probes       []LatencyProbe      `json:"probes"`
	Usage        UsageSnapshot       `json:"usage"`
	DHCP         []DHCPServer        `json:"dhcp,omitempty"`
	PortForwards []PortForwardRule   `json:"port_forwards,omitempty"`
	Collection   CollectionState     `json:"collection"`
}

type TrafficPoint struct {
	TimestampMS            int64  `json:"timestamp_ms"`
	DownloadBps            uint64 `json:"download_bps"`
	UploadBps              uint64 `json:"upload_bps"`
	WanName                string `json:"wan_name,omitempty"`
	StartedAtMS            int64  `json:"started_at_ms"`
	EndedAtMS              int64  `json:"ended_at_ms"`
	DurationMS             int64  `json:"duration_ms"`
	DownloadBytes          string `json:"download_bytes"`
	UploadBytes            string `json:"upload_bytes"`
	ExactDownloadBytes     string `json:"exact_download_bytes"`
	ExactUploadBytes       string `json:"exact_upload_bytes"`
	EstimatedDownloadBytes string `json:"estimated_download_bytes"`
	EstimatedUploadBytes   string `json:"estimated_upload_bytes"`
	SampleCount            int    `json:"sample_count"`
	ExactDurationMS        int64  `json:"exact_duration_ms"`
	EstimatedDurationMS    int64  `json:"estimated_duration_ms"`
	Estimated              bool   `json:"estimated"`
	Complete               bool   `json:"complete"`
}
