// Package watchdog はインフラとゲームサーバーの定期監視・アラート・自動復旧を提供します
package watchdog

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/hideA88/game-server-watchdog/config"
	"github.com/hideA88/game-server-watchdog/internal/bot/command"
	"github.com/hideA88/game-server-watchdog/pkg/docker"
	"github.com/hideA88/game-server-watchdog/pkg/logging"
	"github.com/hideA88/game-server-watchdog/pkg/system"
)

const (
	selfServiceName = "game-watchdog"
	stateRunning    = "running"
	healthUnhealthy = "unhealthy"
)

// Notifier はアラート通知を送信するインターフェースです
type Notifier interface {
	SendMessage(channelID, content string) error
}

// Watcher はホストリソースとコンテナ状態を定期監視します
type Watcher struct {
	cfg         *config.Config
	monitor     system.Monitor
	compose     docker.ComposeService
	notifier    Notifier
	stopTracker *command.StopTracker
	nowFunc     func() time.Time

	mu                  sync.Mutex
	initialized         bool
	prevStates          map[string]string
	prevHealth          map[string]string
	resourceAlertActive map[string]bool
	lastResourceAlert   map[string]time.Time
	restartHistory      map[string][]time.Time
	circuitOpen         map[string]bool
}

// NewWatcher は新しい Watcher を作成します
func NewWatcher(
	cfg *config.Config,
	monitor system.Monitor,
	compose docker.ComposeService,
	notifier Notifier,
	stopTracker *command.StopTracker,
) *Watcher {
	return &Watcher{
		cfg:                 cfg,
		monitor:             monitor,
		compose:             compose,
		notifier:            notifier,
		stopTracker:         stopTracker,
		nowFunc:             time.Now,
		prevStates:          make(map[string]string),
		prevHealth:          make(map[string]string),
		resourceAlertActive: make(map[string]bool),
		lastResourceAlert:   make(map[string]time.Time),
		restartHistory:      make(map[string][]time.Time),
		circuitOpen:         make(map[string]bool),
	}
}

// Start は定期監視ループを開始し、ctx がキャンセルされるまで実行します
func (w *Watcher) Start(ctx context.Context) {
	logger := logging.FromContext(ctx)
	interval := w.cfg.EffectiveWatchdogCheckInterval()
	logger.Info(ctx, "Starting background watchdog",
		logging.String("interval", interval.String()),
		logging.Bool("auto_restart", w.cfg.WatchdogAutoRestart))

	// 初回ベースライン取得
	w.CheckOnce(ctx)

	ticker := time.NewTicker(interval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			logger.Info(ctx, "Stopping background watchdog")
			return
		case <-ticker.C:
			w.CheckOnce(ctx)
		}
	}
}

// CheckOnce は1回分のシステム監視とコンテナ監視を実行します
func (w *Watcher) CheckOnce(ctx context.Context) {
	w.mu.Lock()
	defer w.mu.Unlock()

	w.checkSystemResources(ctx)
	w.checkContainers(ctx)
}

func (w *Watcher) checkSystemResources(ctx context.Context) {
	if w.monitor == nil {
		return
	}
	info, err := w.monitor.GetSystemInfo()
	if err != nil {
		logging.FromContext(ctx).Error(ctx, "Watchdog failed to get system info", logging.ErrorField(err))
		return
	}

	checks := []struct {
		key       string
		label     string
		value     float64
		threshold float64
	}{
		{"cpu", "CPU使用率", info.CPUUsagePercent, w.cfg.EffectiveWatchdogCPUThreshold()},
		{"mem", "メモリ使用率", info.MemoryUsedPercent, w.cfg.EffectiveWatchdogMemThreshold()},
		{"disk", "ディスク使用率", info.DiskUsedPercent, w.cfg.EffectiveWatchdogDiskThreshold()},
	}

	now := w.nowFunc()
	cooldown := w.cfg.EffectiveWatchdogAlertCooldown()

	for _, c := range checks {
		if c.value >= c.threshold {
			last, hasLast := w.lastResourceAlert[c.key]
			if !w.resourceAlertActive[c.key] || !hasLast || now.Sub(last) >= cooldown {
				msg := fmt.Sprintf(
					"🚨 **インフラリソースアラート**: %s が閾値を超えました（現在: %.1f%% / 閾値: %.1f%%）",
					c.label, c.value, c.threshold,
				)
				w.notifyAdminChannels(ctx, msg)
				w.resourceAlertActive[c.key] = true
				w.lastResourceAlert[c.key] = now
			}
		} else if w.resourceAlertActive[c.key] {
			msg := fmt.Sprintf(
				"✅ **インフラリソース復旧**: %s が正常範囲に戻りました（現在: %.1f%% / 閾値: %.1f%%）",
				c.label, c.value, c.threshold,
			)
			w.notifyAdminChannels(ctx, msg)
			w.resourceAlertActive[c.key] = false
		}
	}
}

func (w *Watcher) checkContainers(ctx context.Context) {
	if w.compose == nil {
		return
	}
	containers, err := w.compose.ListContainers(w.cfg.DockerComposePath)
	if err != nil {
		logging.FromContext(ctx).Error(ctx, "Watchdog failed to list containers", logging.ErrorField(err))
		return
	}

	for i := range containers {
		svc := containers[i].Service
		if !w.isMonitoredService(svc) {
			continue
		}

		state := strings.ToLower(containers[i].State)
		health := strings.ToLower(containers[i].HealthStatus)

		if !w.initialized {
			w.prevStates[svc] = state
			w.prevHealth[svc] = health
			continue
		}

		w.evaluateContainerTransition(ctx, svc, state, health)
		w.prevStates[svc] = state
		w.prevHealth[svc] = health
	}

	if !w.initialized {
		w.initialized = true
	}
}

func (w *Watcher) evaluateContainerTransition(ctx context.Context, svc, state, health string) {
	prevState := w.prevStates[svc]
	prevHealth := w.prevHealth[svc]
	formatted := command.FormatServiceName(svc)

	if state == stateRunning {
		w.stopTracker.ClearStopped(svc)
		if prevState != "" && prevState != stateRunning {
			w.circuitOpen[svc] = false
			w.notifyAdminChannels(ctx, fmt.Sprintf("✅ **コンテナ復旧**: %s が稼働状態に戻りました。", formatted))
			w.notifyGameChannels(ctx, svc, fmt.Sprintf("✅ %s が起動・復旧しました。", formatted))
		}
		if health == healthUnhealthy && prevHealth != healthUnhealthy {
			w.notifyAdminChannels(ctx, fmt.Sprintf("⚠️ **ヘルスチェック異常**: %s が `unhealthy` になりました。", formatted))
			if w.cfg.WatchdogAutoRestart {
				w.tryAutoRestart(ctx, svc, false)
			}
		}
		return
	}

	// 稼働中から停止系へ遷移した場合のみ異常検知
	if prevState == stateRunning {
		if w.stopTracker.IsIntentionallyStopped(svc) {
			return
		}
		adminMsg := fmt.Sprintf("🚨 **コンテナ異常停止**: %s が予期せず停止しました（状態: `%s`）。", formatted, state)
		w.notifyAdminChannels(ctx, adminMsg)
		w.notifyGameChannels(ctx, svc, fmt.Sprintf("⚠️ %s が予期せず停止しました。", formatted))

		if w.cfg.WatchdogAutoRestart {
			w.tryAutoRestart(ctx, svc, true)
		}
	}
}

func (w *Watcher) tryAutoRestart(ctx context.Context, svc string, useStart bool) {
	formatted := command.FormatServiceName(svc)
	if w.circuitOpen[svc] {
		return
	}

	now := w.nowFunc()
	window := w.cfg.EffectiveWatchdogRestartWindow()
	maxRestarts := w.cfg.EffectiveWatchdogMaxRestarts()

	// ウィンドウ内の履歴だけ残す
	recent := make([]time.Time, 0, len(w.restartHistory[svc]))
	for _, ts := range w.restartHistory[svc] {
		if now.Sub(ts) <= window {
			recent = append(recent, ts)
		}
	}

	if len(recent) >= maxRestarts {
		w.restartHistory[svc] = recent
		w.circuitOpen[svc] = true
		msg := fmt.Sprintf(
			"🛑 **自動再起動停止（要手動対応）**: %s が %v 以内に %d 回異常が発生したため自動再起動を停止しました。",
			formatted, window, maxRestarts,
		)
		w.notifyAdminChannels(ctx, msg)
		return
	}

	w.restartHistory[svc] = append(recent, now)

	var err error
	if useStart {
		err = w.compose.StartService(w.cfg.DockerComposePath, svc)
	} else {
		err = w.compose.RestartContainer(w.cfg.DockerComposePath, svc)
	}
	if err != nil {
		w.notifyAdminChannels(ctx, fmt.Sprintf("❌ **自動再起動失敗**: %s の復旧に失敗しました: %v", formatted, err))
		return
	}

	w.notifyAdminChannels(ctx, fmt.Sprintf("🔄 **自動再起動実行**: %s の再起動を実行しました。", formatted))
	w.notifyGameChannels(ctx, svc, fmt.Sprintf("🔄 %s の自動再起動を実行しました。", formatted))
}

func (w *Watcher) isMonitoredService(svc string) bool {
	if svc == "" || svc == selfServiceName {
		return false
	}
	if len(w.cfg.WatchdogTargetServices) == 0 {
		return true
	}
	return slices.Contains(w.cfg.WatchdogTargetServices, svc)
}

func (w *Watcher) notifyAdminChannels(ctx context.Context, msg string) {
	if w.notifier == nil {
		return
	}
	targets := w.cfg.AdminChannelIDs
	if len(targets) == 0 {
		targets = w.cfg.AllowedChannelIDs
	}
	for _, chID := range targets {
		if chID == "" {
			continue
		}
		if err := w.notifier.SendMessage(chID, msg); err != nil {
			logging.FromContext(ctx).Error(ctx, "Failed to send watchdog admin alert",
				logging.String("channel_id", chID),
				logging.ErrorField(err))
		}
	}
}

func (w *Watcher) notifyGameChannels(ctx context.Context, svc, msg string) {
	if w.notifier == nil || w.cfg.WatchdogDisableGameChannelNotify {
		return
	}
	for _, gc := range w.cfg.FindGameChannelsByService(svc) {
		if err := w.notifier.SendMessage(gc.ChannelID, msg); err != nil {
			logging.FromContext(ctx).Error(ctx, "Failed to send watchdog game alert",
				logging.String("channel_id", gc.ChannelID),
				logging.ErrorField(err))
		}
	}
}
