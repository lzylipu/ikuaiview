package httpapi

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/gorilla/websocket"
)

const (
	webSocketWriteTimeout = 5 * time.Second
	webSocketPongTimeout  = 60 * time.Second
)

func sameHostOrigin(r *http.Request) bool {
	origin := r.Header.Get("Origin")
	if origin == "" {
		return true // 非浏览器客户端通常不带 Origin
	}
	parsed, err := url.Parse(origin)
	return err == nil && strings.EqualFold(parsed.Host, r.Host)
}

func (a *API) webSocket(w http.ResponseWriter, r *http.Request) {
	upgrader := websocket.Upgrader{
		ReadBufferSize:  1024,
		WriteBufferSize: 32 * 1024,
		CheckOrigin:     sameHostOrigin,
	}
	connection, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		return
	}
	defer connection.Close()
	connection.SetReadLimit(1024)
	_ = connection.SetReadDeadline(time.Now().Add(webSocketPongTimeout))
	connection.SetPongHandler(func(string) error {
		return connection.SetReadDeadline(time.Now().Add(webSocketPongTimeout))
	})
	go func() {
		for {
			if _, _, err := connection.ReadMessage(); err != nil {
				return
			}
		}
	}()

	_ = connection.SetWriteDeadline(time.Now().Add(webSocketWriteTimeout))
	if err := connection.WriteJSON(map[string]any{
		"type": "snapshot",
		"data": a.dashboardPayload(r, true),
	}); err != nil {
		return
	}
	_ = connection.WriteJSON(map[string]any{
		"type": "connection_status", "connected": true, "lastPoll": formatTimestamp(time.Now()),
	})

	updates, cancel := a.collector.Subscribe()
	defer cancel()
	ping := time.NewTicker(20 * time.Second)
	defer ping.Stop()
	for {
		select {
		case <-r.Context().Done():
			return
		case <-ping.C:
			_ = connection.SetWriteDeadline(time.Now().Add(webSocketWriteTimeout))
			if err := connection.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		case <-updates:
			_ = connection.SetWriteDeadline(time.Now().Add(webSocketWriteTimeout))
			if err := connection.WriteJSON(map[string]any{
				"type": "update",
				"data": a.websocketUpdate(r),
			}); err != nil {
				return
			}
		}
	}
}

// websocketUpdate sends only what changed since the last sample: the latest
// traffic point plus the current scalars. The dashboard merges it into its
// rolling buffer, so the payload stays small on every poll.
func (a *API) websocketUpdate(r *http.Request) map[string]any {
	payload := a.dashboardPayload(r, false)
	snapshot := a.collector.Snapshot()
	timestamp := formatTimestamp(snapshot.CollectedAt)
	// traffic 是单点（前端 push 进滚动缓冲），wan_traffic_points 才是多 WAN 数组。
	var primary any
	perWan := make([]any, 0, len(snapshot.Interfaces))
	for index := range snapshot.Interfaces {
		item := snapshot.Interfaces[index]
		if !item.IsWAN {
			continue
		}
		point := map[string]any{
			"timestamp":    timestamp,
			"download_bps": item.RxBps, "upload_bps": item.TxBps, "wan_name": item.WANName,
		}
		perWan = append(perWan, point)
		if primary == nil {
			primary = point
		}
	}
	return map[string]any{
		"system": payload["system"], "gateway": payload["gateway"], "interfaces": payload["interfaces"],
		"isp": payload["isp"], "traffic": primary, "latency_probes": payload["latency_probes"],
		"wifi": payload["wifi"], "stability": payload["stability"],
		"interface_statuses": payload["interface_statuses"], "timestamp": payload["timestamp"],
		"wans": payload["wans"], "wans_isp": payload["wans_isp"],
		"wan_traffic_points": perWan, "ikuai_extra": payload["ikuai_extra"],
	}
}

func (a *API) attachWebSocket(mux *http.ServeMux) {
	mux.HandleFunc("/ws", a.webSocket)
}
