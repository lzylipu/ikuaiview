# Changelog

## v1.1.3 — 2026-12-27

### 🐛 反代阻断 WebSocket 时看板空白

- 新增 `dist/assets/ws-fallback.js`：原生 `/ws` 握手失败或中途断开时，自动改为同源
  轮询 `/api/status`（2 秒一次），把同样的 `snapshot` 消息喂给前端，看板不再只剩空值。
- 直接访问后端时仍优先走原生 WebSocket，不改变现有实时推送行为。

## v1.1.2 — 2026-12-05

### ⚡ 实时量改为 1 秒刷新（对齐爱快面板）

- 采集器新增「实时通道」：两次完整采集之间，每秒调一次 `sysstat TYPE=cpu,memory` 和
  `monitor_iface TYPE=iface_stream`，把 CPU / 内存 / 各接口瞬时速率合并进内存快照并推送 WebSocket。
- 只碰内存，不写 SQLite：设备列表、DHCP、流量记账、历史曲线仍按完整采集间隔（默认 10 秒）。
- `/api/metrics-lite` 和 `/api/status` 因此都是秒级数据，看板也不再 10 秒一跳。
- 悬浮条脚本回到 1 秒轮询（带在途请求保护，网络抖动时不会堆叠请求）。

## v1.1.1 — 2026-12-05

### 🐛 修正 `/api/metrics-lite` 速率单位（比爱快面板大 8 倍）

- 内部 `RxBps`/`TxBps` 是**位/秒**（爱快的 `download`/`upload` 是字节/秒，采集时 ×8），
  冻结的看板前端自己会 ÷8 再按 1024 进位，所以看板本身是对的。
- 新端点直接把内部值当字节/秒输出，导致外部脚本显示的速率正好是爱快面板的 8 倍
  （275 KB/s 被显示成 2.2 MB/s）。现在 `/api/metrics-lite` 输出 ÷8 后的字节/秒。
- 口径仍是同一份快照、同一个 `wanRateTotals()`，只是单位换算放在服务端。
- 测试改为断言 lite = `/api/status` 的 `isp.*` ÷ 8，并校验爱快口径的绝对值。

## v1.1.0 — 2026-12-05

### ✨ 新增 `/api/metrics-lite`（跨域可用的极简指标）

- 5 个字段、约 100 字节：`cpu` / `mem` / `download_bps` / `upload_bps` / `ts`
- 供 OpenWrt LuCI 悬浮条、本地 HTML、其它面板**直接跨源 fetch**，不再需要反代补响应头
- 口径与 `/api/status` 同源：`cpu` = `system.cpu_load`（×100，1 位小数），
  `mem` = `(total_memory − free_memory) / total_memory × 100`（1 位小数，`total_memory` 为 0 时 `null`），
  速率 = `isp.download_bps` / `isp.upload_bps`（两个端点共用 `wanRateTotals()`）
- 只读内存里那份最新快照：不触发采集、不查库、不增加爱快请求
- 取不到数据时指标为 `null`，HTTP 仍 200
- CORS 只开在这个端点：`Allow-Origin: *`、`Allow-Methods: GET, OPTIONS`、`Allow-Headers: *`，
  `OPTIONS` 预检返回 `204`；写接口一律不带 CORS 头
- 新增表驱动测试：与 `dashboardPayload` 同源一致、`total_memory == 0` → `mem: null`、
  OPTIONS 预检、CORS 头、空快照、非 GET/OPTIONS → 405

### 🧹 清理

- `dashboardPayload` 删掉只累加、从不读取的 `totalDown` / `totalUp`
- `/api/status`、`/api/traffic`、`/ws` 的响应结构与数值不变；前端 dist 未重编译

## v1.0.3 — 2026-12-05

### 🐛 版本号来源改为仓库 VERSION 文件

- `/api/health` 明明打了 `-X` 却仍显示 `dev`（BuildKit 层缓存把旧的编译层复用了）。
  改为构建时用 `VERSION` 文件内容生成 `internal/version/version.go`，不再依赖链接参数，
  镜像里的版本号必定和仓库 VERSION 一致。

## v1.0.2 — 2026-12-05

### 🚀 部署简化

- 零配置启动：`docker run -d --name ikuaiview --restart always -p 3000:3000 -v $(pwd)/data:/data lzylipu/ikuaiview:latest`
  - 端口、时区、数据目录、前端目录的默认值全部在镜像里，不再需要任何环境变量
  - `IKUAI_*` 只在想跳过 `/admin` 时才用
- `docker-compose.yml` 精简为端口 + 卷 + 日志上限，`.env` 变成可选项（不再要求 `cp .env.example .env`）

### 🧹 清理与修复

- 删除无用的配置项与遗留环境变量：`IKUAIVIEW_METADATA_POLL_SECONDS`、`IKUAIVIEW_HOMEPAGE_TTL`、`IKUAIVIEW_WS_PUSH_SECONDS`
- 删除无效开关「允许明文 HTTP 连接」——该值从来没被任何逻辑读取，纯摆设
- `PUT /api/config` 的 `requires_restart` 恒为空：连接参数是热加载的，之前会把已保存的字段列出来让界面误报「需要重启」
- `/api/health` 的版本号改为构建期注入（之前硬编码 `2.0.0`，与 `VERSION` 不一致）
- 启动日志里的 `/settings` 提示改为 `/admin`
- 「保存连接」不再要求先测试成功：直接保存会提示未验证，不再出现按钮点不动
- 清理内部临时文档，文档里的示例地址改为通用的 `192.168.1.1`

## v1.0.0 — 2026-12-05

### 🏗️ 架构：三容器 → 单容器

- 移除 `jakes/ikuai-exporter` + `prom/prometheus`，改为 Go 后端直连爱快只读 HTTP API（`/Action/call`）
- 移除 `gateway.py`（约 10 万字符 Python 网关）、`prometheus/`、`scripts/bootstrap.sh`
- 单个 27 MB 镜像：`golang:1.24-alpine` 静态编译 → `alpine:3.21` 运行；无 CGO、无 Python、无 nginx
- 采集结果落 SQLite（`modernc.org/sqlite`），前端静态文件由 Go 进程直接托管

### 📡 采集（适配爱快 4.0.318）

- `sysstat TYPE=verinfo,cpu,memory,disk,stream,uptime` → CPU / 内存 / 磁盘 / 上下行 / 运行时长 / 固件版本
- `homepage TYPE=all` → PPPoE 拨号时长与连接时间、ISP、DNS、连接数分项、本月用量
- `monitor_iface` / `monitor_lanip` → 接口速率与终端明细
- `dhcp_server` / `dnat` → DHCP 地址池余量、端口转发规则（60 秒 TTL）
- `dhcp_lease` + `arp` → 按 IP 纠正终端名称与真实 MAC，落 `device_identity` 缓存

### 🗄️ 存储收敛

- 只保留 `interface_samples` / `traffic_gaps` / `counter_checkpoints` / `device_identity` / `device_overrides`
- 删除 `system_samples` / `device_samples` / `isp_samples` / `traffic_rollups` 并 VACUUM（8.0 MB → 0.72 MB）
- 保留策略：按自然日 48–72 小时，每天 03:00 清理一次（自然日对齐，约 51 小时数据）

### 🎨 前端（冻结产物，未重编译）

- `dist/` 与历史版本逐字节一致，仅 `index.html` 增加 3 行引用
- 新增 `dist/assets/config-entry.js`：右上角齿轮按钮 → `/admin`
- 新增 `dist/admin.html`：后端直接托管的独立配置页（无 Vue 路由改动）
- 新增 `dist/assets/display-fix.css` / `display-fix.js`：窄窗口 WAN 排版修正 + 系统卡片路由器图标
- 运行时长格式对齐旧版 `_fmt_duration_cn`：`1天5小时` / `3小时12分`

### 🔌 接口

- REST：`/api/health`、`/api/status`、`/api/traffic`、`/api/storage`、`/api/storage/prune`、`/api/config`、`/api/config/test-connection`、`/api/devices`、`/api/probes`
- WebSocket：`/ws` 推送 `snapshot` / `update` / `connection_status`
- 无鉴权（单机自用），用于替代旧版 `/api/auth/*` 登录体系

## v0.37.2 — 2026-08-06

### UI（仅移动端）
- DNS tag：`@media ≤820` 一行两个、`gap:5px`、右顶格；桌面仍 v036 两行堆叠

## v0.37.1 — 2026-08-06

### 修复：公网/网关/DNS/总连接桌面+移动不显示
- **根因1**：`index.html` 入口 `index-RXv015.js` 与 `DashboardView` 静态 `import index-B2SGRze5.js` 形成双模块，Pinia store 分裂（WS 写入一份，卡片读另一份默认值）
- **根因2**：identity 字段 Vue 绑定在部分更新路径未落到 DOM
- **修复**：
  - 所有 chunk 统一 `import` 唯一入口 `index-RXv015.js`
  - `index-B2SGRze5.js` / `index-Bl7HeTzf.js` 改为 re-export 薄 shim（禁止再放完整副本）
  - snapshot/update 后 `_syncIdentityDom` 把公网/网关/DNS/总连接写入 DOM（不改布局）
- 测试机 `192.168.1.10:9190` 桌面 1440 + 移动 390 DOM 双验绿

## v037 — 2026-08-06

### 数据保真（不改页面布局）
- gateway：公网 IP / 本月用量 / 总连接 / 终端列表 **last-good**，exporter 半残或空值不再盖掉好数据
- 总连接优先 `ikuai_extra.connections`（TCP+UDP+ICMP），其次 host_conns / 设备 conns
- 前端 store：`ikuai_extra` 入正式类型与 dashboard store；snapshot/update **空值不覆盖**
- dist 双入口合并为单模块入口（见 v0.37.1）

## v036 — 2026-08-05

### UI
- DNS 两行显示、右顶格、不压字（`dns-list` 纵向 + `dns-tag` 右对齐）

## v035 — 2026-08-05

### UI
- WAN 卡片去掉无用「线路」状态块（桌面+移动）
- WAN 各行高度与行距统一（以 dial-grid 37px / gap 10px 为基准）
- 移动端 identity / usage / dial / metrics / connection 同级结构保持

### 数据逻辑
- 流量 live 点裁剪跟随 1H/24H（不再写死 6H）
- `/api/traffic` coverage.completeness 按真实有点跨度计算

### 仓库
- 附带 `frontend/` Vue3 源码，便于二次编译
- 清洗上游品牌文案残留，统一为 iKuaiView / iKuai
- 默认采集间隔 5s（可用环境变量调到 1s）
