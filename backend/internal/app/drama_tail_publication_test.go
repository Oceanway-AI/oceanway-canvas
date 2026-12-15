package app

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func TestStudioInternalOriginalPublication(t *testing.T) {
	ref := &model.StudioMaterialReference{ResourceID: "video", AssetID: "asset", VersionID: "v1", FileID: "file"}
	item := platformclient.AccessResult{ItemID: "video", Status: "error", Error: &platformclient.MaterialError{Code: "materials_variant_not_ready", Retryable: true}}
	if err := validateStudioOriginalAccess(ref, item); !errors.Is(err, errStudioMaterialPublishing) {
		t.Fatalf("unpublished original has no URL: %v", err)
	}
	reject := func(item platformclient.AccessResult) {
		t.Helper()
		if err := validateStudioOriginalAccess(ref, item); err == nil || errors.Is(err, errStudioMaterialPublishing) {
			t.Fatalf("invalid response must not wait or download: %v", err)
		}
	}
	item.ItemID = "other"
	reject(item)
	item.ItemID = "video"
	item.Error.Retryable = false
	reject(item)
	item.Error.Retryable = true
	for _, code := range []string{"materials_forbidden", "materials_not_found", "materials_access_unavailable"} {
		item.Error.Code = code
		reject(item)
	}
	item = platformclient.AccessResult{ItemID: "video", Status: "ready", AssetID: "asset", VersionID: "v1", FileID: "file", ActualVariant: "original", ExpiresAt: time.Now().Add(time.Minute).Format(time.RFC3339)}
	reject(item)
	item.URL = "https://media.example.test/file"
	if err := validateStudioOriginalAccess(ref, item); err != nil {
		t.Fatal(err)
	}
	item.VersionID = "v2"
	reject(item)
	item.VersionID = "v1"
	item.ExpiresAt = time.Now().Add(-time.Minute).Format(time.RFC3339)
	reject(item)
}

func TestDramaTailWaitsForPublishedOriginal(t *testing.T) {
	for _, timeout := range []bool{false, true} {
		name := "published"
		if timeout {
			name = "timeout"
		}
		t.Run(name, func(t *testing.T) {
			f, req := reprocessCommandFixture(t)
			// Seed a completed paid task whose original is still being published.
			if err := f.db.Model(&model.DramaJob{}).Where("id = ?", req.ExpectedJobID).Updates(map[string]any{"status": model.DramaJobRunning, "attempts_json": "[]"}).Error; err != nil {
				t.Fatal(err)
			}
			if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Updates(map[string]any{"video_status": model.DramaMediaRunning, "video_resource_id": "", "tail_frame_resource_id": "", "video_error": ""}).Error; err != nil {
				t.Fatal(err)
			}
			p := mustDramaProduction(t, f.s, f.project)
			project, err := f.s.repo.ProjectForUser(p.UserID, f.project)
			if err != nil {
				t.Fatal(err)
			}
			run := &dramaRun{s: f.s, project: project, production: p, settings: parseDramaSettings(p.SettingsJSON)}
			calls, before := 0, f.provider.mediaPosts.Load()
			f.s.dramaTailFrameHook = func(owner, resourceID string) (string, error) {
				if owner != p.UserID || resourceID != "old-video" {
					t.Fatal("wrong original")
				}
				calls++
				if calls == 1 || timeout {
					return "", errStudioMaterialPublishing
				}
				return "published-tail", nil
			}
			loadJob := func() *model.DramaJob {
				job, err := f.s.repo.DramaJob(f.project, req.ExpectedJobID)
				if err != nil {
					t.Fatal(err)
				}
				return job
			}
			// Exercise the production hand-off: the worker finishes after the first
			// scheduler tick, so the next tick consumes its pending response.
			var pending func()
			f.s.dramaBackgroundRunner = func(work func()) bool { pending = work; return true }
			var first *dramaSyncDeferred
			if err := run.syncRunningJob(loadJob()); !errors.As(err, &first) || pending == nil {
				t.Fatalf("missing background work: %v", err)
			}
			pending()
			f.s.dramaBackgroundRunner = func(work func()) bool { work(); return true }
			for i := 0; i < 2; i++ {
				var deferred *dramaSyncDeferred
				if err := run.syncRunningJob(loadJob()); !errors.As(err, &deferred) {
					t.Fatalf("wait %d: %v", i, err)
				}
			}
			job := loadJob()
			segment, err := f.s.repo.DramaSegment(f.project, f.segment.ID)
			if err != nil || calls != 1 || job.Status != model.DramaJobRunning || job.Error != "" || segment.VideoResourceID != "old-video" || segment.TailFrameResourceID != "" || !dramaJobView(*job).PreparingTail || !strings.Contains(dramaJobView(*job).TaskStage, "准备尾帧") {
				t.Fatalf("publication gate: calls=%d job=%s stage=%q err=%v", calls, job.Status, dramaJobView(*job).TaskStage, err)
			}
			// Fast-forward only the isolated fixture. A new scheduler tick reloads the durable deadline.
			var payload dramaRevisionPayload
			if json.Unmarshal([]byte(job.PayloadJSON), &payload) != nil || payload.Publication == nil {
				t.Fatal("lost publication wait")
			}
			payload.Publication.NextCheck = time.Now().Add(-time.Second)
			if timeout {
				payload.Publication.Deadline = payload.Publication.NextCheck
			}
			raw, err := json.Marshal(payload)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.db.Model(job).Update("payload_json", string(raw)).Error; err != nil {
				t.Fatal(err)
			}
			if err := run.syncRunningJob(loadJob()); err != nil {
				t.Fatal(err)
			}
			job = loadJob()
			segment, err = f.s.repo.DramaSegment(f.project, f.segment.ID)
			if err != nil {
				t.Fatal(err)
			}
			if timeout {
				if !dramaVideoJobReplayable(*job) || !strings.Contains(job.Error, "发布超时") || segment.VideoStatus != model.DramaMediaFailed || segment.TailFrameResourceID != "" {
					t.Fatalf("unexpected timeout: %s %s", job.Status, job.Error)
				}
			} else if job.Status != model.DramaJobSucceeded || segment.VideoStatus != model.DramaMediaReady || segment.TailFrameResourceID != "published-tail" {
				t.Fatalf("not completed: %s %s", job.Status, job.Error)
			}
			var takes int64
			if err := f.db.Model(&model.DramaTake{}).Where("task_id = ?", req.ExpectedTaskID).Count(&takes).Error; err != nil {
				t.Fatal(err)
			}
			var attempts []DramaJobAttempt
			if err := json.Unmarshal([]byte(job.AttemptsJSON), &attempts); err != nil || len(attempts) != 1 || attempts[0].TaskID != req.ExpectedTaskID || attempts[0].Status != string(model.TaskStatusSucceeded) {
				t.Fatalf("unexpected attempts: %v %v", attempts, err)
			}
			if calls != 2 || takes != 1 || segment.VideoResourceID != "old-video" || job.TaskID != req.ExpectedTaskID || f.provider.mediaPosts.Load() != before || strings.Contains(job.PayloadJSON, "publicationWait") || dramaJobView(*job).PreparingTail {
				t.Fatalf("changed original attempt: calls=%d takes=%d", calls, takes)
			}
		})
	}
}
