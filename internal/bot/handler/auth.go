// Package handler はDiscordボットのメッセージハンドラーを提供します
package handler

import (
	"slices"

	"github.com/hideA88/game-server-watchdog/config"
)

// ChannelScope はチャンネルごとの権限スコープを表します
type ChannelScope int

const (
	// ScopeNone はアクセス不可のチャンネル
	ScopeNone ChannelScope = iota
	// ScopeLegacy は従来のフラットな許可リストモード
	ScopeLegacy
	// ScopeAdmin は全機能を利用可能な管理チャンネル
	ScopeAdmin
	// ScopeGame は特定ゲームのみ操作可能なチャンネル
	ScopeGame
)

// ResolveChannelScope はチャンネルIDに対応するスコープを返します
func ResolveChannelScope(cfg *config.Config, channelID string) (ChannelScope, config.GameChannelConfig) {
	if len(cfg.AdminChannelIDs) == 0 && len(cfg.GameChannels) == 0 {
		return ScopeLegacy, config.GameChannelConfig{}
	}
	if slices.Contains(cfg.AdminChannelIDs, channelID) {
		return ScopeAdmin, config.GameChannelConfig{}
	}
	if gc, ok := cfg.FindGameChannel(channelID); ok {
		return ScopeGame, gc
	}
	if slices.Contains(cfg.AllowedChannelIDs, channelID) {
		return ScopeAdmin, config.GameChannelConfig{}
	}
	return ScopeNone, config.GameChannelConfig{}
}

// IsAuthorized はユーザーがボットにアクセスする権限があるかチェック（後方互換用）
func IsAuthorized(cfg *config.Config, channelID, userID string) bool {
	return IsAuthorizedWithRoles(cfg, channelID, userID, nil)
}

// IsAuthorizedWithRoles はチャンネル・ユーザー・ロールを考慮してアクセス権限をチェックします
func IsAuthorizedWithRoles(cfg *config.Config, channelID, userID string, roleIDs []string) bool {
	scope, _ := ResolveChannelScope(cfg, channelID)
	switch scope {
	case ScopeNone:
		return false
	case ScopeGame:
		return true
	case ScopeAdmin:
		if len(cfg.AdminRoleIDs) == 0 && len(cfg.AllowedUserIDs) == 0 {
			return true
		}
		return hasAnyMatch(roleIDs, cfg.AdminRoleIDs) || slices.Contains(cfg.AllowedUserIDs, userID)
	case ScopeLegacy:
		return isLegacyAuthorized(cfg, channelID, userID)
	default:
		return false
	}
}

// CanControlGameService はゲーム専用チャンネルで起動/停止/再起動を実行できるかチェックします
func CanControlGameService(
	cfg *config.Config,
	gc config.GameChannelConfig,
	userID string,
	roleIDs []string,
) bool {
	if hasAnyMatch(roleIDs, cfg.AdminRoleIDs) || slices.Contains(cfg.AllowedUserIDs, userID) {
		return true
	}
	if hasAnyMatch(roleIDs, gc.OperatorRoleIDs) || slices.Contains(gc.OperatorUserIDs, userID) {
		return true
	}
	return false
}

func isLegacyAuthorized(cfg *config.Config, channelID, userID string) bool {
	if len(cfg.AllowedChannelIDs) == 0 && len(cfg.AllowedUserIDs) == 0 {
		return true
	}
	if len(cfg.AllowedChannelIDs) > 0 && !slices.Contains(cfg.AllowedChannelIDs, channelID) {
		return false
	}
	if len(cfg.AllowedUserIDs) > 0 && !slices.Contains(cfg.AllowedUserIDs, userID) {
		return false
	}
	return true
}

func hasAnyMatch(actual, allowed []string) bool {
	for _, a := range actual {
		if slices.Contains(allowed, a) {
			return true
		}
	}
	return false
}
