package httpapi

import (
	"encoding/json"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

func writeJSON(w http.ResponseWriter, payload any) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(payload)
}

// writeCORSHeaders 只给 /api/metrics-lite 用：那一个是纯只读指标，允许
// 任意来源的页面直接 fetch。写接口（/api/config、/api/storage/prune 等）
// 一律不加 CORS 头。
func writeCORSHeaders(w http.ResponseWriter) {
	w.Header().Set("Access-Control-Allow-Origin", "*")
	w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
	w.Header().Set("Access-Control-Allow-Headers", "*")
}

func formatTimestamp(value time.Time) string {
	if value.IsZero() {
		return time.Now().UTC().Format("2006-01-02T15:04:05.000Z")
	}
	return value.UTC().Format("2006-01-02T15:04:05.000Z")
}

// formatUptime 与 GitHub 最后一版 gateway.py 的 _fmt_duration_cn 完全一致：
//
//	< 24 小时 → "3小时12分"
//	≥ 24 小时 → "1天5小时"（不带分钟、不带空格）
//
// 不补前导零：1 天就是 1，100 天就是 100，1000 天就是 1000。
func formatUptime(seconds int64) string {
	if seconds <= 0 {
		return "—"
	}
	if seconds < 86400 {
		return strconv.FormatInt(seconds/3600, 10) + "小时" + strconv.FormatInt((seconds%3600)/60, 10) + "分"
	}
	return strconv.FormatInt(seconds/86400, 10) + "天" + strconv.FormatInt((seconds%86400)/3600, 10) + "小时"
}

// systemVersion 返回完整固件版本串（如 "4.0.318 x64 Build202611301430"）；
// 拿不到完整串时退回短版本号。
func systemVersion(system domain.SystemSnapshot) string {
	if system.VersionFull != "" {
		return system.VersionFull
	}
	return system.Version
}

func formatPercent(value float64) string {
	return strconv.FormatFloat(value, 'f', 1, 64) + "%"
}

func round1(value float64) float64 { return math.Round(value*10) / 10 }

func maxInt64(a, b int64) int64 {
	if a > b {
		return a
	}
	return b
}

func minInt64(a, b int64) int64 {
	if a < b {
		return a
	}
	return b
}

func splitCSV(value string) []string {
	parts := strings.Split(value, ",")
	result := make([]string, 0, len(parts))
	for _, part := range parts {
		if trimmed := strings.TrimSpace(part); trimmed != "" {
			result = append(result, trimmed)
		}
	}
	return result
}

func defaultString(value, fallback string) string {
	if strings.TrimSpace(value) == "" {
		return fallback
	}
	return value
}

func firstWAN(items []domain.InterfaceSnapshot) string {
	for _, item := range items {
		if item.IsWAN {
			return item.Name
		}
	}
	return ""
}

func firstWANIP(items []domain.InterfaceSnapshot) string {
	for _, item := range items {
		if item.IsWAN {
			return item.IP
		}
	}
	return ""
}

func firstWANGateway(items []domain.InterfaceSnapshot) string {
	for _, item := range items {
		if item.IsWAN {
			return item.Gateway
		}
	}
	return ""
}
