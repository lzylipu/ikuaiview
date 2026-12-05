package config

import (
	"encoding/json"
	"testing"
)

func patch(t *testing.T, values map[string]any) map[string]json.RawMessage {
	t.Helper()
	result := make(map[string]json.RawMessage, len(values))
	for key, value := range values {
		encoded, err := json.Marshal(value)
		if err != nil {
			t.Fatalf("marshal %s: %v", key, err)
		}
		result[key] = encoded
	}
	return result
}

func TestApplyPatchPreservesUnrelatedFields(t *testing.T) {
	current := DefaultSettings()
	current.RouterHost = "192.168.1.1"
	current.RouterPort = 443
	current.RouterUsername = "api"
	current.RouterPassword = "secret"

	updated, saved := ApplyPatch(current, patch(t, map[string]any{"theme": "light"}))
	if len(saved) != 1 || saved[0] != "theme" {
		t.Fatalf("saved = %v", saved)
	}
	if updated.Theme != "light" {
		t.Fatalf("theme = %q", updated.Theme)
	}
	if updated.RouterHost != "192.168.1.1" || updated.RouterPassword != "secret" {
		t.Fatalf("connection fields were cleared: %+v", updated)
	}
}

func TestApplyPatchKeepsPasswordWhenBlank(t *testing.T) {
	current := DefaultSettings()
	current.RouterPassword = "secret"
	updated, _ := ApplyPatch(current, patch(t, map[string]any{"router_password": ""}))
	if updated.RouterPassword != "secret" {
		t.Fatalf("password overwritten by empty value: %q", updated.RouterPassword)
	}
	updated, _ = ApplyPatch(current, patch(t, map[string]any{"router_password": "new"}))
	if updated.RouterPassword != "new" {
		t.Fatalf("password not replaced: %q", updated.RouterPassword)
	}
}

func TestRetentionIsFixedAt48Hours(t *testing.T) {
	// 不管传什么档位，校验后都固定成 2 天（48 小时）。
	for _, item := range [][2]int{{7, 30}, {30, 90}, {180, 365}, {0, 0}} {
		settings := DefaultSettings()
		settings.RawRetentionDays = item[0]
		settings.TotalRetentionDays = item[1]
		if err := ValidateSettings(&settings); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if settings.RawRetentionDays != 2 || settings.TotalRetentionDays != 2 {
			t.Fatalf("retention not clamped: %d/%d", settings.RawRetentionDays, settings.TotalRetentionDays)
		}
	}
}

func TestRouterURLDefaultsPort(t *testing.T) {
	settings := DefaultSettings()
	settings.RouterScheme = "https"
	settings.RouterHost = "192.168.1.1"
	settings.RouterPort = 0
	if got := RouterURL(settings); got != "https://192.168.1.1:443" {
		t.Fatalf("RouterURL = %q", got)
	}
}

func TestSaveAndLoadSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/settings.json"
	settings := DefaultSettings()
	settings.RouterHost = "192.168.1.1"
	settings.RouterPassword = "secret"
	if err := SaveSettings(path, settings); err != nil {
		t.Fatalf("save: %v", err)
	}
	loaded, err := LoadSettings(path)
	if err != nil {
		t.Fatalf("load: %v", err)
	}
	if loaded.RouterPassword != "secret" || loaded.RawRetentionDays != 2 {
		t.Fatalf("round trip mismatch: %+v", loaded)
	}
	if len(loaded.ProbeTargets) != 4 {
		t.Fatalf("probe targets = %d", len(loaded.ProbeTargets))
	}
}
