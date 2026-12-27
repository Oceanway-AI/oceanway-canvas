package app

import (
	"encoding/json"
	"testing"
	"time"

	"yingce/backend/internal/model"
)

func TestDramaMediaRetryPolicy(t *testing.T) {
	s, db, _, _ := creationTestService(t)
	project := &model.Project{ID: "retry-project", UserID: "1"}
	task := &model.Task{ID: "original-request", UserID: "1", ProjectID: project.ID, Provider: "platform", Type: "canvas_image", Status: model.TaskStatusFailed, PlatformGenerationRequest: "platform-original", ResultJSON: `{"executionState":"failed","fundsState":"released"}`,
		ExecutionDiagnosticJSON: `{"code":"provider_timeout","category":"model","phase":"generation","submissionOutcome":"submitted","recoveryAction":"none","recoveryAvailability":"unavailable"}`}
	for name, mutate := range map[string]func(*model.Task){
		"funds still held": func(v *model.Task) { v.ResultJSON = `{"executionState":"failed","fundsState":"reserved"}` },
		"result saved":     func(v *model.Task) { v.ResultJSON = `{"executionState":"succeeded","fundsState":"released"}` },
		"unknown timeout": func(v *model.Task) {
			v.ExecutionDiagnosticJSON = `{"code":"timeout","category":"model","phase":"submission","submissionOutcome":"unknown","recoveryAction":"query_original","recoveryAvailability":"available"}`
		},
		"permission": func(v *model.Task) {
			v.ExecutionDiagnosticJSON = `{"code":"permission_denied","category":"platform","phase":"submission","submissionOutcome":"rejected","recoveryAction":"none","recoveryAvailability":"unavailable"}`
		},
		"recovery":  func(v *model.Task) { v.MediaRecoveryJSON = `{}` },
		"cancelled": func(v *model.Task) { v.Status = model.TaskStatusCancelled },
	} {
		t.Run(name, func(t *testing.T) {
			v := *task
			mutate(&v)
			if retryableDramaMediaFailure(&v) {
				t.Fatal("must not issue another request")
			}
		})
	}
	if !retryableDramaMediaFailure(task) {
		t.Fatal("confirmed, refunded transient failure must be retryable")
	}
	zero, three, invalid := 0, 3, 6
	if (DramaSettings{}).mediaRetryLimit() != 3 || (DramaSettings{MediaRetries: &zero}).mediaRetryLimit() != 0 || (DramaSettings{MediaRetries: &invalid}).validateMediaRetries() == nil {
		t.Fatal("retry configuration bounds")
	}
	cast := &model.DramaCast{ID: "retry-cast", ProjectID: project.ID, Kind: "character", Revision: 2, ImageStatus: model.DramaMediaRunning}
	job := &model.DramaJob{ID: "retry-job", ProjectID: project.ID, CastID: cast.ID, Kind: model.DramaJobCastImage, Status: model.DramaJobRunning, TaskID: task.ID, RetryLimit: &three, PayloadJSON: `{"revision":2}`}
	for _, row := range []any{project, task, job} {
		if err := db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{*cast}); err != nil {
		t.Fatal(err)
	}
	run := &dramaRun{s: s, project: project, settings: DramaSettings{MediaRetries: &three}}
	old := *job
	old.RetryLimit = nil
	if ok, err := run.scheduleMediaRetry(&old, task); ok || err != nil {
		t.Fatal("pre-upgrade running job must not restart", err)
	}
	before := time.Now()
	if err := run.syncRunningJob(job); err != nil {
		t.Fatal(err)
	}
	var restored model.DramaJob
	if err := db.First(&restored, "id = ?", job.ID).Error; err != nil {
		t.Fatal(err)
	}
	if restored.Status != model.DramaJobQueued || restored.TaskID != "" || restored.AutoRetry != 1 || restored.Attempt != 1 || restored.RetryLimit == nil || *restored.RetryLimit != 3 || restored.NextRetryAt == nil || restored.NextRetryAt.Before(before.Add(5*time.Second)) {
		t.Fatalf("durable retry: %+v", restored)
	}
	var attempts []json.RawMessage
	if json.Unmarshal([]byte(restored.AttemptsJSON), &attempts) != nil || len(attempts) != 1 {
		t.Fatal("original attempt must remain available")
	}
	if ok, err := run.scheduleMediaRetry(&restored, task); ok || err != nil {
		t.Fatal("replay must not schedule twice", err)
	}
	exhausted := *job
	exhausted.AutoRetry = 3
	if ok, err := run.scheduleMediaRetry(&exhausted, task); ok || err != nil {
		t.Fatal("retry limit ignored", err)
	}
	if err := db.Model(cast).Update("revision", 3).Error; err != nil {
		t.Fatal(err)
	}
	job.ID, job.Status, job.TaskID, job.AutoRetry = "stale-job", model.DramaJobRunning, task.ID, 0
	if err := db.Create(job).Error; err != nil {
		t.Fatal(err)
	}
	if ok, err := run.scheduleMediaRetry(job, task); !ok || err != nil || job.Status != model.DramaJobCanceled {
		t.Fatal("edited target must cancel old retry", err)
	}
	var count int64
	if err := db.Model(&model.Task{}).Count(&count).Error; err != nil || count != 1 {
		t.Fatal("policy checks must not generate tasks", count, err)
	}
}
