package httpapi

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/lzylipu/ikuaiview/internal/config"
	"github.com/lzylipu/ikuaiview/internal/ikuai"
	"github.com/lzylipu/ikuaiview/internal/storage"
)

// configPayload is the FullConfig contract consumed by the dashboard settings
// page. Extra keys (storage/retention info) are ignored by that page and used
// by the standalone configuration screen.
func (a *API) configPayload(settings config.Settings) map[string]any {
	store := a.storagePayload(settings)
	return map[string]any{
		"router_type":                "ikuai",
		"revision":                   settings.Revision,
		"router_host":                settings.RouterHost,
		"router_port":                settings.RouterPort,
		"router_scheme":              settings.RouterScheme,
		"router_username":            settings.RouterUsername,
		"password_set":               settings.RouterPassword != "",
		"router_configured":          settings.RouterHost != "",
		"accept_invalid_certs":       settings.AcceptInvalidCerts,
		"allow_insecure_router_http": settings.AllowInsecureRouterHTTP,
		"poll_interval_secs":         settings.PollIntervalSecs,
		"probe_interval_secs":        settings.ProbeIntervalSecs,
		"db_raw_retention_days":      settings.RawRetentionDays,
		"db_total_retention_days":    settings.TotalRetentionDays,
		"latency_good_ms":            settings.LatencyGoodMS,
		"latency_poor_ms":            settings.LatencyPoorMS,
		"theme":                      settings.Theme,
		"wizard_completed":           settings.WizardCompleted,
		"storage_dir":                store["data_dir"],
		"database_path":              store["database_path"],
		"database_bytes":             store["database_bytes"],
		"storage":                    store,
		"retention_options":          retentionOptions(),
	}
}

// retentionOptions 返回固定的保留策略。速率曲线只服务看板的 1 小时 / 24 小时
// 两条线，48 小时就够，不再提供多档位。
func retentionOptions() []map[string]any {
	return []map[string]any{
		{"label": "固定 48 小时", "raw_days": 2, "total_days": 2},
	}
}

func (a *API) storagePayload(settings config.Settings) map[string]any {
	payload := map[string]any{
		"data_dir":             a.dataDir,
		"database_path":        a.databasePath,
		"database_bytes":       a.store.DatabaseSize(a.databasePath),
		"raw_retention_days":   settings.RawRetentionDays,
		"total_retention_days": settings.TotalRetentionDays,
		"retention_hours":      int(storage.RateWindow.Hours()),
		"prune_at":             "每天 03:00",
		"prune_hour":           storage.PruneHour,
		"next_prune_ms":        storage.NextPruneAt(time.Now()).UnixMilli(),
	}
	if counts, err := a.store.Counts(context.Background()); err == nil {
		payload["counts"] = counts
	}
	if result, at := a.collector.PruneResult(); !at.IsZero() {
		payload["last_prune"] = map[string]any{
			"at_ms": at.UnixMilli(), "raw_deleted": result.RawDeleted,
			"gaps_deleted": result.GapsDeleted,
		}
	}
	if info, err := os.Stat(a.dataDir); err == nil && info.IsDir() {
		payload["writable"] = true
	}
	return payload
}

func (a *API) configHandler(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPut:
		a.updateConfig(w, r)
	default:
		writeJSON(w, a.configPayload(a.currentSettings()))
	}
}

func (a *API) updateConfig(w http.ResponseWriter, r *http.Request) {
	var patch map[string]json.RawMessage
	decoder := json.NewDecoder(r.Body)
	if err := decoder.Decode(&patch); err != nil {
		errorEnvelope(w, http.StatusBadRequest, "invalid_configuration", "配置内容不是合法 JSON")
		return
	}
	current := a.currentSettings()
	if raw, ok := patch["expected_revision"]; ok {
		var expected int
		if err := json.Unmarshal(raw, &expected); err == nil && expected != 0 && expected != current.Revision {
			errorEnvelope(w, http.StatusConflict, "stale_config_mutation", "配置已被其他会话修改")
			return
		}
		delete(patch, "expected_revision")
	}
	updated, saved := config.ApplyPatch(current, patch)
	if len(saved) == 0 {
		errorEnvelope(w, http.StatusBadRequest, "empty_configuration", "没有可保存的配置项")
		return
	}
	if err := config.ValidateSettings(&updated); err != nil {
		errorEnvelope(w, http.StatusBadRequest, "invalid_configuration", err.Error())
		return
	}
	updated.Revision = current.Revision + 1
	if err := config.SaveSettings(a.settingsPath, updated); err != nil {
		errorEnvelope(w, http.StatusInternalServerError, "config_save_failed", "保存配置失败: "+err.Error())
		return
	}
	if a.apply != nil {
		a.apply(updated)
	}
	writeJSON(w, map[string]any{
		"saved": saved, "requires_restart": config.RequiresRestart(saved), "revision": updated.Revision,
	})
}

// testConnection validates iKuai credentials without persisting them.
func (a *API) testConnection(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	var draft struct {
		RouterHost         string `json:"router_host"`
		RouterPort         int    `json:"router_port"`
		RouterScheme       string `json:"router_scheme"`
		RouterUsername     string `json:"router_username"`
		RouterPassword     string `json:"router_password"`
		AcceptInvalidCerts bool   `json:"accept_invalid_certs"`
	}
	_ = json.NewDecoder(r.Body).Decode(&draft)
	current := a.currentSettings()
	settings := current
	if strings.TrimSpace(draft.RouterHost) != "" {
		settings.RouterHost = strings.TrimSpace(draft.RouterHost)
		settings.RouterScheme = draft.RouterScheme
		settings.RouterPort = draft.RouterPort
		settings.RouterUsername = strings.TrimSpace(draft.RouterUsername)
		settings.AcceptInvalidCerts = draft.AcceptInvalidCerts
		if draft.RouterPassword != "" {
			settings.RouterPassword = draft.RouterPassword
		}
	}
	baseURL := config.RouterURL(settings)
	if baseURL == "" {
		writeJSON(w, map[string]any{"success": false, "error": "请先填写路由器地址"})
		return
	}
	client, err := ikuai.NewClient(baseURL, settings.RouterUsername, settings.RouterPassword, settings.AcceptInvalidCerts, 2*time.Minute)
	if err != nil {
		writeJSON(w, map[string]any{"success": false, "error": err.Error()})
		return
	}
	if err := client.Login(); err != nil {
		writeJSON(w, map[string]any{"success": false, "error": "登录失败: " + err.Error()})
		return
	}
	raw, err := client.Call("sysstat", map[string]any{"TYPE": "verinfo,cpu,memory"})
	if err != nil {
		writeJSON(w, map[string]any{"success": false, "error": "接口调用失败: " + err.Error()})
		return
	}
	version, model := ikuai.SystemIdentity(raw)
	writeJSON(w, map[string]any{"success": true, "version": version, "model": model})
}
