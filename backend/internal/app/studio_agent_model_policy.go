package app

import (
	"context"
	"encoding/json"
	"regexp"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/canvas/contract"
)

// A tool argument (including a quotation selected by the LLM) is not a user
// selection. Read the actual instruction, with a deliberately narrow syntax.
var studioModelDirective = regexp.MustCompile(`^(?:请)?(?:使用模型|选择模型|指定模型|模型)[：:]\s*(\S+)$`)
var studioModelCommand = regexp.MustCompile(`^(?:请)?(?:使用|用|改用|切换到)\s*([A-Za-z0-9][A-Za-z0-9._:/-]*)\s*(?:模型\s*)?(?:生成|绘制|制作|出图|$)`)
var studioAlternativeModel = regexp.MustCompile(`(?i)(?:或者|还是|或改用|或用)\s*[a-z0-9]`)
var studioExcludedModel = regexp.MustCompile(`(?i)(?:不要|避免|不能|禁止|不再|别|不)(?:使用|选用|选择|用)\s*([a-z0-9][a-z0-9._:/-]*)`)

func studioUserMediaModel(instruction, hint, mode string) string {
	// The existing question card sends the actual answer, not a tool call.
	// Never trust a hidden option ID with a different user-visible label.
	var form struct {
		Type                    string
		Answers, DisplayAnswers map[string]json.RawMessage
		UseRecommendedDefaults  bool
	}
	if json.Unmarshal([]byte(instruction), &form) == nil && form.Type == "form_answer" && !form.UseRecommendedDefaults {
		for _, key := range []string{mode + "Model", "model"} {
			var value, label string
			if json.Unmarshal(form.Answers[key], &value) == nil && value != "" && (form.DisplayAnswers[key] == nil || json.Unmarshal(form.DisplayAnswers[key], &label) == nil && label == value) {
				return value
			}
		}
	}
	first, _, _ := strings.Cut(strings.TrimSpace(instruction), "\n")
	if match := studioModelDirective.FindStringSubmatch(strings.TrimSpace(first)); match != nil {
		return match[1]
	}
	if hint != "" && strings.TrimSpace(instruction) == hint {
		return hint
	}
	if match := studioModelCommand.FindStringSubmatch(strings.TrimSpace(first)); match != nil {
		return match[1]
	}
	return ""
}

func (s *Service) studioAgentDefaultMediaModel(userID, runID, kind string) (string, error) {
	root, err := s.repo.StudioExecution(userID, runID)
	if err != nil {
		return "", err
	}
	var frozen studioExecutionEnvelope
	if err := s.decryptStudioValue(root.EnvelopeEncrypted, &frozen); err != nil {
		return "", err
	}
	items := frozen.CatalogSummaries
	if frozen.OnDemandMedia {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		items, err = s.studioReadExecutionMediaSummaries(ctx, root, kind, "", true)
		if err != nil {
			return "", err
		}
	} else if frozen.CatalogVersion == "" {
		for _, item := range frozen.Catalog {
			items = append(items, platformclient.ModelSummary{Model: item})
		}
	}
	name := ""
	for _, item := range items {
		if item.IsDefault && item.ModelType == kind && item.InvocationStatus == "available" && item.ModelName != "" {
			if name != "" && name != item.ModelName {
				return "", BadAuthRequest("平台返回多个默认模型，请明确选择本次型号")
			}
			name = item.ModelName
		}
	}
	if name == "" {
		return "", BadAuthRequest("该类型没有可用的平台默认模型，请展示兼容型号并让用户选择，尚未提交生成")
	}
	return name, nil
}

func studioSelectAgentMediaModel(a *cloudAgentMediaArgs, state *cloudAgentRuntime, draft *contract.ModelSelection, defaultModel func() (string, error)) error {
	instruction := cloudAgentLatestUserInstruction(state.Canonical.Messages)
	if instruction == "" {
		instruction = state.Request.Prompt
	}
	hint := a.ChannelModelKey
	name := studioUserMediaModel(instruction, hint, a.Mode)
	if name != "" && studioAlternativeModel.MatchString(instruction) || name == "" && (a.ConfigurationChange.includes("model") || hint != "" && strings.Contains(instruction, hint)) {
		return BadAuthRequest("未能确认本轮指定的模型。请用户直接回复「使用模型：完整型号」，或在原草稿中选择；尚未报价")
	}
	if name == "" && draft != nil {
		if draft.ChannelID != StudioPlatformChannelID || draft.ModelKey == "" || draft.LogicalModelID != "" {
			return BadAuthRequest("草稿原模型不可用，请用户重新选择平台型号")
		}
		name = draft.ModelKey
	}
	if name == "" {
		var err error
		name, err = defaultModel()
		if err != nil {
			return err
		}
	}
	for _, excluded := range studioExcludedModel.FindAllStringSubmatch(instruction, -1) {
		if strings.EqualFold(excluded[1], name) {
			return BadAuthRequest("当前选型与用户排除的型号冲突，请选择其他兼容型号，尚未报价")
		}
	}
	if hint != "" && hint != name {
		if a.ConfigurationChange.includes("nativeVariantId") || a.ConfigurationChange.includes("nativeParameters") {
			return BadAuthRequest("变体或参数指定给了其他型号，请按所选型号重新确认，尚未报价")
		}
		a.NativeVariantID, a.NativeParameters, a.ImageParameters = "", "", ""
	}
	a.ChannelID, a.ChannelModelKey, a.LogicalModelID = StudioPlatformChannelID, name, ""
	return nil
}
