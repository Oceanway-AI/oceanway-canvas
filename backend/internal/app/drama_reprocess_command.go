package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

type ReprocessDramaSegmentVideoCommandRequest struct {
	CommandID                  string `json:"commandId"`
	ExpectedProductionRevision *int64 `json:"expectedProductionRevision"`
	ExpectedEpisodeRevision    *int64 `json:"expectedEpisodeRevision"`
	ExpectedSegmentID          string `json:"expectedSegmentId"`
	ExpectedRevision           *int64 `json:"expectedRevision"`
	ExpectedJobID              string `json:"expectedJobId"`
	ExpectedTaskID             string `json:"expectedTaskId"`
}

func dramaReprocessConflict() error {
	err := NewAppError(409, "原视频或作业已变化，请重新读取；不能按相同序号替换其他片段")
	err.Reason = "drama_reprocess_changed"
	return err
}

func (s *Service) ReprocessStudioDramaSegmentVideoCommand(ctx context.Context, session platformclient.SessionContext, owner, projectID, episodeID string, index int, req ReprocessDramaSegmentVideoCommandRequest) (DramaCommandReceipt, error) {
	return s.applyStudioDramaProductionCommand(ctx, session, owner, projectID, req.CommandID, "segment.video.reprocess", projectID+"/"+episodeID+"/"+itoa(index), req, req.ExpectedProductionRevision, func(repo *repository.Repository, p *model.DramaProduction, _ *model.StudioExecution, _ dramaCommandScope) (dramaProductionCommandResult, error) {
		result := dramaProductionCommandResult{Target: "segment", EpisodeIDs: []string{episodeID}, JobIDs: []string{req.ExpectedJobID}, TaskIDs: []string{req.ExpectedTaskID}, DispatchPolicy: DramaDispatchSelectedOnly}
		if req.ExpectedSegmentID == "" || req.ExpectedJobID == "" || req.ExpectedTaskID == "" || index < 0 {
			return result, BadAuthRequest("恢复需要原片段、作业与任务标识")
		}
		for _, revision := range []*int64{req.ExpectedEpisodeRevision, req.ExpectedRevision} {
			if err := dramaRequireEditVersion(revision); err != nil {
				return result, err
			}
		}
		checks := []repository.DramaRevisionCheck{{Kind: "episode", ID: episodeID, Expected: req.ExpectedEpisodeRevision}, {Kind: "segment", ID: req.ExpectedSegmentID, Expected: req.ExpectedRevision}}
		err := repo.WithDramaEditRevisions(projectID, checks, func(tx *repository.Repository) error {
			segment, err := tx.DramaSegment(projectID, req.ExpectedSegmentID)
			if err != nil {
				return dramaLookupError(err)
			}
			if segment.EpisodeID != episodeID || segment.SegmentIndex != index || segment.VideoStatus != model.DramaMediaFailed || segment.VideoResourceID == "" {
				return dramaReprocessConflict()
			}
			jobs, err := tx.RecentDramaSegmentJobs(projectID, episodeID)
			if err != nil {
				return err
			}
			var original *model.DramaJob
			for i := range jobs {
				if jobs[i].Kind == model.DramaJobSegmentVideo && jobs[i].ShotID == segment.ID {
					original = &jobs[i]
					break
				}
			}
			if original == nil || original.ID != req.ExpectedJobID || original.TaskID != req.ExpectedTaskID || !dramaVideoJobReplayable(*original) {
				return dramaReprocessConflict()
			}
			var payload dramaRevisionPayload
			if json.Unmarshal([]byte(original.PayloadJSON), &payload) != nil || payload.Revision != segment.Revision {
				return dramaReprocessConflict()
			}
			if err := tx.LockDramaRetryTasks(owner, projectID, []string{req.ExpectedTaskID}); err != nil {
				return err
			}
			task, err := tx.TaskForUser(owner, req.ExpectedTaskID)
			if err != nil {
				return dramaLookupError(err)
			}
			if task.ProjectID != projectID || task.Provider != "platform" || task.Type != "canvas_video" || task.Status != model.TaskStatusSucceeded || dramaTaskResource(task) != segment.VideoResourceID {
				return dramaReprocessConflict()
			}
			resource, err := tx.ResourceForUser(owner, segment.VideoResourceID)
			if err != nil {
				return dramaLookupError(err)
			}
			if resource.Status != model.ResourceStatusReady || resource.Kind != "video" {
				return dramaReprocessConflict()
			}
			reopened, err := tx.ReopenDramaSegmentVideoJob(original.ID, segment.ID, task.ID)
			if err != nil {
				return err
			}
			if !reopened {
				return dramaReprocessConflict()
			}
			payload.ReprocessOnly = true
			payload.Publication = nil
			raw, err := json.Marshal(payload)
			if err != nil {
				return err
			}
			if err := tx.UpdateRunningDramaVideoPayload(original, string(raw)); err != nil {
				return err
			}
			result.changed = true
			return nil
		})
		if errors.Is(err, gorm.ErrRecordNotFound) {
			err = dramaReprocessConflict()
		}
		return result, err
	})
}

func (s *Service) recoverStudioDramaVideoResults(ctx context.Context) {
	if s.IsDraining() {
		return
	}
	jobs, err := s.repo.StudioDramaVideoReprocessingJobs()
	if err != nil {
		return
	}
	for _, candidate := range jobs {
		if ctx.Err() != nil {
			return
		}
		release, acquired, err := s.coordinator.Acquire(ctx, "drama:"+candidate.ProjectID, 1, dramaLeaseTTL)
		if err != nil || !acquired {
			continue
		}
		err = s.recoverStudioDramaVideoResult(candidate.ProjectID, candidate.ID)
		release()
		var pending *dramaSyncDeferred
		if err != nil && !errors.As(err, &pending) {
			slog.Warn("drama local result recovery deferred", "project", candidate.ProjectID, "job", candidate.ID, "error_type", fmt.Sprintf("%T", err))
		}
	}
}

func (s *Service) recoverStudioDramaVideoResult(projectID, jobID string) error {
	job, err := s.repo.DramaJob(projectID, jobID)
	if err != nil {
		return err
	}
	var payload dramaRevisionPayload
	if job.Status != model.DramaJobRunning || job.Kind != model.DramaJobSegmentVideo || json.Unmarshal([]byte(job.PayloadJSON), &payload) != nil || !payload.ReprocessOnly {
		return nil
	}
	p, err := s.repo.DramaProduction(projectID)
	if err != nil {
		return err
	}
	project, err := s.repo.ProjectForUser(p.UserID, projectID)
	if err != nil {
		return err
	}
	task, err := s.repo.TaskForUser(p.UserID, job.TaskID)
	if err != nil {
		return err
	}
	if task.ProjectID != projectID || task.Status != model.TaskStatusSucceeded || task.Type != "canvas_video" || task.Provider != "platform" {
		return dramaReprocessConflict()
	}
	run := &dramaRun{s: s, project: project, production: p, settings: parseDramaSettings(p.SettingsJSON), meta: parseDramaBibleMeta(p.BibleJSON)}
	// This is exclusively original result application; no authority lookup,
	// global planner, task creation, dispatch or provider status POST occurs.
	return run.syncRunningJob(job)
}
