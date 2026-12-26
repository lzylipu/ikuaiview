# 🛡️ iKuaiView — 爱快单容器看板

> 一个容器搞定：直连爱快只读 API 采集 → SQLite 落盘 → Vue 看板展示。

[**🇬🇧 English**](README_EN.md) ・ [部署文档](docs/SINGLE-CONTAINER.md)

![status](https://img.shields.io/badge/status-active-success)
![license](https://img.shields.io/badge/license-MIT-blue)
![go](https://img.shields.io/badge/Go-1.24-00ADD8?logo=go)
![docker](https://img.shields.io/badge/image-27MB-2496ED?logo=docker)
![firmware](https://img.shields.io/badge/iKuai-4.0.318-3f8cff)

---

## 📖 简介 / Overview

iKuaiView 把原本「ikuai-exporter + Prometheus + 看板」三件套压成一个容器：**Go 后端直连爱快只读 HTTP API**，自己算速率、自己写 SQLite、自己托管前端静态文件。没有 exporter、没有 Prometheus、没有 nginx，也没有用户登录。

适配爱快 **4.0.318**（x64）。旧版三件套在 4.0.310+ 上 CPU / 内存 / 磁盘采不到，本项目重写了数据采集层，不再依赖 `jakes/ikuai-exporter`。

It collapses the old 3-container stack (exporter + Prometheus + dashboard) into a **single 27 MB container**: a Go backend talks to the iKuai read-only HTTP API directly, computes rates itself, persists to SQLite, and serves the prebuilt Vue dashboard.

---

## ✨ 特性 / Features

- 🐳 **单容器**：`docker compose up -d` 即完成，镜像 27 MB（alpine + 静态 Go 二进制，无 CGO）
- 📊 **实时看板**：CPU / 内存 / 速率每秒刷新（对齐爱快面板），设备与流量记账 10 秒一轮；速率曲线 1 小时 / 24 小时
- 🖥️ **系统状态**：CPU、内存、磁盘、运行时长、固件版本（真实采集，非估算）
- 🌐 **WAN 详情**：PPPoE 拨号时长 / 连接时间、公网 IP、网关、DNS、ISP、上下行累计
- 📶 **终端列表**：每台设备的实时速率与累计流量，名称/MAC 由 DHCP 租约 + ARP 按 IP 纠正
- 🔌 **网络服务**：DHCP 地址池余量、端口转发规则
- 🩺 **延迟探测**：阿里 DNS / Google DNS / GitHub / YouTube 四个固定目标，颜色分级
- 🗄️ **自动收敛的存储**：只存看板真正读的数据，按自然日 48–72 小时滚动，每天 03:00 清理
- ⚙️ **网页配置**：右上角齿轮 → `/admin`，改完即生效，无需重启容器
- 🔓 **无账号体系**：局域网自用设备，开箱即用

---

## 🎨 界面与适配 / UI & Responsive

看板采用**两列四区**布局，尽量在一屏内把关键数字并排放下，不做长页面滚动：

| 区域 | 内容 |
|---|---|
| 左列上 | 系统状态：CPU、内存、磁盘、运行时长、固件版本 |
| 左列下 | 网络服务：WAN 详情、DHCP 地址池余量、端口转发规则 |
| 右列上 | 速率：上下行实时曲线（1 小时 / 24 小时） |
| 右列下 | 终端列表：每台设备的实时速率与累计流量 |

三档断点，全部写在 `DashboardView` 的样式里：

| 视口宽度 | 布局 |
|---|---|
| ≥ 821 px | 两列四区，桌面完整形态 |
| 471 – 820 px | 两列压缩，卡片间距与字号收紧，仍保持并排 |
| ≤ 470 px | 单列堆叠，卡片满宽，表格横向不溢出 |

其他界面行为：

- **右上角齿轮**进 `/admin`（配置页），旁边是明暗主题切换；两者都是纯前端状态，刷新不变。
- 速率每秒刷新一次（对齐爱快面板），设备列表与流量记账每 10 秒一轮，因此数字是「跳一下再停」而不是连续抖动。
- 快照带 `stale` 标记：本轮采集失败时接口会标出数据已过期，看板据此提示而不是无声显示旧值。

---

## 🚀 快速开始 / Quick Start

### 前置条件

- 一台能访问爱快管理页的 Linux / NAS / 软路由（x86_64 或 arm64）
- Docker 20.10+（`docker compose` 或 `docker-compose` 均可）
- 爱快管理页里建一个**只读账号**（系统设置 → 用户管理），并放行该账号的 API 权限

### 方式一：docker run（最短）

```bash
docker run -d --name ikuaiview --restart always \
  -p 3000:3000 -v $(pwd)/data:/data \
  lzylipu/ikuaiview:latest
```

打开 `http://<主机IP>:3000`，点右上角齿轮进 `/admin`，填爱快地址 + 账号密码，点「保存连接」。
**不用 `.env`、不用环境变量、不用重启容器**——端口、时区、数据目录的默认值都已经烘进镜像。

### 方式二：Compose（和上面等价）

```bash
git clone https://github.com/lzylipu/ikuaiview.git
cd ikuaiview
mkdir -p data
docker compose up -d
```

> 新版 Docker 用 `docker compose`，老版本用 `docker-compose`；两者都能直接跑仓库里的 `docker-compose.yml`。

### 只有想跳过配置页时才需要环境变量

```bash
docker run -d --name ikuaiview --restart always \
  -p 3000:3000 -v $(pwd)/data:/data \
  -e IKUAI_URL=https://192.168.1.1 -e IKUAI_USERNAME=api \
  -e IKUAI_PASSWORD=your-password -e IKUAI_INSECURE_SKIP=true \
  lzylipu/ikuaiview:latest
```

### 方式三：本地构建镜像

```bash
# 单架构，构建完直接打本地 tag
docker build -t ikuaiview:local .

# 多架构（需要 buildx，先建一次 builder）
docker buildx create --name ikuai-builder --use --bootstrap
docker buildx build \
  --platform linux/amd64,linux/arm64 \
  -t lzylipu/ikuaiview:latest \
  --push .
```

构建产物约 27 MB，两阶段：`golang:1.24-alpine` 编出静态二进制 → 拷进 `alpine:3.21`。

---

## ⚙️ 配置 / Configuration

环境变量**全部可选**，只在首次启动时作为初始值写入 `./data/settings.json`。日常使用不需要任何环境变量，直接在 `/admin` 页面配置即可，改完热生效。

| 变量 / Variable | 默认 / Default | 说明 / Description |
|---|---|---|
| `IKUAI_URL` | 空 | 可选。爱快地址，如 `https://192.168.1.1` |
| `IKUAI_USERNAME` | 空 | 可选。只读账号用户名 |
| `IKUAI_PASSWORD` | 空 | 可选。只读账号密码 |
| `IKUAI_INSECURE_SKIP` | `false` | 可选。允许自签证书（爱快 4.0.310+ 强制 HTTPS，通常需要 `true`；/admin 里也能勾） |
| `IKUAI_PORT` | `3000` | 容器内监听端口（镜像内已设） |
| `TZ` | `Asia/Shanghai` | 时区（镜像内已设），影响 03:00 清理与本机时间显示 |
| `IKUAIVIEW_DATA_DIR` | `/data` | SQLite 与 `settings.json` 存放目录（镜像内已设） |
| `IKUAIVIEW_ASSET_DIR` | `./dist` | 前端静态文件目录（镜像内已设，一般不用改） |
| `IKUAIVIEW_POLL_SECONDS` | `10` | 采集间隔（秒） |

### 网页配置（`/admin`）

看板右上角、主题切换按钮右边的齿轮图标进入：

- **连接状态**：爱快在线、固件版本、WAN 地址、终端数、最后采集时间
- **iKuai 连接**：主机 / 端口 / HTTPS / 账号 / 密码 / 自签证书，带「测试连接」
- **采集与数据保留**：轮询间隔、探测间隔、保留策略（固定 48–72 小时，不可调）
- **数据存储**：库大小、各表行数、上次清理、下次清理时间

---

## 🗄️ 数据存储 / Storage

只存**看板真正会读**的数据，其余全部实时采集：

| 表 | 内容 |
|---|---|
| `interface_samples` | 各接口速率/累计采样（速率曲线唯一数据源） |
| `traffic_gaps` | 采集中断区间（避免把断档当成 0 流量） |
| `counter_checkpoints` | 计数器基线，用于识别爱快重启 |
| `device_identity` | IP → 名称 / 真实 MAC 缓存 |
| `device_overrides` | 用户自定义设备名 |

保留策略：**按自然日保留 48–72 小时，每天 03:00 清理一次**。凌晨 3 点清理时删掉「今天零点往前 2 天」之前的数据，所以库里始终有 2～3 个自然日。稳态库大小约 1–3 MB，一年也长不到 100 MB。

---

## 📁 项目结构 / Project Structure

```
ikuaiview/
├── cmd/ikuaiview/          # 程序入口：装配 config / storage / collector / httpapi
├── internal/
│   ├── config/             # 设置读写、校验、环境变量播种
│   ├── ikuai/              # 爱快只读 API 客户端、解析、延迟探测、设备身份
│   ├── collector/          # 采集循环、重启检测、每日清理、WS 广播
│   ├── storage/            # SQLite 建表 / 采样 / 清理 / 设备缓存
│   ├── domain/             # 快照领域模型
│   └── httpapi/            # REST + WebSocket + 静态资源
├── dist/                   # 预编译前端（冻结产物，服务端直接托管）
├── docs/SINGLE-CONTAINER.md
├── Dockerfile
└── docker-compose.yml
```

> `dist/` 是**冻结的预编译产物**，与看板实际显示完全一致，仓库内不提供可重新编译它的 Vue 源码（历史源码见提交 `0497411`）。前端改动请直接改 `dist/assets/` 下的独立文件。

---

## 🔌 接口 / API

无鉴权，仅监听局域网。

| 方法 | 路径 | 说明 |
|---|---|---|
| `GET` | `/api/health` | 健康检查 |
| `GET` | `/api/status` | 系统/网关/终端快照 |
| `GET` | `/api/metrics-lite` | 5 字段极简指标，**跨域可用**（见下） |
| `GET` | `/api/traffic?range=1H` / `24H` | 速率曲线 |
| `GET` | `/api/storage` | 库大小、行数、清理时间 |
| `POST` | `/api/storage/prune` | 立即清理 |
| `GET` / `PUT` | `/api/config` | 读取/部分更新设置 |
| `POST` | `/api/config/test-connection` | 测试爱快连通性 |
| `GET` | `/api/devices` | 终端列表 |
| `GET` / `PUT` | `/api/probes` | 延迟目标 |
| `WS` | `/ws` | 实时推送 `snapshot` / `update` / `connection_status` |

> 经 Lucky / Nginx 等反向代理访问时，如果代理没有转发 WebSocket，前端会自动回退到同源 `/api/status` 轮询（2 秒一次），看板仍能正常显示数据。

### 📊 极简指标接口（跨域可用）/ Mini metrics (CORS)

给 OpenWrt LuCI 悬浮条、本地 HTML、其它面板这类**外部页面**用：只有 5 个字段、约 100 字节，
带 CORS 头，任意来源都能直接 `fetch`，不用再挂反代补响应头。

```bash
curl -D - -H "Origin: http://example.com" http://<主机IP>:3000/api/metrics-lite
```

```json
{"cpu":40.3,"mem":46.0,"download_bps":386088,"upload_bps":3125904,"ts":"2026-12-05T04:07:31.124Z"}
```

| 字段 / Field | 说明 / Meaning |
|---|---|
| `cpu` | CPU 占用百分比，与 `/api/status` 的 `system.cpu_load` 同源，1 位小数 |
| `mem` | 内存占用百分比 `(total_memory − free_memory) / total_memory × 100`，1 位小数；`total_memory` 为 0 时 `null` |
| `download_bps` / `upload_bps` | 所有 WAN 口速率合计，单位**字节/秒**：等于 `/api/status` 的 `isp.download_bps` / `isp.upload_bps` ÷ 8。和爱快面板显示的 KB/s 对得上（爱快 100 KB/s = 这里 102400） |
| `ts` | 本次采样时间（UTC，毫秒精度） |

- 数值直接取自内存里那份最新快照：**不触发采集、不查库、不增加爱快请求频率** —— 后端本来
  就每秒刷新一次 CPU / 内存 / 速率（只打 2 个轻量只读接口，不写数据库），所以这里拿到的就是秒级数据，和爱快面板同步。
- 还没采到数据时四个指标给 `null`，HTTP 仍然是 200。
- CORS 只开在这一个端点：`Access-Control-Allow-Origin: *`、`Allow-Methods: GET, OPTIONS`、
  `Allow-Headers: *`，预检 `OPTIONS` 返回 `204`。`/api/config`、`/api/storage/prune` 等写接口**不带** CORS 头。
- 浏览器里直接用：

```js
const m = await fetch('http://192.168.1.10:3000/api/metrics-lite').then((r) => r.json());
console.log(`CPU ${m.cpu}% / 内存 ${m.mem}% / ↓${m.download_bps} B/s ↑${m.upload_bps} B/s`);
```

---

## 🔧 故障排查 / Troubleshooting

| 现象 / Symptom | 处理 / Fix |
|---|---|
| 打开是空白页 / 404 | 确认 `IKUAIVIEW_ASSET_DIR=./dist`，镜像内 `/app/dist` 存在 |
| 连接测试失败 `x509` / 证书错误 | `/admin` 勾选「允许自签证书」，或设 `IKUAI_INSECURE_SKIP=true` |
| 登录返回 `code 1003 Access denied` | 该接口未对只读账号放行；本项目只用白名单接口（`sysstat` / `homepage` / `monitor_iface` / `monitor_lanip` / `dhcp_server` / `dhcp_lease` / `arp` / `dnat`） |
| CPU / 内存一直是 0 | 确认爱快 ≥ 4.0.318；旧版 exporter 采不到，本项目的 `sysstat` 采集不依赖它 |
| 时区差 8 小时 | 容器必须带 `TZ=Asia/Shanghai` |
| 端口被占 | 改 compose 的 `"3000:3000"` 左侧，右侧保持 3000 |
| 数据想清空重来 | 停容器 → 删 `./data` → 重启，会自动重建 |

---

## 🧪 测试 / Testing

```bash
go vet ./...
go test ./...
gofmt -l ./cmd ./internal
```

覆盖：清理策略（自然日边界 / 03:00 触发）、时长格式化、版本回退、爱快响应解析、设备去重与 IP 优先匹配、延迟目标定义。

---

## 📄 许可证 / License

[MIT](LICENSE) — 与原项目一致。

---

## 🙏 鸣谢 / Acknowledgments

- 前端看板 UI 来自原项目 [lzylipu/ikuaiview](https://github.com/lzylipu/ikuaiview) 的历史版本，保持原样未改动
- 采集逻辑参考原 `gateway.py` 的口径（延迟目标、用量统计、设备名称纠正）
