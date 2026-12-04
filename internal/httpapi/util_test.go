package httpapi

import (
	"testing"

	"github.com/lzylipu/ikuaiview/internal/domain"
)

// formatUptime 对齐 GitHub 最后一版 gateway.py 的 _fmt_duration_cn。
func TestFormatUptimeMatchesLegacyGateway(t *testing.T) {
	cases := []struct {
		seconds int64
		want    string
	}{
		{0, "—"},
		{3 * 3600, "3小时0分"},
		{3*3600 + 12*60, "3小时12分"},
		{86399, "23小时59分"},
		{86400, "1天0小时"},
		{26 * 3600, "1天2小时"},
		{100 * 86400, "100天0小时"},
		{1000 * 86400, "1000天0小时"},
		{26*86400 + 4*3600 + 13*60, "26天4小时"},
	}
	for _, c := range cases {
		if got := formatUptime(c.seconds); got != c.want {
			t.Fatalf("formatUptime(%d) = %q, want %q", c.seconds, got, c.want)
		}
	}
}

func TestFormatUptimeHasNoWhitespace(t *testing.T) {
	for _, seconds := range []int64{3 * 3600, 26 * 3600, 26 * 86400} {
		got := formatUptime(seconds)
		for _, r := range got {
			if r == ' ' || r == '\u2009' || r == '\u00a0' {
				t.Fatalf("formatUptime(%d) 里出现空格: %q", seconds, got)
			}
		}
	}
}

func TestSystemVersionPrefersFullString(t *testing.T) {
	full := systemVersion(domain.SystemSnapshot{Version: "4.0.318", VersionFull: "4.0.318 x64 Build202611301430"})
	if full != "4.0.318 x64 Build202611301430" {
		t.Fatalf("full version = %q", full)
	}
	fallback := systemVersion(domain.SystemSnapshot{Version: "4.0.318"})
	if fallback != "4.0.318" {
		t.Fatalf("fallback version = %q", fallback)
	}
}
