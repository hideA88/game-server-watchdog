// Package config はアプリケーションの設定を管理します
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/joho/godotenv"
	"github.com/kelseyhightower/envconfig"

	"github.com/hideA88/game-server-watchdog/pkg/logging"
)

const (
	defaultWatchdogCheckInterval = 60 * time.Second
	defaultWatchdogCPUThreshold  = 85.0
	defaultWatchdogMemThreshold  = 90.0
	defaultWatchdogDiskThreshold = 90.0
	defaultWatchdogAlertCooldown = 15 * time.Minute
	defaultWatchdogMaxRestarts   = 3
	defaultWatchdogRestartWindow = 15 * time.Minute
)

// GameChannelConfig はゲーム専用チャンネルと操作権限の対応を定義します
type GameChannelConfig struct {
	ChannelID       string   `json:"channel_id"`
	Service         string   `json:"service"`
	OperatorRoleIDs []string `json:"operator_role_ids,omitempty"`
	OperatorUserIDs []string `json:"operator_user_ids,omitempty"`
}

// Config holds the application configuration
type Config struct {
	DiscordToken             string              `envconfig:"DISCORD_TOKEN" required:"true"`
	DebugMode                bool                `envconfig:"DEBUG_MODE" default:"false"`
	LogLevel                 logging.Level       `envconfig:"-"` // 環境変数から直接読み込まない
	LogLevelStr              string              `envconfig:"LOG_LEVEL" default:""`
	AllowedChannelIDs        []string            `envconfig:"ALLOWED_CHANNEL_IDS" separator:","`
	AllowedUserIDs           []string            `envconfig:"ALLOWED_USER_IDS" separator:","`
	AdminChannelIDs          []string            `envconfig:"ADMIN_CHANNEL_IDS" separator:","`
	AdminRoleIDs             []string            `envconfig:"ADMIN_ROLE_IDS" separator:","`
	GameChannelsRaw          string              `envconfig:"GAME_CHANNELS" default:""`
	GameChannels             []GameChannelConfig `envconfig:"-"`
	DockerComposePath        string              `envconfig:"DOCKER_COMPOSE_PATH" default:"docker-compose.yml"`
	DockerComposeProjectName string              `envconfig:"DOCKER_COMPOSE_PROJECT_NAME" default:""`

	// Watchdog 定期監視設定
	WatchdogEnabled                  bool          `envconfig:"WATCHDOG_ENABLED"`
	WatchdogCheckInterval            time.Duration `envconfig:"WATCHDOG_CHECK_INTERVAL"`
	WatchdogCPUThreshold             float64       `envconfig:"WATCHDOG_CPU_THRESHOLD"`
	WatchdogMemThreshold             float64       `envconfig:"WATCHDOG_MEM_THRESHOLD"`
	WatchdogDiskThreshold            float64       `envconfig:"WATCHDOG_DISK_THRESHOLD"`
	WatchdogAutoRestart              bool          `envconfig:"WATCHDOG_AUTO_RESTART"`
	WatchdogTargetServices           []string      `envconfig:"WATCHDOG_TARGET_SERVICES" separator:","`
	WatchdogAlertCooldown            time.Duration `envconfig:"WATCHDOG_ALERT_COOLDOWN"`
	WatchdogMaxRestarts              int           `envconfig:"WATCHDOG_MAX_RESTARTS"`
	WatchdogRestartWindow            time.Duration `envconfig:"WATCHDOG_RESTART_WINDOW"`
	WatchdogDisableGameChannelNotify bool          `envconfig:"WATCHDOG_DISABLE_GAME_CHANNEL_NOTIFY"`
}

// Load は環境変数から設定を読み込みます
func Load() (*Config, error) {
	// .envファイルが存在する場合のみ読み込む
	_ = godotenv.Load()

	var cfg Config
	if err := envconfig.Process("", &cfg); err != nil {
		return nil, err
	}

	// ログレベルの変換と検証（大文字小文字を区別しない）
	if cfg.LogLevelStr != "" {
		// loggingパッケージの大文字小文字を区別しない関数を使用
		level, err := logging.ParseLevelCaseInsensitiveWithWarning(cfg.LogLevelStr)
		if err != nil {
			// 無効な値の場合は警告を出力
			fmt.Fprintf(os.Stderr, "Invalid LOG_LEVEL: %s, using info level\n", cfg.LogLevelStr)
		}
		cfg.LogLevel = level
	} else {
		// 未指定の場合はInfoレベル
		cfg.LogLevel = logging.InfoLevel
	}

	// ゲームチャンネル設定のパース
	if strings.TrimSpace(cfg.GameChannelsRaw) != "" {
		gameChannels, parseErr := parseGameChannels(cfg.GameChannelsRaw)
		if parseErr != nil {
			return nil, fmt.Errorf("invalid GAME_CHANNELS: %w", parseErr)
		}
		cfg.GameChannels = gameChannels
	}

	// 設定の検証
	if err := cfg.Validate(); err != nil {
		return nil, fmt.Errorf("configuration validation failed: %w", err)
	}

	return &cfg, nil
}

// Validate は設定値の妥当性を検証します
func (c *Config) Validate() error {
	var errs []error

	// Discord tokenの検証
	if err := validateDiscordToken(c.DiscordToken); err != nil {
		errs = append(errs, fmt.Errorf("invalid DISCORD_TOKEN: %w", err))
	}

	// DockerCompose pathの検証（デフォルト値以外の場合のみ）
	if c.DockerComposePath != "" && c.DockerComposePath != "docker-compose.yml" {
		if _, err := os.Stat(c.DockerComposePath); os.IsNotExist(err) {
			errs = append(errs, fmt.Errorf("DOCKER_COMPOSE_PATH file not found: %s", c.DockerComposePath))
		}
	}

	// チャンネルIDの検証
	for _, channelID := range c.AllowedChannelIDs {
		if channelID != "" && !isValidDiscordID(channelID) {
			errs = append(errs, fmt.Errorf("invalid channel ID: %s", channelID))
		}
	}

	// ユーザーIDの検証
	for _, userID := range c.AllowedUserIDs {
		if userID != "" && !isValidDiscordID(userID) {
			errs = append(errs, fmt.Errorf("invalid user ID: %s", userID))
		}
	}

	// 管理チャンネルID・管理者ロールIDの検証
	errs = append(errs, validateDiscordIDList("admin channel ID", c.AdminChannelIDs)...)
	errs = append(errs, validateDiscordIDList("admin role ID", c.AdminRoleIDs)...)

	// ゲームチャンネル設定の検証
	for _, gc := range c.GameChannels {
		if !isValidDiscordID(gc.ChannelID) {
			errs = append(errs, fmt.Errorf("invalid game channel ID: %s", gc.ChannelID))
		}
		if strings.TrimSpace(gc.Service) == "" {
			errs = append(errs, fmt.Errorf("empty service name for game channel: %s", gc.ChannelID))
		}
		errs = append(errs, validateDiscordIDList("operator role ID", gc.OperatorRoleIDs)...)
		errs = append(errs, validateDiscordIDList("operator user ID", gc.OperatorUserIDs)...)
	}

	if len(errs) > 0 {
		return errors.Join(errs...)
	}

	return nil
}

// EffectiveWatchdogCheckInterval は有効な監視チェック間隔を返します
func (c *Config) EffectiveWatchdogCheckInterval() time.Duration {
	if c.WatchdogCheckInterval > 0 {
		return c.WatchdogCheckInterval
	}
	return defaultWatchdogCheckInterval
}

// EffectiveWatchdogCPUThreshold は有効なCPU閾値を返します
func (c *Config) EffectiveWatchdogCPUThreshold() float64 {
	if c.WatchdogCPUThreshold > 0 {
		return c.WatchdogCPUThreshold
	}
	return defaultWatchdogCPUThreshold
}

// EffectiveWatchdogMemThreshold は有効なメモリ閾値を返します
func (c *Config) EffectiveWatchdogMemThreshold() float64 {
	if c.WatchdogMemThreshold > 0 {
		return c.WatchdogMemThreshold
	}
	return defaultWatchdogMemThreshold
}

// EffectiveWatchdogDiskThreshold は有効なディスク閾値を返します
func (c *Config) EffectiveWatchdogDiskThreshold() float64 {
	if c.WatchdogDiskThreshold > 0 {
		return c.WatchdogDiskThreshold
	}
	return defaultWatchdogDiskThreshold
}

// EffectiveWatchdogAlertCooldown は有効なアラートクールダウン時間を返します
func (c *Config) EffectiveWatchdogAlertCooldown() time.Duration {
	if c.WatchdogAlertCooldown > 0 {
		return c.WatchdogAlertCooldown
	}
	return defaultWatchdogAlertCooldown
}

// EffectiveWatchdogMaxRestarts はウィンドウ内の最大自動再起動回数を返します
func (c *Config) EffectiveWatchdogMaxRestarts() int {
	if c.WatchdogMaxRestarts > 0 {
		return c.WatchdogMaxRestarts
	}
	return defaultWatchdogMaxRestarts
}

// EffectiveWatchdogRestartWindow は自動再起動回数制限のウィンドウ時間を返します
func (c *Config) EffectiveWatchdogRestartWindow() time.Duration {
	if c.WatchdogRestartWindow > 0 {
		return c.WatchdogRestartWindow
	}
	return defaultWatchdogRestartWindow
}

// FindGameChannel は指定チャンネルIDに対応するゲームチャンネル設定を返します
func (c *Config) FindGameChannel(channelID string) (GameChannelConfig, bool) {
	for _, gc := range c.GameChannels {
		if gc.ChannelID == channelID {
			return gc, true
		}
	}
	return GameChannelConfig{}, false
}

// FindGameChannelsByService は指定サービス名に対応するゲームチャンネル設定を返します
func (c *Config) FindGameChannelsByService(service string) []GameChannelConfig {
	var matched []GameChannelConfig
	for _, gc := range c.GameChannels {
		if gc.Service == service {
			matched = append(matched, gc)
		}
	}
	return matched
}

func validateDiscordIDList(label string, ids []string) []error {
	var errs []error
	for _, id := range ids {
		if id != "" && !isValidDiscordID(id) {
			errs = append(errs, fmt.Errorf("invalid %s: %s", label, id))
		}
	}
	return errs
}

// parseGameChannels は JSON配列または "channelID:service[:role1|role2]" 形式をパースします
func parseGameChannels(raw string) ([]GameChannelConfig, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, nil
	}

	if strings.HasPrefix(trimmed, "[") {
		var channels []GameChannelConfig
		if err := json.Unmarshal([]byte(trimmed), &channels); err != nil {
			return nil, fmt.Errorf("failed to parse JSON: %w", err)
		}
		return channels, nil
	}

	entries := strings.Split(trimmed, ",")
	channels := make([]GameChannelConfig, 0, len(entries))
	for _, entry := range entries {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		parts := strings.Split(entry, ":")
		if len(parts) < 2 || len(parts) > 3 {
			return nil, fmt.Errorf("expected channel_id:service[:role1|role2], got %q", entry)
		}
		gc := GameChannelConfig{
			ChannelID: strings.TrimSpace(parts[0]),
			Service:   strings.TrimSpace(parts[1]),
		}
		if len(parts) == 3 && strings.TrimSpace(parts[2]) != "" {
			for _, roleID := range strings.Split(parts[2], "|") {
				roleID = strings.TrimSpace(roleID)
				if roleID != "" {
					gc.OperatorRoleIDs = append(gc.OperatorRoleIDs, roleID)
				}
			}
		}
		channels = append(channels, gc)
	}
	return channels, nil
}

// validateDiscordToken はDiscord tokenの基本的な形式を検証します
func validateDiscordToken(token string) error {
	if len(token) < 50 {
		return errors.New("token too short (minimum 50 characters)")
	}

	// Discord botトークンの基本的な形式をチェック
	// 通常、Discord botトークンは3つの部分がピリオドで区切られている
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return errors.New("invalid token format (expected 3 parts separated by dots)")
	}

	return nil
}

// isValidDiscordID はDiscord IDの形式を検証します
func isValidDiscordID(id string) bool {
	// Discord IDは17-19桁の数字
	if len(id) < 17 || len(id) > 19 {
		return false
	}

	// 数値であることを確認
	_, err := strconv.ParseUint(id, 10, 64)
	return err == nil
}
