package handler

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/bwmarrin/discordgo"

	"github.com/hideA88/game-server-watchdog/config"
	"github.com/hideA88/game-server-watchdog/internal/bot/command"
	"github.com/hideA88/game-server-watchdog/internal/bot/usermsg"
	"github.com/hideA88/game-server-watchdog/pkg/docker"
	"github.com/hideA88/game-server-watchdog/pkg/logging"
	"github.com/hideA88/game-server-watchdog/pkg/system"
)

const helpCommandName = "help"

// CommandHandler represents a command handler with its function
type CommandHandler struct {
	Cmd         command.Command
	SendMsgFunc sendMessageFunc
}

type sendMessageFunc func(
	s *discordgo.Session,
	m *discordgo.MessageCreate,
	content string,
	components []discordgo.MessageComponent,
) (*discordgo.Message, error)

func sendMessage(
	s *discordgo.Session,
	m *discordgo.MessageCreate,
	content string,
	components []discordgo.MessageComponent,
) (*discordgo.Message, error) {
	if len(components) > 0 {
		return s.ChannelMessageSendComplex(m.ChannelID, &discordgo.MessageSend{
			Content:    content,
			Components: components,
		})
	}
	return s.ChannelMessageSend(m.ChannelID, content)
}

// Router はメッセージをルーティングして適切なコマンドに振り分ける
type Router struct {
	ctx                 context.Context
	config              *config.Config
	monitor             system.Monitor
	compose             docker.ComposeService
	commands            map[string]*CommandHandler
	interactionHandlers []command.InteractionHandler
	containerCmd        *command.ContainerCommand
	stopTracker         *command.StopTracker
}

// NewRouter は新しいルーターを作成し、コマンドを登録
func NewRouter(ctx context.Context, cfg *config.Config, monitor system.Monitor, compose docker.ComposeService) *Router {
	stopTracker := command.NewStopTracker()
	r := &Router{
		ctx:                 ctx,
		config:              cfg,
		monitor:             monitor,
		compose:             compose,
		commands:            make(map[string]*CommandHandler),
		interactionHandlers: []command.InteractionHandler{},
		stopTracker:         stopTracker,
	}

	// コマンドを初期化して登録
	pingCmd := command.NewPingCommand()
	helpCmd := command.NewHelpCommand()
	statusCmd := command.NewStatusCommand(monitor)
	monitorCmd := command.NewMonitorCommand(ctx, compose, monitor, cfg.DockerComposePath)
	monitorCmd.SetStopTracker(stopTracker)
	containerCmd := command.NewContainerCommand(compose, cfg.DockerComposePath)
	startCmd := command.NewStartCommand(compose, cfg.DockerComposePath, stopTracker)
	stopCmd := command.NewStopCommand(compose, cfg.DockerComposePath, stopTracker)
	restartCmd := command.NewRestartCommand(compose, cfg.DockerComposePath)
	restartCmd.SetStopTracker(stopTracker)
	logsCmd := command.NewLogsCommand(compose, cfg.DockerComposePath)
	r.containerCmd = containerCmd

	r.RegisterCommand(pingCmd, sendMessage)
	r.RegisterCommand(helpCmd, sendMessage)
	r.RegisterCommand(statusCmd, sendMessage)
	r.RegisterCommand(monitorCmd, sendMessage)
	r.RegisterCommand(containerCmd, sendMessage)
	r.RegisterCommand(startCmd, sendMessage)
	r.RegisterCommand(stopCmd, sendMessage)
	r.RegisterCommand(restartCmd, sendMessage)
	r.RegisterCommand(logsCmd, sendMessage)

	// インタラクションハンドラーを登録
	r.RegisterInteractionHandler(monitorCmd)

	// helpコマンドに利用可能なコマンドを設定
	commands := []command.Command{
		pingCmd, helpCmd, statusCmd, monitorCmd, containerCmd,
		startCmd, stopCmd, restartCmd, logsCmd,
	}
	helpCmd.SetCommands(commands)

	return r
}

// StopTracker はルーターが使用する意図的停止トラッカーを返します
func (r *Router) StopTracker() *command.StopTracker {
	return r.stopTracker
}

// RegisterCommand はコマンドを登録
func (r *Router) RegisterCommand(cmd command.Command, sendMsgFunc sendMessageFunc) {
	r.commands[cmd.Name()] = &CommandHandler{
		Cmd:         cmd,
		SendMsgFunc: sendMsgFunc,
	}
}

// RegisterInteractionHandler はインタラクションハンドラーを登録
func (r *Router) RegisterInteractionHandler(handler command.InteractionHandler) {
	r.interactionHandlers = append(r.interactionHandlers, handler)
}

func stripMentions(content string, mentions []string) string {
	cleanContent := strings.TrimSpace(content)
	for _, userID := range mentions {
		mention := "<@" + userID + ">"
		cleanContent = strings.ReplaceAll(cleanContent, mention, "")
		mention = "<@!" + userID + ">"
		cleanContent = strings.ReplaceAll(cleanContent, mention, "")
	}
	return strings.TrimSpace(cleanContent)
}

// ParseCommand はメッセージからメンションを削除してコマンドと引数を抽出
func ParseCommand(content string, mentions []string) (command string, args []string) {
	cleanContent := stripMentions(content, mentions)

	// コマンドと引数を分割
	parts := strings.Fields(cleanContent)
	if len(parts) == 0 {
		return "", nil
	}

	command = strings.ToLower(parts[0])
	args = parts[1:]
	return command, args
}

// CheckMention はメッセージ内に特定のユーザーがメンションされているかチェック
func CheckMention(mentions []string, targetUserID string) bool {
	for _, userID := range mentions {
		if userID == targetUserID {
			return true
		}
	}
	return false
}

// ExecuteCommand はコマンドを実行して結果を返す
func (r *Router) ExecuteCommand(commandName string, args []string) (string, error) {
	handler, exists := r.commands[commandName]
	if !exists {
		return "", fmt.Errorf("不明なコマンドです。`@ボット help`でコマンド一覧を確認してください。")
	}
	return handler.Cmd.Execute(args)
}

// Handle はDiscordのメッセージイベントを処理
func (r *Router) Handle(s *discordgo.Session, m *discordgo.MessageCreate) {
	logger := logging.FromContext(r.ctx)

	// ボット自身のメッセージは無視
	if m.Author.ID == s.State.User.ID {
		return
	}

	// メンションされたユーザーのIDリストを作成
	mentionIDs := make([]string, len(m.Mentions))
	for i, user := range m.Mentions {
		mentionIDs[i] = user.ID
	}

	// ボットがメンションされているかチェック
	if !CheckMention(mentionIDs, s.State.User.ID) {
		return
	}

	// アクセス権限チェック
	roleIDs := extractMemberRoles(m.Member)
	if !IsAuthorizedWithRoles(r.config, m.ChannelID, m.Author.ID, roleIDs) {
		logger.Warn(r.ctx, "Unauthorized access attempt",
			logging.String("user_id", m.Author.ID),
			logging.String("channel_id", m.ChannelID))
		return
	}

	// コマンドをパース
	commandName, args := ParseCommand(m.Content, mentionIDs)
	mentionText := stripMentions(m.Content, mentionIDs)

	// ゲーム専用チャンネルの場合はスコープ制御を適用
	scope, gameCfg := ResolveChannelScope(r.config, m.ChannelID)
	if commandName == "" {
		if scope == ScopeGame {
			r.sendGameMentionReply(s, m, gameCfg, roleIDs, mentionText)
		} else {
			r.sendAdminMentionReply(s, m, mentionText)
		}
		return
	}

	if scope == ScopeGame {
		r.handleGameChannelCommand(s, m, gameCfg, commandName, args, roleIDs, mentionText)
		return
	}

	r.handleAdminCommand(s, m, commandName, args, mentionText)
}

func (r *Router) handleAdminCommand(
	s *discordgo.Session,
	m *discordgo.MessageCreate,
	commandName string,
	args []string,
	mentionText string,
) {
	logger := logging.FromContext(r.ctx)

	// 未登録コマンド（雑談・呼びかけ）は人格応答＋ボタンを返す
	handler, exists := r.commands[commandName]
	if !exists {
		r.sendAdminMentionReply(s, m, mentionText)
		return
	}

	// コマンドを実行
	result, err := r.ExecuteCommand(commandName, args)
	if err != nil {
		logger.Error(r.ctx, "コマンド実行エラー", logging.ErrorField(err))
		_, _ = s.ChannelMessageSend(m.ChannelID, err.Error())
		return
	}

	// インタラクティブコマンドの場合はコンポーネントも送信
	var components []discordgo.MessageComponent
	if commandName == helpCommandName {
		components = buildAdminHelpComponents()
	} else if interactiveCmd, ok := handler.Cmd.(interface {
		GetComponents(args []string) ([]discordgo.MessageComponent, error)
	}); ok {
		if comps, err := interactiveCmd.GetComponents(args); err == nil {
			components = comps
		}
	}

	if _, err := handler.SendMsgFunc(s, m, result, components); err != nil {
		logger.Error(r.ctx, "メッセージの送信に失敗しました", logging.ErrorField(err))
		_, _ = s.ChannelMessageSend(m.ChannelID, "メッセージの送信中にエラーが発生しました。")
	}
}

func extractMemberRoles(member *discordgo.Member) []string {
	if member == nil {
		return nil
	}
	return member.Roles
}

func (r *Router) handleGameChannelCommand(
	s *discordgo.Session,
	m *discordgo.MessageCreate,
	gameCfg config.GameChannelConfig,
	commandName string,
	args []string,
	roleIDs []string,
	mentionText string,
) {
	logger := logging.FromContext(r.ctx)

	switch commandName {
	case "ping":
		res, _ := r.ExecuteCommand("ping", nil)
		_, _ = s.ChannelMessageSend(m.ChannelID, res)
	case helpCommandName:
		r.sendGameHelp(s, m, gameCfg, roleIDs)
	case "status":
		res, err := r.containerCmd.ExecuteGameStatus(gameCfg.Service)
		if err != nil {
			logger.Error(r.ctx, "ゲームステータス取得エラー", logging.ErrorField(err))
			_, _ = s.ChannelMessageSend(m.ChannelID, err.Error())
			return
		}
		_, _ = s.ChannelMessageSend(m.ChannelID, res)
	case "start", "stop", "restart":
		if !CanControlGameService(r.config, gameCfg, m.Author.ID, roleIDs) {
			_, _ = s.ChannelMessageSend(m.ChannelID, "⛔ この操作は管理者または各部の部長のみ実行できます。")
			return
		}
		if len(args) > 0 && args[0] != gameCfg.Service {
			msg := fmt.Sprintf("⚠️ このチャンネルでは `%s` のみ操作できます。", gameCfg.Service)
			_, _ = s.ChannelMessageSend(m.ChannelID, msg)
			return
		}
		res, err := r.ExecuteCommand(commandName, []string{gameCfg.Service})
		if err != nil {
			logger.Error(r.ctx, "ゲーム操作コマンドエラー", logging.ErrorField(err))
			_, _ = s.ChannelMessageSend(m.ChannelID, err.Error())
			return
		}
		_, _ = s.ChannelMessageSend(m.ChannelID, res)
	default:
		if isAdminOnlyCommand(commandName) {
			_, _ = s.ChannelMessageSend(m.ChannelID, "⚠️ このコマンドは管理チャンネルでのみ使用できます。")
			return
		}
		r.sendGameMentionReply(s, m, gameCfg, roleIDs, mentionText)
	}
}

func isAdminOnlyCommand(commandName string) bool {
	switch commandName {
	case "monitor", "container", "logs":
		return true
	default:
		return false
	}
}

func (r *Router) buildMentionContext(text string, service string, canControl bool) usermsg.MentionContext {
	ctx := usermsg.MentionContext{
		Text:       text,
		Service:    service,
		CanControl: canControl,
		Now:        time.Now(),
	}

	if service == "" {
		if r.monitor != nil {
			if info, err := r.monitor.GetSystemInfo(); err == nil && info != nil {
				threshold := usermsg.HighLoadThresholdPercent()
				ctx.SystemHighLoad = info.CPUUsagePercent >= threshold || info.MemoryUsedPercent >= threshold
			}
		}
		if r.compose != nil && r.config != nil {
			if containers, err := r.compose.ListContainers(r.config.DockerComposePath); err == nil {
				for _, c := range containers {
					if c.State != "running" {
						ctx.StoppedContainers++
					}
				}
			}
		}
		return ctx
	}

	if r.compose != nil && r.config != nil {
		if containers, err := r.compose.ListContainers(r.config.DockerComposePath); err == nil {
			for _, c := range containers {
				if c.Service == service {
					running := c.State == "running"
					ctx.GameRunning = &running
					break
				}
			}
		}
	}
	return ctx
}

func (r *Router) sendAdminMentionReply(
	s *discordgo.Session,
	m *discordgo.MessageCreate,
	mentionText string,
) {
	reply := usermsg.BuildMentionReply(r.buildMentionContext(mentionText, "", true))
	_, _ = s.ChannelMessageSendComplex(m.ChannelID, &discordgo.MessageSend{
		Content:    reply,
		Components: buildAdminHelpComponents(),
	})
}

func (r *Router) sendGameMentionReply(
	s *discordgo.Session,
	m *discordgo.MessageCreate,
	gameCfg config.GameChannelConfig,
	roleIDs []string,
	mentionText string,
) {
	canControl := CanControlGameService(r.config, gameCfg, m.Author.ID, roleIDs)
	reply := usermsg.BuildMentionReply(r.buildMentionContext(mentionText, gameCfg.Service, canControl))
	_, _ = s.ChannelMessageSendComplex(m.ChannelID, &discordgo.MessageSend{
		Content:    reply,
		Components: buildGameHelpComponents(gameCfg.Service, canControl),
	})
}

func (r *Router) sendGameHelp(
	s *discordgo.Session,
	m *discordgo.MessageCreate,
	gameCfg config.GameChannelConfig,
	roleIDs []string,
) {
	canControl := CanControlGameService(r.config, gameCfg, m.Author.ID, roleIDs)
	helpMsg := fmt.Sprintf(
		"**%s チャンネルで利用可能なコマンド:**\n"+
			"`@ボット ping` - 応答確認\n"+
			"`@ボット status` - %s の稼働状況を表示",
		gameCfg.Service, gameCfg.Service,
	)
	if canControl {
		helpMsg += fmt.Sprintf(
			"\n`@ボット start` - %s を起動\n"+
				"`@ボット stop` - %s を停止\n"+
				"`@ボット restart` - %s を再起動",
			gameCfg.Service, gameCfg.Service, gameCfg.Service,
		)
	}
	_, _ = s.ChannelMessageSendComplex(m.ChannelID, &discordgo.MessageSend{
		Content:    helpMsg,
		Components: buildGameHelpComponents(gameCfg.Service, canControl),
	})
}

// HandleInteraction はDiscordのインタラクションイベントを処理
func (r *Router) HandleInteraction(s *discordgo.Session, i *discordgo.InteractionCreate) {
	logger := logging.FromContext(r.ctx)

	// メッセージコンポーネントのインタラクションのみ処理
	if i.Type != discordgo.InteractionMessageComponent {
		return
	}

	// アクセス権限チェック
	var userID string
	var roleIDs []string
	if i.Member != nil {
		roleIDs = i.Member.Roles
		if i.Member.User != nil {
			userID = i.Member.User.ID
		}
	}
	if !IsAuthorizedWithRoles(r.config, i.ChannelID, userID, roleIDs) {
		logger.Warn(r.ctx, "Unauthorized interaction",
			logging.String("user_id", userID),
			logging.String("channel_id", i.ChannelID))
		err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{
				Content: "このアクションを実行する権限がありません。",
				Flags:   discordgo.MessageFlagsEphemeral,
			},
		})
		if err != nil {
			logger.Error(r.ctx, "Failed to respond to unauthorized interaction", logging.ErrorField(err))
		}
		return
	}

	data := i.MessageComponentData()

	if strings.HasPrefix(data.CustomID, helpActionPrefix) {
		r.handleHelpButtonInteraction(s, i, data.CustomID, userID, roleIDs)
		return
	}

	// 登録されたハンドラーから適切なものを探す
	for _, handler := range r.interactionHandlers {
		if handler.CanHandle(data.CustomID) {
			if err := handler.HandleInteraction(s, i); err != nil {
				logger.Error(r.ctx, "Failed to handle interaction", logging.ErrorField(err))
				// エラー応答を試みる
				_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
					Type: discordgo.InteractionResponseChannelMessageWithSource,
					Data: &discordgo.InteractionResponseData{
						Content: "処理中にエラーが発生しました。",
						Flags:   discordgo.MessageFlagsEphemeral,
					},
				})
			}
			return
		}
	}

	// 未知のインタラクション
	logger.Warn(r.ctx, "Unknown interaction custom ID",
		logging.String("custom_id", data.CustomID))
}
