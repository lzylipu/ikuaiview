package httpapi

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAttachAssetsServesWebSocketFallback(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	index := `<script src="/assets/ws-fallback.js?v=1"></script>` +
		`<script type="module" src="/assets/index.js"></script>`
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(index), 0o644); err != nil {
		t.Fatal(err)
	}
	fallback := "window.__wsFallback = true;"
	if err := os.WriteFile(filepath.Join(dir, "assets", "ws-fallback.js"), []byte(fallback), 0o644); err != nil {
		t.Fatal(err)
	}

	api := &API{}
	mux := http.NewServeMux()
	api.AttachAssets(mux, dir)

	page := httptest.NewRecorder()
	mux.ServeHTTP(page, httptest.NewRequest(http.MethodGet, "/", nil))
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "ws-fallback.js") {
		t.Fatalf("index 必须加载 WebSocket 回退脚本: code=%d body=%s", page.Code, page.Body.String())
	}

	script := httptest.NewRecorder()
	mux.ServeHTTP(script, httptest.NewRequest(http.MethodGet, "/assets/ws-fallback.js?v=1", nil))
	if script.Code != http.StatusOK || script.Body.String() != fallback {
		t.Fatalf("回退脚本应由后端直接托管: code=%d body=%q", script.Code, script.Body.String())
	}
}
