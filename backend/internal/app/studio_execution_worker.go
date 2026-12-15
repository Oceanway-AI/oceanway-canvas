package app

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *Service) StartStudioWorker() {
	if !s.UsesPlatformIdentity() {
		return
	}
	ctx, started := s.backgroundWorkers().Start()
	if !started {
		return
	}
	s.taskWorker().start(ctx)
	s.runWorkerLoop(s.syncMaterialProjects)
	if s.StudioNativePaidEnabled() {
		s.startDramaScheduler()
	}
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			if roots, err := s.repo.StudioAgentRootsWithoutRun(); err == nil {
				for _, root := range roots {
					_, _ = s.CloudAgentRun(root.UserID, root.ID)
				}
			}
			s.recoverCloudAgentPiRunners()
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			s.recoverStudioDramaCanvasMedia(ctx)
			s.recoverStudioDramaVideoResults(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
	s.runWorkerLoop(func(ctx context.Context) {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			s.releaseCompletedStudioExecutions(ctx)
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	})
}

func (s *Service) processStudioTask(ctx context.Context, task *model.Task) error {
	ctx, siteErr := s.taskSiteContext(ctx, task)
	if siteErr != nil {
		return siteErr
	}
	if task.Provider != "platform" {
		return s.failStudioTask(task, "此任务尚未接通平台执行")
	}
	execution, err := s.repo.StudioExecution(task.UserID, task.ID)
	if err != nil {
		return err
	}
	var envelope studioExecutionEnvelope
	if err := s.decryptStudioValue(execution.EnvelopeEncrypted, &envelope); err != nil {
		return err
	}
	if envelope.Task.ID != task.ID || envelope.Task.UserID != task.UserID {
		return errors.New("平台执行记录归属无效")
	}
	if envelope.Product != task.PlatformProduct {
		return errors.New("平台执行产品归属无效")
	}
	if !strings.HasPrefix(execution.AuthorizationEncrypted, encryptedSettingPrefix) {
		return errors.New("平台执行授权密文无效")
	}
	authorization, err := s.decryptSettingSecret(execution.AuthorizationEncrypted)
	if err != nil {
		return errors.New("平台执行授权无法解密")
	}
	exec := platformclient.ExecutionContext{Authorization: authorization}
	if envelope.Selection.Kind != "text" {
		return s.processStudioMedia(ctx, task, execution, envelope, exec)
	}
	var raw []byte
	if execution.ResponseEncrypted != "" {
		if err := s.decryptStudioValue(execution.ResponseEncrypted, &raw); err != nil {
			return err
		}
	} else {
		var first bool
		if execution.State == "prepared" && strings.HasPrefix(execution.CommandID, "drama-step:") &&
			(envelope.DramaBudgetID == "" || !s.StudioDramaRunBudgetEnabled() || !strings.HasPrefix(authorization, "exb_")) {
			return s.repo.DeferRunningTaskForProviderPoll(task.ID, task.LeaseOwner, "整剧预算未开放，尚未派发", 30*time.Second)
		}
		if execution.DramaProjectID != "" && execution.State == "prepared" {
			if err = s.validateFrozenStudioDramaCanvasBudget(task.UserID, task.ProjectID, execution.DramaProjectID); err != nil {
				return s.failStudioTask(task, err.Error())
			}
			err = s.repo.WithStudioDramaCanvasBudget(task.UserID, task.ProjectID, execution.DramaProjectID, func(repo *repository.Repository) error {
				var e error
				first, e = repo.SubmitStudioExecution(task)
				return e
			})
		} else if envelope.DramaBudgetID != "" && execution.State == "prepared" {
			err = s.repo.Transaction(func(repo *repository.Repository) error {
				running, e := repo.RunningDramaForDispatch(task.ProjectID, task.ID)
				if e != nil {
					return e
				}
				if !running {
					return repository.ErrDramaJobChanged
				}
				first, e = repo.SubmitStudioExecution(task)
				return e
			})
			if errors.Is(err, repository.ErrDramaJobChanged) {
				return s.repo.DeferRunningTaskForProviderPoll(task.ID, task.LeaseOwner, "制作已暂停，尚未派发", 10*time.Second)
			}
		} else if envelope.TextRetries > 0 && execution.State == "prepared" {
			active, claimErr := s.repo.WithActiveStudioAgentStep(task, func(repo *repository.Repository) error {
				var err error
				first, err = repo.SubmitStudioExecution(task)
				return err
			})
			if claimErr != nil {
				return claimErr
			}
			if !active {
				return s.failStudioTaskWithState(task, "模型步骤已停止", "本轮已停止，未重新提交模型请求", "")
			}
		} else {
			first, err = s.repo.SubmitStudioExecution(task)
		}
		if err != nil {
			return err
		}
		if first {
			response, err := s.studioGateway(ctx).Client.SubmitText(ctx, exec, envelope.Selection.TextProtocol, envelope.RequestID, envelope.Body)
			if err != nil && envelope.DramaBudgetID != "" && response != nil && response.StatusCode == 403 {
				var deny struct {
					Error struct {
						Code string `json:"code"`
					} `json:"error"`
				}
				if json.Unmarshal(response.Body, &deny) == nil && deny.Error.Code == "run_budget_exhausted" {
					// Freeze new dispatch immediately. Only an original receipt can finish this child.
					if e := s.repo.UpdateDramaProduction(firstNonEmpty(execution.DramaProjectID, task.ProjectID), map[string]any{"status": model.DramaStatusWaiting, "pause_reason": "run_budget_exhausted"}); e != nil {
						return e
					}
				}
			}
			if response != nil {
				if requestID := response.Header.Get("X-Oneapi-Request-Id"); studioMaterialID.MatchString(requestID) {
					if saveErr := s.repo.SaveStudioTextRequestID(task, requestID); saveErr != nil {
						return saveErr
					}
				}
			}
			if err != nil && response != nil {
				return s.deferStudioTextRejection(task, response)
			}
			if err != nil || response.StatusCode == 202 {
				return s.deferStudioTask(task)
			}
			raw = response.Body
		} else {
			recovery, err := s.studioGateway(ctx).Client.RecoverText(ctx, exec, envelope.RequestID)
			if err != nil {
				return s.deferStudioTask(task)
			}
			receipt := recovery.Data
			if receipt.RequestID != envelope.RequestID || (receipt.Version != "" && receipt.Version != "oceanway.text-request.v1") {
				return s.deferStudioTask(task)
			}
			if envelope.AgentRunID != "" && (receipt.Version != "oceanway.text-request.v1" || receipt.TaskID == "" || (receipt.Status != "failed" && receipt.Status != "ready" && receipt.Status != "pending") || receipt.Ready != (receipt.Status == "ready")) {
				return s.deferStudioTask(task)
			}
			fingerprint := fmt.Sprintf("%x", sha256.Sum256(append([]byte(envelope.Selection.Protocol+"\x00"), envelope.Body...)))
			if receipt.Protocol != envelope.Selection.Protocol || receipt.Fingerprint != fingerprint {
				return s.deferStudioTask(task)
			}
			if envelope.DramaBudgetID != "" && receipt.Status == "failed" && receipt.Failure != nil && receipt.Failure.NoExecution && receipt.Failure.Code == "run_budget_exhausted" {
				return s.repo.Transaction(func(repo *repository.Repository) error {
					if e := repo.UpdateDramaProduction(firstNonEmpty(execution.DramaProjectID, task.ProjectID), map[string]any{"status": model.DramaStatusWaiting, "pause_reason": "run_budget_exhausted"}); e != nil {
						return e
					}
					changed, e := repo.UpdateTaskTerminalState(task.ID, task.LeaseOwner, model.TaskStatusRunning, model.TaskStatusFailed, "预算不足，未派发", "run_budget_exhausted", time.Now())
					if e != nil {
						return e
					}
					if !changed {
						return repository.ErrTaskStateConflict
					}
					return repo.CompleteStudioExecution(task.ID)
				})
			}
			if studioMaterialID.MatchString(receipt.PlatformRequestID) && receipt.PlatformRequestID != task.ProviderRequestID {
				if err := s.repo.SaveStudioTextRequestID(task, receipt.PlatformRequestID); err != nil {
					return err
				}
			}
			failed := receipt.Status == "FAILURE" || receipt.Status == "failed"
			if studioTextTimeoutReleased(receipt) {
				return s.failStudioReleasedTextTimeout(task)
			}
			if failed && receipt.Failure != nil && !receipt.Failure.NoExecution {
				return s.deferStudioTextRecovery(task, receipt)
			}
			if !receipt.Ready && !failed && !studioTextRecordedParameterRejection(task, receipt) {
				return s.deferStudioTextRecovery(task, receipt)
			}
			if !receipt.Ready {
				return s.handleStudioTextFailure(task, execution, envelope, receipt)
			}
			raw = receipt.Response
		}
		encrypted, err := s.encryptStudioValue(raw)
		if err != nil {
			return err
		}
		if err := s.repo.SaveStudioExecutionResponse(task, encrypted); err != nil {
			return err
		}
	}
	var payload map[string]any
	if json.Unmarshal(raw, &payload) != nil {
		return s.failStudioTextResult(task, "平台原响应无法解析，已保留原任务，请核对结果")
	}
	result, err := parseAgentToolPayload(payload, studioTextWire(envelope.Selection.TextProtocol))
	if err != nil || stringValue(result["text"]) == "" && len(interfaceSlice(result["toolCalls"])) == 0 {
		return s.failStudioTextResult(task, "平台原响应没有可用内容，已保留原任务，请核对结果")
	}
	task.ExecutionDiagnosticJSON = ""
	if usage := studioTextUsage(raw, envelope.Selection.TextProtocol); usage != nil {
		result["usage"] = usage
	}
	if envelope.CommerceResultMetadata != nil {
		input := canvasGenerationInput{Metadata: envelope.CommerceResultMetadata}
		input.Config.Model = task.Model
		if err := s.validateEcommerceWorkbenchResult(task.UserID, input, result); err != nil {
			return s.failStudioTextResult(task, err.Error())
		}
	}
	return s.completeStudioTask(ctx, task, result)
}

func (s *Service) completeStudioTask(ctx context.Context, task *model.Task, result map[string]any) error {
	encoded, err := json.Marshal(result)
	if err != nil {
		return err
	}
	now := time.Now()
	task.Status, task.Stage, task.Progress, task.ResultJSON, task.CompletedAt, task.Error = model.TaskStatusSucceeded, "生成完成", 100, string(encoded), &now, ""
	task.NextPollAt = nil
	err = s.repo.SaveTaskCompletionWithRegistration(task, model.TaskStatusRunning, nil, func(repo *repository.Repository) error { return repo.CompleteStudioExecution(task.ID) })
	if err != nil {
		return err
	}
	s.releaseCompletedStudioExecutions(ctx)
	return nil
}

func (s *Service) deferStudioTask(task *model.Task) error {
	if diagnostic := taskExecutionDiagnostic(task); diagnostic != nil && diagnostic.Phase == "recovery" && diagnostic.RetryClass == "recover_original" && diagnostic.SafeMessage != "" {
		return s.repo.DeferRunningTaskForProviderPoll(task.ID, task.LeaseOwner, diagnostic.SafeMessage, 30*time.Second)
	}
	return s.repo.DeferRunningTaskForProviderPoll(task.ID, task.LeaseOwner, "正在查询平台原请求，请勿重复生成", 5*time.Second)
}

func (s *Service) failStudioTask(task *model.Task, message string) error {
	return s.failStudioTaskWithState(task, "原任务待核对", message, "")
}

func (s *Service) failStudioTaskWithState(task *model.Task, stage, message, diagnostic string) error {
	return s.repo.Transaction(func(repo *repository.Repository) error {
		changed, err := repo.UpdateTaskTerminalState(task.ID, task.LeaseOwner, model.TaskStatusRunning, model.TaskStatusFailed, stage, message, time.Now())
		if err != nil {
			return err
		}
		if !changed {
			return repository.ErrTaskStateConflict
		}
		if diagnostic != "" {
			if err := repo.UpdateTaskExecutionDiagnostic(task.UserID, task.ID, diagnostic); err != nil {
				return err
			}
		}
		return repo.CompleteStudioExecution(task.ID)
	})
}

func (s *Service) releaseCompletedStudioExecutions(ctx context.Context) {
	if s.StudioNativePaidEnabled() {
		if err := s.repo.CompleteInactiveStudioDramas(); err != nil {
			return
		}
	}
	if err := s.repo.CompleteStudioAgentExecutions(); err != nil {
		return
	}
	rows, err := s.repo.StudioExecutionsToRelease()
	if err != nil {
		return
	}
	for _, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if row.DramaProjectID != "" {
			_ = s.repo.ReleaseStudioExecution(row.TaskID)
			continue
		}
		if !strings.HasPrefix(row.AuthorizationEncrypted, encryptedSettingPrefix) {
			continue
		}
		auth, err := s.decryptSettingSecret(row.AuthorizationEncrypted)
		if err != nil {
			continue
		}
		ownerContext, err := s.executionSiteContext(ctx, &row)
		if err != nil {
			continue
		}
		call, cancel := context.WithTimeout(ownerContext, 10*time.Second)
		_, err = s.studioGateway(call).Client.ReleaseExecution(call, auth)
		cancel()
		if err == nil {
			_ = s.repo.ReleaseStudioExecution(row.TaskID)
		}
	}
}
