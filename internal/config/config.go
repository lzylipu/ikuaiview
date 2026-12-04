package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Config is the process-level configuration. Everything that the user can
// change from the dashboard is persisted in Settings and can override the
// environment defaults at runtime.
type Config struct {
	IKuaiURL      string
	IKuaiUsername string
	IKuaiPassword string
	ListenAddress string
	DataDir       string
	AssetDir      string
	PollInterval  time.Duration
	MetadataTTL   time.Duration
	HomepageTTL   time.Duration
	PushInterval  time.Duration
	SessionTTL    time.Duration
	InsecureTLS   bool
	Settings      Settings
}

// ProbeTarget is a latency probe that can be edited from the configuration
// page. Host is the display name only (bare IP / domain, no port); Mode / Port /
// ProbeHost carry the legacy probe semantics and stay optional.
type ProbeTarget struct {
	Name      string `json:"name"`
	Host      string `json:"host"`
	Category  string `json:"category"`
	Mode      string `json:"mode,omitempty"`
	Port      int    `json:"port,omitempty"`
	ProbeHost string `json:"probe_host,omitempty"`
}

// Settings contains the user-configurable values exposed by the top-right
// configuration entry. RouterPassword is persisted but never returned by the
// API.
type Settings struct {
	Revision                int           `json:"revision"`
	RouterScheme            string        `json:"router_scheme"`
	RouterHost              string        `json:"router_host"`
	RouterPort              int           `json:"router_port"`
	RouterUsername          string        `json:"router_username"`
	RouterPassword          string        `json:"-"`
	AcceptInvalidCerts      bool          `json:"accept_invalid_certs"`
	AllowInsecureRouterHTTP bool          `json:"allow_insecure_router_http"`
	PollIntervalSecs        int           `json:"poll_interval_secs"`
	ProbeIntervalSecs       int           `json:"probe_interval_secs"`
	RawRetentionDays        int           `json:"db_raw_retention_days"`
	TotalRetentionDays      int           `json:"db_total_retention_days"`
	LatencyGoodMS           int           `json:"latency_good_ms"`
	LatencyPoorMS           int           `json:"latency_poor_ms"`
	Theme                   string        `json:"theme"`
	WizardCompleted         bool          `json:"wizard_completed"`
	ProbeTargets            []ProbeTarget `json:"-"`
}

type persistedSettings struct {
	Settings
	RouterPassword string        `json:"router_password,omitempty"`
	ProbeTargets   []ProbeTarget `json:"probe_targets,omitempty"`
}

func (c Config) DatabasePath() string { return filepath.Join(c.DataDir, "ikuaiview.db") }
func (c Config) SettingsPath() string { return filepath.Join(c.DataDir, "settings.json") }

func Load() Config {
	dataDir := env("IKUAIVIEW_DATA_DIR", "/data")
	cfg := Config{
		IKuaiURL:      env("IKUAI_URL", ""),
		IKuaiUsername: env("IKUAI_USERNAME", ""),
		IKuaiPassword: env("IKUAI_PASSWORD", ""),
		ListenAddress: ":" + env("IKUAI_PORT", "3000"),
		DataDir:       dataDir,
		AssetDir:      env("IKUAIVIEW_ASSET_DIR", "./dist"),
		PollInterval:  envDuration("IKUAIVIEW_POLL_SECONDS", 10*time.Second),
		MetadataTTL:   envDuration("IKUAIVIEW_METADATA_POLL_SECONDS", 30*time.Second),
		HomepageTTL:   envDuration("IKUAIVIEW_HOMEPAGE_TTL", 5*time.Minute),
		PushInterval:  envDuration("IKUAIVIEW_WS_PUSH_SECONDS", 5*time.Second),
		SessionTTL:    envDuration("IKUAIVIEW_SESSION_TTL", 10*time.Minute),
		InsecureTLS:   envBool("IKUAI_INSECURE_SKIP", false),
	}
	cfg.Settings = DefaultSettings()
	if saved, err := LoadSettings(cfg.SettingsPath()); err == nil {
		cfg.Settings = saved
	} else {
		// First boot: seed the editable settings from the environment so the
		// configuration page shows the connection that is actually in use.
		cfg.Settings = settingsFromEnv(cfg)
	}
	cfg.applySettings()
	return cfg
}

// applySettings lets persisted settings override environment defaults.
func (c *Config) applySettings() {
	s := c.Settings
	if s.RouterHost != "" {
		c.IKuaiURL = RouterURL(s)
		c.IKuaiUsername = s.RouterUsername
		if s.RouterPassword != "" {
			c.IKuaiPassword = s.RouterPassword
		}
		c.InsecureTLS = s.AcceptInvalidCerts
	}
	if s.PollIntervalSecs > 0 {
		c.PollInterval = time.Duration(s.PollIntervalSecs) * time.Second
	}
}

func settingsFromEnv(cfg Config) Settings {
	settings := DefaultSettings()
	if parsed, err := url.Parse(cfg.IKuaiURL); err == nil && parsed.Hostname() != "" {
		settings.RouterScheme = parsed.Scheme
		if settings.RouterScheme == "" {
			settings.RouterScheme = "http"
		}
		settings.RouterHost = parsed.Hostname()
		if port := parsed.Port(); port != "" {
			if value, err := strconv.Atoi(port); err == nil {
				settings.RouterPort = value
			}
		}
	}
	settings.RouterUsername = cfg.IKuaiUsername
	settings.RouterPassword = cfg.IKuaiPassword
	settings.AcceptInvalidCerts = cfg.InsecureTLS
	settings.PollIntervalSecs = int(cfg.PollInterval / time.Second)
	return settings
}

// RouterConfigured reports whether a router host has been persisted.
func (s *Settings) RouterConfigured() bool { return strings.TrimSpace(s.RouterHost) != "" }

func DefaultSettings() Settings {
	return Settings{
		Revision: 1, RouterScheme: "https", RouterHost: "", RouterPort: 443,
		PollIntervalSecs: 10, ProbeIntervalSecs: 60,
		RawRetentionDays: 2, TotalRetentionDays: 2,
		LatencyGoodMS: 50, LatencyPoorMS: 200,
		Theme: "auto", WizardCompleted: true, AllowInsecureRouterHTTP: true,
		ProbeTargets: DefaultProbeTargets(),
	}
}

func DefaultProbeTargets() []ProbeTarget {
	return []ProbeTarget{
		{Name: "阿里 DNS", Host: "223.5.5.5", Category: "dns", Mode: "tcp"},
		{Name: "Google DNS", Host: "8.8.8.8", Category: "dns", Mode: "tls"},
		{Name: "GitHub", Host: "github.com", Category: "repo", Mode: "tls"},
		{Name: "YouTube", Host: "youtube.com", Category: "cdn", Mode: "tls", ProbeHost: "www.youtube.com"},
	}
}

func RouterURL(s Settings) string {
	host := strings.TrimSpace(s.RouterHost)
	if host == "" {
		return ""
	}
	port := s.RouterPort
	if port <= 0 {
		port = 80
		if s.RouterScheme == "https" {
			port = 443
		}
	}
	scheme := s.RouterScheme
	if scheme == "" {
		scheme = "http"
	}
	return scheme + "://" + host + ":" + strconv.Itoa(port)
}

func LoadSettings(path string) (Settings, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return Settings{}, err
	}
	var saved persistedSettings
	if err := json.Unmarshal(data, &saved); err != nil {
		return Settings{}, err
	}
	settings := saved.Settings
	if settings.Revision < 1 {
		settings.Revision = 1
	}
	settings.RouterPassword = saved.RouterPassword
	settings.ProbeTargets = saved.ProbeTargets
	// 速率曲线固定只留 48 小时（看板只画 1 小时 / 24 小时两条线）。
	settings.RawRetentionDays = 2
	settings.TotalRetentionDays = 2
	if settings.PollIntervalSecs <= 0 {
		settings.PollIntervalSecs = 10
	}
	if settings.ProbeIntervalSecs <= 0 {
		settings.ProbeIntervalSecs = 60
	}
	if settings.Theme == "" {
		settings.Theme = "auto"
	}
	if len(settings.ProbeTargets) == 0 {
		settings.ProbeTargets = DefaultProbeTargets()
	}
	return settings, nil
}

func SaveSettings(path string, settings Settings) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	payload := persistedSettings{Settings: settings, RouterPassword: settings.RouterPassword, ProbeTargets: settings.ProbeTargets}
	data, err := json.MarshalIndent(payload, "", "  ")
	if err != nil {
		return err
	}
	temp := path + ".tmp"
	if err := os.WriteFile(temp, data, 0o600); err != nil {
		return err
	}
	if err := os.Rename(temp, path); err != nil {
		_ = os.Remove(temp)
		return err
	}
	return nil
}

// ValidateSettings checks the caller-supplied values and normalises the ones
// that are no longer configurable (保留期固定 48 小时), so the caller must pass
// a pointer and persist the normalised struct.
func ValidateSettings(s *Settings) error {
	if s.RouterScheme != "" && s.RouterScheme != "http" && s.RouterScheme != "https" {
		return errors.New("router scheme must be http or https")
	}
	if s.RouterPort < 0 || s.RouterPort > 65535 {
		return errors.New("router port must be between 0 and 65535")
	}
	if s.PollIntervalSecs < 1 || s.PollIntervalSecs > 3600 {
		return errors.New("poll interval must be between 1 and 3600 seconds")
	}
	if s.ProbeIntervalSecs < 10 || s.ProbeIntervalSecs > 86400 {
		return errors.New("probe interval must be between 10 and 86400 seconds")
	}
	// 保留期固定 48 小时，配置里不再接受自定义档位。
	s.RawRetentionDays, s.TotalRetentionDays = 2, 2
	if s.LatencyGoodMS < 0 || s.LatencyPoorMS <= s.LatencyGoodMS {
		return errors.New("latency thresholds are invalid")
	}
	return nil
}

// ApplyPatch merges a partial configuration update (the configuration page
// saves one field at a time) into the current settings.
func ApplyPatch(current Settings, patch map[string]json.RawMessage) (Settings, []string) {
	updated := current
	saved := make([]string, 0, len(patch))
	stringField := func(key string, target *string) {
		raw, ok := patch[key]
		if !ok {
			return
		}
		var value string
		if err := json.Unmarshal(raw, &value); err != nil {
			return
		}
		*target = strings.TrimSpace(value)
		saved = append(saved, key)
	}
	intField := func(key string, target *int) {
		raw, ok := patch[key]
		if !ok {
			return
		}
		var value int
		if err := json.Unmarshal(raw, &value); err != nil {
			return
		}
		*target = value
		saved = append(saved, key)
	}
	boolField := func(key string, target *bool) {
		raw, ok := patch[key]
		if !ok {
			return
		}
		var value bool
		if err := json.Unmarshal(raw, &value); err != nil {
			return
		}
		*target = value
		saved = append(saved, key)
	}

	stringField("router_scheme", &updated.RouterScheme)
	stringField("router_host", &updated.RouterHost)
	intField("router_port", &updated.RouterPort)
	stringField("router_username", &updated.RouterUsername)
	boolField("accept_invalid_certs", &updated.AcceptInvalidCerts)
	boolField("allow_insecure_router_http", &updated.AllowInsecureRouterHTTP)
	intField("poll_interval_secs", &updated.PollIntervalSecs)
	intField("probe_interval_secs", &updated.ProbeIntervalSecs)
	intField("db_raw_retention_days", &updated.RawRetentionDays)
	intField("db_total_retention_days", &updated.TotalRetentionDays)
	// 保留期已经固定成 48 小时；前端万一提交旧档位，这里直接改回去。
	updated.RawRetentionDays, updated.TotalRetentionDays = 2, 2
	intField("latency_good_ms", &updated.LatencyGoodMS)
	intField("latency_poor_ms", &updated.LatencyPoorMS)
	stringField("theme", &updated.Theme)
	if raw, ok := patch["wizard_completed"]; ok {
		var value bool
		if err := json.Unmarshal(raw, &value); err == nil {
			updated.WizardCompleted = value
			saved = append(saved, "wizard_completed")
		}
	}
	// The password is only replaced when the caller explicitly sends it.
	if raw, ok := patch["router_password"]; ok {
		var value string
		if err := json.Unmarshal(raw, &value); err == nil && value != "" {
			updated.RouterPassword = value
			saved = append(saved, "router_password")
		}
	}
	if raw, ok := patch["probe_targets"]; ok {
		var targets []ProbeTarget
		if err := json.Unmarshal(raw, &targets); err == nil {
			updated.ProbeTargets = targets
			saved = append(saved, "probe_targets")
		}
	}
	return updated, saved
}

// RequiresRestart lists the fields that need the collector to be rebuilt.
func RequiresRestart(saved []string) []string {
	restart := make([]string, 0, 4)
	for _, key := range saved {
		switch key {
		case "router_scheme", "router_host", "router_port", "router_username", "router_password", "accept_invalid_certs":
			restart = append(restart, key)
		case "poll_interval_secs", "probe_interval_secs":
			restart = append(restart, key)
		}
	}
	return restart
}

func (s Settings) ProbeEvery() time.Duration {
	if s.ProbeIntervalSecs <= 0 {
		return time.Minute
	}
	return time.Duration(s.ProbeIntervalSecs) * time.Second
}

func (s Settings) PollEvery() time.Duration {
	if s.PollIntervalSecs <= 0 {
		return 10 * time.Second
	}
	return time.Duration(s.PollIntervalSecs) * time.Second
}

func (s Settings) String() string {
	return fmt.Sprintf("%s://%s:%d", s.RouterScheme, s.RouterHost, s.RouterPort)
}

func env(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}

func envDuration(key string, fallback time.Duration) time.Duration {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	if seconds, err := strconv.Atoi(value); err == nil {
		return time.Duration(seconds) * time.Second
	}
	if duration, err := time.ParseDuration(value); err == nil {
		return duration
	}
	return fallback
}

func envBool(key string, fallback bool) bool {
	value := os.Getenv(key)
	if value == "" {
		return fallback
	}
	parsed, err := strconv.ParseBool(value)
	if err != nil {
		return fallback
	}
	return parsed
}
