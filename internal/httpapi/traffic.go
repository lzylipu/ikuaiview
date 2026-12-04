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

// traffic serves the historical traffic chart (/api/traffic).
func (a *API) traffic(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	endMS := parseIntParam(query.Get("end"), time.Now().UnixMilli())
	if endMS <= 0 {
		endMS = time.Now().UnixMilli()
	}
	startMS := parseIntParam(query.Get("start"), 0)
	if startMS <= 0 {
		if window, ok := rangeWindow(query.Get("range")); ok {
			startMS = endMS - window.Milliseconds()
		} else {
			startMS = endMS - int64(time.Hour/time.Millisecond)
		}
	}
	if startMS >= endMS {
		startMS = endMS - int64(time.Hour/time.Millisecond)
	}
	durationMS := endMS - startMS

	bucketMS := chooseBucket(durationMS)
	interfaceID := query.Get("interface_id")
	if interfaceID == "" {
		interfaceID = query.Get("wan_name")
	}
	snapshot := a.collector.Snapshot()
	if interfaceID == "" {
		interfaceID = firstWAN(snapshot.Interfaces)
	}
	if interfaceID == "" {
		interfaceID = "wan1"
	}

	points, err := a.store.Traffic(r.Context(), interfaceID, startMS, endMS, bucketMS)
	if err != nil {
		errorEnvelope(w, http.StatusInternalServerError, "traffic_query_failed", "读取流量历史失败")
		return
	}
	gaps, err := a.store.Gaps(r.Context(), interfaceID, startMS, endMS)
	if err != nil {
		errorEnvelope(w, http.StatusInternalServerError, "traffic_gap_failed", "读取流量缺口失败")
		return
	}

	seconds := float64(bucketMS) / 1000
	var totalDown, totalUp uint64
	items := make([]map[string]any, 0, len(points))
	var firstTS, lastTS int64
	for index, point := range points {
		if index == 0 {
			firstTS = point.TimestampMS
		}
		lastTS = point.TimestampMS
		downloadBytes := uint64(math.Round(float64(point.DownloadBps) * seconds))
		uploadBytes := uint64(math.Round(float64(point.UploadBps) * seconds))
		totalDown += downloadBytes
		totalUp += uploadBytes
		items = append(items, map[string]any{
			"timestamp_ms": point.TimestampMS, "download_bps": point.DownloadBps, "upload_bps": point.UploadBps,
			"wan_name":      interfaceID,
			"started_at_ms": point.TimestampMS, "ended_at_ms": point.TimestampMS + bucketMS,
			"duration_ms":              bucketMS,
			"download_bytes":           strconv.FormatUint(downloadBytes, 10),
			"upload_bytes":             strconv.FormatUint(uploadBytes, 10),
			"exact_download_bytes":     strconv.FormatUint(downloadBytes, 10),
			"exact_upload_bytes":       strconv.FormatUint(uploadBytes, 10),
			"estimated_download_bytes": "0", "estimated_upload_bytes": "0",
			"sample_count": 1, "exact_duration_ms": bucketMS, "estimated_duration_ms": 0,
			"estimated": false, "complete": true,
		})
	}

	covered := int64(0)
	if len(points) > 0 {
		covered = lastTS - firstTS + bucketMS
		if covered > durationMS {
			covered = durationMS
		}
	}
	completeness := 0.0
	if durationMS > 0 {
		completeness = math.Max(0, math.Min(1, float64(covered)/float64(durationMS)))
	}

	wanInterfaces := make([]any, 0)
	for _, item := range snapshot.Interfaces {
		if !item.IsWAN {
			continue
		}
		wanInterfaces = append(wanInterfaces, interfaceMetadata(item, firstTS, lastTS))
	}
	if len(wanInterfaces) == 0 {
		wanInterfaces = append(wanInterfaces, map[string]any{
			"id": interfaceID, "name": interfaceID, "kind": "wan", "hardware_id": interfaceID,
			"aggregate": false, "first_seen_at_ms": firstTS, "last_seen_at_ms": lastTS,
		})
	}

	writeJSON(w, map[string]any{
		"schema_version": 4,
		"router": map[string]any{
			"id": "ikuai", "hardware_identity": "ikuai-host", "fallback_target": interfaceID,
			"identity_source": "static", "first_seen_at_ms": firstTS, "last_seen_at_ms": lastTS,
		},
		"interface": map[string]any{
			"id": interfaceID, "name": interfaceID, "kind": "wan", "hardware_id": interfaceID,
			"aggregate": false, "first_seen_at_ms": firstTS, "last_seen_at_ms": lastTS,
		},
		"wan_interfaces": wanInterfaces,
		"points":         items,
		"interval_secs":  bucketMS / 1000,
		"bucket_size_ms": bucketMS,
		"wan_names":      wanNames(snapshot.Interfaces),
		"totals": map[string]any{
			"download_bytes":           strconv.FormatUint(totalDown, 10),
			"upload_bytes":             strconv.FormatUint(totalUp, 10),
			"exact_download_bytes":     strconv.FormatUint(totalDown, 10),
			"exact_upload_bytes":       strconv.FormatUint(totalUp, 10),
			"estimated_download_bytes": "0", "estimated_upload_bytes": "0",
			"estimated": false, "complete": completeness >= 0.95, "coverage_ratio": completeness,
		},
		"coverage": map[string]any{
			"requested_duration_ms": durationMS, "exact_duration_ms": covered,
			"estimated_duration_ms": 0, "covered_duration_ms": covered,
			"completeness": completeness, "gap_count": len(gaps),
		},
	})
}

func chooseBucket(durationMS int64) int64 {
	switch {
	case durationMS > 30*24*int64(time.Hour/time.Millisecond):
		return 3600 * 1000
	case durationMS > 7*24*int64(time.Hour/time.Millisecond):
		return 1800 * 1000
	case durationMS > 24*int64(time.Hour/time.Millisecond):
		return 300 * 1000
	case durationMS > 6*int64(time.Hour/time.Millisecond):
		return 60 * 1000
	default:
		return 10 * 1000
	}
}

func rangeWindow(value string) (time.Duration, bool) {
	switch strings.ToUpper(strings.TrimSpace(value)) {
	case "5M":
		return 5 * time.Minute, true
	case "1H":
		return time.Hour, true
	case "6H":
		return 6 * time.Hour, true
	case "24H":
		return 24 * time.Hour, true
	case "7D":
		return 7 * 24 * time.Hour, true
	case "30D":
		return 30 * 24 * time.Hour, true
	}
	return 0, false
}

func interfaceMetadata(item domain.InterfaceSnapshot, firstTS, lastTS int64) map[string]any {
	return map[string]any{
		"id": item.ID, "name": item.Name, "kind": "wan", "hardware_id": item.ID,
		"aggregate": false, "first_seen_at_ms": firstTS, "last_seen_at_ms": lastTS,
	}
}

func wanNames(items []domain.InterfaceSnapshot) []string {
	names := make([]string, 0, len(items))
	for _, item := range items {
		if item.IsWAN {
			names = append(names, item.WANName)
		}
	}
	return names
}

func decodeJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	return decoder.Decode(target)
}
