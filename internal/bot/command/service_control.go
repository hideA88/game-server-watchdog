package command

import (
	"fmt"
	"sync"

	"github.com/hideA88/game-server-watchdog/pkg/docker"
)

func executeServiceAction(
	compose docker.ComposeService,
	composePath string,
	locks *sync.Map,
	serviceName string,
	action func(composePath, serviceName string) error,
) (bool, string, error) {
	if _, loaded := locks.LoadOrStore(serviceName, true); loaded {
		msg := fmt.Sprintf("⚠️ %s は現在操作中です。しばらくお待ちください。", FormatServiceName(serviceName))
		return false, msg, nil
	}
	defer locks.Delete(serviceName)

	containers, err := compose.ListContainers(composePath)
	if err != nil {
		return false, "", fmt.Errorf("コンテナ情報の取得に失敗しました: %w", err)
	}

	found := false
	for i := range containers {
		if containers[i].Service == serviceName {
			found = true
			break
		}
	}
	if !found {
		return false, fmt.Sprintf("❌ サービス '%s' が見つかりません", serviceName), nil
	}

	if err := action(composePath, serviceName); err != nil {
		return false, "", err
	}
	return true, "", nil
}
