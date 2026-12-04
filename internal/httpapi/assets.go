package httpapi

import (
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func (a *API) AttachAssets(mux *http.ServeMux, assetDir string) {
	if assetDir == "" {
		return
	}
	root, err := os.Getwd()
	if err != nil {
		return
	}
	assetRoot := assetDir
	if !filepath.IsAbs(assetRoot) {
		assetRoot = filepath.Join(root, assetDir)
	}
	assets := http.FileServer(http.Dir(assetRoot))
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/ws" {
			http.NotFound(w, r)
			return
		}
		// 配置页是后端附带的独立静态页（不属于 SPA 产物），
		// 这样前端 dist 可以保持与 GitHub 上一版逐字节一致。
		if r.URL.Path == "/admin" || r.URL.Path == "/admin/" {
			page := filepath.Join(assetRoot, "admin.html")
			if _, err := os.Stat(page); err == nil {
				w.Header().Set("Cache-Control", "no-store")
				http.ServeFile(w, r, page)
				return
			}
		}
		path := filepath.Join(assetRoot, filepath.Clean(r.URL.Path))
		if info, err := os.Stat(path); err == nil && !info.IsDir() {
			assets.ServeHTTP(w, r)
			return
		}
		index := filepath.Join(assetRoot, "index.html")
		if _, err := os.Stat(index); err == nil {
			http.ServeFile(w, r, index)
			return
		}
		http.NotFound(w, r)
	})
}
