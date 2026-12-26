package collector

import (
	"context"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/lzylipu/ikuaiview/internal/domain"
	"github.com/lzylipu/ikuaiview/internal/ikuai"
	"github.com/lzylipu/ikuaiview/internal/storage"
)

// Runtime is the hot-reloadable part of the collector. The configuration page
// can change any of these values without restarting the container.
type Runtime struct {
	Backend    *ikuai.Backend
	Interval   time.Duration
	ProbeEvery time.Duration
	Targets    []ikuai.ProbeTarget
	GoodMS     int
	PoorMS     int
}

type Collector struct {
	store  *storage.Store
	logger *slog.Logger

	mu          sync.RWMutex
	rt          Runtime
	snapshot    domain.Snapshot
	lastCollect time.Time
	probedAt    time.Time
	probeResult []domain.LatencyProbe
	pruneResult storage.PruneResult
	lastPrune   time.Time

	// DHCP 租约里的 IP ↔ 名称 ↔ MAC 对应表。启动时从库里读出来，之后每
	// identityEvery 从爱快刷新一次，抓不到就继续用上一次的结果。
	identityMu  sync.RWMutex
	identities  []domain.DeviceIdentity
	identityTry time.Time

	listeners map[chan struct{}]struct{}
}

func New(store *storage.Store, logger *slog.Logger) *Collector {
	return &Collector{store: store, logger: logger, listeners: make(map[chan struct{}]struct{})}
}

// Configure swaps the router client, cadence, probes and retention without
// dropping the current snapshot.
func (c *Collector) Configure(rt Runtime) {
	if rt.Interval <= 0 {
		rt.Interval = 10 * time.Second
	}
	if rt.ProbeEvery <= 0 {
		rt.ProbeEvery = time.Minute
	}
	if len(rt.Targets) == 0 {
		rt.Targets = ikuai.DefaultProbeTargets()
	}
	c.mu.Lock()
	c.rt = rt
	c.mu.Unlock()
	c.loadIdentities()
}

const identityEvery = 60 * time.Second

// liveEvery 是两次完整采集之间刷新实时量的间隔。爱快面板本身就是秒级刷新，
// 这里跟它对齐；只打两个轻量只读接口，不写库。
const liveEvery = time.Second

// collectLive 把 CPU / 内存 / 接口瞬时速率合并进当前快照，并通知 WebSocket
// 客户端。完全不落盘，历史曲线仍按完整采集的间隔写入。
func (c *Collector) collectLive(ctx context.Context) {
	c.mu.RLock()
	backend := c.rt.Backend
	c.mu.RUnlock()
	if backend == nil {
		return
	}
	live, err := backend.CollectLive()
	if err != nil && live.CollectedAt.IsZero() {
		return
	}
	c.mu.Lock()
	// 只在本来就有快照时合并，避免首帧半成品覆盖完整数据。
	if !c.snapshot.CollectedAt.IsZero() {
		if live.System.CPULoad > 0 {
			c.snapshot.System.CPULoad = live.System.CPULoad
		}
		if live.System.TotalMemory > 0 {
			c.snapshot.System.TotalMemory = live.System.TotalMemory
			c.snapshot.System.FreeMemory = live.System.FreeMemory
			c.snapshot.System.MemoryUsed = live.System.MemoryUsed
			c.snapshot.System.MemoryTotalRaw = live.System.MemoryTotalRaw
			c.snapshot.System.MemoryFreeRaw = live.System.MemoryFreeRaw
		}
		applyLiveRates(c.snapshot.Interfaces, live.Interfaces)
		c.snapshot.CollectedAt = live.CollectedAt
	}
	c.mu.Unlock()
	c.notify()
}

// applyLiveRates 按接口名把最新的瞬时速率写回已有快照，其余字段（IP、拨号时长、
// ISP 等）保持完整采集时的值不动。
func applyLiveRates(current []domain.InterfaceSnapshot, live []domain.InterfaceSnapshot) {
	for index := range current {
		for _, item := range live {
			if item.ID != current[index].ID && item.Name != current[index].Name {
				continue
			}
			current[index].RxBps = item.RxBps
			current[index].TxBps = item.TxBps
			break
		}
	}
}

// loadIdentities rehydrates the DHCP identity cache from SQLite so that names
// and MACs survive a container restart even before the first router poll.
func (c *Collector) loadIdentities() {
	identities, err := c.store.DeviceIdentities(context.Background())
	if err != nil {
		c.logger.Warn("load device identities", "error", err)
		return
	}
	if len(identities) == 0 {
		return
	}
	c.identityMu.Lock()
	c.identities = identities
	c.identityMu.Unlock()
}

// refreshIdentities pulls the router's DHCP lease table. It is configuration
// data, not a counter, so once per minute is plenty.
func (c *Collector) refreshIdentities(ctx context.Context) {
	c.identityMu.RLock()
	last := c.identityTry
	c.identityMu.RUnlock()
	if !last.IsZero() && time.Since(last) < identityEvery {
		return
	}
	c.identityMu.Lock()
	c.identityTry = time.Now()
	c.identityMu.Unlock()

	c.mu.RLock()
	backend := c.rt.Backend
	c.mu.RUnlock()
	if backend == nil {
		return
	}
	identities, err := backend.FetchDeviceIdentities()
	if err != nil || len(identities) == 0 {
		// 抓不到就保留上一次的表，界面继续用缓存里的名字。
		if err != nil {
			c.logger.Warn("fetch dhcp identities", "error", err)
		}
		return
	}
	if err := c.store.SaveDeviceIdentities(ctx, identities); err != nil {
		c.logger.Error("save device identities", "error", err)
	}
	c.identityMu.Lock()
	previous := len(c.identities)
	c.identities = identities
	c.identityMu.Unlock()
	// 每分钟都会刷一次，只有条数变化才记日志，避免把日志刷大。
	if previous != len(identities) {
		c.logger.Info("device identities refreshed", "count", len(identities), "previous", previous)
	}
}

func (c *Collector) Start(ctx context.Context) {
	// 实时通道：每秒刷一次 CPU / 内存 / 接口速率，跟爱快面板同节拍。
	go func() {
		ticker := time.NewTicker(liveEvery)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.collectLive(ctx)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		c.tick(ctx)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				c.tick(ctx)
			}
		}
	}()
}

// Run collects once immediately and then follows the configured cadence.
func (c *Collector) tick(ctx context.Context) {
	c.mu.RLock()
	rt := c.rt
	lastCollect := c.lastCollect
	c.mu.RUnlock()
	if rt.Backend == nil {
		return
	}
	if lastCollect.IsZero() || time.Since(lastCollect) >= rt.Interval {
		c.collectAndStore(ctx)
	}
	if c.probeDue() {
		c.refreshProbes()
	}
	c.refreshIdentities(ctx)
	c.maybePrune(ctx)
}

func (c *Collector) probeDue() bool {
	c.mu.RLock()
	defer c.mu.RUnlock()
	if c.rt.ProbeEvery <= 0 {
		return false
	}
	return c.snapshot.Probes == nil || time.Since(c.probedAt) >= c.rt.ProbeEvery
}

func (c *Collector) refreshProbes() {
	c.mu.RLock()
	rt := c.rt
	c.mu.RUnlock()
	probes := ikuai.ProbeLatencyTargets(rt.Targets, rt.GoodMS, rt.PoorMS)
	c.mu.Lock()
	c.snapshot.Probes = probes
	c.probeResult = probes
	c.probedAt = time.Now()
	c.mu.Unlock()
	c.notify()
}

func (c *Collector) collectAndStore(ctx context.Context) {
	c.mu.RLock()
	backend := c.rt.Backend
	previous := cloneSnapshot(c.snapshot)
	c.mu.RUnlock()
	if backend == nil {
		return
	}
	snapshot, err := backend.Collect()
	if err != nil {
		c.logger.Warn("iKuai collection failed", "error", err)
		if !previous.CollectedAt.IsZero() {
			for _, item := range previous.Interfaces {
				if gapErr := c.store.RecordGap(ctx, item.ID, previous.CollectedAt.UnixMilli(), snapshot.CollectedAt.UnixMilli(), "collection_failed"); gapErr != nil {
					c.logger.Error("record traffic gap", "error", gapErr)
				}
			}
		}
	}
	// DHCP 租约里的名称/MAC 覆盖掉主路由看到的网桥 MAC 和 "openwrt-lan"。
	c.identityMu.RLock()
	identities := c.identities
	c.identityMu.RUnlock()
	ikuai.ApplyDeviceIdentities(&snapshot, identities)

	// 本月累计：爱快日统计落库 + 汇总（跨 PPPoE 重拨、跨重启都不断）。
	c.applyMonthlyUsage(ctx, &snapshot)

	c.mu.Lock()
	// Probe results are refreshed on their own cadence.
	snapshot.Probes = c.snapshot.Probes
	c.snapshot = snapshot
	c.lastCollect = snapshot.CollectedAt
	c.mu.Unlock()

	if err := c.store.SaveSnapshot(ctx, snapshot); err != nil {
		c.logger.Error("save snapshot", "error", err)
	}
	c.updateCheckpoints(ctx, snapshot)
	c.notify()
}

// updateCheckpoints tracks absolute byte counters so that a router reboot can
// be detected and recorded as a gap instead of a zero-rate sample.
func (c *Collector) updateCheckpoints(ctx context.Context, snapshot domain.Snapshot) {
	for _, item := range snapshot.Interfaces {
		previous, found, err := c.store.LoadCounterCheckpoint(ctx, item.ID)
		if err != nil {
			c.logger.Error("load counter checkpoint", "interface", item.ID, "error", err)
			continue
		}
		if found && storage.DetectCounterReset(previous, item.RxBytes, item.TxBytes) {
			c.logger.Warn("interface counter reset detected", "interface", item.ID)
			if gapErr := c.store.RecordGap(ctx, item.ID, previous.ObservedAt.UnixMilli(), snapshot.CollectedAt.UnixMilli(), "counter_reset"); gapErr != nil {
				c.logger.Error("record counter reset gap", "interface", item.ID, "error", gapErr)
			}
		}
		if err := c.store.SaveCounterCheckpoint(ctx, storage.CounterCheckpoint{
			InterfaceID: item.ID,
			RxCounter:   item.RxBytes,
			TxCounter:   item.TxBytes,
			ObservedAt:  snapshot.CollectedAt,
		}); err != nil {
			c.logger.Error("save counter checkpoint", "interface", item.ID, "error", err)
		}
	}
}

// pruneDue 判断今天 03:00 那一轮是否还没跑：取「最近一个已经过去的 03:00」，
// 上次清理早于它就说明需要清。
func pruneDue(now, last time.Time) bool {
	target := storage.NextPruneAt(now).AddDate(0, 0, -1)
	return last.Before(target)
}

func (c *Collector) maybePrune(ctx context.Context) {
	c.mu.RLock()
	last := c.lastPrune
	c.mu.RUnlock()
	if !pruneDue(time.Now(), last) {
		return
	}
	c.mu.Lock()
	c.lastPrune = time.Now()
	c.mu.Unlock()
	result, err := c.store.Prune(ctx)
	if err != nil {
		c.logger.Error("retention prune", "error", err)
		return
	}
	c.mu.Lock()
	c.pruneResult = result
	c.mu.Unlock()
	cutoff := time.UnixMilli(result.CutoffMS).Format("2006-01-02 15:04")
	c.logger.Info("retention prune", "raw_deleted", result.RawDeleted, "kept_since", cutoff)
}

// cloneSnapshot 隔离 HTTP 序列化、历史采样与后台实时刷新使用的切片。
// 结构体直接赋值仍会共享底层数组，调用方读取时 collectLive 可能正在写入。
func cloneSnapshot(snapshot domain.Snapshot) domain.Snapshot {
	snapshot.Interfaces = slices.Clone(snapshot.Interfaces)
	for index := range snapshot.Interfaces {
		snapshot.Interfaces[index].DNS = slices.Clone(snapshot.Interfaces[index].DNS)
	}
	snapshot.Devices = slices.Clone(snapshot.Devices)
	snapshot.Probes = slices.Clone(snapshot.Probes)
	snapshot.DHCP = slices.Clone(snapshot.DHCP)
	snapshot.PortForwards = slices.Clone(snapshot.PortForwards)
	snapshot.Usage.Daily = slices.Clone(snapshot.Usage.Daily)
	snapshot.Collection.Sources = slices.Clone(snapshot.Collection.Sources)
	return snapshot
}

func (c *Collector) Snapshot() domain.Snapshot {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return cloneSnapshot(c.snapshot)
}

// Runtime returns the active cadence and retention for the configuration API.
func (c *Collector) Runtime() Runtime {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.rt
}

func (c *Collector) PruneResult() (storage.PruneResult, time.Time) {
	c.mu.RLock()
	defer c.mu.RUnlock()
	return c.pruneResult, c.lastPrune
}

// PruneNow runs the retention policy immediately.
func (c *Collector) PruneNow(ctx context.Context) (storage.PruneResult, error) {
	result, err := c.store.Prune(ctx)
	if err != nil {
		return result, err
	}
	c.mu.Lock()
	c.pruneResult = result
	c.lastPrune = time.Now()
	c.mu.Unlock()
	return result, nil
}

// Subscribe receives a signal whenever a new router sample or probe result is
// available. The returned cancel function must be called by the consumer.
func (c *Collector) Subscribe() (<-chan struct{}, func()) {
	channel := make(chan struct{}, 1)
	c.mu.Lock()
	c.listeners[channel] = struct{}{}
	c.mu.Unlock()
	cancel := func() {
		c.mu.Lock()
		if _, ok := c.listeners[channel]; ok {
			delete(c.listeners, channel)
			close(channel)
		}
		c.mu.Unlock()
	}
	return channel, cancel
}

func (c *Collector) notify() {
	c.mu.Lock()
	defer c.mu.Unlock()
	for channel := range c.listeners {
		select {
		case channel <- struct{}{}:
		default:
		}
	}
}
