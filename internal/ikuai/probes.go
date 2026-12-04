package ikuai

import (
	"crypto/tls"
	"net"
	"strconv"
	"strings"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// ProbeTarget is one latency probe destination.
//
// Host 只放前端展示用的名字（裸 IP 或域名，不带端口）；端口和探测方式由
// Category 推出来，跟旧版 gateway.py 的 PROBE_TARGETS 语义保持一致。
type ProbeTarget struct {
	Name     string `json:"name"`
	Host     string `json:"host"`
	Category string `json:"category"`
	// Mode 是探测方式：tcp（默认给 dns 类别）或 tls（默认给其它类别）。
	// Port 缺省按类别取 53 / 443；ProbeHost 用于握手点跟展示名不同的情况
	// （youtube.com 裸域不带证书，握手走 www.youtube.com）。三者都只在配置里
	// 使用，不会出现在看板返回的数据里。
	Mode      string `json:"mode,omitempty"`
	Port      int    `json:"port,omitempty"`
	ProbeHost string `json:"probe_host,omitempty"`
}

// DefaultProbeTargets 与旧版一致：国内 DNS 走 TCP 直连，另外三个国际目标
// （Google DNS / GitHub / YouTube）走 TLS 握手计时，必须穿过代理链路才算数。
func DefaultProbeTargets() []ProbeTarget {
	return []ProbeTarget{
		{Name: "阿里 DNS", Host: "223.5.5.5", Category: "dns", Mode: "tcp"},
		{Name: "Google DNS", Host: "8.8.8.8", Category: "dns", Mode: "tls"},
		{Name: "GitHub", Host: "github.com", Category: "repo", Mode: "tls"},
		{Name: "YouTube", Host: "youtube.com", Category: "cdn", Mode: "tls", ProbeHost: "www.youtube.com"},
	}
}

// ProbeLatency measures the default targets with the default thresholds.
func ProbeLatency() []domain.LatencyProbe {
	return ProbeLatencyTargets(DefaultProbeTargets(), 50, 200)
}

// ProbeLatencyTargets measures every configured target.
//
// 计时口径：
//   - 国内 DNS：TCP connect 到 53（被过滤时退回真实 UDP 查询）
//   - 国际目标：TLS 握手完成时刻。透明代理会立刻代答 TCP SYN（量出来 ~1ms 假值），
//     但 TLS 必须穿越完整代理链路跟目标协商成功才结束，延时是真实的。
func ProbeLatencyTargets(targets []ProbeTarget, goodMS, poorMS int) []domain.LatencyProbe {
	if len(targets) == 0 {
		targets = DefaultProbeTargets()
	}
	if poorMS <= goodMS {
		goodMS, poorMS = 50, 200
	}
	probes := make([]domain.LatencyProbe, 0, len(targets))
	for _, target := range targets {
		hostOnly, port := targetAddress(target)
		probe := domain.LatencyProbe{
			Target:   target.Name,
			Host:     hostOnly,
			Status:   "down",
			Category: target.Category,
		}
		if probe.Target == "" {
			probe.Target = hostOnly
		}
		var elapsed float64
		var ok bool
		if probeMode(target) == "tcp" {
			elapsed, ok = probeTCP(net.JoinHostPort(hostOnly, port))
			if !ok && target.Category == "dns" {
				// 部分网络会过滤 TCP/53，退回真实 UDP 查询。
				elapsed, ok = probeDNS(net.JoinHostPort(hostOnly, port))
			}
		} else {
			elapsed, ok = probeTLS(probeHost(target, hostOnly), port)
		}
		if ok {
			probe.LatencyMS = &elapsed
			probe.Status = classifyLatencyWith(elapsed, goodMS, poorMS)
		}
		probes = append(probes, probe)
	}
	return probes
}

// targetAddress strips an optional ":port" from the configured host and applies
// the legacy defaults (DNS 53, everything else 443). The port never reaches the
// dashboard — 前端只显示裸 IP / 域名。
func targetAddress(target ProbeTarget) (string, string) {
	host := strings.TrimSpace(target.Host)
	port := ""
	if parsedHost, parsedPort, err := net.SplitHostPort(host); err == nil {
		host, port = parsedHost, parsedPort
	}
	if port == "" && target.Port > 0 {
		port = strconv.Itoa(target.Port)
	}
	if port == "" {
		// 端口跟着探测方式走：TLS 永远 443；TCP 方式下 DNS 目标用 53。
		if probeMode(target) == "tcp" && target.Category == "dns" {
			port = "53"
		} else {
			port = "443"
		}
	}
	return host, port
}

// probeMode returns tcp or tls. Explicit mode wins; otherwise dns targets are
// measured over TCP and everything else over TLS.
func probeMode(target ProbeTarget) string {
	switch strings.ToLower(strings.TrimSpace(target.Mode)) {
	case "tcp":
		return "tcp"
	case "tls":
		return "tls"
	}
	if target.Category == "dns" {
		return "tcp"
	}
	return "tls"
}

// probeHost maps a display host to the name that actually terminates TLS.
// youtube.com 裸域不带证书，握手点用 www.youtube.com（旧版同样处理）。
func probeHost(target ProbeTarget, host string) string {
	if custom := strings.TrimSpace(target.ProbeHost); custom != "" {
		return custom
	}
	return handshakeHost(host)
}

// handshakeHost maps a display host to the name that actually terminates TLS.
// youtube.com 裸域不带证书，握手点用 www.youtube.com（旧版同样处理）。
func handshakeHost(host string) string {
	if strings.EqualFold(host, "youtube.com") {
		return "www.youtube.com"
	}
	return host
}

// probeTLS times a full TLS handshake. Certificate checks are off so bare IP
// targets (8.8.8.8) still produce a number instead of a verify error.
func probeTLS(host, port string) (float64, bool) {
	dialer := &net.Dialer{Timeout: 5 * time.Second}
	start := time.Now()
	conn, err := tls.DialWithDialer(dialer, "tcp", net.JoinHostPort(host, port), &tls.Config{
		InsecureSkipVerify: true,
		ServerName:         host,
	})
	if err != nil {
		return 0, false
	}
	elapsed := float64(time.Since(start).Microseconds()) / 1000
	_ = conn.Close()
	return elapsed, true
}

// probeDNS sends a minimal A query and measures the round trip.
func probeDNS(host string) (float64, bool) {
	conn, err := net.DialTimeout("udp", host, 3*time.Second)
	if err != nil {
		return 0, false
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	query := buildDNSQuery()
	start := time.Now()
	if _, err := conn.Write(query); err != nil {
		return 0, false
	}
	buf := make([]byte, 512)
	if _, err := conn.Read(buf); err != nil {
		return 0, false
	}
	return float64(time.Since(start).Microseconds()) / 1000, true
}

// buildDNSQuery builds a standard recursive A query for example.com.
func buildDNSQuery() []byte {
	name := []byte{7, 'e', 'x', 'a', 'm', 'p', 'l', 'e', 3, 'c', 'o', 'm', 0}
	message := make([]byte, 12+len(name)+4)
	message[0] = 0x12 // transaction id high byte
	message[1] = 0x34 // transaction id low byte
	message[2] = 0x01 // recursion desired
	message[5] = 0x01 // qdcount = 1
	copy(message[12:], name)
	offset := 12 + len(name)
	message[offset] = 0x00
	message[offset+1] = 0x01 // type A
	message[offset+2] = 0x00
	message[offset+3] = 0x01 // class IN
	return message
}

func probeTCP(address string) (float64, bool) {
	start := time.Now()
	conn, err := net.DialTimeout("tcp", address, 3*time.Second)
	if err != nil {
		return 0, false
	}
	_ = conn.Close()
	return float64(time.Since(start).Microseconds()) / 1000, true
}

func classifyLatency(elapsed float64) string { return classifyLatencyWith(elapsed, 50, 200) }

func classifyLatencyWith(elapsed float64, goodMS, poorMS int) string {
	switch {
	case elapsed < float64(goodMS):
		return "good"
	case elapsed < float64(poorMS):
		return "moderate"
	default:
		return "poor"
	}
}

func formatLatency(value *float64) string {
	if value == nil {
		return "—"
	}
	return strconv.FormatFloat(*value, 'f', 1, 64) + "ms"
}
