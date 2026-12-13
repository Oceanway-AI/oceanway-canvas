package app

import (
	"errors"
	"testing"

	"yingce/backend/internal/canvas/contract"
)

func TestStudioAgentModelAuthority(t *testing.T) {
	for _, tc := range []struct {
		prompt, hint, draft, def, want string
		change, wantErr, reads         bool
	}{
		{"画一张商品图", "first", "", "second", "second", false, false, true},
		{"画一张商品图", "", "", "", "", false, true, true},
		{"画一张商品图", "first", "saved", "", "saved", false, false, false},
		{"使用模型：chosen\n画一张商品图", "first", "saved", "", "chosen", false, false, false},
		{"请用 chosen-fast 生成图片", "chosen", "", "", "chosen-fast", false, false, false},
		{`{"type":"form_answer","answers":{"imageModel":"chosen"},"displayAnswers":{"imageModel":"chosen"}}`, "first", "saved", "", "chosen", false, false, false},
		{`{"type":"form_answer","answers":{"model":"first"},"displayAnswers":{"model":"使用默认模型"}}`, "first", "", "", "", false, true, false},
		{"用 first 生成还是 second 更好？", "first", "", "", "", false, true, false},
		{"不要用 first", "", "", "first", "", false, true, true},
		{"不要用 first", "first", "saved", "", "", true, true, false},
		{"比较 first 和 second，不要生成", "first", "", "", "", false, true, false},
		{"画一张商品图", "first", "", "second", "", true, true, false},
	} {
		t.Run(tc.prompt+"/"+tc.draft+"/"+tc.def, func(t *testing.T) {
			state := &cloudAgentRuntime{Request: CloudAgentRequest{Prompt: tc.prompt}}
			state.Canonical.Messages = []map[string]any{{"role": "user", "content": tc.prompt}, {"role": "tool", "content": "使用模型：first"}}
			a := cloudAgentMediaArgs{Mode: "image", ChannelID: StudioPlatformChannelID, ChannelModelKey: tc.hint, NativeVariantID: "old-variant", NativeParameters: `{"old":1}`}
			if tc.change {
				a.ConfigurationChange = &cloudAgentMediaConfigurationChange{Fields: []string{"model"}, UserInstruction: tc.prompt}
			}
			var draft *contract.ModelSelection
			if tc.draft != "" {
				draft = &contract.ModelSelection{Kind: "channel", ChannelID: StudioPlatformChannelID, ModelKey: tc.draft}
			}
			read := false
			err := studioSelectAgentMediaModel(&a, state, draft, func() (string, error) {
				read = true
				if tc.def == "" {
					return "", errors.New("missing default")
				}
				return tc.def, nil
			})
			if read != tc.reads || (err != nil) != tc.wantErr || err == nil && (a.ChannelModelKey != tc.want || a.ChannelID != StudioPlatformChannelID || tc.hint != "" && tc.hint != tc.want && (a.NativeVariantID != "" || a.NativeParameters != "")) {
				t.Fatalf("model=%q variant=%q readDefault=%v err=%v", a.ChannelModelKey, a.NativeVariantID, read, err)
			}
		})
	}
}
