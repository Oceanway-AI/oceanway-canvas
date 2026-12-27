package app

import (
	"encoding/json"
	"testing"

	"yingce/backend/internal/model"
)

func TestStudioDramaImportCommandReplayPreservesLaterEditsAndLineage(t *testing.T) {
	s, db, session, provider, input := newDramaProductionCommandFixture(t)
	for _, entity := range []any{
		&model.Project{ID: "source-work", UserID: "1", Name: "Source"},
		&model.DramaProduction{ProjectID: "source-work", UserID: "1", Status: model.DramaStatusWaiting},
		&model.Resource{ID: "source-image", UserID: "1", Kind: "image", MimeType: "image/png", Status: model.ResourceStatusReady},
	} {
		if err := db.Create(entity).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{{ID: "source-cast", ProjectID: "source-work", Kind: "character", Name: "甲", Appearance: "黑衣", ImageResourceID: "source-image", ImageStatus: model.DramaMediaReady}, {ID: "source-look", ParentID: "source-cast", ProjectID: "source-work", Kind: "character", Name: "甲", LookName: "日常", Appearance: "蓝衣", ImageStatus: model.DramaMediaDraft}}); err != nil {
		t.Fatal(err)
	}
	req := ImportDramaCastCommandRequest{ImportDramaCastRequest: ImportDramaCastRequest{SourceProjectID: "source-work", CastIDs: []string{"source-cast"}, MatchByName: true, ReplaceExisting: true}, CommandID: "import-once", ExpectedProductionRevision: input.ExpectedProductionRevision}
	receipt, err := s.ImportStudioDramaCastCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil || receipt.Replayed {
		t.Fatalf("import=%+v %v", receipt, err)
	}
	cast, _ := s.repo.DramaCast("preview-project", "preview-cast")
	if cast.SourceProjectID != "source-work" || cast.SourceCastID != "source-cast" || cast.ImageResourceID != "source-image" || !cast.Locked {
		t.Fatalf("import lost original linkage/lock=%+v", cast)
	}
	casts, _ := s.repo.DramaCasts("preview-project")
	if len(casts) != 2 {
		t.Fatalf("imported graph=%+v", casts)
	}
	for _, look := range casts {
		if look.SourceCastID == "source-look" && look.ParentID != cast.ID {
			t.Fatal("imported look lost base relation")
		}
	}
	if err := s.repo.UpdateDramaCastFields(cast.ID, map[string]any{"appearance": "后续手动编辑"}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.Project{}).Where("id = ?", "source-work").Update("user_id", "2").Error; err != nil {
		t.Fatal(err)
	}
	replayed, err := s.ImportStudioDramaCastCommand(t.Context(), session, "1", "preview-project", req)
	if err != nil || !replayed.Replayed {
		t.Fatalf("import replay=%+v %v", replayed, err)
	}
	cast, _ = s.repo.DramaCast("preview-project", cast.ID)
	if cast.Appearance != "后续手动编辑" || provider.otherWrites.Load() != 0 {
		t.Fatal("import replay overwrote edit or invoked provider")
	}
	for _, entity := range []any{&model.Task{}, &model.DramaJob{}} {
		var count int64
		if err := db.Model(entity).Where("project_id = ?", "preview-project").Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("free import generated %T=%d %v", entity, count, err)
		}
	}
}

func TestStudioDramaImportCommandBusyRejectionIsDurable(t *testing.T) {
	s, db, session, _, input := newDramaProductionCommandFixture(t)
	for _, entity := range []any{&model.Project{ID: "source-work", UserID: "1", Name: "Source"}, &model.DramaProduction{ProjectID: "source-work", UserID: "1"}} {
		if err := db.Create(entity).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{{ID: "source-cast", ProjectID: "source-work", Kind: "character", Name: "甲"}}); err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaCast{}).Where("id = ?", "preview-cast").Update("image_status", model.DramaMediaRunning).Error; err != nil {
		t.Fatal(err)
	}
	req := ImportDramaCastCommandRequest{ImportDramaCastRequest: ImportDramaCastRequest{SourceProjectID: "source-work", CastIDs: []string{"source-cast"}, MatchByName: true}, CommandID: "import-busy", ExpectedProductionRevision: input.ExpectedProductionRevision}
	_, err := s.ImportStudioDramaCastCommand(t.Context(), session, "1", "preview-project", req)
	assertDramaCommandReason(t, err, "drama_cast_import_conflict")
	row, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "preview-project")
	if err != nil || row.State != model.DramaCommandRejected {
		t.Fatalf("busy rejection not durable=%+v %v", row, err)
	}
}

func TestStudioDramaCancelCommandQueuedBoundAndSubmitted(t *testing.T) {
	for _, state := range []string{"queued", "bound", "submitted"} {
		t.Run(state, func(t *testing.T) {
			s, db, session, _, input := newDramaProductionCommandFixture(t)
			job := model.DramaJob{ID: "cancel-job", ProjectID: "preview-project", EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", Kind: model.DramaJobSegmentVideo, Status: model.DramaJobQueued, RunWhilePaused: true, PayloadJSON: `{"revision":7}`}
			if state != "queued" {
				job.Status, job.TaskID = model.DramaJobRunning, "bound-task"
				task := model.Task{ID: job.TaskID, UserID: "1", ProjectID: "preview-project", Type: "canvas_video", Provider: "platform", Status: model.TaskStatusQueued}
				execution := model.StudioExecution{TaskID: task.ID, UserID: "1", State: "prepared"}
				if state == "submitted" {
					task.PlatformGenerationRequest, execution.State = "original-request", "submitted"
				}
				for _, entity := range []any{&task, &execution} {
					if err := db.Create(entity).Error; err != nil {
						t.Fatal(err)
					}
				}
			}
			if err := db.Create(&job).Error; err != nil {
				t.Fatal(err)
			}
			if err := db.Model(&model.DramaSegment{}).Where("id = ?", job.ShotID).Updates(map[string]any{"video_status": model.DramaMediaQueued, "video_resource_id": "old-video"}).Error; err != nil {
				t.Fatal(err)
			}
			req := CancelDramaJobCommandRequest{CommandID: "cancel-once", ExpectedProductionRevision: input.ExpectedProductionRevision, ExpectedJobStatus: job.Status, ExpectedTaskID: job.TaskID}
			receipt, err := s.CancelStudioDramaJobCommand(t.Context(), session, "1", "preview-project", job.ID, req)
			if state == "submitted" {
				assertDramaCommandReason(t, err, "drama_job_not_cancelable")
				row, e := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, "preview-project")
				if e != nil || row.State != model.DramaCommandRejected {
					t.Fatalf("submitted cancellation not rejected=%+v %v", row, e)
				}
				return
			}
			if err != nil || productionCommandResult(t, receipt).NoOp {
				t.Fatalf("cancel=%+v %v", receipt, err)
			}
			saved, _ := s.repo.DramaJob("preview-project", job.ID)
			segment, _ := s.repo.DramaSegment("preview-project", job.ShotID)
			if saved.Status != model.DramaJobCanceled || segment.VideoResourceID != "old-video" || segment.VideoStatus != model.DramaMediaStale {
				t.Fatalf("cancel lost old result job=%+v segment=%+v", saved, segment)
			}
			replay, err := s.CancelStudioDramaJobCommand(t.Context(), session, "1", "preview-project", job.ID, req)
			if err != nil || !replay.Replayed {
				t.Fatalf("cancel replay=%+v %v", replay, err)
			}
			if state == "bound" {
				task, _ := s.repo.Task(job.TaskID)
				if task.Status != model.TaskStatusCancelled || task.CancellationSource != model.TaskCancellationUserRequest {
					t.Fatalf("original queued task not cancelled=%+v", task)
				}
			}
		})
	}
}

func TestStudioDramaTruncatedBibleCommandReplaysAndStaysScoped(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	f.provider.catalog.Store(dramaCanvasTextCatalog)
	if err := f.db.Model(&model.DramaProduction{}).Where("project_id = ?", f.project).Update("stage", model.DramaStageBible).Error; err != nil {
		t.Fatal(err)
	}
	result, _ := json.Marshal(map[string]any{"text": `{"characters":[`, "usage": map[string]any{"output": 4096}})
	task := model.Task{ID: "truncated-original", UserID: "1", ProjectID: f.project, Provider: "platform", Model: "candidate-text", Type: "canvas_text", Status: model.TaskStatusSucceeded, ResultJSON: string(result)}
	envelope, err := f.s.encryptStudioValue(studioExecutionEnvelope{Task: task, DramaBudgetID: f.authority.BudgetID, Body: []byte(`{"max_tokens":4096}`)})
	if err != nil {
		t.Fatal(err)
	}
	response, err := f.s.encryptStudioValue([]byte(`{"choices":[{"finish_reason":"length"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	for _, entity := range []any{&task, &model.StudioExecution{TaskID: task.ID, UserID: "1", State: "completed", EnvelopeEncrypted: envelope, ResponseEncrypted: response}, &model.DramaJob{ID: "truncated-job", ProjectID: f.project, Kind: model.DramaJobBible, Status: model.DramaJobFailed, TaskID: task.ID}} {
		if err := f.db.Create(entity).Error; err != nil {
			t.Fatal(err)
		}
	}
	p := mustDramaProduction(t, f.s, f.project)
	req := RegenerateTruncatedDramaBibleCommandRequest{CommandID: "bible-replacement", ExpectedProductionRevision: &p.Revision, ExpectedJobID: "truncated-job", ExpectedTaskID: task.ID, DispatchPolicy: DramaDispatchSelectedOnly}
	receipt, err := f.s.RegenerateTruncatedStudioBibleCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil || productionCommandResult(t, receipt).ResumesProject {
		t.Fatalf("bible command=%+v %v", receipt, err)
	}
	job, _ := f.s.repo.DramaJob(f.project, "truncated-job")
	if job.Attempt != 1 || job.TaskID != "" || !job.RunWhilePaused || job.Status != model.DramaJobQueued || mustDramaProduction(t, f.s, f.project).Status != model.DramaStatusWaiting {
		t.Fatalf("bible scope=%+v", job)
	}
	f.provider.catalog.Store(`{"success":true,"data":{"items":[]}}`)
	replayed, err := f.s.RegenerateTruncatedStudioBibleCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil || !replayed.Replayed {
		t.Fatalf("bible replay=%+v %v", replayed, err)
	}
	if f.provider.textPosts.Load() != 0 || f.provider.mediaPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatal("command submitted a provider request")
	}
	original, _ := f.s.repo.Task(task.ID)
	if original.ResultJSON != string(result) || original.Status != model.TaskStatusSucceeded {
		t.Fatal("truncated original result was lost")
	}
	req.CommandID = "bible-already-replaced"
	_, err = f.s.RegenerateTruncatedStudioBibleCommand(t.Context(), f.session, "1", f.project, req)
	assertSkillRuntimeStatus(t, err, 409)
	rejected, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", req.CommandID, f.project)
	if err != nil || rejected.State != model.DramaCommandRejected {
		t.Fatalf("changed original bible has no durable rejection: %+v %v", rejected, err)
	}
}
