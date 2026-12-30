package command

import (
	"fmt"
	"sync"

	"github.com/hideA88/game-server-watchdog/pkg/docker"
)

// StartCommand handles the start command
type StartCommand struct {
	compose           docker.ComposeService
	composePath       string
	serviceOperations *sync.Map
	stopTracker       *StopTracker
}

// NewStartCommand creates a new StartCommand
func NewStartCommand(
	compose docker.ComposeService,
	composePath string,
	stopTracker *StopTracker,
) *StartCommand {
	if composePath == "" {
		composePath = defaultComposePath
	}
	return &StartCommand{
		compose:           compose,
		composePath:       composePath,
		serviceOperations: &sync.Map{},
		stopTracker:       stopTracker,
	}
}

// Name returns the command name
func (c *StartCommand) Name() string {
	return "start"
}

// Description returns the command description
func (c *StartCommand) Description() string {
	return "指定されたコンテナを起動"
}

// Execute runs the command
func (c *StartCommand) Execute(args []string) (string, error) {
	if len(args) == 0 {
		return "使用方法: `@bot start <サービス名>`", nil
	}

	serviceName := args[0]
	c.stopTracker.ClearStopped(serviceName)

	ok, msg, err := executeServiceAction(
		c.compose,
		c.composePath,
		c.serviceOperations,
		serviceName,
		c.compose.StartService,
	)
	if err != nil {
		return fmt.Sprintf("❌ %s の起動に失敗しました: %v", FormatServiceName(serviceName), err), nil
	}
	if !ok {
		return msg, nil
	}

	return fmt.Sprintf("🚀 %s を起動しました！", FormatServiceName(serviceName)), nil
}
