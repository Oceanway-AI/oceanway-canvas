package app

import (
	"context"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type RegenerateTruncatedDramaBibleCommandRequest struct {
	CommandID                  string `json:"commandId"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
	ExpectedJobID              string `json:"expectedJobId"`
	ExpectedTaskID             string `json:"expectedTaskId"`
	DispatchPolicy             string `json:"dispatchPolicy"`
}

func (s *Service) RegenerateTruncatedStudioBibleCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID string, req RegenerateTruncatedDramaBibleCommandRequest) (DramaCommandReceipt, error) {
	var capability *platformclient.TextCapability
	var preparedRoot string
	return s.applyStudioDramaProductionCommand(ctx, session, owner, projectID, req.CommandID, "bible.regenerate_truncated", projectID, req, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, root *model.StudioExecution, scope dramaCommandScope) (dramaProductionCommandResult, error) {
		result := dramaProductionCommandResult{Target: "bible", JobIDs: []string{}, EpisodeIDs: []string{}, DispatchPolicy: req.DispatchPolicy}
		if req.DispatchPolicy != DramaDispatchSelectedOnly {
			return result, BadAuthRequest("重新生成截断设定仅执行当前步骤")
		}
		if err := s.requireDramaCommandBudget(root, scope, p); err != nil {
			return result, err
		}
		job, err := repo.LatestDramaJob(projectID, model.DramaJobBible, "")
		if err != nil {
			return result, dramaLookupError(err)
		}
		if req.ExpectedJobID == "" || req.ExpectedTaskID == "" || req.ExpectedJobID != job.ID || req.ExpectedTaskID != job.TaskID {
			return result, NewAppError(409, "原截断作业已变化，请重新读取")
		}
		if root.EnvelopeEncrypted != preparedRoot || capability == nil {
			return result, NewAppError(409, "原模型授权已变化，请重新读取")
		}
		if _, err := s.regenerateTruncatedStudioBible(ctx, session, owner, projectID, repo, false, capability); err != nil {
			return result, err
		}
		result.JobIDs, result.changed = []string{job.ID}, true
		return result, nil
	}, func(scope dramaCommandScope) error {
		// Catalog IO happens before the command/root/production locks. The root
		// snapshot is checked again by the mutation callback before adoption.
		root, err := s.repo.StudioExecution(owner, projectID)
		if err != nil {
			return err
		}
		p, err := s.repo.DramaProduction(projectID)
		if err != nil {
			return err
		}
		if err := s.requireDramaCommandBudget(root, scope, p); err != nil {
			return err
		}
		var authority studioDramaAuthority
		if err := s.decryptStudioValue(root.EnvelopeEncrypted, &authority); err != nil {
			return err
		}
		job, err := s.repo.LatestDramaJob(projectID, model.DramaJobBible, "")
		if err != nil {
			return dramaLookupError(err)
		}
		if req.ExpectedJobID != job.ID || req.ExpectedTaskID != job.TaskID {
			return NewAppError(409, "原截断作业已变化，请重新读取")
		}
		task, err := s.repo.TaskForUser(owner, job.TaskID)
		if err != nil {
			return dramaLookupError(err)
		}
		selected, ok := authority.Models[task.Model]
		if !ok {
			return Forbidden("原模型委托不匹配")
		}
		capability, err = s.dramaTextCapability(ctx, session, selected)
		preparedRoot = root.EnvelopeEncrypted
		return err
	})
}
