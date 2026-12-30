package usermsg

import (
	"fmt"
	"math/rand/v2"
	"strings"
	"time"
)

const highLoadThresholdPercent = 80.0

// HighLoadThresholdPercent は高負荷判定に使用する CPU / メモリ使用率のしきい値です。
func HighLoadThresholdPercent() float64 {
	return highLoadThresholdPercent
}

// MentionContext はメンション応答の生成に必要なコンテキスト情報を保持します。
type MentionContext struct {
	// Text はメンションを除いたユーザーの発言テキスト。
	Text string
	// Service はゲームチャンネルの対象サービス名（管理チャンネル等の場合は空文字）。
	Service string
	// CanControl はゲームチャンネルで起動・停止・再起動の操作権限があるかどうか。
	CanControl bool
	// Now は現在時刻（ゼロ値の場合は time.Now() を使用）。
	Now time.Time
	// SystemHighLoad は CPU またはメモリが高負荷状態かどうか。
	SystemHighLoad bool
	// StoppedContainers は停止中のコンテナ数（管理チャンネル向け）。
	StoppedContainers int
	// GameRunning は対象ゲームコンテナが稼働中かどうか（nil の場合は不明）。
	GameRunning *bool
	// Picker は候補スライスからインデックスを選ぶ関数（nil の場合は乱数を使用）。
	Picker func(n int) int
}

type keywordReplyRule struct {
	keywords []string
	replies  []string
}

var keywordReplyRules = []keywordReplyRule{
	{
		keywords: []string{"おはよう", "おは"},
		replies: []string{
			"……ん、おはよ。見張り番はこれから寝たいとこだけど。",
			"おはよー。今日もサーバーは一応動いてるよ、たぶん。",
			"ふぁ……おはよう。朝から元気だねえ。",
		},
	},
	{
		keywords: []string{"おやすみ"},
		replies: []string{
			"おやすみー。あとは見張っとくからゆっくり寝な。",
			"ん、おやすみ。何かあったら通知しとくよ。",
			"おつかれ、おやすみ。深夜番は任せて。",
		},
	},
	{
		keywords: []string{"ありがとう", "あざす", "助かる", "たすかる"},
		replies: []string{
			"ん、どういたしまして。仕事しただけだし。",
			"おっ、礼を言われるとちょっと照れるな。また何かあればボタンどうぞ。",
			"いえいえ。見張り番冥利に尽きるね。",
		},
	},
	{
		keywords: []string{"おつかれ", "お疲れ", "疲れ"},
		replies: []string{
			"そっちもおつかれ。ほら、サーバーでも眺めて一息つきなよ。",
			"おつかれさまー。こっちは座って見てるだけだから楽なもんよ。",
			"おつかれ。何か操作するなら下のボタン使っちゃって。",
		},
	},
	{
		keywords: []string{"生きてる", "起きてる", "いる？", "寝てる"},
		replies: []string{
			"……ん、起きてるよ。寝てないってば。",
			"ちゃんと生きてるよ。呼吸するようにログ眺めてる。",
			"いるいる。見張り番がサボるわけないじゃん……たぶん。",
		},
	},
	{
		keywords: []string{"眠い", "ねむい", "ねむ"},
		replies: []string{
			"わかる……こっちも深夜番でずっと眠い。",
			"コーヒーでも淹れる？見張りは交代できないけどさ。",
			"ねむいよね。操作だけボタンでサクッと済ませちゃおう。",
		},
	},
}

var statusKeywords = []string{"調子", "元気", "どう？", "状況"}

// BuildMentionReply は気だるげ・マイペースな見張り番としてのメンション応答文を生成します。
func BuildMentionReply(ctx MentionContext) string {
	now := ctx.Now
	if now.IsZero() {
		now = time.Now()
	}
	pick := ctx.Picker
	if pick == nil {
		pick = rand.IntN
	}

	trimmed := strings.TrimSpace(ctx.Text)
	if trimmed != "" {
		if containsAny(trimmed, statusKeywords) {
			if statusLines := buildStatusCandidates(ctx); len(statusLines) > 0 {
				return pickFrom(statusLines, pick)
			}
			return pickFrom([]string{
				"んー、まあぼちぼちかな。気になるなら下のボタンで見てみて。",
				"こっちはいつも通りマイペースだよ。サーバーの調子はボタンから確認できるよ。",
				"悪くないよ。今のところは平和そのもの。",
			}, pick)
		}
		for _, rule := range keywordReplyRules {
			if containsAny(trimmed, rule.keywords) {
				return pickFrom(rule.replies, pick)
			}
		}
	}

	candidates := buildStatusCandidates(ctx)
	if !ctx.SystemHighLoad {
		candidates = append(candidates, buildTimeOfDayCandidates(now)...)
		candidates = append(candidates,
			"はいはい、見張り番ですよっと。何か用？",
			"呼んだ？詳しいコマンドが見たいときは `@ボット help` って打ってね。",
		)
	}

	return pickFrom(candidates, pick)
}

func buildStatusCandidates(ctx MentionContext) []string {
	if ctx.Service != "" {
		if ctx.GameRunning != nil {
			if *ctx.GameRunning {
				return []string{
					fmt.Sprintf("ん、呼んだ？`%s` は今のところ元気に動いてるよ。", ctx.Service),
					fmt.Sprintf("はいはい、見張り番ですよっと。`%s` は稼働中。用があるならボタンどうぞ。", ctx.Service),
				}
			}
			if ctx.CanControl {
				return []string{
					fmt.Sprintf("……ん？`%s` は今お休み中みたいだね。起こすなら下のボタン押して。", ctx.Service),
					fmt.Sprintf("お疲れ。`%s` は止まってるっぽいよ。起動する？", ctx.Service),
				}
			}
			return []string{
				fmt.Sprintf("……ん？`%s` は今お休み中みたいだね。動かしたいときは部長か管理者に頼んでみて。", ctx.Service),
			}
		}
		return []string{
			fmt.Sprintf("はいはい、`%s` の見張り番だよ。用があるなら下のボタンからどうぞ。", ctx.Service),
		}
	}

	if ctx.SystemHighLoad {
		return []string{
			"……ん、ちょっとCPUかメモリが重いかも。下のボタンで様子見とく？",
			"呼んだ？サーバーが少し息切れしてるっぽいんだよね。確認しとく？",
		}
	}
	if ctx.StoppedContainers > 0 {
		return []string{
			fmt.Sprintf("ん、呼んだ？いま %d 個ほどお休み中のコンテナがあるみたいだよ。", ctx.StoppedContainers),
			"はいはい、見張り番です。いくつか止まってるコンテナがあるっぽいね。",
		}
	}
	return []string{
		"……ん、呼んだ？こっちは今のところ平和だよ。",
	}
}

func buildTimeOfDayCandidates(now time.Time) []string {
	hour := now.Hour()
	switch {
	case hour >= 5 && hour <= 10:
		return []string{
			"ん……まだ朝か……。サーバーはちゃんと起きてるよ。",
			"朝からご苦労さま。見張り番はぼちぼちやってるよ。",
		}
	case hour >= 11 && hour <= 17:
		return []string{
			"こんちは。見張り番やってるよ。用があるならボタンどうぞ。",
			"……ふぁ。昼下がりは平和でいいね。何か操作する？",
		}
	case hour >= 18 && hour <= 23:
		return []string{
			"おつかれ。今夜もサーバー見張ってるよ。",
			"こんばんは。今日も異常なし……のつもり。確認する？",
		}
	default:
		return []string{
			"……こんな時間に呼ぶ？深夜番だから起きてるけどさ。",
			"深夜の見張り番へようこそ。用件は下のボタンでサクッとどうぞ。",
		}
	}
}

func containsAny(text string, keywords []string) bool {
	lower := strings.ToLower(text)
	for _, kw := range keywords {
		if strings.Contains(lower, strings.ToLower(kw)) {
			return true
		}
	}
	return false
}

func pickFrom(candidates []string, pick func(n int) int) string {
	if len(candidates) == 0 {
		return "……ん、呼んだ？"
	}
	if len(candidates) == 1 {
		return candidates[0]
	}
	idx := pick(len(candidates))
	if idx >= 0 && idx < len(candidates) {
		return candidates[idx]
	}
	return candidates[0]
}
