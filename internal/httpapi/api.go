package httpapi

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"

	"github.com/lzylipu/ikuaiview/internal/collector"
	"github.com/lzylipu/ikuaiview/internal/config"
	"github.com/lzylipu/ikuaiview/internal/domain"
	"github.com/lzylipu/ikuaiview/internal/storage"
	"github.com/lzylipu/ikuaiview/internal/version"
)

// API exposes the read-only dashboard plus the small configuration surface.
// There is intentionally no authentication: this build is a single-user LAN
// appliance.
type API struct {
	collector    *collector.Collector
	store        *storage.Store
	settingsPath string
	dataDir      string
	databasePath string
	apply        func(config.Settings)
	// snap overrides the snapshot source. Production always leaves it nil and
	// reads collector.Snapshot(), which is the same in-memory sample every
	// endpoint renders; tests inject a fixed snapshot here.
	snap func() domain.Snapshot
}

func New(collector *collector.Collector, store *storage.Store, settingsPath, dataDir, databasePath string) *API {
	return &API{
		collector: collector, store: store, settingsPath: settingsPath,
		dataDir: dataDir, databasePath: databasePath,
	}
}

// currentSnapshot returns the latest collected sample. Every read-only
// endpoint goes through it, so /api/status and /api/metrics-lite can never
// disagree and neither triggers a collection.
func (a *API) currentSnapshot() domain.Snapshot {
	if a.snap != nil {
		return a.snap()
	}
	return a.collector.Snapshot()
}

// SetApplier registers the callback used to hot-reload the collector after a
// configuration change.
func (a *API) SetApplier(apply func(config.Settings)) { a.apply = apply }

func (a *API) Register(mux *http.ServeMux) {
	a.attachWebSocket(mux)
	mux.HandleFunc("/api/health", a.health)
	mux.HandleFunc("/api/status", a.status)
	mux.HandleFunc("/api/metrics-lite", a.metricsLite)
	mux.HandleFunc("/api/traffic", a.traffic)
	mux.HandleFunc("/api/storage", a.storageInfo)
	mux.HandleFunc("/api/storage/prune", a.pruneStorage)
	mux.HandleFunc("/api/auth/status", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"setup_required": false, "authenticated": true, "oidc": nil})
	})
	mux.HandleFunc("/api/auth/me", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"username": "admin", "display_name": "管理员", "role": "admin",
			"session_kind": "local", "auth_method": "password", "provider_name": nil,
			"capabilities": []string{"read", "configure", "manage_devices", "manage_sessions"},
		})
	})
	mux.HandleFunc("/api/auth/login", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{
			"username": "admin", "display_name": "管理员", "role": "admin",
			"session_kind": "local", "auth_method": "password", "provider_name": nil,
			"capabilities": []string{"read", "configure", "manage_devices", "manage_sessions"},
		})
	})
	mux.HandleFunc("/api/auth/logout", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("/api/auth/sessions", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, map[string]any{"sessions": []any{}})
	})
	mux.HandleFunc("/api/config", a.configHandler)
	mux.HandleFunc("/api/config/test-connection", a.testConnection)
	mux.HandleFunc("/api/devices", a.devices)
	mux.HandleFunc("/api/devices/", a.deviceOverride)
	mux.HandleFunc("/api/oui/lookup", a.ouiLookup)
	mux.HandleFunc("/api/probes", a.probeTargets)
	mux.HandleFunc("/api/probes/reset", a.resetProbeTargets)
}

func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, map[string]any{"status": "ok", "version": version.Version})
}

func (a *API) status(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, a.dashboardPayload(r, true))
}

func (a *API) storageInfo(w http.ResponseWriter, _ *http.Request) {
	settings := a.currentSettings()
	info := a.storagePayload(settings)
	writeJSON(w, info)
}

// pruneStorage runs the retention policy immediately instead of waiting for
// the daily 03:00 background job.
func (a *API) pruneStorage(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	result, err := a.collector.PruneNow(r.Context())
	if err != nil {
		errorEnvelope(w, http.StatusInternalServerError, "prune_failed", "执行保留策略失败: "+err.Error())
		return
	}
	// 手动清理顺手把库压回实际大小（自动清理只在真删了数据时才 VACUUM）。
	if err := a.store.Vacuum(r.Context()); err != nil {
		errorEnvelope(w, http.StatusInternalServerError, "prune_failed", "压缩数据库失败: "+err.Error())
		return
	}
	writeJSON(w, map[string]any{
		"ok": true, "raw_deleted": result.RawDeleted, "gaps_deleted": result.GapsDeleted,
		"cutoff_ms": result.CutoffMS, "database_bytes": a.store.DatabaseSize(a.databasePath),
	})
}

func (a *API) currentSettings() config.Settings {
	settings, err := config.LoadSettings(a.settingsPath)
	if err != nil {
		settings = config.DefaultSettings()
	}
	return settings
}

// errorEnvelope matches the shape the dashboard expects for API failures.
func errorEnvelope(w http.ResponseWriter, status int, code, message string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"error": map[string]any{
			"code": code, "message": message, "fields": map[string]any{}, "request_id": "",
		},
	})
}

func parseIntParam(value string, fallback int64) int64 {
	value = strings.TrimSpace(value)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseInt(value, 10, 64)
	if err != nil {
		return fallback
	}
	return parsed
}
