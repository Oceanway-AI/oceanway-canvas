package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/ecommerceagent"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/production"
)

func (s *Service) SelectStudioEcommerceStyle(ctx context.Context, session platformclient.SessionContext, owner, recommendation string, choice EcommerceStyleChoice) (any, error) {
	ctx = s.domainContext(ctx, "commerce")
	item, err := s.repo.EcommerceRecommendation(owner, recommendation)
	if err != nil {
		return nil, NotFound("推荐任务不存在")
	}
	var pending *model.Task
	pendingResult := errors.New("style result pending")
	selection, err := s.SelectEcommerceCreativeStyle(ctx, owner, recommendation, choice, func(brief any, hint *ecommerceagent.Recommendation) (ecommerceagent.Recommendation, error) {
		var result ecommerceagent.Recommendation
		intent, _ := json.Marshal([]any{recommendation, choice})
		command := fmt.Sprintf("commerce-style-%x", sha256.Sum256(intent))
		task, e := s.StudioTaskByCommand(owner, command, owner)
		if e != nil {
			var appErr *AppError
			if !errors.Is(e, gorm.ErrRecordNotFound) && (!errors.As(e, &appErr) || appErr.Status != 404) {
				return result, e
			}
			setting, _, e := s.StudioCommerceModels(ctx, session)
			if e != nil {
				return result, e
			}
			rows, _, e := studioReadCatalogSummaries(platformclient.ModelSummaryQuery{Query: setting.ModelKey, ModelType: "text", Limit: 50}, func(q platformclient.ModelSummaryQuery) (platformclient.Result[platformclient.ModelSummaryPage], error) {
				return s.studioGateway(ctx).Client.ModelSummaries(ctx, session, q)
			}, func(row platformclient.ModelSummary) bool { return row.ModelName == setting.ModelKey })
			if e != nil {
				return result, studioCatalogError(e)
			}
			if len(rows) != 1 {
				return result, BadAuthRequest("当前没有可用的风格模型")
			}
			q := studioSummaryDetailQuery(rows[0], "")
			d, e := s.studioGateway(ctx).Client.ModelDetail(ctx, session, q)
			if e != nil {
				return result, studioCatalogError(e)
			}
			if e = studioValidateCatalogDetail(d.Data, q); e != nil {
				return result, e
			}
			selected, e := platformintegration.SelectModel(d.Data.Model, "")
			if e != nil {
				return result, e
			}
			req := CreateTaskRequest{CommandID: command, ProjectID: item.ProjectID, Type: "canvas_text", Operation: "text", Model: selected.Name, Prompt: ecommerceagent.CustomStyleRequest(brief, choice.Name, choice.Description, hint), Platform: &StudioTaskOptions{ExpectedUserID: owner, ExpectedPriceVersion: selected.Price.Version, NativePaidConfirmed: true}, Input: map[string]any{"mode": "text", "config": map[string]any{"channelId": StudioPlatformChannelID, "model": selected.Name, "systemPrompt": ecommerceagent.CustomStyleSystem}, "metadata": map[string]any{"source": "studio-native-commerce"}}}
			task, _, e = s.StudioCreateTask(ctx, owner, session, req)
			if e != nil {
				return result, e
			}
		}
		if task.Status == model.TaskStatusQueued || task.Status == model.TaskStatusRunning {
			pending = task
			return result, pendingResult
		}
		if task.Status != model.TaskStatusSucceeded {
			return result, BadAuthRequest("风格改写失败，请从原任务查看结果")
		}
		text, e := dramaTaskText(task)
		if e != nil {
			return result, e
		}
		text, e = production.ExtractJSONObject(text)
		if e != nil {
			return result, e
		}
		if e = json.Unmarshal([]byte(text), &result); e != nil {
			return result, BadAuthRequest("风格改写结果无法解析")
		}
		if choice.Name != "" {
			result.Label = choice.Name
		}
		return result, nil
	})
	if errors.Is(err, pendingResult) {
		return map[string]any{"status": "processing", "taskId": pending.ID}, nil
	}
	return selection, err
}
