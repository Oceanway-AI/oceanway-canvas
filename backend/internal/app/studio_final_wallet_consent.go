package app

import (
	"context"
	"net/http"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func studioFinalBill(task *model.Task, receipt platformclient.MediaGeneration) *model.StudioFinalWalletConsent {
	if task.Type != "canvas_video" || task.Provider != "platform" || task.PlatformWorkspaceID != "" ||
		task.PlatformGenerationRequest != receipt.RequestID || receipt.TaskID == "" || task.ProviderRequestID != receipt.TaskID ||
		receipt.ExecutionState != "succeeded" {
		return nil
	}
	if receipt.OperationID != "" {
		if receipt.FundsState != "reserved" {
			return nil
		}
	} else if receipt.FundsState != "" && receipt.FundsState != "reserved" {
		return nil
	}
	bill := receipt.FinalWalletConsent
	if bill == nil || (bill.State != "required" && bill.State != "recorded") || !studioValidDecimal(bill.TotalPoints) || receipt.OperationID == "" && bill.PriceVersion == "" {
		return nil
	}
	return &model.StudioFinalWalletConsent{State: bill.State, TotalPoints: bill.TotalPoints}
}

func (s *Service) StudioConfirmFinalWalletBill(ctx context.Context, userID, id, total string, session platformclient.SessionContext) (*platformclient.Response, error) {
	response := &platformclient.Response{Header: make(http.Header)}
	if session.Origin == "" || session.Cookie == "" {
		return response, Forbidden("确认结算需要原付款人的页面会话")
	}
	if !studioValidDecimal(total) {
		return response, BadAuthRequest("最终总额无效")
	}
	task, err := s.repo.WithContext(ctx).TaskForUser(userID, id)
	if err != nil || task.PlatformGenerationRequest == "" || task.Type != "canvas_video" || task.Provider != "platform" || task.PlatformWorkspaceID != "" {
		return response, NotFound("任务不存在或不可访问")
	}
	ctx, err = s.taskSiteContext(ctx, task)
	if err != nil {
		return response, err
	}
	if s.SiteProduct(ctx) != "studio" {
		return response, &AppError{Status: 409, Code: 409, Reason: "product_final_bill_unavailable", Message: "当前 Platform 合同尚未开放此站点的个人视频最终账单确认"}
	}
	execution, err := s.repo.StudioExecution(userID, id)
	if err != nil {
		return response, err
	}
	if execution.DramaProjectID != "" {
		return response, dramaCanvasBudgetUnavailable()
	}
	g, err := s.studioGateway(ctx).Client.GetMediaGeneration(ctx, platformclient.MediaGenerationAuth{Session: &session}, task.PlatformGenerationRequest)
	g.Response.AppendCookies(response.Header)
	if err != nil {
		return response, NewAppError(503, "暂时无法读取原账单，请刷新任务")
	}
	bill := studioFinalBill(task, g)
	if bill == nil || bill.TotalPoints != total {
		return response, NewAppError(409, "原账单已更新，请刷新任务后核对")
	}
	if bill.State == "recorded" {
		return response, nil
	}
	var receipt *platformclient.Response
	if g.OperationID == "" {
		receipt, err = s.studioGateway(ctx).Client.ConfirmMediaTaskFinalBill(ctx, session, g.RequestID, g.TaskID, *g.FinalWalletConsent)
	} else {
		receipt, err = s.studioGateway(ctx).Client.ConfirmMediaGenerationFinalBill(ctx, session, g.RequestID, g.TaskID, g.OperationID, total)
	}
	receipt.AppendCookies(response.Header)
	if err != nil {
		if receipt != nil && receipt.StatusCode == http.StatusConflict {
			return response, NewAppError(409, "原账单已更新，请刷新任务后核对")
		}
		return response, NewAppError(503, "暂未取得确认回执，请刷新原任务")
	}
	return response, nil
}
