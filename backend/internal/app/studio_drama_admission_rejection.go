package app

import (
	"context"
	"encoding/json"
	"strings"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

func (s *Service) rejectStudioDramaNameAdmission(ctx context.Context, owner, id, hash string, authority studioDramaAuthority, authorization string, command *model.DramaCommand) (DramaSummary, error) {
	envelope, err := s.encryptStudioValue(authority)
	if err != nil {
		return DramaSummary{}, err
	}
	auth, err := s.encryptSettingSecret(authorization)
	if err != nil {
		return DramaSummary{}, err
	}
	rejected := dramaCommandRejection{Status: 409, Reason: ReasonProjectNameConflict, Message: "已有同名作品，请换一个名称"}
	receipt, err := s.encryptStudioValue(rejected)
	if err != nil {
		return DramaSummary{}, err
	}
	if err := s.repo.PrepareStudioDramaAdmissionRejection(owner, id, hash, envelope, auth, receipt); err != nil {
		return DramaSummary{}, err
	}
	root, err := s.repo.StudioExecution(owner, id)
	if err != nil {
		return DramaSummary{}, err
	}
	return s.resumeStudioDramaAdmissionRejection(ctx, root, command)
}

func (s *Service) resumeStudioDramaAdmissionRejection(ctx context.Context, root *model.StudioExecution, command *model.DramaCommand) (DramaSummary, error) {
	var rejected dramaCommandRejection
	if s.decryptStudioValue(root.ResponseEncrypted, &rejected) != nil || rejected.Status != 409 || rejected.Reason != ReasonProjectNameConflict {
		return DramaSummary{}, NewAppError(503, "原开工拒绝记录暂时无法读取，请继续查询原操作")
	}
	if root.State == "drama_rejecting" {
		auth, err := s.decryptSettingSecret(root.AuthorizationEncrypted)
		if err != nil || !strings.HasPrefix(auth, "exb_") {
			return DramaSummary{}, NewAppError(503, "原开工授权尚未完成清理，请继续查询原操作")
		}
		if _, err = s.studioGateway(ctx).Client.ReleaseExecution(ctx, auth); err != nil {
			failure := WrapAppError(503, "原开工授权尚未完成清理，请继续查询原操作", err)
			failure.Reason = "drama_start_cleanup_pending"
			return DramaSummary{}, failure
		}
		if err = s.repo.Transaction(func(repo *repository.Repository) error {
			if err := repo.CompleteStudioDramaAdmissionRejection(root.UserID, root.TaskID, root.IntentHash); err != nil {
				return err
			}
			if command != nil {
				raw, _ := json.Marshal(rejected)
				_, _, err := repo.CompleteDramaCommand(*command, repository.DramaCommandOutcome{ProjectID: root.TaskID, State: model.DramaCommandRejected, ResultJSON: string(raw)})
				return err
			}
			return nil
		}); err != nil {
			return DramaSummary{}, err
		}
	}
	if command != nil {
		raw, _ := json.Marshal(rejected)
		return DramaSummary{}, readDramaCommandRejection(&model.DramaCommand{CommandID: command.CommandID, Operation: command.Operation, State: model.DramaCommandRejected, ResultJSON: string(raw)})
	}
	failure := NewAppError(rejected.Status, rejected.Message)
	failure.Reason = rejected.Reason
	return DramaSummary{}, failure
}

func studioDramaRejectedReceipt(root *model.StudioExecution, rejected dramaCommandRejection, scope dramaCommandScope, commandID string) DramaCommandReceipt {
	raw, _ := json.Marshal(rejected)
	return DramaCommandReceipt{CommandID: commandID, ProjectID: root.TaskID, Operation: "production.start", State: model.DramaCommandRejected, Product: scope.Product, WorkspaceID: scope.Workspace, Replayed: true, CreatedAt: root.CreatedAt, Result: raw}
}
