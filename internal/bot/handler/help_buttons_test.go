package handler

import (
	"testing"

	"github.com/bwmarrin/discordgo"
)

func TestBuildAdminHelpComponents(t *testing.T) {
	t.Parallel()
	comps := buildAdminHelpComponents()
	if len(comps) != 1 {
		t.Fatalf("expected 1 ActionsRow, got %d", len(comps))
	}
	row, ok := comps[0].(discordgo.ActionsRow)
	if !ok {
		t.Fatalf("expected ActionsRow, got %T", comps[0])
	}
	if len(row.Components) != 2 {
		t.Fatalf("expected 2 buttons, got %d", len(row.Components))
	}
}

func TestBuildGameHelpComponents(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		service     string
		canControl  bool
		wantButtons int
	}{
		{
			name:        "一般部員はステータス確認ボタンのみ",
			service:     "minecraft",
			canControl:  false,
			wantButtons: 1,
		},
		{
			name:        "管理者・部長は起動/停止/再起動ボタンも表示",
			service:     "palworld",
			canControl:  true,
			wantButtons: 4,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			comps := buildGameHelpComponents(tt.service, tt.canControl)
			if len(comps) != 1 {
				t.Fatalf("expected 1 ActionsRow, got %d", len(comps))
			}
			row, ok := comps[0].(discordgo.ActionsRow)
			if !ok {
				t.Fatalf("expected ActionsRow, got %T", comps[0])
			}
			if len(row.Components) != tt.wantButtons {
				t.Errorf("got %d buttons, want %d", len(row.Components), tt.wantButtons)
			}
		})
	}
}
