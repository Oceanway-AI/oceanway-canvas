package app

import (
	"context"
	"errors"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type CancelDramaJobCommandRequest struct {
	CommandID                  string `json:"commandId"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
	ExpectedJobStatus          string `json:"expectedJobStatus"`
	ExpectedTaskID             string `json:"expectedTaskId"`
}

func (s *Service) CancelStudioDramaJobCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, jobID string, req CancelDramaJobCommandRequest) (DramaCommandReceipt, error) {
	cancelledTask := ""
	out, err := s.applyStudioDramaProductionCommand(ctx, session, owner, projectID, req.CommandID, "job.cancel", jobID, req, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, _ *model.StudioExecution, _ dramaCommandScope) (dramaProductionCommandResult, error) {
		result := dramaProductionCommandResult{Target: "job", EpisodeIDs: []string{}, JobIDs: []string{jobID}, DispatchPolicy: DramaDispatchSelectedOnly}
		job, err := repo.DramaJob(projectID, jobID)
		if err != nil {
			return result, dramaLookupError(err)
		}
		if job.Status == model.DramaJobCanceled {
			return result, nil
		}
		if req.ExpectedJobStatus != job.Status || req.ExpectedTaskID != job.TaskID {
			return result, dramaJobNotCancelable()
		}
		now := time.Now()
		next := *job
		next.Status, next.FinishedAt, next.Error = model.DramaJobCanceled, &now, ""
		switch {
		case job.Status == model.DramaJobQueued && job.TaskID == "":
		case job.Status == model.DramaJobRunning && job.TaskID != "":
			task, err := repo.TaskForUser(owner, job.TaskID)
			if err != nil {
				return result, dramaLookupError(err)
			}
			if task.ProjectID != projectID || task.Status != model.TaskStatusQueued || taskUpstreamSubmitted(task) || task.PlatformGenerationRequest != "" {
				return result, dramaJobNotCancelable()
			}
			if task.Provider == "platform" {
				execution, err := repo.StudioExecution(owner, task.ID)
				if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
					return result, err
				}
				if err != nil || execution.State != "prepared" {
					return result, dramaJobNotCancelable()
				}
			}
			recordDramaAttempt(&next, job.TaskID, string(model.TaskStatusCancelled), dramaJobCancellationMessage)
			task.Error = "任务已取消"
			recordTaskDiagnostic(task, "cancellation", "task_cancelled", taskSubmissionOutcome(task, true), "reconcile_cancellation", nil)
			intent := model.TaskCancellationIntent{Source: model.TaskCancellationUserRequest, ActorID: owner, RequestedAt: now, Diagnostic: *task.Diagnostic}
			applied, err := repo.CancelQueuedTaskIfCurrent(task, now, intent)
			if err != nil {
				return result, err
			}
			if !applied {
				return result, dramaJobNotCancelable()
			}
			cancelledTask = task.ID
		default:
			return result, dramaJobNotCancelable()
		}
		if err := applyDramaJobCancellation(repo, job); err != nil {
			return result, err
		}
		if err := repo.BindDramaJobTask(&next, job.Status, job.TaskID); err != nil {
			if errors.Is(err, repository.ErrDramaJobChanged) {
				return result, dramaJobNotCancelable()
			}
			return result, err
		}
		result.changed = true
		return result, nil
	})
	if err == nil && !out.Replayed && cancelledTask != "" {
		s.cancelActiveTask(cancelledTask)
		_ = s.finalizeTaskTextReplay(cancelledTask, model.TaskStatusCancelled)
	}
	return out, err
}
