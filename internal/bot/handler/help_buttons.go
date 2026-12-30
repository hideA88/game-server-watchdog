package handler

import (
	"fmt"
	"strings"

	"github.com/bwmarrin/discordgo"

	"github.com/hideA88/game-server-watchdog/pkg/logging"
)

const (
	helpActionPrefix       = "help_action_"
	helpActionAdminStatus  = "help_action_admin_status"
	helpActionAdminMonitor = "help_action_admin_monitor"
	helpActionGamePrefix   = "help_action_game_"
)

func buildAdminHelpComponents() []discordgo.MessageComponent {
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{
			Components: []discordgo.MessageComponent{
				discordgo.Button{
					Label:    "🖥️ 監視ダッシュボード",
					Style:    discordgo.PrimaryButton,
					CustomID: helpActionAdminMonitor,
				},
				discordgo.Button{
					Label:    "📊 サーバーステータス",
					Style:    discordgo.SecondaryButton,
					CustomID: helpActionAdminStatus,
				},
			},
		},
	}
}

func buildGameHelpComponents(service string, canControl bool) []discordgo.MessageComponent {
	buttons := []discordgo.MessageComponent{
		discordgo.Button{
			Label:    "📊 ステータス確認",
			Style:    discordgo.PrimaryButton,
			CustomID: fmt.Sprintf("%sstatus_%s", helpActionGamePrefix, service),
		},
	}
	if canControl {
		buttons = append(buttons,
			discordgo.Button{
				Label:    "🚀 起動",
				Style:    discordgo.SuccessButton,
				CustomID: fmt.Sprintf("%sstart_%s", helpActionGamePrefix, service),
			},
			discordgo.Button{
				Label:    "🛑 停止",
				Style:    discordgo.DangerButton,
				CustomID: fmt.Sprintf("%sstop_%s", helpActionGamePrefix, service),
			},
			discordgo.Button{
				Label:    "🔄 再起動",
				Style:    discordgo.SecondaryButton,
				CustomID: fmt.Sprintf("%srestart_%s", helpActionGamePrefix, service),
			},
		)
	}
	return []discordgo.MessageComponent{
		discordgo.ActionsRow{Components: buttons},
	}
}

func (r *Router) handleHelpButtonInteraction(
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
	customID string,
	userID string,
	roleIDs []string,
) {
	logger := logging.FromContext(r.ctx)
	scope, gameCfg := ResolveChannelScope(r.config, i.ChannelID)

	if customID == helpActionAdminStatus || customID == helpActionAdminMonitor {
		if scope != ScopeAdmin && scope != ScopeLegacy {
			respondEphemeral(s, i, "⚠️ この操作は管理チャンネルでのみ使用できます。")
			return
		}
		r.handleAdminHelpButton(s, i, customID)
		return
	}

	if !strings.HasPrefix(customID, helpActionGamePrefix) {
		return
	}
	rest := strings.TrimPrefix(customID, helpActionGamePrefix)
	parts := strings.SplitN(rest, "_", 2)
	if len(parts) != 2 {
		logger.Warn(r.ctx, "Invalid game help button customID", logging.String("custom_id", customID))
		return
	}
	action, service := parts[0], parts[1]

	if scope != ScopeGame || gameCfg.Service != service {
		respondEphemeral(s, i, "⚠️ このチャンネルではこの操作を実行できません。")
		return
	}

	if action == "status" {
		res, err := r.containerCmd.ExecuteGameStatus(service)
		if err != nil {
			respondEphemeral(s, i, err.Error())
			return
		}
		_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
			Type: discordgo.InteractionResponseChannelMessageWithSource,
			Data: &discordgo.InteractionResponseData{Content: res},
		})
		return
	}

	if action != "start" && action != "stop" && action != "restart" {
		return
	}
	if !CanControlGameService(r.config, gameCfg, userID, roleIDs) {
		respondEphemeral(s, i, "⛔ この操作は管理者または各部の部長のみ実行できます。")
		return
	}

	r.executeDeferredAction(s, i, func() (string, []discordgo.MessageComponent, error) {
		res, err := r.ExecuteCommand(action, []string{service})
		return res, nil, err
	})
}

func (r *Router) handleAdminHelpButton(
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
	customID string,
) {
	if customID == helpActionAdminStatus {
		r.executeDeferredAction(s, i, func() (string, []discordgo.MessageComponent, error) {
			res, err := r.ExecuteCommand("status", nil)
			return res, nil, err
		})
		return
	}

	if customID == helpActionAdminMonitor {
		r.executeDeferredAction(s, i, func() (string, []discordgo.MessageComponent, error) {
			res, err := r.ExecuteCommand("monitor", nil)
			if err != nil {
				return "", nil, err
			}
			var comps []discordgo.MessageComponent
			if handler, ok := r.commands["monitor"]; ok {
				if interactiveCmd, ok := handler.Cmd.(interface {
					GetComponents(args []string) ([]discordgo.MessageComponent, error)
				}); ok {
					comps, _ = interactiveCmd.GetComponents(nil)
				}
			}
			return res, comps, nil
		})
	}
}

func (r *Router) executeDeferredAction(
	s *discordgo.Session,
	i *discordgo.InteractionCreate,
	fn func() (string, []discordgo.MessageComponent, error),
) {
	logger := logging.FromContext(r.ctx)
	if err := s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseDeferredChannelMessageWithSource,
	}); err != nil {
		logger.Error(r.ctx, "Failed to defer interaction", logging.ErrorField(err))
		return
	}

	content, comps, err := fn()
	if err != nil {
		content = err.Error()
		comps = nil
	}

	edit := &discordgo.WebhookEdit{Content: &content}
	if comps != nil {
		edit.Components = &comps
	}
	if _, err := s.InteractionResponseEdit(i.Interaction, edit); err != nil {
		logger.Error(r.ctx, "Failed to edit deferred response", logging.ErrorField(err))
	}
}

func respondEphemeral(s *discordgo.Session, i *discordgo.InteractionCreate, msg string) {
	_ = s.InteractionRespond(i.Interaction, &discordgo.InteractionResponse{
		Type: discordgo.InteractionResponseChannelMessageWithSource,
		Data: &discordgo.InteractionResponseData{
			Content: msg,
			Flags:   discordgo.MessageFlagsEphemeral,
		},
	})
}
