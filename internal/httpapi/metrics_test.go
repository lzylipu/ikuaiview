package httpapi

import (
	"encoding/json"
	"math"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
	"github.com/lzylipu/ikuaiview/internal/storage"
)

func sampleSnapshot() domain.Snapshot {
	return domain.Snapshot{
		CollectedAt: time.Date(2026, 12, 5, 4, 7, 31, 124*int(time.Millisecond), time.UTC),
		System: domain.SystemSnapshot{
			CPULoad:     0.4032,
			TotalMemory: 1_902_812,
			FreeMemory:  1_027_518,
		},
		Interfaces: []domain.InterfaceSnapshot{
			// 只有 WAN 口的速率进合计，lan1 的必须被忽略。
			// RxBps/TxBps 内部口径是 bit/s，所以要 ×8 才对应 386088 B/s。
			{ID: "1", Name: "wan1", IsWAN: true, Running: true, RxBps: 386_088 * 8, TxBps: 3_125_904 * 8},
			{ID: "2", Name: "lan1", Running: true, RxBps: 900 * 8, TxBps: 800 * 8},
		},
	}
}

func newTestAPI(t *testing.T, snapshot domain.Snapshot) *API {
	t.Helper()
	store, err := storage.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	return &API{
		store:        store,
		databasePath: "test.db",
		snap:         func() domain.Snapshot { return snapshot },
	}
}

type metricsLiteBody struct {
	CPU         *float64 `json:"cpu"`
	Memory      *float64 `json:"mem"`
	DownloadBps *uint64  `json:"download_bps"`
	UploadBps   *uint64  `json:"upload_bps"`
	Timestamp   string   `json:"ts"`
}

func doMetricsLite(t *testing.T, api *API, method string) *httptest.ResponseRecorder {
	t.Helper()
	recorder := httptest.NewRecorder()
	api.metricsLite(recorder, httptest.NewRequest(method, metricsLitePath, nil))
	return recorder
}

func decodeMetricsLite(t *testing.T, recorder *httptest.ResponseRecorder) (metricsLiteBody, map[string]any) {
	t.Helper()
	var body metricsLiteBody
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode body %q: %v", recorder.Body.String(), err)
	}
	var raw map[string]any
	if err := json.Unmarshal(recorder.Body.Bytes(), &raw); err != nil {
		t.Fatalf("decode raw body: %v", err)
	}
	return body, raw
}

// 正常 snapshot：五个字段齐全、体积够小，并且与 /api/status 的对应字段一致。
func TestMetricsLiteMatchesDashboardPayload(t *testing.T) {
	snapshot := sampleSnapshot()
	api := newTestAPI(t, snapshot)

	recorder := doMetricsLite(t, api, http.MethodGet)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if got := recorder.Body.Len(); got > 400 {
		t.Fatalf("body is %d bytes, want < 400: %s", got, recorder.Body.String())
	}
	body, raw := decodeMetricsLite(t, recorder)
	if len(raw) != 5 {
		t.Fatalf("body has %d fields, want 5: %s", len(raw), recorder.Body.String())
	}
	for _, key := range []string{"cpu", "mem", "download_bps", "upload_bps", "ts"} {
		if _, ok := raw[key]; !ok {
			t.Fatalf("body is missing %q: %s", key, recorder.Body.String())
		}
	}

	dashboard := api.dashboardPayload(httptest.NewRequest(http.MethodGet, "/api/status", nil), false)
	system, ok := dashboard["system"].(map[string]any)
	if !ok {
		t.Fatalf("dashboard system is %T", dashboard["system"])
	}
	isp, ok := dashboard["isp"].(map[string]any)
	if !ok {
		t.Fatalf("dashboard isp is %T", dashboard["isp"])
	}

	cpu, ok := system["cpu_load"].(float64)
	if !ok {
		t.Fatalf("cpu_load is %T", system["cpu_load"])
	}
	if body.CPU == nil || math.Abs(*body.CPU-cpu) > 0.05 {
		t.Fatalf("cpu = %v, want %v (±0.05)", body.CPU, cpu)
	}

	wantMem := round1((float64(snapshot.System.TotalMemory) - float64(snapshot.System.FreeMemory)) / float64(snapshot.System.TotalMemory) * 100)
	if body.Memory == nil || math.Abs(*body.Memory-wantMem) > 0.05 {
		t.Fatalf("mem = %v, want %v (±0.05)", body.Memory, wantMem)
	}

	if want, ok := isp["download_bps"].(uint64); !ok || body.DownloadBps == nil || *body.DownloadBps != want/8 {
		t.Fatalf("download_bps = %v, want %v (isp/8)", body.DownloadBps, isp["download_bps"])
	}
	if want, ok := isp["upload_bps"].(uint64); !ok || body.UploadBps == nil || *body.UploadBps != want/8 {
		t.Fatalf("upload_bps = %v, want %v (isp/8)", body.UploadBps, isp["upload_bps"])
	}
	// 内部口径是 bit/s（386088 B/s × 8），对外端点必须 ÷8 还原成字节/秒，
	// 否则外部脚本会把 275 KB/s 显示成 2.2 MB/s。
	if *body.DownloadBps != 386_088 || *body.UploadBps != 3_125_904 {
		t.Fatalf("rates = %d/%d, want 386088/3125904 bytes per second", *body.DownloadBps, *body.UploadBps)
	}
	if body.Timestamp != "2026-12-05T04:07:31.124Z" {
		t.Fatalf("ts = %q", body.Timestamp)
	}
}

// total_memory 为 0 → mem 是 null，HTTP 仍然 200。
func TestMetricsLiteNullMemoryWhenTotalIsZero(t *testing.T) {
	snapshot := sampleSnapshot()
	snapshot.System.TotalMemory = 0
	snapshot.System.FreeMemory = 0
	api := newTestAPI(t, snapshot)

	recorder := doMetricsLite(t, api, http.MethodGet)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	if !strings.Contains(recorder.Body.String(), `"mem":null`) {
		t.Fatalf("body = %s, want mem null", recorder.Body.String())
	}
	body, raw := decodeMetricsLite(t, recorder)
	if body.Memory != nil {
		t.Fatalf("mem = %v, want null", *body.Memory)
	}
	if raw["mem"] != nil {
		t.Fatalf("mem = %v, want null", raw["mem"])
	}
}

// 还没采到数据（CollectedAt 为零）→ 四个指标都是 null，不 panic、不 500。
func TestMetricsLiteEmptySnapshot(t *testing.T) {
	api := newTestAPI(t, domain.Snapshot{})

	recorder := doMetricsLite(t, api, http.MethodGet)
	if recorder.Code != http.StatusOK {
		t.Fatalf("status = %d, want 200", recorder.Code)
	}
	body, _ := decodeMetricsLite(t, recorder)
	if body.CPU != nil || body.Memory != nil || body.DownloadBps != nil || body.UploadBps != nil {
		t.Fatalf("want all null, got %s", recorder.Body.String())
	}
	if body.Timestamp == "" {
		t.Fatalf("ts must never be empty: %s", recorder.Body.String())
	}
}

// OPTIONS 预检 → 204 + CORS 头，无 body。
func TestMetricsLiteOptionsPreflight(t *testing.T) {
	api := newTestAPI(t, sampleSnapshot())

	recorder := doMetricsLite(t, api, http.MethodOptions)
	if recorder.Code != http.StatusNoContent {
		t.Fatalf("status = %d, want 204", recorder.Code)
	}
	if recorder.Body.Len() != 0 {
		t.Fatalf("body = %q, want empty", recorder.Body.String())
	}
	assertCORSHeaders(t, recorder)
}

// GET 响应头必须带 Allow-Origin: *。
func TestMetricsLiteCORSHeaders(t *testing.T) {
	api := newTestAPI(t, sampleSnapshot())

	recorder := doMetricsLite(t, api, http.MethodGet)
	assertCORSHeaders(t, recorder)
	if contentType := recorder.Header().Get("Content-Type"); contentType != "application/json" {
		t.Fatalf("Content-Type = %q", contentType)
	}
}

func assertCORSHeaders(t *testing.T, recorder *httptest.ResponseRecorder) {
	t.Helper()
	want := map[string]string{
		"Access-Control-Allow-Origin":  "*",
		"Access-Control-Allow-Methods": "GET, OPTIONS",
		"Access-Control-Allow-Headers": "*",
	}
	for header, value := range want {
		if got := recorder.Header().Get(header); got != value {
			t.Fatalf("%s = %q, want %q", header, got, value)
		}
	}
}

// 写接口 / 完整快照一律不带 CORS 头，避免以后有人顺手全局加。
func TestOtherEndpointsHaveNoCORSHeaders(t *testing.T) {
	api := newTestAPI(t, sampleSnapshot())

	statusRecorder := httptest.NewRecorder()
	api.status(statusRecorder, httptest.NewRequest(http.MethodGet, "/api/status", nil))
	if got := statusRecorder.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("/api/status Allow-Origin = %q, want empty", got)
	}

	pruneRecorder := httptest.NewRecorder()
	api.pruneStorage(pruneRecorder, httptest.NewRequest(http.MethodGet, "/api/storage/prune", nil))
	if got := pruneRecorder.Header().Get("Access-Control-Allow-Origin"); got != "" {
		t.Fatalf("/api/storage/prune Allow-Origin = %q, want empty", got)
	}
}

// 非 GET/OPTIONS 一律 405，并给出 Allow。
func TestMetricsLiteRejectsWrites(t *testing.T) {
	api := newTestAPI(t, sampleSnapshot())

	recorder := doMetricsLite(t, api, http.MethodPost)
	if recorder.Code != http.StatusMethodNotAllowed {
		t.Fatalf("status = %d, want 405", recorder.Code)
	}
	if allow := recorder.Header().Get("Allow"); allow != "GET, OPTIONS" {
		t.Fatalf("Allow = %q", allow)
	}
}
