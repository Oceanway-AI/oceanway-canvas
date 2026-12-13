package app

import (
	"encoding/json"
	"errors"
	"strings"
	"time"

	"yingce/backend/internal/model"
	"yingce/backend/internal/repository"
)

// Adapted from OAC e60a4ebc: persist the attempt, backoff and revision guard.
// Platform receipts and released funds replace upstream's local billing checks.
var dramaMediaBackoff = [...]time.Duration{5 * time.Second, 15 * time.Second, 30 * time.Second}

func (s DramaSettings) validateMediaRetries() error {
	if s.MediaRetries != nil && (*s.MediaRetries < 0 || *s.MediaRetries > 5) {
		return BadAuthRequest("自动重试次数须为 0 至 5 次，0 表示关闭")
	}
	return nil
}

func (s DramaSettings) mediaRetryLimit() int {
	if s.MediaRetries == nil {
		return 3
	}
	return max(0, min(5, *s.MediaRetries))
}

func (r *dramaRun) scheduleMediaRetry(job *model.DramaJob, task *model.Task) (bool, error) {
	// Jobs already in flight before this policy have no snapshot and are not restarted.
	if job.RetryLimit == nil || job.AutoRetry >= *job.RetryLimit || (job.Kind != model.DramaJobCastImage && job.Kind != model.DramaJobSegmentVideo) || !retryableDramaMediaFailure(task) {
		return false, nil
	}
	if task.UserID != r.project.UserID || task.ProjectID != job.ProjectID || job.TaskID != task.ID || job.Status != model.DramaJobRunning {
		return false, nil
	}
	var payload dramaRevisionPayload
	if err := json.Unmarshal([]byte(job.PayloadJSON), &payload); err != nil {
		return false, err
	}
	next := *job
	due := time.Now().Add(dramaMediaBackoff[min(job.AutoRetry, len(dramaMediaBackoff)-1)])
	next.AutoRetry, next.NextRetryAt = job.AutoRetry+1, &due
	next.Status, next.TaskID, next.Error = model.DramaJobQueued, "", task.Error
	next.FinishedAt = nil
	next.Attempt++
	err := r.s.repo.Transaction(func(tx *repository.Repository) error {
		var updated bool
		var err error
		if job.Kind == model.DramaJobSegmentVideo {
			updated, err = tx.UpdateDramaSegmentRevision(job.ShotID, payload.Revision, map[string]any{"video_status": model.DramaMediaQueued})
		} else {
			cast, e := tx.DramaCast(job.ProjectID, job.CastID)
			if e != nil {
				return e
			}
			if !cast.Locked {
				updated, err = tx.UpdateDramaCastRevision(job.CastID, payload.Revision, map[string]any{"image_status": model.DramaMediaQueued})
			}
		}
		if err != nil {
			return err
		}
		if !updated {
			next.Status, next.NextRetryAt = model.DramaJobCanceled, nil
		}
		return tx.BindDramaJobTask(&next, model.DramaJobRunning, task.ID)
	})
	if errors.Is(err, repository.ErrDramaJobChanged) {
		return true, nil
	}
	if err != nil {
		return false, &dramaSyncDeferred{err: err}
	}
	*job = next
	return true, nil
}

func retryableDramaMediaFailure(task *model.Task) bool {
	if task == nil || !studioMediaFailureAllowsNewRequest(task) || dramaTaskResource(task) != "" {
		return false
	}
	diagnostic := taskExecutionDiagnostic(task)
	if diagnostic.Category != "model" && diagnostic.Category != "platform" {
		return false
	}
	// An unchanged invalid input, denied request or canceled job needs user action.
	code := strings.ToLower(diagnostic.Code)
	for _, blocked := range []string{"policy", "content", "safety", "sensitive", "invalid", "auth", "forbidden", "quota", "budget", "insufficient", "permission", "config", "unsupported", "cancel"} {
		if strings.Contains(code, blocked) {
			return false
		}
	}
	return true
}
