package app

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestDramaFailureStateCommitsWithJob(t *testing.T) {
	s, db := newTimelineTaskTestService(t)
	if err := db.Create(&model.Project{ID: "failure-project", UserID: "usr-drama", Name: "failure"}).Error; err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{model.DramaJobCastImage, model.DramaJobSegmentPrompt, model.DramaJobSegmentVideo} {
		t.Run(kind, func(t *testing.T) {
			cast := model.DramaCast{ID: kind, ProjectID: "failure-project", Revision: 7, ImageStatus: model.DramaMediaQueued, ImageResourceID: "retained-image"}
			segment := model.DramaSegment{ID: kind, ProjectID: cast.ProjectID, EpisodeID: kind, Revision: 7, PromptStatus: model.DramaMediaRunning, VideoStatus: model.DramaMediaRunning, VideoResourceID: "retained-video"}
			job := model.DramaJob{ID: kind, ProjectID: cast.ProjectID, CastID: cast.ID, ShotID: segment.ID, Kind: kind, Status: model.DramaJobQueued, PayloadJSON: encodeDramaRevision(7)}
			if err := s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
				t.Fatal(err)
			}
			for _, row := range []any{&segment, &job} {
				if err := db.Create(row).Error; err != nil {
					t.Fatal(err)
				}
			}
			run := &dramaRun{s: s}
			callback := "test:fail-object-write"
			if err := db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Table == "drama_casts" || tx.Statement.Table == "drama_segments" {
					tx.AddError(errors.New("simulated slot write failure"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			err := run.failJob(&job, "供应方拒绝请求")
			if removeErr := db.Callback().Update().Remove(callback); removeErr != nil {
				t.Fatal(removeErr)
			}
			if err == nil {
				t.Fatal("slot write failure was swallowed")
			}
			stored, err := s.repo.DramaJob(job.ProjectID, job.ID)
			if err != nil || stored.Status != model.DramaJobQueued || job.Status != model.DramaJobQueued || stored.FinishedAt != nil {
				t.Fatalf("partial terminal state after rollback: %+v %v", stored, err)
			}
			if err := run.failJob(&job, "供应方拒绝请求"); err != nil {
				t.Fatal(err)
			}
			stored, err = s.repo.DramaJob(job.ProjectID, job.ID)
			if err != nil || stored.Status != model.DramaJobFailed || stored.Error != "供应方拒绝请求" || stored.FinishedAt == nil {
				t.Fatalf("job failure not recorded: %+v %v", stored, err)
			}
			currentCast, _ := s.repo.DramaCast(cast.ProjectID, cast.ID)
			currentSegment, _ := s.repo.DramaSegment(segment.ProjectID, segment.ID)
			if currentCast.ImageResourceID != "retained-image" || currentSegment.VideoResourceID != "retained-video" {
				t.Fatal("failure removed an existing result")
			}
			switch kind {
			case model.DramaJobCastImage:
				if currentCast.ImageStatus != model.DramaMediaFailed {
					t.Fatal("cast still queued")
				}
			case model.DramaJobSegmentPrompt:
				if currentSegment.PromptStatus != model.DramaMediaFailed || currentSegment.PromptError != stored.Error {
					t.Fatal("prompt failure differs from job")
				}
			case model.DramaJobSegmentVideo:
				if currentSegment.VideoStatus != model.DramaMediaFailed || currentSegment.VideoError != stored.Error {
					t.Fatal("video failure differs from job")
				}
			}
		})
	}
	t.Run("newer-asset-and-cancelled-job-are-preserved", func(t *testing.T) {
		cast := model.DramaCast{ID: "edited-cast", ProjectID: "failure-project", Revision: 8, ImageStatus: model.DramaMediaReady, ImageResourceID: "uploaded-image"}
		job := model.DramaJob{ID: "old-job", ProjectID: cast.ProjectID, CastID: cast.ID, Kind: model.DramaJobCastImage, Status: model.DramaJobQueued, PayloadJSON: encodeDramaRevision(7)}
		if err := s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
			t.Fatal(err)
		}
		if err := db.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
		run := &dramaRun{s: s}
		if err := run.failJob(&job, "原任务失败"); err != nil {
			t.Fatal(err)
		}
		current, err := s.repo.DramaCast(cast.ProjectID, cast.ID)
		if err != nil {
			t.Fatal(err)
		}
		if current.Revision != 8 || current.ImageStatus != model.DramaMediaReady || current.ImageResourceID != cast.ImageResourceID {
			t.Fatal("stale job overwrote newer upload")
		}
		job.ID, job.Status = "cancelled-job", model.DramaJobCanceled
		if err := db.Create(&job).Error; err != nil {
			t.Fatal(err)
		}
		job.Status = model.DramaJobQueued
		if err := run.failJob(&job, "late failure"); err != nil {
			t.Fatal(err)
		}
		stored, _ := s.repo.DramaJob(job.ProjectID, job.ID)
		if stored.Status != model.DramaJobCanceled {
			t.Fatal("late failure overwrote cancellation")
		}
	})
	var tasks int64
	if err := db.Model(&model.Task{}).Count(&tasks).Error; err != nil || tasks != 0 {
		t.Fatalf("status reconciliation created tasks: %d %v", tasks, err)
	}
}
