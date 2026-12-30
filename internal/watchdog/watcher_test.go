package watchdog

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/hideA88/game-server-watchdog/config"
	"github.com/hideA88/game-server-watchdog/internal/bot/command"
	"github.com/hideA88/game-server-watchdog/pkg/docker"
	"github.com/hideA88/game-server-watchdog/pkg/system"
)

type sentMessage struct {
	channelID string
	content   string
}

type mockNotifier struct {
	messages []sentMessage
}

func (m *mockNotifier) SendMessage(channelID, content string) error {
	m.messages = append(m.messages, sentMessage{channelID: channelID, content: content})
	return nil
}

func TestWatcher_CheckOnce_SystemAlertsAndRecovery(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		AdminChannelIDs:       []string{"admin-ch"},
		WatchdogCPUThreshold:  80,
		WatchdogMemThreshold:  90,
		WatchdogDiskThreshold: 90,
		WatchdogAlertCooldown: 10 * time.Minute,
	}

	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	sysInfo := &system.SystemInfo{CPUUsagePercent: 85, MemoryUsedPercent: 50, DiskUsedPercent: 30}
	mockMon := &system.MockMonitor{
		SystemInfo: sysInfo,
	}
	notifier := &mockNotifier{}
	w := NewWatcher(cfg, mockMon, nil, notifier, nil)
	w.nowFunc = func() time.Time { return now }

	// 1回目: 閾値超過でアラート送信
	w.CheckOnce(context.Background())
	if len(notifier.messages) != 1 || !strings.Contains(notifier.messages[0].content, "CPU使用率") {
		t.Fatalf("expected 1 CPU alert, got %+v", notifier.messages)
	}

	// 2回目（クールダウン内）: 再送されない
	now = now.Add(5 * time.Minute)
	w.CheckOnce(context.Background())
	if len(notifier.messages) != 1 {
		t.Fatalf("expected cooldown to suppress duplicate alert, got %+v", notifier.messages)
	}

	// 3回目: 正常値に戻ったら復旧通知
	sysInfo.CPUUsagePercent = 40
	now = now.Add(1 * time.Minute)
	w.CheckOnce(context.Background())
	if len(notifier.messages) != 2 || !strings.Contains(notifier.messages[1].content, "復旧") {
		t.Fatalf("expected recovery message, got %+v", notifier.messages)
	}
}

func TestWatcher_CheckOnce_ContainerTransitions(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name              string
		intentionalStop   bool
		autoRestart       bool
		wantAdminContains string
		wantGameNotified  bool
		wantStartCalled   bool
	}{
		{
			name:              "稼働中から予期せず停止するとアラートと自動再起動",
			intentionalStop:   false,
			autoRestart:       true,
			wantAdminContains: "コンテナ異常停止",
			wantGameNotified:  true,
			wantStartCalled:   true,
		},
		{
			name:              "意図的停止の場合はアラートも自動再起動もしない",
			intentionalStop:   true,
			autoRestart:       true,
			wantAdminContains: "",
			wantGameNotified:  false,
			wantStartCalled:   false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			cfg := &config.Config{
				AdminChannelIDs:     []string{"admin-ch"},
				WatchdogAutoRestart: tt.autoRestart,
				GameChannels: []config.GameChannelConfig{
					{ChannelID: "mc-ch", Service: "minecraft"},
				},
			}

			containers := []docker.ContainerInfo{
				{Service: "minecraft", State: "running", HealthStatus: "healthy"},
				{Service: "rust", State: "exited", HealthStatus: "none"},
			}
			startCalled := false
			mockCompose := &docker.MockComposeService{
				ListContainersFunc: func(_ string) ([]docker.ContainerInfo, error) {
					return containers, nil
				},
				StartServiceFunc: func(_, svc string) error {
					if svc == "minecraft" {
						startCalled = true
					}
					return nil
				},
			}

			tracker := command.NewStopTracker()
			notifier := &mockNotifier{}
			w := NewWatcher(cfg, nil, mockCompose, notifier, tracker)

			// 初回ベースライン: rust は既に exited なので通知されない
			w.CheckOnce(context.Background())
			if len(notifier.messages) != 0 {
				t.Fatalf("expected no alerts on initial baseline, got %+v", notifier.messages)
			}

			if tt.intentionalStop {
				tracker.MarkStopped("minecraft")
			}
			containers[0].State = "exited"

			w.CheckOnce(context.Background())
			if startCalled != tt.wantStartCalled {
				t.Errorf("startCalled = %v, want %v", startCalled, tt.wantStartCalled)
			}

			hasAdmin := false
			hasGame := false
			for _, m := range notifier.messages {
				if m.channelID == "admin-ch" && tt.wantAdminContains != "" && strings.Contains(m.content, tt.wantAdminContains) {
					hasAdmin = true
				}
				if m.channelID == "mc-ch" {
					hasGame = true
				}
			}
			if (tt.wantAdminContains != "") != hasAdmin {
				t.Errorf("hasAdmin = %v, messages = %+v", hasAdmin, notifier.messages)
			}
			if tt.wantGameNotified != hasGame {
				t.Errorf("hasGame = %v, want %v", hasGame, tt.wantGameNotified)
			}
		})
	}
}

func TestWatcher_AutoRestart_CircuitBreaker(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		AdminChannelIDs:       []string{"admin-ch"},
		WatchdogAutoRestart:   true,
		WatchdogMaxRestarts:   2,
		WatchdogRestartWindow: 10 * time.Minute,
	}

	containers := []docker.ContainerInfo{
		{Service: "palworld", State: "running", HealthStatus: "healthy"},
	}
	startCount := 0
	mockCompose := &docker.MockComposeService{
		ListContainersFunc: func(_ string) ([]docker.ContainerInfo, error) {
			return containers, nil
		},
		StartServiceFunc: func(_, _ string) error {
			startCount++
			return nil
		},
	}

	notifier := &mockNotifier{}
	w := NewWatcher(cfg, nil, mockCompose, notifier, command.NewStopTracker())
	now := time.Date(2026, 12, 31, 0, 0, 0, 0, time.UTC)
	w.nowFunc = func() time.Time { return now }

	// Baseline
	w.CheckOnce(context.Background())

	// 1回目・2回目の停止→自動再起動
	for i := 0; i < 2; i++ {
		containers[0].State = "exited"
		w.CheckOnce(context.Background())
		containers[0].State = "running"
		w.CheckOnce(context.Background())
	}

	// 3回目: maxRestarts=2 を超えてサーキットブレーカー発動
	containers[0].State = "exited"
	w.CheckOnce(context.Background())

	if startCount != 2 {
		t.Fatalf("expected 2 restarts before circuit breaker, got %d", startCount)
	}
	foundCircuitMsg := false
	for _, m := range notifier.messages {
		if strings.Contains(m.content, "自動再起動停止") {
			foundCircuitMsg = true
			break
		}
	}
	if !foundCircuitMsg {
		t.Fatalf("expected circuit breaker alert, got %+v", notifier.messages)
	}
}
