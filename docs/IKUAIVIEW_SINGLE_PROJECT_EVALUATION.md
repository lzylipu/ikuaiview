# iKuaiView 单项目集成评估报告

> 评估日期：2026-12-03  
> 评估对象：`lzylipu/ikuaiview` 当前代码、现有 `jakes/ikuai-exporter:latest` 与 `prom/prometheus:latest` 三件套、公开可借鉴项目  
> 报告性质：架构与实施评估，不直接实施功能改造

## 1. 结论摘要

建议将 iKuaiView 演进为**单容器、单 SQLite、单采集会话**的 iKuai 专用监控面板：采集、实时推送、历史存储、历史查询和前端展示全部收敛到当前项目。

但实施上不应一次性删除 exporter 与 Prometheus，而应分三步：

1. **先直采**：在 iKuaiView 内增加 iKuai `sysstat`、`monitor_iface`、`monitor_lanip` 的统一采集层，CPU、内存、网速和终端数据不再只依赖 exporter。
2. **再持久化**：把系统资源、WAN 速率和终端累计写入 SQLite；用 SQLite 聚合表替代 Prometheus 的 1 小时 / 24 小时历史查询。
3. **最后退场**：确认新存储连续运行并通过验收后，移除 exporter 与 Prometheus 容器；保留 `/metrics` 仅作为可选兼容端点，而不是主数据链路。

这条路线比“长期维护 exporter fork + Prometheus”更符合当前项目状态，也比“一次性重写整个项目”风险更低。

---

## 2. 当前项目实际依赖关系

### 2.1 当前运行拓扑

```text
iKuai
  ├─ /Action/login + /Action/call
  │    ├─ iKuaiView gateway.py 直接采集
  │    │    ├─ dhcp_static / arp / monitor_lanip
  │    │    ├─ wan / dnat / dhcp_server / monitor_iface
  │    │    ├─ sysstat 连接数
  │    │    └─ homepage 月度用量
  │    └─ jakes/ikuai-exporter
  │         └─ /metrics：CPU、内存、uptime、设备流量、接口流量
  │
  └─ Prometheus
       └─ 每 30 秒抓 exporter，保存 WAN 速率时序
              ↓
         iKuaiView /api/traffic
              ↓
         Vue 流量历史图
```

### 2.2 exporter 在当前面板中承担的功能

`gateway.py` 的 `fetch_exporter_metrics()` 当前解析以下指标：

| 类别 | Prometheus 指标 | 在 iKuaiView 中的用途 |
|---|---|---|
| CPU | `ikuai_cpu_usage_ratio{id="core/N"}` | 首屏 CPU 百分比、各核平均值 |
| 内存 | `ikuai_memory_size_bytes` | 总内存 |
| 内存 | `ikuai_memory_usage_bytes` | 已用内存、内存百分比 |
| 在线数 | `ikuai_device_count` | 在线终端数量 |
| 运行时长 | `ikuai_uptime{id="host"}` | 路由器运行时长；重启判定 |
| 版本 | `ikuai_version` | 固件版本字符串 |
| 接口 | `ikuai_iface_info` | WAN 名称、IP、协议、接口列表 |
| 实时速率 | `ikuai_network_*_kbytes_per_second` | WAN/LAN 实时上下行 |
| 累计流量 | `ikuai_network_*_bytes` | WAN 和终端累计字节 |
| 连接数 | `ikuai_network_conn_count` | 主机和终端连接数 |
| 设备 | `ikuai_device_info` | 设备 IP、MAC、在线集合 |

也就是说，exporter 并非只提供 CPU/内存；当前面板的**设备在线集合、终端累计字节、WAN/LAN 实时速率、接口信息和 uptime**也都经由 `/metrics` 进入面板。

### 2.3 Prometheus 在当前面板中承担的功能

Prometheus 当前只承担一个明确职责：为 `/api/traffic` 提供历史 WAN 速率查询。

查询指标：

```promql
ikuai_network_recv_kbytes_per_second{id="iface/wan1"}
ikuai_network_send_kbytes_per_second{id="iface/wan1"}
```

查询路径：

```text
GET /api/traffic
  → Prometheus /api/v1/query_range
  → 按 10s bucket 取窗口峰值
  → 与进程内 _chart_ring 合并
  → 返回 schema_version=4
```

当前同时存在两级历史缓存：

1. **进程内 `_chart_ring`**：10 秒一个点，默认最多 8640 点，即约 24 小时；服务重启即丢失。
2. **Prometheus TSDB**：持久保存，重启不丢；`/api/traffic` 每次都尝试读取，用来补齐 ring 之外的 1h / 24h 数据。

前端已经具备独立的流量历史页、范围选择、接口选择和 schema v4 解析，所以**去掉 Prometheus 不需要重做前端历史功能**；主要工作在后端存储和查询层。

### 2.4 SQLite 当前已经承担的功能

当前 `ikuaiview.db` 已有：

- `iface_daily_bytes`：接口每日字节；
- `device_monthly_bytes`：终端月度累计；
- `reboot_baseline`：跨 iKuai 重启的终端字节基线；
- `system_boot_track`：路由器启动记录。

因此项目已经不是“面板套 Prometheus”的简单前端，已有完整的后端数据库、采集会话、WebSocket 和持久化基础。

---

## 3. 当前问题成因判断

### 3.1 CPU / 内存失效而网速仍正常

`jakeslee/ikuai-exporter` 当前对系统状态采用固定结构解析：

- CPU 假定每一项是带 `%` 的字符串，并强制去掉最后一个字符；
- 内存假定存在 `total / available / cached / buffers`；
- 任一强类型字段反序列化失败，可能使整个 `sysStat` 模块失败。

新版 iKuai 的字段格式或单位变化后，最可能的结果是：

- CPU 字符串格式改变，固定截位解析失真或报错；
- 内存字段改名或结构改变，强类型反序列化失败；
- `sysStat` 整体失败，CPU 和内存同时缺失；
- `monitor_iface` / `monitor_lanip` 未变，因此网速和设备列表仍正常。

这与当前现象吻合。准确修改仍需以新版 iKuai 的原始脱敏响应为准，不能只按猜测修改解析器。

### 3.2 当前直采链路已经有雏形，但只取了连接数

`gateway.py` 已经请求：

```json
{"func_name":"sysstat","param":{"TYPE":"verinfo,cpu,memory,stream"}}
```

但当前只从中读取 TCP / UDP / ICMP 连接数，CPU、内存和部分 stream 字段没有进入统一数据结构。这是新增直采时最合适的接入点，不需要再引入另一套会话管理。

---

## 4. 可借鉴的开源实现

### 4.1 jakeslee/ikuai-exporter

- 地址：<https://github.com/jakeslee/ikuai-exporter>
- 许可证：LGPL-3.0
- 用途：iKuai 4.x API、认证、Prometheus 指标定义、系统状态和接口采集参考。
- 借鉴内容：字段语义、指标单位、`iface/wan1` 与 `host` 的区别、CPU/内存结构、接口/终端采集流程。
- 局限：强类型结构与固定 CPU 字符串解析对固件升级敏感；引入其代码到 MIT 项目时需注意 LGPL 边界。

**建议借鉴协议与字段语义，不建议直接复制大段实现。**

### 4.2 unDefFtr/RouterView

- 地址：<https://github.com/unDefFtr/RouterView>
- 许可证：MIT
- 架构：Rust/Axum 后端 + Vue 前端 + SQLite + REST + WebSocket。
- 最有价值的做法：定义厂商中立的 `RouterBackend` trait 和 `RouterData`，厂商原始响应只在 backend/transform 层解析，上层 poller、存储、WebSocket 不依赖厂商字段。
- 其 SQLite 流量模型比本报告的简化表结构更完整：`traffic_samples` 保存原始区间样本，`traffic_rollups` 保存分钟/小时聚合，`traffic_gaps` 显式记录采集中断，`counter_checkpoints` 保存累计计数器差分状态；默认原始数据保留 7 天、总数据保留 90 天，并按批次清理过期样本。
- 其查询层默认返回约 1200 点、最多限制 5000 点、最大查询范围 90 天，并计算 coverage/completeness。这些边界适合借鉴到 iKuaiView 的范围查询和响应限流中。
- 对当前项目的启发：iKuaiView 可把 `gateway.py` 逐步拆成：
  - `IKuaiClient`：认证与 `/Action/call`；
  - `IKuaiBackend`：完整采集快照；
  - `transform`：iKuai 原始字段 → 面板中立模型；
  - `repository`：SQLite 持久化与范围聚合；
  - `poller`：按频率调度；
  - `api/ws`：对前端输出稳定协议。

### 4.3 vgate-project/monitor-etl

- 历史定位：把 iKuai API 翻译为 Netdata 兼容接口。
- 可借鉴：API → 中立/兼容指标层的转换思路，以及 `md5_hex` 登录方式。
- 核查状态：截至 2026-12-03，公开地址 <https://github.com/vgate-project/monitor-etl> 返回 404，无法核验其当前源码、许可证和字段映射，因此本报告不把其具体实现作为依据。
- 不建议作为新架构基础：其目标仍是 Netdata 兼容，与当前面板的 SQLite 和 schema v4 目标不匹配。

### 4.4 其他值得参考的通用项目

| 项目 | 借鉴点 | 是否适合直接引入 |
|---|---|---|
| Grafana Mimir / VictoriaMetrics | Prometheus PromQL、标签和降采样模型 | 过重，不适合单路由器家庭场景 |
| TimescaleDB | SQL 超表、连续聚合、保留策略 | PostgreSQL 依赖过重 |
| ClickHouse | 高压缩时序和长期聚合 | 对单设备明显过重 |
| SQLite + UPSERT | 轻量持久化、事务、本地部署 | **最适合当前项目** |
| Netdata | 指标语义、采集失败降级、图表数据模型 | 借鉴设计，不引入整套运行时 |

### 4.5 最终选型

**采用 SQLite，不引入新的数据库服务。**

理由：

- 已有 SQLite 连接、事务和迁移机制；
- 单设备、十几到几十台终端，数据量很小；
- 目标只需 1 小时 / 24 小时及更长范围曲线；
- 单容器部署与备份最简单；
- Python 标准库已经支持，无需新增数据库客户端依赖。

---

## 5. 建议的目标架构

```text
                    ┌─────────────────────────┐
                    │ iKuai API Client        │
                    │ login / session / call  │
                    └────────────┬────────────┘
                                 │ 原始响应
                    ┌────────────▼────────────┐
                    │ IKuaiBackend + Transform│
                    │ CPU/内存/速率/设备/接口 │
                    └────────────┬────────────┘
                                 │ 统一 Snapshot
                    ┌────────────▼────────────┐
                    │ Poller / Scheduler      │
                    │ fast 5s / normal 30s   │
                    │ / slow 300s             │
                    └──────┬───────────┬──────┘
                           │           │
                 ┌─────────▼───┐   ┌───▼──────────┐
                 │ SQLite      │   │ Snapshot Cache│
                 │ raw/rollup  │   │ last-good    │
                 └─────────┬───┘   └───┬──────────┘
                           │           │
                    ┌──────▼───────────▼──────┐
                    │ REST + WebSocket         │
                    │ stable schema v4         │
                    └────────────┬────────────┘
                                 │
                              Vue Panel
```

### 5.1 中立数据模型

建议后端统一为类似以下结构：

```json
{
  "sample_time": {"unix_ms": 0, "monotonic": 0},
  "system": {
    "cpu_load": 0.25,
    "cpu_cores": [0.20, 0.30],
    "total_memory": 0,
    "free_memory": 0,
    "used_memory": 0,
    "uptime_seconds": 0,
    "version": "",
    "model": ""
  },
  "interfaces": [
    {"id": "wan1", "rx_bps": 0, "tx_bps": 0, "rx_bytes": 0, "tx_bytes": 0}
  ],
  "devices": [],
  "connections": {"total": 0, "tcp": 0, "udp": 0, "icmp": 0}
}
```

关键原则：CPU、内存等暂时不支持的字段应为 `null`，不能伪装为 0。

### 5.2 采集调度

按数据变化速度和接口开销分层：

| 任务 | 建议频率 | iKuai 接口 | 存储策略 |
|---|---:|---|---|
| CPU、内存、uptime、连接数 | 5～10 秒 | `sysstat` | 原始 30 秒或 60 秒落库 |
| WAN/LAN 实时速率 | 5～10 秒 | `monitor_iface` | 原始 10 秒落库；查询时聚合 |
| 在线终端和终端速率 | 10～15 秒 | `monitor_lanip` | 在线状态不必每秒落库 |
| DHCP/ARP/备注 | 30～60 秒 | `dhcp_static`、`arp` | 元数据缓存 + 变化写入 |
| WAN/DNAT/DHCP 服务 | 30～60 秒 | `wan`、`dnat`、`dhcp_server` | 配置快照或仅缓存 |
| 首页月用量 | 5 分钟 | `homepage` | 5 分钟一次即可 |

`sysstat` 实测约 50ms，通常不是性能瓶颈；真正需要避免的是 `homepage`（约 1.1 秒、170KB）进入高频路径，以及每条 WebSocket 消息独立登录/回源。

### 5.3 统一 session 与回源控制

当前 exporter 的 `/metrics` 是 pull-on-request；多客户端或 WebSocket 高频访问会放大 API 调用。收敛到 iKuaiView 后应改为：

- 一个后台 poller 负责回源；
- 多个浏览器只消费缓存和 WebSocket；
- 一个 iKuai session；
- session 过期时只重登一次；
- 前端请求频率不能决定 iKuai 请求频率。

这会同时解决兼容性和请求放大问题。

---

## 6. SQLite 历史存储设计

### 6.1 建议表结构

#### 系统资源原始采样

```sql
CREATE TABLE system_samples (
    ts_ms INTEGER NOT NULL,
    cpu_load REAL,
    cpu_cores_json TEXT,
    mem_total_bytes INTEGER,
    mem_free_bytes INTEGER,
    mem_used_bytes INTEGER,
    uptime_seconds INTEGER,
    source TEXT NOT NULL,
    PRIMARY KEY (ts_ms)
);
```

#### 接口速率原始采样

```sql
CREATE TABLE interface_samples (
    ts_ms INTEGER NOT NULL,
    interface_id TEXT NOT NULL,
    rx_bps INTEGER NOT NULL,
    tx_bps INTEGER NOT NULL,
    rx_bytes INTEGER NOT NULL,
    tx_bytes INTEGER NOT NULL,
    PRIMARY KEY (ts_ms, interface_id)
);
```

同时建议借鉴 RouterView 的三个辅助结构：

```sql
-- 聚合表：1m/5m/1h 等粒度
CREATE TABLE traffic_rollups (
    interface_id TEXT NOT NULL,
    bucket_start_ms INTEGER NOT NULL,
    bucket_size_ms INTEGER NOT NULL,
    rx_peak_bps INTEGER NOT NULL,
    tx_peak_bps INTEGER NOT NULL,
    rx_avg_bps INTEGER NOT NULL,
    tx_avg_bps INTEGER NOT NULL,
    sample_count INTEGER NOT NULL,
    PRIMARY KEY (interface_id, bucket_start_ms, bucket_size_ms)
);

-- 显式缺口：服务重启、接口离线、采集失败
CREATE TABLE traffic_gaps (
    interface_id TEXT NOT NULL,
    started_at_ms INTEGER NOT NULL,
    ended_at_ms INTEGER NOT NULL,
    reason TEXT NOT NULL,
    PRIMARY KEY (interface_id, started_at_ms)
);

-- 累计计数器检查点：处理计数器回绕与路由器重启
CREATE TABLE counter_checkpoints (
    interface_id TEXT NOT NULL,
    rx_counter INTEGER NOT NULL,
    tx_counter INTEGER NOT NULL,
    observed_at_ms INTEGER NOT NULL,
    reboot_marker TEXT,
    PRIMARY KEY (interface_id)
);
```

`traffic_gaps` 很重要：缺失数据不能插值为零流量；`counter_checkpoints` 用于在累计计数器重置或回绕时中止无意义的差分计算。

#### 终端累计采样

```sql
CREATE TABLE device_samples (
    ts_ms INTEGER NOT NULL,
    ip TEXT NOT NULL,
    mac TEXT,
    name TEXT,
    rx_bps INTEGER NOT NULL,
    tx_bps INTEGER NOT NULL,
    rx_bytes INTEGER NOT NULL,
    tx_bytes INTEGER NOT NULL,
    online INTEGER NOT NULL,
    PRIMARY KEY (ts_ms, ip)
);
```

现有 `device_monthly_bytes` 和 `reboot_baseline` 可以继续承担月度账本与跨重启修正；`device_samples` 主要承担历史查询。

### 6.2 查询与聚合

对于 1 小时 / 24 小时：

- 直接查原始表；
- 按目标 bucket 聚合；
- 流量图继续使用窗口峰值，保持当前 UI 的视觉语义；
- 缺失区间返回 gap，而不是补 0。

对于 7 天 / 30 天：

- 建立分钟、小时聚合表；
- 原始数据保留 7～30 天；
- 分钟聚合保留 1 年；
- 小时聚合长期保留。

可使用 SQLite UPSERT + `INSERT ... SELECT ... GROUP BY` 做 rollup，不必引入独立调度框架。

### 6.3 容量估算

假设：

- 系统采样：每 30 秒一条，约 2880 条/天；
- 接口采样：每 10 秒一条，约 8640 条/天；
- 终端采样：每 10 秒、20 台设备，约 172800 条/天。

即使按每行约 100～200 字节估算，一年也只是数十到数百 MB 量级，SQLite 完全能够承担。通过 rollup 和删除原始数据可进一步降低占用。

---

## 7. `/api/traffic` 替换设计

当前前端已经接受 schema v4，因此后端只需保持响应结构不变：

- `router`
- `interface`
- `wan_interfaces`
- `points`
- `interval_secs`
- `bucket_size_ms`
- `totals`
- `coverage`

后端内部改为：

```text
/api/traffic
  → 参数校验
  → SQLite 查询 interface_samples
  → 按 bucket 聚合峰值
  → 合并内存 ring（仅用于极近端实时补点）
  → 计算 totals / coverage / gap_count
  → 返回原有 schema v4
```

这样：

- 前端 API 类型与流量历史页无需重写；
- Prometheus 查询代码可删除；
- 1h / 24h 数据在 iKuaiView 重启后仍保留；
- 数据来源统一，未来 CPU/内存历史也可沿用同一查询层。

需要修正一个现有问题：当前后端主要按 `wan_name` 读取，而前端已经支持 `interface_id`。新实现应优先使用 `interface_id`，否则才回退到 `wan_name`，否则多 WAN 场景会混淆。

---

## 8. CPU / 内存直采的实现要求

### 8.1 兼容解析，而不是替换成单一格式

CPU 解析器应接受：

- `"15%"`；
- `"15"`；
- `15`；
- `15.0`；
- `{"usage": 15}`；
- `{"value": "15%"}`。

内存解析器应接受：

- `total / available / free / used / cached / buffers` 的任意有效组合；
- 字节、KiB、MiB 等单位；
- 数值字符串；
- 缺失字段返回 `null`，而不是 0。

### 8.2 数值语义

- CPU 统一保存为 0～1 的 ratio；
- 内存统一保存为 bytes；
- 网速统一保存为 bytes/s；
- 原始 iKuai 单位只在 transform 层处理。

这样可以避免当前 exporter 中 KB/s 与 bytes/s 的混用问题。

### 8.3 降级策略

每项数据独立降级，不让一个字段拖垮整个采集：

```text
iKuai 直采 → exporter（过渡期）→ last-good → null + 采集状态
```

建议快照中增加采集元信息：

```json
{
  "collection": {
    "source": "ikuai_api",
    "cpu_source": "ikuai_api",
    "memory_source": "ikuai_api",
    "traffic_source": "ikuai_api",
    "stale": false,
    "last_error": null
  }
}
```

---

## 9. 建议代码结构

当前 `gateway.py` 已超过 2000 行，继续直接往里面加功能会让采集、存储、HTTP 和 WebSocket 相互缠绕。建议按以下边界拆分，但不必立刻改成 Rust：

```text
backend/
  ikuai/
    client.py       # login、session、call、错误码处理
    backend.py      # 一次采集生成完整 Snapshot
    transform.py    # iKuai 原始字段 → 中立模型
    parsers.py      # CPU/内存/单位兼容解析
  storage/
    sqlite.py       # schema、migration、upsert
    traffic.py      # 时间范围、bucket、rollup
    devices.py      # 月度累计与重启基线
  services/
    poller.py       # fast / normal / slow 调度
    snapshot.py     # 缓存、last-good、采集状态
  api/
    rest.py
    websocket.py
  main.py
```

第一阶段可保持 Python 标准库实现，不引入 Web 框架；先把逻辑边界拆清，再决定是否需要 FastAPI/Axum。

---

## 10. 分阶段实施方案

### 阶段 0：建立新版响应样本与测试夹具

- 采集新版 iKuai 的脱敏 `sysstat`、`monitor_iface`、`monitor_lanip` 响应；
- 固化为 JSON fixture；
- 为 CPU、内存、单位和字段缺失写解析测试；
- 记录 exporter 当前输出作为过渡期对照。

**验收**：同一份 fixture 能稳定解析出 CPU、内存、速率、uptime 和连接数。

### 阶段 1：新增 iKuai 直采后端，保留 exporter

- 新增 `IKuaiClient` 和 `IKuaiBackend`；
- CPU、内存、接口速率、uptime 改为 API 主源；
- exporter 暂作回退；
- 前端协议不变；
- 增加采集来源和错误状态。

**验收**：停掉 exporter，CPU、内存、网速、设备、接口仍可正常显示。

### 阶段 2：SQLite 原始采样与历史查询

- 新增 system/interface/device samples 表；
- 统一 poller 落库；
- `/api/traffic` 优先查 SQLite；
- Prometheus 暂作回退或只做并行对照；
- 校验 1h / 24h 点数、峰值、gap、coverage 和 totals。

**验收**：重启 iKuaiView 后历史曲线仍存在，且与 Prometheus 并行采样误差在可接受范围内。

### 阶段 3：移除 Prometheus

- 删除 `query_range` 依赖；
- Compose 只保留 iKuaiView；
- 增加 rollup 与保留策略；
- 更新 README、部署脚本和镜像说明。

**验收**：单容器运行，1h / 24h / 7d / 30d 查询正常，重启不丢历史。

### 阶段 4：决定是否保留 exporter

默认建议移除。若未来仍需标准 `/metrics`，可以：

- 在 iKuaiView 内提供可选 Prometheus exposition 端点；或
- 单独维护一个极薄的 exporter adapter，复用同一采集服务。

不建议再长期依赖独立 exporter 的 `/metrics` 作为主数据源。

---

## 11. 工作量与风险评估

| 项目 | 复杂度 | 预计改动量 | 主要风险 |
|---|---:|---:|---|
| CPU/内存兼容解析 | 中 | 0.5～1 天 | 新版真实响应结构未知 |
| API 直采后端 | 中 | 1～2 天 | 与现有设备元数据逻辑合并 |
| SQLite 系统/接口采样 | 中 | 1～2 天 | 采样频率、磁盘增长 |
| `/api/traffic` SQLite 查询 | 中 | 1～2 天 | 多 WAN 与 bucket 语义一致性 |
| 前端适配 | 低 | 0.5～1 天 | 主要增加 null/stale 展示 |
| 删除 Prometheus/Exporter | 低 | 0.5～1 天 | 部署升级与回退 |
| 模块化重构 | 中高 | 2～4 天 | 行为回归，需要充分测试 |

### 主要风险

1. **新版字段格式未知**：必须先拿到真实脱敏响应再定解析器。
2. **多 WAN 标识不一致**：当前代码混用 `wan1`、`iface/wan1` 和 `interface_id`，整合时需统一。
3. **速率单位混用**：exporter 是 KB/s，内部目标统一为 bytes/s。
4. **峰值语义变化**：现有图使用窗口峰值，不是均值；替换存储后必须保持。
5. **空值与零混淆**：采集失败不能写 0，否则历史曲线出现假谷值。
6. **服务重启期间的数据缺口**：需要明确显示 gap 和 coverage。
7. **删除 exporter 时遗漏终端累计依赖**：必须先让 `monitor_lanip` 的累计字节直接驱动现有月度账本。

---

## 12. 项目后续方向建议

### 推荐定位

将 iKuaiView 从“Grafana 替代面板 + exporter 适配层”明确定位为：

> **iKuai 专用、自包含、可长期独立维护的路由器监控面板。**

核心竞争力不应是通用 Prometheus 生态，而应是：

- 对 iKuai 各版本 API 的适配；
- 对国内家庭网络场景的设备识别和统计；
- 更适合手机和局域网的轻量 UI；
- 单容器、低资源、无外部数据库；
- 采集失败可诊断、数据来源透明；
- 月度用量和终端累计不因 iKuai 重启丢失。

### 技术路线选择

| 路线 | 结论 |
|---|---|
| 继续三件套并长期等作者更新 | 不推荐，已发生 CPU/内存兼容问题 |
| 长期 fork exporter + Prometheus | 可行但偏重，不符合单项目目标 |
| 在 iKuaiView 内直采，保留 SQLite | **推荐** |
| 一次性重写成 Rust/Axum | 暂不推荐，先用 Python 完成边界拆分 |
| 引入 TimescaleDB/ClickHouse | 不推荐，部署复杂度与收益不匹配 |

### 最终建议

优先实施“阶段 0 + 阶段 1”，先让面板具备不依赖 exporter 的完整实时数据能力；随后实施阶段 2，把历史曲线也收回 SQLite。完成后，项目即可从三件套真正收敛成单项目，而且前端大部分工作可以保留。

---

## 13. 附：关键代码位置

| 功能 | 当前实现位置 |
|---|---|
| exporter / Prometheus 配置 | `gateway.py:19-20` |
| iKuai session 与调用 | `gateway.py:487-528` 附近 |
| 现有 sysstat 连接数直采 | `gateway.py:695-706` |
| exporter 指标解析 | `gateway.py:946-1191` |
| 终端月度累计与重启修正 | `gateway.py:1199-1333` |
| 内存 ring 速率采样 | `gateway.py:104-156` |
| Prometheus 历史查询 | `gateway.py:1893-1988` |
| schema v4 响应 | `gateway.py:2053-2104` |
| 前端历史 API | `frontend/src/api/index.ts:438-714` |
| 前端历史图 | `frontend/src/components/dashboard/TrafficChart.vue` |
| 前端历史页 | `frontend/src/views/TrafficView.vue` |
| Compose 三件套 | `docker-compose.yml` |
