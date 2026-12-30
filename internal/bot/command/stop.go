package command

import (
	"fmt"
	"sync"

	"github.com/hideA88/game-server-watchdog/pkg/docker"
)

// StopCommand handles the stop command
type StopCommand struct {
	compose           docker.ComposeService
	composePath       string
	serviceOperations *sync.Map
	stopTracker       *StopTracker
}

// NewStopCommand creates a new StopCommand
func NewStopCommand(
	compose docker.ComposeService,
	composePath string,
	stopTracker *StopTracker,
) *StopCommand {
	if composePath == "" {
		composePath = defaultComposePath
	}
	return &StopCommand{
		compose:           compose,
		composePath:       composePath,
		serviceOperations: &sync.Map{},
		stopTracker:       stopTracker,
	}
}

// Name returns the command name
func (c *StopCommand) Name() string {
	return "stop"
}

// Description returns the command description
func (c *StopCommand) Description() string {
	return "指定されたコンテナを停止"
}

// Execute runs the command
func (c *StopCommand) Execute(args []string) (string, error) {
	if len(args) == 0 {
		return "使用方法: `@bot stop <サービス名>`", nil
	}

	serviceName := args[0]
	c.stopTracker.MarkStopped(serviceName)

	ok, msg, err := executeServiceAction(
		c.compose,
		c.composePath,
		c.serviceOperations,
		serviceName,
		c.compose.StopService,
	)
	if err != nil {
		c.stopTracker.ClearStopped(serviceName)
		return fmt.Sprintf("❌ %s の停止に失敗しました: %v", FormatServiceName(serviceName), err), nil
	}
	if !ok {
		c.stopTracker.ClearStopped(serviceName)
		return msg, nil
	}

	return fmt.Sprintf("🛑 %s を停止しました！", FormatServiceName(serviceName)), nil
}
