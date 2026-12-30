package usermsg

import (
	"strings"
	"testing"
	"time"
)

func boolPtr(v bool) *bool {
	return &v
}

func firstPicker(_ int) int {
	return 0
}

func TestBuildMentionReply(t *testing.T) {
	t.Parallel()

	morning := time.Date(2026, 12, 31, 7, 0, 0, 0, time.Local)
	daytime := time.Date(2026, 12, 31, 14, 0, 0, 0, time.Local)
	evening := time.Date(2026, 12, 31, 21, 0, 0, 0, time.Local)
	lateNight := time.Date(2026, 12, 31, 2, 0, 0, 0, time.Local)

	tests := []struct {
		name         string
		ctx          MentionContext
		wantContains []string
	}{
		{
			name: "キーワード: おはよう",
			ctx: MentionContext{
				Text:   "おはよう",
				Now:    morning,
				Picker: firstPicker,
			},
			wantContains: []string{"おはよ"},
		},
		{
			name: "キーワード: おやすみ",
			ctx: MentionContext{
				Text:   "おやすみ！",
				Now:    lateNight,
				Picker: firstPicker,
			},
			wantContains: []string{"おやすみ"},
		},
		{
			name: "キーワード: ありがとう",
			ctx: MentionContext{
				Text:   "ありがとう",
				Now:    evening,
				Picker: firstPicker,
			},
			wantContains: []string{"どういたしまして"},
		},
		{
			name: "キーワード: おつかれ",
			ctx: MentionContext{
				Text:   "おつかれさま",
				Now:    evening,
				Picker: firstPicker,
			},
			wantContains: []string{"おつかれ"},
		},
		{
			name: "キーワード: 生きてる",
			ctx: MentionContext{
				Text:   "生きてる？",
				Now:    lateNight,
				Picker: firstPicker,
			},
			wantContains: []string{"起きてるよ"},
		},
		{
			name: "キーワード: 眠い",
			ctx: MentionContext{
				Text:   "眠い",
				Now:    lateNight,
				Picker: firstPicker,
			},
			wantContains: []string{"深夜番"},
		},
		{
			name: "キーワード: 調子どう（高負荷時）",
			ctx: MentionContext{
				Text:           "調子どう？",
				Now:            daytime,
				SystemHighLoad: true,
				Picker:         firstPicker,
			},
			wantContains: []string{"CPUかメモリが重いかも"},
		},
		{
			name: "管理チャンネル: 高負荷時は負荷警告セリフ",
			ctx: MentionContext{
				Now:            daytime,
				SystemHighLoad: true,
				Picker:         firstPicker,
			},
			wantContains: []string{"CPUかメモリが重いかも"},
		},
		{
			name: "管理チャンネル: 停止中コンテナあり",
			ctx: MentionContext{
				Now:               daytime,
				StoppedContainers: 2,
				Picker:            firstPicker,
			},
			wantContains: []string{"2 個", "お休み中"},
		},
		{
			name: "管理チャンネル: 正常稼働時は平和セリフ",
			ctx: MentionContext{
				Now:    daytime,
				Picker: firstPicker,
			},
			wantContains: []string{"平和だよ"},
		},
		{
			name: "管理チャンネル: 時間帯（朝）の候補が選ばれる",
			ctx: MentionContext{
				Now: morning,
				Picker: func(_ int) int {
					return 1
				},
			},
			wantContains: []string{"朝"},
		},
		{
			name: "管理チャンネル: 時間帯（深夜）の候補が選ばれる",
			ctx: MentionContext{
				Now: lateNight,
				Picker: func(_ int) int {
					return 1
				},
			},
			wantContains: []string{"深夜番"},
		},
		{
			name: "ゲームチャンネル: 稼働中",
			ctx: MentionContext{
				Service:     "minecraft",
				CanControl:  true,
				GameRunning: boolPtr(true),
				Now:         evening,
				Picker:      firstPicker,
			},
			wantContains: []string{"minecraft", "元気に動いてるよ"},
		},
		{
			name: "ゲームチャンネル: 停止中（操作権限あり）",
			ctx: MentionContext{
				Service:     "palworld",
				CanControl:  true,
				GameRunning: boolPtr(false),
				Now:         evening,
				Picker:      firstPicker,
			},
			wantContains: []string{"palworld", "お休み中", "ボタン押して"},
		},
		{
			name: "ゲームチャンネル: 停止中（操作権限なし）",
			ctx: MentionContext{
				Service:     "palworld",
				CanControl:  false,
				GameRunning: boolPtr(false),
				Now:         evening,
				Picker:      firstPicker,
			},
			wantContains: []string{"palworld", "部長か管理者"},
		},
		{
			name: "ゲームチャンネル: 状態不明",
			ctx: MentionContext{
				Service:    "valheim",
				CanControl: true,
				Now:        daytime,
				Picker:     firstPicker,
			},
			wantContains: []string{"valheim", "見張り番"},
		},
		{
			name: "範囲外インデックスを返すPickerでもパニックしない",
			ctx: MentionContext{
				Now: daytime,
				Picker: func(_ int) int {
					return 999
				},
			},
			wantContains: []string{"平和だよ"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			got := BuildMentionReply(tt.ctx)
			if got == "" {
				t.Fatal("BuildMentionReply() returned empty string")
			}
			for _, want := range tt.wantContains {
				if !strings.Contains(got, want) {
					t.Errorf("BuildMentionReply() = %q, want to contain %q", got, want)
				}
			}
		})
	}
}
