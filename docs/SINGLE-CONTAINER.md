# 单容器版说明（v1.0.1，2026-12-05）

目标：把原来的「exporter + 存储 + 展示」三件套收成**一个容器**，同时**前端展示保持 GitHub 9 月最后一版（0497411）的产物不变**。

## 1. 前端：原样不动

`dist/` 直接取自 GitHub `origin/main`（0497411，2026-09-05）的构建产物，**没有重新编译**。

逐文件 MD5 对比结果：GitHub 版 238 个文件里 **237 个字节完全一致**，唯一的差异是：

| 文件 | 变化 |
|---|---|
| `dist/index.html` | 增加 1 行齿轮按钮脚本 + 2 行显示修正引用 |
| `dist/assets/config-entry.js` | 新增（约 3KB），只在导航栏最右侧补一个齿轮按钮 |
| `dist/assets/display-fix.css` | 新增，窄窗口排版修正（设备表塌陷、WAN 身份行挤压、DNS 溢出）；**不碰版本号字号和栅格** |
| `dist/assets/display-fix.js` | 新增，窄屏断点切换后自动刷新一次；把系统卡片左上角的硬盘图标换成路由器图标；**不做版本号裁剪** |
| `dist/admin.html` | 新增，配置页（独立静态页，不属于 SPA 产物） |

所有 `assets/*.js`、`assets/*.css`、字体、图片**一个字节都没改**，没有改任何 Vue 组件、样式、路由或 store。

齿轮按钮用的是页面里现成的 `.icon-button` 样式（带 `data-v-e695946d` 作用域属性），位置在「主题切换」按钮右边，即导航栏最右端，点击整页跳转到 `/admin`。

## 2. 后端：一个 Go 二进制

- 采集：直连 iKuai 只读 HTTP API（`/Action/call`），适配 **4.0.318**
  - `sysstat TYPE=verinfo,cpu,memory,disk,stream,uptime` → CPU（数组百分比）、内存（KiB total/available）、磁盘、上下行速率、运行时长
  - `monitor_iface TYPE=all` → 各接口速率/累计、WAN IP/网关
  - `homepage TYPE=all` → PPPoE 拨号信息、ISP、DNS、连接数分项、终端名称/类型、本月用量
  - `monitor_lanip` → 终端流量明细、连接数
  - `dhcp_server` → DHCP 地址池（`addr_pool`）与剩余可用地址（`available`）
  - `dnat` → 端口映射规则（名称/内网地址端口/外网端口/协议）
  - `dhcp_lease`（退回 `dhcp_static`）+ `arp` → **IP ↔ 名称 ↔ 真实 MAC** 对应表，按 IP 合并后落 `device_identity` 表缓存
  - 这些是配置类数据，按 60 秒 TTL 刷新，失败时沿用上次结果

### 运行时长 / 版本号（与 GitHub 最后一版一致）

- 运行时长格式照抄旧版 `gateway.py` 的 `_fmt_duration_cn`：不到一天 `3小时12分`，满一天 `1天5小时`（不再带分钟、不带任何空格）
- 版本号直接用爱快 `verstring` 完整串，**后端不裁剪、前端不注入**；窄屏下由原版前端自己退回 `4.0.318 x64`，桌面端超过栏宽时由原版 `.truncate` 出省略号

### 设备名称 / MAC 纠正

主路由在 `monitor_lanip` 里看到的终端 MAC，常常是旁路由或 PVE 网桥的 MAC
（多台设备共用 `bc:24:11:00:00:01`），名字也都被统一成 `openwrt-lan`。后端因此每 60 秒
从 `dhcp_lease` 和 `arp` 拉一次按 IP 索引的对应表：

- 名字：租约表的 `termname` 优先，其次 ARP 的 `termname` / 主机名
- MAC：以 ARP 表为准（真实链路地址），租约表次之

抓到就写进 `device_identity`，抓不到继续用上一次的缓存；界面渲染时按 IP 覆盖，
IP 对不上（新设备）就照旧用实时数据。

### 延迟探测

沿用旧版 `gateway.py` 的口径，四个固定目标（地址只显示裸 IP / 域名，不带端口）：

| 目标 | 探测方式 |
|---|---|
| 阿里 DNS `223.5.5.5` | TCP connect :53（被过滤时退回真实 UDP 查询） |
| Google DNS `8.8.8.8` | TLS 握手（证书校验关闭，裸 IP 也能测） |
| GitHub `github.com` | TLS 握手 |
| YouTube `youtube.com` | 握手点 `www.youtube.com`（裸域不带证书） |

为什么国际目标必须用 TLS：旁路由的透明代理会立刻代答 TCP SYN，裸 TCP 只有 ~1ms 假值；
TLS 必须穿过完整代理链路跟目标协商成功才结束，这个数字是真实的。

- 存储：SQLite（单文件），写入 `IKUAIVIEW_DATA_DIR`（默认 `/data`）
  - **只存速率曲线要用的数据**：`interface_samples`（每接口一行）
  - 清理策略：**每天 03:00 清一次**，删掉「今天零点往前 2 天」之前的数据。
    例：4 号 03:00 清理时保留 2 号 00:00 之后，即 2 号、3 号全天 + 今天 3 小时 ≈ 51 小时；
    库内数据始终在 48–72 小时之间（手动点「立即清理」也按同一自然日边界）
  - CPU / 内存 / 终端流量 / 连接数 / 已记录用量 / DHCP / 端口映射 / 延迟 **不落盘**，
    每次采样直接读爱快上屏
  - 另存三张小表：`device_identity`（IP↔名称↔MAC）、`traffic_gaps`（采集空隙）、
    `counter_checkpoints`（重启检测）、`device_overrides`（用户改名）
  - 老版本的 `system_samples` / `device_samples` / `isp_samples` / `traffic_rollups`
    会在启动迁移里直接 DROP 并 VACUUM
- 服务：同一进程既提供 `/api/*`、`/ws`，也托管 `dist` 静态文件，无需 nginx

## 3. 配置页 `/admin`

后端附带的独立静态页（`dist/admin.html`），**不修改前端 SPA**，包含：

- 连接状态：爱快在线状态、固件版本、WAN 地址、终端数、最后采集时间（CPU / 内存 / 速率每秒刷新，设备列表 10 秒一轮）
- iKuai 连接：主机 / 端口 / HTTPS·HTTP / 用户名 / 密码（留空不修改）/ 允许自签证书，带「测试连接」
- 采集与保留：轮询间隔、探测间隔、数据保留（**固定按自然日保留 48–72 小时**，每天 03:00 清理，不可调）
- 数据存储：数据目录、数据库文件、库大小、各表记录数、保留窗口、设备名称缓存条数、「立即清理过期数据」

保存走 `PUT /api/config`（带 `expected_revision` 防并发），改完**热生效**，不重启容器。

## 4. 接口清单

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/health` | 健康检查 |
| GET | `/api/status` | 完整看板快照（和 WS snapshot 同结构） |
| GET | `/api/metrics-lite` | 5 字段极简指标，**带 CORS**，供外部页面跨源取数（见 §4.1） |
| GET | `/api/traffic?start=&end=&interface_id=` | 历史流量（schema_version 4） |
| GET/PUT | `/api/config` | 读取 / 增量保存配置 |
| POST | `/api/config/test-connection` | 不落库试登录 |
| GET/PUT/POST | `/api/probes`、`/api/probes/reset` | 延迟探测站点 |
| GET/PUT | `/api/devices`、`/api/devices/{mac}` | 设备改名/改类型 |
| GET | `/api/oui/lookup?macs=` | MAC 厂商（未内置库，返回 null） |
| GET | `/api/storage` | 存储用量/记录数 |
| POST | `/api/storage/prune` | 立即执行保留策略 |
| GET | `/api/auth/status`、`/api/auth/me` | 无登录，固定返回管理员 |
| WS | `/ws` | `snapshot` → `connection_status` → `update`（每次采集一帧） |

### 4.1 `/api/metrics-lite`（跨域只读）

外部页面（LuCI 悬浮条、本地 HTML、其它面板）跨源取数用，不用再挂反代补响应头。

```bash
curl -D - -H "Origin: http://example.com" http://<主机IP>:3000/api/metrics-lite
# {"cpu":40.3,"mem":46.0,"download_bps":386088,"upload_bps":3125904,"ts":"2026-12-05T04:07:31.124Z"}
```

| 字段 | 口径 |
|---|---|
| `cpu` | `system.cpu_load`（已 ×100），1 位小数 |
| `mem` | `(total_memory − free_memory) / total_memory × 100`，1 位小数；`total_memory` 为 0 → `null` |
| `download_bps` / `upload_bps` | `isp.download_bps` / `isp.upload_bps`（所有 WAN 口合计）÷ 8，单位**字节/秒**，与爱快面板 KB/s 对齐 |
| `ts` | 本次采样时间，UTC 毫秒 |

- 数据来自 `collector.Snapshot()` 那份内存快照，和 `/api/status` 走同一个 `wanRateTotals()`，
  不另行采集、不查库、不增加爱快请求。快照里的 CPU / 内存 / 速率由采集器的「实时通道」
  每秒刷新一次（2 个轻量只读调用：`sysstat TYPE=cpu,memory` + `monitor_iface TYPE=iface_stream`），
  设备列表、DHCP、流量记账仍按 10 秒的完整采集间隔走，历史曲线不受影响。
- 响应体约 100 字节；四个指标取不到时给 `null`，HTTP 仍 200。
- 响应头：`Access-Control-Allow-Origin: *`、`Access-Control-Allow-Methods: GET, OPTIONS`、
  `Access-Control-Allow-Headers: *`；`OPTIONS` 预检返回 `204`。非 GET/OPTIONS 返回 `405` + `Allow`。
- **CORS 只开在这一个端点**，写接口（`/api/config`、`/api/storage/prune` 等）一律不带。

## 5. 部署

**零配置启动**：镜像里已经带了端口（3000）、时区（Asia/Shanghai）、数据目录（/data）
和前端目录（/app/dist）的默认值，不需要任何环境变量。

```bash
docker run -d --name ikuaiview --restart always \
  -p 3000:3000 -v $(pwd)/data:/data \
  lzylipu/ikuaiview:latest
```

然后打开 `http://<主机IP>:3000`，点右上角齿轮进 `/admin`，填爱快地址、端口、账号密码，
点「保存连接」——立即生效，不用重启容器，也不需要 `.env` 文件。

想跳过配置页（无界面部署），再传这四个变量播种一次即可：

```yaml
environment:
  IKUAI_URL: "https://192.168.1.1"
  IKUAI_USERNAME: "api"
  IKUAI_PASSWORD: "change-me"
  IKUAI_INSECURE_SKIP: "true"
volumes:
  - ./data:/data
```

迁移：整个 `data/` 目录拷走即可（`ikuaiview.db` + `settings.json`）。

## 6. 存储占用（实测）

只存速率曲线之后，库体积跟终端数量无关，只跟「接口数 × 轮询频率 × 48 小时」有关。
2026-12-04 在测试机上按真实库统计：`interface_samples` 31.6 字节/行，
加主键和索引合计约 **71 字节/行**。

| 项 | 数值 |
|---|---|
| 每次轮询写入 | 2 行（LAN + WAN），约 142 字节 |
| 48 小时行数（10 秒轮询） | 34,560 行 |
| 48 小时稳态体积 | **≈ 2.5 MB（含索引）** |
| 实测 9,588 行时库体积 | 720 KB |

其他轮询间隔（48 小时稳态）：5 秒 ≈ 5 MB，30 秒 ≈ 0.9 MB。

日志：只有启动信息 + 每天一次 `retention prune`，约 5 KiB/天（≈ 1.8 MiB/年）；
compose 里已设 `json-file` 上限 10 MB × 3 个文件，异常刷日志也不会撑爆磁盘。
