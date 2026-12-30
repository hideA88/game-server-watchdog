package command

import "sync"

// StopTracker はユーザー操作による意図的なサービス停止状態を追跡します
type StopTracker struct {
	mu      sync.RWMutex
	stopped map[string]bool
}

// NewStopTracker は新しい StopTracker を作成します
func NewStopTracker() *StopTracker {
	return &StopTracker{
		stopped: make(map[string]bool),
	}
}

// MarkStopped はサービスが意図的に停止されたことを記録します
func (t *StopTracker) MarkStopped(service string) {
	if t == nil || service == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	t.stopped[service] = true
}

// ClearStopped はサービスの意図的停止記録を解除します
func (t *StopTracker) ClearStopped(service string) {
	if t == nil || service == "" {
		return
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	delete(t.stopped, service)
}

// IsIntentionallyStopped はサービスが意図的に停止中かどうかを返します
func (t *StopTracker) IsIntentionallyStopped(service string) bool {
	if t == nil || service == "" {
		return false
	}
	t.mu.RLock()
	defer t.mu.RUnlock()
	return t.stopped[service]
}
