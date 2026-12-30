package command

import (
	"errors"
	"strings"
	"testing"

	"github.com/hideA88/game-server-watchdog/pkg/docker"
)

func TestStartCommand_Execute(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		args        []string
		containers  []docker.ContainerInfo
		startErr    error
		wantContain string
		wantStopped bool
	}{
		{
			name:        "引数なし",
			args:        nil,
			wantContain: "使用方法",
		},
		{
			name: "正常起動",
			args: []string{"minecraft"},
			containers: []docker.ContainerInfo{
				{Service: "minecraft", State: "exited"},
			},
			wantContain: "起動しました",
			wantStopped: false,
		},
		{
			name: "存在しないサービス",
			args: []string{"unknown"},
			containers: []docker.ContainerInfo{
				{Service: "minecraft", State: "exited"},
			},
			wantContain: "見つかりません",
		},
		{
			name: "起動エラー",
			args: []string{"palworld"},
			containers: []docker.ContainerInfo{
				{Service: "palworld", State: "exited"},
			},
			startErr:    errors.New("docker error"),
			wantContain: "起動に失敗しました",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tracker := NewStopTracker()
			tracker.MarkStopped("minecraft")

			mockCompose := &docker.MockComposeService{
				ListContainersFunc: func(_ string) ([]docker.ContainerInfo, error) {
					return tt.containers, nil
				},
				StartServiceFunc: func(_, _ string) error {
					return tt.startErr
				},
			}

			cmd := NewStartCommand(mockCompose, "docker-compose.yml", tracker)
			got, err := cmd.Execute(tt.args)
			if err != nil {
				t.Fatalf("Execute() unexpected error = %v", err)
			}
			if !strings.Contains(got, tt.wantContain) {
				t.Errorf("Execute() = %q, want containing %q", got, tt.wantContain)
			}
			if len(tt.args) > 0 && tt.args[0] == "minecraft" && tracker.IsIntentionallyStopped("minecraft") != tt.wantStopped {
				t.Errorf("IsIntentionallyStopped = %v, want %v", tracker.IsIntentionallyStopped("minecraft"), tt.wantStopped)
			}
		})
	}
}

func TestStopCommand_Execute(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		args        []string
		containers  []docker.ContainerInfo
		stopErr     error
		wantContain string
		wantStopped bool
	}{
		{
			name:        "引数なし",
			args:        nil,
			wantContain: "使用方法",
		},
		{
			name: "正常停止で意図的停止が記録される",
			args: []string{"palworld"},
			containers: []docker.ContainerInfo{
				{Service: "palworld", State: "running"},
			},
			wantContain: "停止しました",
			wantStopped: true,
		},
		{
			name: "停止エラー時は意図的停止がクリアされる",
			args: []string{"palworld"},
			containers: []docker.ContainerInfo{
				{Service: "palworld", State: "running"},
			},
			stopErr:     errors.New("docker error"),
			wantContain: "停止に失敗しました",
			wantStopped: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tracker := NewStopTracker()
			mockCompose := &docker.MockComposeService{
				ListContainersFunc: func(_ string) ([]docker.ContainerInfo, error) {
					return tt.containers, nil
				},
				StopServiceFunc: func(_, _ string) error {
					return tt.stopErr
				},
			}

			cmd := NewStopCommand(mockCompose, "docker-compose.yml", tracker)
			got, err := cmd.Execute(tt.args)
			if err != nil {
				t.Fatalf("Execute() unexpected error = %v", err)
			}
			if !strings.Contains(got, tt.wantContain) {
				t.Errorf("Execute() = %q, want containing %q", got, tt.wantContain)
			}
			if len(tt.args) > 0 && tracker.IsIntentionallyStopped(tt.args[0]) != tt.wantStopped {
				t.Errorf("IsIntentionallyStopped = %v, want %v", tracker.IsIntentionallyStopped(tt.args[0]), tt.wantStopped)
			}
		})
	}
}

func TestContainerCommand_ExecuteGameStatus_HidesPortsAndID(t *testing.T) {
	t.Parallel()
	mockCompose := &docker.MockComposeService{
		ListContainersFunc: func(_ string) ([]docker.ContainerInfo, error) {
			return []docker.ContainerInfo{
				{
					ID:           "abcdef1234567890",
					Name:         "minecraft-bedrock-server",
					Service:      "minecraft",
					State:        "running",
					RunningFor:   "8h",
					HealthStatus: "healthy",
					Ports:        []string{"19132:19132/udp"},
				},
			}, nil
		},
		GetContainerStatsFunc: func(_ string) (*docker.ContainerStats, error) {
			return &docker.ContainerStats{
				CPUPercent:    12.3,
				MemoryPercent: 25.0,
				MemoryUsage:   "4GiB / 16GiB",
			}, nil
		},
	}

	cmd := NewContainerCommand(mockCompose, "docker-compose.yml")
	got, err := cmd.ExecuteGameStatus("minecraft")
	if err != nil {
		t.Fatalf("ExecuteGameStatus() unexpected error = %v", err)
	}

	for _, forbidden := range []string{"ポート", "19132", "コンテナID", "abcdef123456"} {
		if strings.Contains(got, forbidden) {
			t.Errorf("ExecuteGameStatus() leaked %q in output:\n%s", forbidden, got)
		}
	}
	for _, want := range []string{"minecraft-bedrock-server", "running", "healthy", "CPU使用率"} {
		if !strings.Contains(got, want) {
			t.Errorf("ExecuteGameStatus() missing %q in output:\n%s", want, got)
		}
	}
}
