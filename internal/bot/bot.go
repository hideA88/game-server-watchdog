// Package bot はDiscordボットの実装を提供します
package bot

import (
	"context"
	"fmt"

	"github.com/bwmarrin/discordgo"

	"github.com/hideA88/game-server-watchdog/config"
	"github.com/hideA88/game-server-watchdog/internal/bot/command"
	"github.com/hideA88/game-server-watchdog/internal/bot/handler"
	"github.com/hideA88/game-server-watchdog/pkg/docker"
	"github.com/hideA88/game-server-watchdog/pkg/logging"
	"github.com/hideA88/game-server-watchdog/pkg/system"
)

// Bot represents a Discord bot instance
type Bot struct {
	session     *discordgo.Session
	config      *config.Config
	stopTracker *command.StopTracker
}

// New は新しいBotインスタンスを作成します
func New(
	ctx context.Context,
	config *config.Config,
	monitor system.Monitor,
	compose docker.ComposeService,
) (*Bot, error) {
	session, err := discordgo.New("Bot " + config.DiscordToken)
	if err != nil {
		return nil, fmt.Errorf("error creating Discord session: %w", err)
	}

	// ルーターを初期化して登録
	router := handler.NewRouter(ctx, config, monitor, compose)
	session.AddHandler(router.Handle)
	session.AddHandler(router.HandleInteraction)

	bot := &Bot{
		session:     session,
		config:      config,
		stopTracker: router.StopTracker(),
	}

	return bot, nil
}

// SendMessage は指定されたチャンネルにメッセージを送信します
func (b *Bot) SendMessage(channelID, content string) error {
	_, err := b.session.ChannelMessageSend(channelID, content)
	return err
}

// StopTracker はBotが使用する意図的停止トラッカーを返します
func (b *Bot) StopTracker() *command.StopTracker {
	return b.stopTracker
}

// Start starts the Discord bot session
func (b *Bot) Start(ctx context.Context) error {
	// セッションを開く
	if err := b.session.Open(); err != nil {
		return fmt.Errorf("error opening connection: %w", err)
	}

	logger := logging.FromContext(ctx)
	logger.Info(ctx, "Bot is now running. Press CTRL-C to exit.")
	return nil
}

// Stop stops the Discord bot session
func (b *Bot) Stop() {
	// Discordセッションを閉じる
	_ = b.session.Close()
}
