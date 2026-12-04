# iKuaiView 单项目技术栈与工程结构建议

> 结论日期：2026-12-03  
> 目标：一个项目、一个容器、一个 SQLite，覆盖 iKuai 采集、CPU/内存、实时网速、1 小时/24 小时历史、REST/WebSocket 和 Vue 前端。

## 1. 先把几个概念说清楚

### Rust、Go、Python 是什么

它们是后端编程语言：

- **Python**：动态语言，当前 iKuaiView 后端使用；开发快、调试简单，标准库自带 HTTP 和 SQLite。
- **Go**：静态编译语言；单文件部署、并发模型简单、内存占用低，适合常驻采集服务。
- **Rust**：静态编译语言；内存安全、并发性能好，但开发和维护成本最高。

### “写成 Rust 那种格式”是什么意思

我上一份报告里的“Rust 格式”并不是说项目必须用 Rust，也不是指某一种文件后缀。准确说，指的是采用 RouterView 一类成熟项目体现出的**工程结构**：

```text
后端入口
├── HTTP 路由和中间件
├── API 处理器
├── WebSocket 推送
├── 采集调度器
├── iKuai 协议适配器
├── 厂商原始数据转换层
├── SQLite 存储层
└── 配置与生命周期管理
```

这种结构可以用 Python、Go 或 Rust 实现。对于当前项目，真正值得借鉴的是：

1. 厂商原始字段只在一个 adapter/transform 层解析；
2. 采集调度与 HTTP 请求分离；
3. 数据库写入与 API 查询分离；
4. 原始采样、聚合、缺口分别建模；
5. 统一配置、启动、关闭和健康检查；
6. 前端只依赖稳定的 JSON/WebSocket 协议。

### REST 是什么

REST 是前后端之间的一种 API 约定，不是编程语言。例如：

```text
GET  /api/status
GET  /api/devices
GET  /api/interfaces
GET  /api/traffic?start=...&end=...&interface_id=wan1
GET  /api/system/history?range=1h
WS   /ws
```

它与 Go、Rust、Python 没有绑定关系。无论后端用哪种语言，REST 都一样。WebSocket 则负责把实时快照推送给页面，避免浏览器每隔几秒重复请求所有数据。

## 2. 参考项目对比

### 2.1 RouterView：与当前目标最接近

项目：<https://github.com/unDefFtr/RouterView>

- Rust + Axum + Vue + SQLite + REST/WebSocket。
- 后台轮询路由器，将流量历史存入 SQLite。
- 厂商中立 `RouterBackend` trait 和 `RouterData` 中间模型。
- 原始样本 `traffic_samples`、聚合 `traffic_rollups`、缺口 `traffic_gaps`、累计计数器检查点 `counter_checkpoints` 分层存储。
- 查询层计算 coverage/completeness，并限制最大点数和查询时间范围。
- 明确区分采集、数据库维护、实时推送和 API。

**结论**：架构最值得借鉴，但不必照抄 Rust 语言或 RouterOS 特有逻辑。

### 2.2 ikuai-exporter：协议与字段参考

项目：<https://github.com/jakeslee/ikuai-exporter>

- Go 实现，负责 iKuai API 采集和 Prometheus 指标输出。
- 对 iKuai 4.x 的 session、sysstat、interface、lanDevice 字段定义最有参考价值。
- 使用 Go 的 iKuai API 类型库，说明“用 Go 做 iKuai 采集”是成熟路径。
- 其问题是强类型字段和固定 CPU 字符串解析对固件变化敏感。

**结论**：借鉴 iKuai 协议与字段语义；新后端需要容忍版本差异，不能原样复制其解析假设。

### 2.3 Uptime Kuma：单项目交互范式参考

项目：<https://github.com/louislam/uptime-kuma>

- Vue 3 + Node.js 后端 + SQLite + WebSocket，是一个成熟的一体化自托管监控项目。
- 页面主要通过 Socket.IO 实时更新，REST 用于配置、查询和初始数据。
- 前端体验、状态管理和实时推送方式值得参考。

**结论**：iKuaiView 继续使用 Vue 是合理的；实时数据可采用“REST 初始快照 + WebSocket 增量更新”。

### 2.4 Go 的工程范式参考

项目：<https://github.com/go-chi/chi>

- 轻量、模块化、标准库兼容的 Go HTTP 路由。
- 路由、中间件、业务处理器和数据库层可以自然分开。
- Go 官方 `net/http` 从新版本起已支持方法路由和路径参数，轻量项目甚至不必额外引入框架。

**结论**：如果选择 Go，可以从标准库起步；只有路由分组、文档生成等需求确实增加时再使用 chi。

## 3. Python、Go、Rust 对当前项目的比较

| 维度 | Python | Go | Rust |
|---|---|---|---|
| 当前代码复用 | 最高 | 需要重写后端 | 需要重写后端 |
| iKuai API 调试速度 | 最快 | 快 | 中等 |
| 单文件/小镜像部署 | 一般 | 很好 | 很好 |
| 常驻服务资源占用 | 一般 | 很低 | 很低 |
| 并发采集与 WebSocket | 够用 | 很适合 | 很适合 |
| SQLite 支持 | 标准库自带 | 需选择驱动 | 需选择驱动 |
| 开发维护成本 | 低 | 中 | 高 |
| 编译检查 | 弱 | 强 | 强 |
| 团队后续接手 | 容易 | 容易 | 相对困难 |
| 当前项目适配度 | 高 | 高 | 中 |

### 为什么现在不推荐 Rust

Rust 的并发和内存安全很好，RouterView 也证明它适合监控项目。但是当前 iKuaiView 已有大量可工作的 Python 后端逻辑和完整 Vue 前端。此时整体切换 Rust，会同时引入：

- iKuai API 解析层重写；
- SQLite 模型重写；
- HTTP/WebSocket 重写；
- 大量所有权、异步 trait 和生命周期复杂度；
- 更高测试和维护成本。

这些成本并不会让 CPU、内存或网速采集变得更准确。它适合“项目从零开始且明确追求最高可靠性和并发能力”的场景，不适合当前以功能整合和快速交付为核心的目标。

### 为什么也不建议继续把 Python 全写在一个文件里

语言本身不是主要问题，主要问题是当前 `gateway.py` 同时承担：

- iKuai 登录和 API 调用；
- 原始数据解析；
- exporter 文本解析；
- Prometheus 查询；
- SQLite 初始化和写入；
- HTTP 路由；
- WebSocket 推送；
- 静态文件分发；
- 登录和权限逻辑。

继续往这个文件增加采集器、rollup、gap 和测试，会让后续维护越来越困难。

## 4. 最终推荐：Go 后端 + Vue 前端 + SQLite

综合网络项目实践和当前代码状态，推荐最终技术栈：

```text
后端：Go
HTTP：标准库 net/http（按需使用 chi）
WebSocket：成熟的轻量 Go WebSocket 库
SQLite：纯 Go 或 CGO SQLite 驱动
前端：现有 Vue 3 + Pinia + ECharts
采集：统一 iKuai session + 分层调度
部署：一个 Docker 镜像、一个数据目录
```

### 为什么最终选 Go

1. **最符合单项目目标**：编译为一个小程序，与 Vue 静态文件一起装进一个镜像。
2. **适合常驻服务**：低内存、低 CPU，NAS、树莓派和普通家用服务器都轻松运行。
3. **并发模型简单**：HTTP、WebSocket、采集任务和数据库维护可以用 goroutine 清楚分离。
4. **iKuai 已有成熟先例**：ikuai-exporter 就是 Go，可参考其协议客户端和字段定义。
5. **比重写 Rust 更经济**：Go 的工程复杂度明显低于 Rust，同时满足性能和部署要求。
6. **前端可以完整保留**：Vue/ECharts/Pinia 和 API 类型不需要推倒重来。
7. **测试更容易**：Go 的静态类型、接口和并发原语适合建立稳定的后端边界。

### 推荐依赖策略

- HTTP：先用 `net/http`；若路由分组与 OpenAPI 文档收益明显，再引入 `chi`。
- SQLite：优先纯 Go 驱动，避免 CGO 破坏静态编译和跨架构构建；如果驱动兼容性不足，再评估 CGO。
- WebSocket：选维护活跃、实现简洁的库，不自己手写帧协议。
- JSON：优先标准库；只有确实需要复杂生成代码时再引入代码生成工具。
- 日志：优先标准库 `log/slog`。
- 配置：环境变量 + 结构体配置解析。

原则是依赖越少越好。这个项目不需要 ORM、微服务框架、消息队列或 Kubernetes。

## 5. 建议的 Go 项目结构

```text
ikuaiview/
├── cmd/
│   └── ikuaiview/
│       └── main.go              # 进程入口、配置、优雅退出
├── internal/
│   ├── config/
│   │   └── config.go            # 环境变量和默认值
│   ├── ikuai/
│   │   ├── client.go            # login、session、call、错误码
│   │   ├── backend.go           # 完整采集快照
│   │   ├── transform.go         # 原始响应 → 中立模型
│   │   └── parsers.go           # CPU/内存/单位兼容解析
│   ├── domain/
│   │   ├── snapshot.go          # SystemSnapshot、InterfaceSnapshot
│   │   └── traffic.go           # 历史点、coverage、gap
│   ├── collector/
│   │   ├── scheduler.go         # fast/normal/slow 三档调度
│   │   └── snapshot_cache.go    # 最新快照与 last-good
│   ├── storage/
│   │   ├── db.go                # 打开、迁移、WAL、事务
│   │   ├── system.go            # 系统资源采样
│   │   ├── traffic.go           # 接口采样、rollup、gap
│   │   └── devices.go           # 设备历史与月度累计
│   ├── httpapi/
│   │   ├── router.go            # 路由注册
│   │   ├── middleware.go        # request id、认证、日志
│   │   ├── status.go
│   │   ├── devices.go
│   │   ├── traffic.go
│   │   └── system.go
│   ├── realtime/
│   │   ├── hub.go               # 客户端连接管理
│   │   └── publisher.go         # 快照广播
│   └── web/
│       └── embed.go             # 嵌入 Vue 静态资源
├── frontend/                    # 保留现有 Vue 3 工程
├── migrations/                  # SQL 数据库迁移
├── Dockerfile
├── docker-compose.yml
└── go.mod
```

这才是我从 RouterView 等项目借鉴的“格式”：不是把文件改成 `.rs`，而是把职责拆开。

## 6. API 设计建议

### 6.1 实时状态

```http
GET /api/status
```

返回当前统一快照：

```json
{
  "collected_at_ms": 0,
  "system": {
    "cpu_load": 0.25,
    "cpu_cores": [0.20, 0.30],
    "total_memory": 0,
    "free_memory": 0,
    "used_memory": 0,
    "uptime_seconds": 0,
    "version": ""
  },
  "interfaces": [],
  "devices": [],
  "connections": {},
  "collection": {
    "source": "ikuai_api",
    "stale": false,
    "last_error": null
  }
}
```

### 6.2 历史数据

```http
GET /api/traffic?interface_id=wan1&start=...&end=...
GET /api/system/history?range=1h
```

流量接口继续保持当前 schema v4，避免破坏已有前端。CPU/内存历史可以新增接口，但建议使用相同的时间范围、bucket、coverage 约定。

### 6.3 REST 与 WebSocket 分工

```text
REST：
- 页面首次加载
- 历史范围查询
- 设备备注和设置修改
- 运维状态查询

WebSocket：
- 最新系统状态
- 实时上下行速率
- 在线设备变化
- 采集健康状态
```

不要让每个浏览器客户端自己触发一次 iKuai 回源。后端应只有一个 poller；所有客户端共享同一份最新快照。

## 7. 采集模型建议

参照 RouterView 的分层，但按 iKuai 接口开销分成三档：

```text
fast（5～10 秒）
├── sysstat：CPU、内存、uptime、连接数
└── monitor_iface：接口实时速率

normal（30 秒）
├── monitor_lanip：在线设备和终端流量
├── dhcp_static / arp：DHCP 与设备元数据
└── wan / dnat / dhcp_server：网络配置

slow（5 分钟）
└── homepage：月度和首页统计
```

采集规则：

- 一个共享 iKuai session；
- session 过期后统一重登一次；
- 每类数据独立失败，不能因为 CPU 字段异常而丢弃网速；
- 采集失败保存 last-good，但必须标记 stale；
- 缺失区间写 gap，不能补 0；
- 原始计数器和实时速率分开处理；
- 路由器重启时通过 uptime/boot marker 处理计数器回绕。

## 8. SQLite 模型建议

保留当前已有账本表，同时增加：

```text
system_samples          # CPU、内存、uptime
interface_samples       # 各接口速率和累计计数
device_samples          # 终端速率、在线状态、累计流量
traffic_rollups         # 分钟/小时聚合
traffic_gaps            # 采集中断或接口离线
counter_checkpoints     # 累计计数器与重启标记
```

索引以查询路径为中心：

```sql
CREATE INDEX idx_interface_samples_scope_time
ON interface_samples(interface_id, ts_ms);

CREATE INDEX idx_system_samples_time
ON system_samples(ts_ms);

CREATE INDEX idx_traffic_rollups_scope_time
ON traffic_rollups(interface_id, bucket_start_ms, bucket_size_ms);
```

写入使用短事务和批量 UPSERT；查询根据时间范围选择原始表或 rollup，不在每次 API 请求时扫描全库。

## 9. Docker 部署形态

目标 Compose 只保留一个服务：

```yaml
services:
  ikuaiview:
    image: lzylipu/ikuaiview:latest
    restart: unless-stopped
    environment:
      IKUAI_URL: "${IKUAI_URL}"
      IKUAI_USERNAME: "${IKUAI_USERNAME}"
      IKUAI_PASSWORD: "${IKUAI_PASSWORD}"
      IKUAI_PORT: "3000"
      IKUAIVIEW_DATA_DIR: "/data"
    volumes:
      - ./data:/data
    ports:
      - "3000:3000"
```

最终镜像包含：

```text
ikuaiview 二进制
Vue 静态资源
SQLite 数据库目录
```

不再包含：

```text
ikuai-exporter
prometheus
prometheus-data
```

## 10. 迁移路线

### 第一阶段：保持现有前端和 API

先把 Go 后端做成兼容层：

- 复刻当前 `/api/status`、`/api/devices`、`/api/traffic` 等协议；
- 先接现有 SQLite 数据；
- 对照 Python 版本输出，验证前端无感知。

### 第二阶段：接入原生 iKuai 采集

- 实现登录和 session；
- 接入 sysstat、monitor_iface、monitor_lanip；
- 建立统一 Snapshot；
- 停止依赖 exporter。

### 第三阶段：建立历史存储

- 创建 system/interface/device samples；
- `/api/traffic` 改为 SQLite 查询；
- 保留 Prometheus 一段时间做并行对照；
- 确认点数、峰值、coverage 和 totals 一致。

### 第四阶段：删除旧组件

- 删除 Compose 中的 exporter 和 Prometheus；
- 删除 Python gateway；
- 更新 README、镜像和升级说明；
- 完成单容器验收。

## 11. 最终决策表

| 问题 | 决定 |
|---|---|
| 单项目是否意味着单语言？ | 不意味着；前端 Vue、后端 Go 属于同一个仓库和一个镜像 |
| 是否一定要用 Rust？ | 不需要；Rust 是可选实现语言，不是架构标准 |
| 是否继续用 Python？ | 可作为过渡和回退实现，但最终推荐 Go |
| 是否用 Go？ | **是，作为最终后端语言** |
| 数据库用什么？ | SQLite，单文件、单服务 |
| HTTP 怎么写？ | REST 提供查询与配置，WebSocket 提供实时推送 |
| 前端是否重写？ | 不重写，继续 Vue 3 + Pinia + ECharts |
| 是否引入 ORM？ | 不需要，参数化 SQL 和小型 repository 足够 |
| 是否引入微服务？ | 不需要，单进程单容器即可 |
| 是否保留 Prometheus？ | 过渡期保留，完成 SQLite 历史切换后删除 |
| 是否保留 exporter？ | 过渡期保留，Go 直采验收后删除 |

## 12. 一句话结论

**最优方案不是“把项目改成 Rust”，而是把 iKuaiView 改成一个 Go + Vue + SQLite 的单仓库、单镜像监控项目：Go 负责 iKuai 采集、调度、REST、WebSocket 和数据库，Vue 保留现有界面，SQLite 承担全部历史数据；RouterView 借鉴分层和存储模型，ikuai-exporter 借鉴 iKuai 协议，Uptime Kuma 借鉴实时交互。**
