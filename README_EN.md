# 🛡️ iKuaiView — Single-Container iKuai Dashboard

> One container does it all: read the iKuai read-only API → store in SQLite → serve the Vue dashboard.

[**🇨🇳 中文**](README.md) ・ [Deployment notes](docs/SINGLE-CONTAINER.md)

![status](https://img.shields.io/badge/status-active-success)
![license](https://img.shields.io/badge/license-MIT-blue)
![go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go)
![docker](https://img.shields.io/badge/image-27MB-2496ED?logo=docker)
![firmware](https://img.shields.io/badge/iKuai-4.0.318-3f8cff)

---

## 📖 Overview

iKuaiView squeezes the old three-container stack (ikuai-exporter + Prometheus + dashboard) into **a single 27 MB container**. The Go backend talks to the iKuai read-only HTTP API directly, computes rates itself, persists to SQLite, and serves the prebuilt frontend — no exporter, no Prometheus, no nginx, and no user accounts.

Built for iKuai firmware **4.0.318** (x64). The legacy stack lost CPU / memory / disk metrics on 4.0.310+, so the collection layer here was rewritten and no longer depends on `jakes/ikuai-exporter`.

---

## ✨ Features

- 🐳 **One container** — `docker compose up -d` and you are done; 27 MB image (alpine + static Go binary, no CGO)
- 📊 **Live dashboard** — WebSocket push every 10 s; rate charts for 1 h / 24 h
- 🖥️ **System status** — CPU, memory, disk, uptime, firmware version (real collection, not estimates)
- 🌐 **WAN details** — PPPoE dial duration / connect time, public IP, gateway, DNS, ISP, byte totals
- 📶 **Device list** — per-device live rate and totals; names/MACs corrected from DHCP leases + ARP keyed by IP
- 🔌 **Network services** — DHCP pool availability, port-forwarding rules
- 🩺 **Latency probes** — Alibaba DNS / Google DNS / GitHub / YouTube, colour-graded
- 🗄️ **Self-limiting storage** — only what the dashboard actually reads; rolling 48–72 h, pruned daily at 03:00
- ⚙️ **Web config** — gear icon top-right → `/admin`; changes apply instantly, no container restart
- 🔓 **No auth** — meant for a LAN appliance

---

## 🎨 UI & Responsive

The dashboard uses a **two-column, four-zone** layout so the key numbers sit side by side in one screenful instead of a long scrolling page:

| Zone | Content |
|---|---|
| Left top | System status: CPU, memory, disk, uptime, firmware version |
| Left bottom | Network services: WAN details, DHCP pool availability, port-forwarding rules |
| Right top | Rates: up/down charts (1 h / 24 h) |
| Right bottom | Device list: per-device live rate and totals |

Three breakpoints, all in the `DashboardView` stylesheet:

| Viewport width | Layout |
|---|---|
| ≥ 821 px | Two columns, four zones — full desktop layout |
| 471 – 820 px | Two columns compressed; gaps and type shrink, pairs stay side by side |
| ≤ 470 px | Single column, full-width cards, tables never scroll horizontally |

Other interface behaviour:

- The **gear icon** opens `/admin`; the theme toggle sits next to it. Both are pure front-end state and survive a reload.
- Values arrive over **WebSocket**: CPU / memory / interface rates are refreshed **every second** (matching the iKuai panel itself), while the full collection — device list, traffic accounting, history — runs every 10 s. Numbers therefore step once per second rather than stuttering continuously.
- Snapshots carry a `stale` flag plus `last_error`: when a collection round fails, the API says so instead of silently serving old values.

---

## 🚀 Quick Start

### Prerequisites

- Any Linux / NAS / router box that can reach the iKuai admin page (x86_64 or arm64)
- Docker 20.10+ (`docker compose` or `docker-compose` both work)
- A **read-only account** on the iKuai side (System → Users) with API permission

### Option 1: docker run (shortest)

```bash
docker run -d --name ikuaiview --restart always \
  -p 3000:3000 -v $(pwd)/data:/data \
  lzylipu/ikuaiview:latest
```

Open `http://<host-ip>:3000`, click the gear icon, fill in the iKuai address and
credentials, hit "save". **No `.env`, no environment variables, no restart** — the
port, timezone and data directory defaults are baked into the image.

### Option 2: Compose (equivalent)

```bash
git clone https://github.com/lzylipu/ikuaiview.git
cd ikuaiview
mkdir -p data
docker compose up -d
```

> Newer Docker uses `docker compose`, older ones use `docker-compose`; both run the
> repo's `docker-compose.yml` unchanged.

### Environment variables are only needed to skip the config page

```bash
docker run -d --name ikuaiview --restart always \
  -p 3000:3000 -v $(pwd)/data:/data \
  -e IKUAI_URL=https://192.168.1.1 -e IKUAI_USERNAME=api \
  -e IKUAI_PASSWORD=your-password -e IKUAI_INSECURE_SKIP=true \
  lzylipu/ikuaiview:latest
```

### Option 3: Build the image yourself

```bash
# single architecture
docker build -t ikuaiview:local .

# multi-arch (needs buildx; create the builder once)
docker buildx create --name ikuai-builder --use --bootstrap
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t lzylipu/ikuaiview:latest \
  --push .
```

The result is ~27 MB: a two-stage build compiles a static binary in `golang:1.24-alpine`, then copies it into `alpine:3.21`.

---

## ⚙️ Configuration

Every environment variable is **optional** and only used as a first-boot seed written into `./data/settings.json`. Day to day you need none of them: configure everything on `/admin`, changes apply without a restart.

| Variable | Default | Description |
|---|---|---|
| `IKUAI_URL` | empty | optional; iKuai address, e.g. `https://192.168.1.1` |
| `IKUAI_USERNAME` | empty | optional; read-only username |
| `IKUAI_PASSWORD` | empty | optional; read-only password |
| `IKUAI_INSECURE_SKIP` | `false` | optional; accept self-signed certs (iKuai 4.0.310+ forces HTTPS) |
| `IKUAI_PORT` | `3000` | listen port inside the container (baked into the image) |
| `TZ` | `Asia/Shanghai` | timezone (baked into the image); affects the 03:00 prune and displayed times |
| `IKUAIVIEW_DATA_DIR` | `/data` | SQLite + `settings.json` location (baked into the image) |
| `IKUAIVIEW_ASSET_DIR` | `./dist` | static asset directory (baked into the image) |
| `IKUAIVIEW_POLL_SECONDS` | `10` | collection interval (seconds) |

### Web config (`/admin`)

Gear icon at the top-right, right of the theme toggle:

- **Connection status** — online state, firmware version, WAN IP, device count, last poll time
- **iKuai connection** — host / port / scheme / credentials / self-signed certs, with a "test connection" button
- **Collection & retention** — poll interval, probe interval, retention (fixed 48–72 h, not adjustable)
- **Storage** — DB size, per-table row counts, last and next prune time

---

## 🗄️ Storage

Only tables the dashboard actually reads are kept; everything else is collected live on every poll:

| Table | Content |
|---|---|
| `interface_samples` | per-interface rate/byte samples (the only source of the rate chart) |
| `traffic_gaps` | collection gaps, so an outage is not charted as zero traffic |
| `counter_checkpoints` | counter baselines used to detect router reboots |
| `device_identity` | IP → name / real MAC cache |
| `device_overrides` | user-defined device names |

Retention: **48–72 h aligned to calendar days, pruned once a day at 03:00**. The 03:00 run deletes anything before "midnight minus two days", so the DB always holds 2–3 calendar days. Steady-state size is 1–3 MB; even a full year stays under 100 MB.

---

## 📁 Project Structure

```
ikuaiview/
├── cmd/ikuaiview/          # entrypoint: wires config / storage / collector / httpapi
├── internal/
│   ├── config/             # settings load/save/validate, env seeding
│   ├── ikuai/              # iKuai read-only client, parsers, latency probes, device identity
│   ├── collector/          # poll loop, reboot detection, daily prune, WS broadcast
│   ├── storage/            # SQLite schema / samples / prune / device cache
│   ├── domain/             # snapshot domain models
│   └── httpapi/            # REST + WebSocket + static assets
├── dist/                   # prebuilt frontend (frozen artifact, served as-is)
├── docs/SINGLE-CONTAINER.md
├── Dockerfile
└── docker-compose.yml
```

> `dist/` is a **frozen prebuilt artifact** matching what the dashboard actually renders. The Vue sources that produced it are not included (see commit `0497411` for the historical sources). Frontend tweaks go into the standalone files under `dist/assets/`.

---

## 🔌 API

No authentication; LAN only.

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/api/health` | health check |
| `GET` | `/api/status` | system / gateway / device snapshot |
| `GET` | `/api/metrics-lite` | 5-field mini metrics, **CORS enabled** (see below) |
| `GET` | `/api/traffic?range=1H` / `24H` | rate history |
| `GET` | `/api/storage` | DB size, row counts, prune timing |
| `POST` | `/api/storage/prune` | prune now |
| `GET` / `PUT` | `/api/config` | read / partial-update settings |
| `POST` | `/api/config/test-connection` | test iKuai connectivity |
| `GET` | `/api/devices` | device list |
| `GET` / `PUT` | `/api/probes` | latency targets |
| `WS` | `/ws` | `snapshot` / `update` / `connection_status` frames |

> Behind a reverse proxy (Lucky / Nginx) that does not forward WebSocket, the page automatically falls back to same-origin `/api/status` polling every 2 seconds, so the dashboard still shows data.

### 📊 Mini metrics endpoint (CORS enabled)

For **external pages** — an OpenWrt LuCI overlay bar, a local HTML file, another dashboard.
Five fields, ~100 bytes, CORS headers on every response, so a cross-origin `fetch` just works
and no reverse proxy is needed to inject headers.

```bash
curl -D - -H "Origin: http://example.com" http://<host>:3000/api/metrics-lite
```

```json
{"cpu":40.3,"mem":46.0,"download_bps":386088,"upload_bps":3125904,"ts":"2026-12-05T04:07:31.124Z"}
```

| Field | Meaning |
|---|---|
| `cpu` | CPU load percentage — same source as `system.cpu_load` in `/api/status`, one decimal |
| `mem` | Memory percentage `(total_memory − free_memory) / total_memory × 100`, one decimal; `null` when `total_memory` is 0 |
| `download_bps` / `upload_bps` | Sum of all WAN rates in **bytes per second**: `/api/status` `isp.download_bps` / `isp.upload_bps` divided by 8. Matches the iKuai panel (100 KB/s there = 102400 here) |
| `ts` | Sample time (UTC, millisecond precision) |

- Values are read straight from the latest in-memory snapshot: **no extra collection, no DB
  query, no additional iKuai API calls** — the collector already refreshes CPU / memory / rates
  once per second (two light read-only calls, nothing written to SQLite), so these are
  second-by-second values that stay in sync with the iKuai panel.
- Before the first sample the four metrics are `null`; the HTTP status is still 200.
- CORS is limited to this endpoint: `Access-Control-Allow-Origin: *`,
  `Allow-Methods: GET, OPTIONS`, `Allow-Headers: *`, and `OPTIONS` preflight returns `204`.
  Write endpoints (`/api/config`, `/api/storage/prune`, …) send **no** CORS headers.
- From the browser:

```js
const m = await fetch('http://192.168.1.10:3000/api/metrics-lite').then((r) => r.json());
console.log(`CPU ${m.cpu}% / MEM ${m.mem}% / down ${m.download_bps} B/s up ${m.upload_bps} B/s`);
```

---

## 🔧 Troubleshooting

| Symptom | Fix |
|---|---|
| Blank page / 404 | Ensure `IKUAIVIEW_ASSET_DIR=./dist` and that `/app/dist` exists in the image |
| Connection test fails with `x509` | Tick "allow self-signed" in `/admin`, or set `IKUAI_INSECURE_SKIP=true` |
| `code 1003 Access denied` | That endpoint is not whitelisted for the read-only account; this project only uses `sysstat` / `homepage` / `monitor_iface` / `monitor_lanip` / `dhcp_server` / `dhcp_lease` / `arp` / `dnat` |
| CPU / memory always 0 | Confirm iKuai ≥ 4.0.318; the legacy exporter could not collect these, this project's `sysstat` path does not depend on it |
| Times off by 8 hours | The container must have `TZ=Asia/Shanghai` |
| Port already in use | Change the left side of `"3000:3000"` in compose; keep the right side at 3000 |
| Want a clean slate | Stop the container, delete `./data`, start again — schema is recreated |

---

## 🧪 Testing

```bash
go vet ./...
go test ./...
gofmt -l ./cmd ./internal
```

Coverage: prune policy (calendar-day boundary / 03:00 trigger), duration formatting, version fallback, iKuai response parsing, device de-duplication with IP-first matching, latency target definitions.

---

## 📄 License

[MIT](LICENSE), same as the original project.

---

## 🙏 Acknowledgments

- Dashboard UI comes from the original [lzylipu/ikuaiview](https://github.com/lzylipu/ikuaiview) and is kept byte-identical
- Collection semantics (latency targets, usage accounting, device-name correction) follow the original `gateway.py`
