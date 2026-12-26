package httpapi

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gorilla/websocket"
)

func TestWebSocketUpgradeBehindReverseProxy(t *testing.T) {
	// 模拟 Lucky/反代：浏览器访问外网域名，反代把 Host 改写成后端内网地址，
	// 浏览器带过去的 Origin 仍是外网域名。握手不能被 Origin 校验拒绝。
	upgrader := websocket.Upgrader{CheckOrigin: allowWebSocketOrigin}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		conn, err := upgrader.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		_ = conn.WriteMessage(websocket.TextMessage, []byte("ok"))
	}))
	defer server.Close()

	wsURL := "ws" + strings.TrimPrefix(server.URL, "http") + "/ws"
	headers := http.Header{}
	headers.Set("Origin", "https://ikuaiview.example.com:16601")
	conn, response, err := websocket.DefaultDialer.Dial(wsURL, headers)
	if err != nil {
		status := 0
		if response != nil {
			status = response.StatusCode
		}
		t.Fatalf("反向代理改写 Host 后 WebSocket 握手失败: %v (HTTP %d)", err, status)
	}
	defer conn.Close()
	if _, message, err := conn.ReadMessage(); err != nil || string(message) != "ok" {
		t.Fatalf("握手成功但未收到消息: message=%q err=%v", message, err)
	}
}
