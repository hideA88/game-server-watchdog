package handler

import (
	"testing"

	"github.com/hideA88/game-server-watchdog/config"
)

func TestIsAuthorized(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		config         *config.Config
		channelID      string
		userID         string
		expectedResult bool
	}{
		{
			name: "制限なし - 全員許可",
			config: &config.Config{
				AllowedChannelIDs: []string{},
				AllowedUserIDs:    []string{},
			},
			channelID:      "channel123",
			userID:         "user123",
			expectedResult: true,
		},
		{
			name: "チャンネル制限 - 許可されたチャンネル",
			config: &config.Config{
				AllowedChannelIDs: []string{"channel123", "channel456"},
				AllowedUserIDs:    []string{},
			},
			channelID:      "channel123",
			userID:         "user123",
			expectedResult: true,
		},
		{
			name: "チャンネル制限 - 許可されていないチャンネル",
			config: &config.Config{
				AllowedChannelIDs: []string{"channel123", "channel456"},
				AllowedUserIDs:    []string{},
			},
			channelID:      "channel789",
			userID:         "user123",
			expectedResult: false,
		},
		{
			name: "ユーザー制限 - 許可されたユーザー",
			config: &config.Config{
				AllowedChannelIDs: []string{},
				AllowedUserIDs:    []string{"user123", "user456"},
			},
			channelID:      "channel123",
			userID:         "user123",
			expectedResult: true,
		},
		{
			name: "ユーザー制限 - 許可されていないユーザー",
			config: &config.Config{
				AllowedChannelIDs: []string{},
				AllowedUserIDs:    []string{"user123", "user456"},
			},
			channelID:      "channel123",
			userID:         "user789",
			expectedResult: false,
		},
		{
			name: "チャンネルとユーザー両方制限 - 両方許可",
			config: &config.Config{
				AllowedChannelIDs: []string{"channel123"},
				AllowedUserIDs:    []string{"user123"},
			},
			channelID:      "channel123",
			userID:         "user123",
			expectedResult: true,
		},
		{
			name: "チャンネルとユーザー両方制限 - チャンネルのみ許可",
			config: &config.Config{
				AllowedChannelIDs: []string{"channel123"},
				AllowedUserIDs:    []string{"user123"},
			},
			channelID:      "channel123",
			userID:         "user456",
			expectedResult: false,
		},
		{
			name: "チャンネルとユーザー両方制限 - ユーザーのみ許可",
			config: &config.Config{
				AllowedChannelIDs: []string{"channel123"},
				AllowedUserIDs:    []string{"user123"},
			},
			channelID:      "channel456",
			userID:         "user123",
			expectedResult: false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			result := IsAuthorized(tt.config, tt.channelID, tt.userID)
			if result != tt.expectedResult {
				t.Errorf("IsAuthorized() = %v, want %v", result, tt.expectedResult)
			}
		})
	}
}

func TestIsAuthorizedWithRoles_And_CanControlGameService(t *testing.T) {
	t.Parallel()
	cfg := &config.Config{
		AdminChannelIDs: []string{"1500835007101669416"},
		AdminRoleIDs:    []string{"1500836312901746858"},
		AllowedUserIDs:  []string{"999000000000000001"},
		GameChannels: []config.GameChannelConfig{
			{
				ChannelID:       "1554726891397713960",
				Service:         "minecraft",
				OperatorRoleIDs: []string{"1587786665282502666"},
				OperatorUserIDs: []string{"888000000000000001"},
			},
		},
	}

	tests := []struct {
		name        string
		channelID   string
		userID      string
		roleIDs     []string
		wantAuth    bool
		wantControl bool
	}{
		{
			name:      "管理チャンネル - 管理者ロールあり",
			channelID: "1500835007101669416",
			userID:    "111",
			roleIDs:   []string{"1500836312901746858"},
			wantAuth:  true,
		},
		{
			name:      "管理チャンネル - 一般ロールのみ",
			channelID: "1500835007101669416",
			userID:    "111",
			roleIDs:   []string{"1587786665282502666"},
			wantAuth:  false,
		},
		{
			name:        "ゲームチャンネル - 一般部員は閲覧可・操作不可",
			channelID:   "1554726891397713960",
			userID:      "222",
			roleIDs:     []string{"1501127930904973382"},
			wantAuth:    true,
			wantControl: false,
		},
		{
			name:        "ゲームチャンネル - 部長ロールは操作可",
			channelID:   "1554726891397713960",
			userID:      "222",
			roleIDs:     []string{"1587786665282502666"},
			wantAuth:    true,
			wantControl: true,
		},
		{
			name:        "ゲームチャンネル - 部長ユーザーIDは操作可",
			channelID:   "1554726891397713960",
			userID:      "888000000000000001",
			roleIDs:     nil,
			wantAuth:    true,
			wantControl: true,
		},
		{
			name:        "ゲームチャンネル - 管理者ロールは操作可",
			channelID:   "1554726891397713960",
			userID:      "222",
			roleIDs:     []string{"1500836312901746858"},
			wantAuth:    true,
			wantControl: true,
		},
		{
			name:      "対象外チャンネル",
			channelID: "1501178210308722808",
			userID:    "111",
			roleIDs:   []string{"1500836312901746858"},
			wantAuth:  false,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			gotAuth := IsAuthorizedWithRoles(cfg, tt.channelID, tt.userID, tt.roleIDs)
			if gotAuth != tt.wantAuth {
				t.Errorf("IsAuthorizedWithRoles() = %v, want %v", gotAuth, tt.wantAuth)
			}
			scope, gc := ResolveChannelScope(cfg, tt.channelID)
			if scope == ScopeGame {
				gotCtrl := CanControlGameService(cfg, gc, tt.userID, tt.roleIDs)
				if gotCtrl != tt.wantControl {
					t.Errorf("CanControlGameService() = %v, want %v", gotCtrl, tt.wantControl)
				}
			}
		})
	}
}
