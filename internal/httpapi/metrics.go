package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// metricsLiteEndpoint 是给外部页面（OpenWrt LuCI 悬浮条、本地 HTML、其它
// 面板）用的极简只读端点：只有 5 个字段，允许任意来源跨域读取。
//
// 它不触发采集、不查库、不额外调用爱快接口，只把采集器内存里那份最新的
// snapshot 摊平成 5 个数字，因此和 /api/status 的对应字段同源同值。
const metricsLitePath = "/api/metrics-lite"

// metricsLitePayload 的字段顺序就是线上 JSON 的字段顺序，别随手调换。
//
// 速率单位是「字节/秒」，和爱快面板的 KB/s 一一对应（×1024）。注意
// /api/status 里的 download_bps / upload_bps 是「位/秒」，冻结的看板前端
// 自己会 ÷8 再按 1024 进位；对外端点这里直接把 ÷8 做掉，外部脚本拿到的
// 就是能直接当 B/s 用的数，不会比爱快面板大 8 倍。
type metricsLitePayload struct {
	CPU         any    `json:"cpu"`
	Memory      any    `json:"mem"`
	DownloadBps any    `json:"download_bps"`
	UploadBps   any    `json:"upload_bps"`
	Timestamp   string `json:"ts"`
}

func newMetricsLitePayload(snapshot domain.Snapshot) metricsLitePayload {
	payload := metricsLitePayload{Timestamp: formatTimestamp(snapshot.CollectedAt)}
	// CollectedAt 为零说明还没采到过任何数据，此时四个指标都给 null，
	// HTTP 仍然是 200，让调用方自己决定怎么展示。
	if snapshot.CollectedAt.IsZero() {
		return payload
	}
	payload.CPU = formatDecimal(snapshot.System.CPULoad * 100)
	if percent, ok := memoryUsedPercent(snapshot.System); ok {
		payload.Memory = formatDecimal(percent)
	}
	downBits, upBits := wanRateTotals(snapshot.Interfaces)
	payload.DownloadBps = downBits / 8
	payload.UploadBps = upBits / 8
	return payload
}

// memoryUsedPercent 与看板内存卡同口径：(total - free) / total × 100。
// total 为 0（还没采到数据）时返回 ok=false，由调用方输出 null。
func memoryUsedPercent(system domain.SystemSnapshot) (float64, bool) {
	if system.TotalMemory == 0 {
		return 0, false
	}
	free := system.FreeMemory
	if free > system.TotalMemory {
		free = system.TotalMemory
	}
	used := float64(system.TotalMemory-free) / float64(system.TotalMemory) * 100
	return round1(used), true
}

// formatDecimal 保留 1 位小数，并且让 JSON 里保留 "46.0" 这种写法，
// 而不是被 encoding/json 压成 "46"。
func formatDecimal(value float64) json.Number {
	return json.Number(strconv.FormatFloat(value, 'f', 1, 64))
}

// metricsLite 只读，任何来源都能 fetch，所以只有它带 CORS 头。
func (a *API) metricsLite(w http.ResponseWriter, r *http.Request) {
	writeCORSHeaders(w)
	if r.Method == http.MethodOptions {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, OPTIONS")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	writeJSON(w, newMetricsLitePayload(a.currentSnapshot()))
}
