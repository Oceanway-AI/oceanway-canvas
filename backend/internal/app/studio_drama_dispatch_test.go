package app

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/protocol"
	"yingce/backend/internal/repository"
)

func TestStudioDramaTailUsesPublishedReferenceCombination(t *testing.T) {
	maxRefs := int64(9)
	video := dramaVideoFixture()
	media := studioDramaMediaModel{Caps: ModelCapabilityConfig{Video: &video}, Variants: []platformintegration.ModelSelection{
		{Kind: "video", GenerationV1: true, NativeEndpoint: platformintegration.NativeEndpoint{NativeRequest: &platformintegration.NativeRequestVariant{References: []platformintegration.NativeReferenceSlot{{Role: "first_frame"}}}}},
		{Kind: "video", GenerationV1: true, NativeEndpoint: platformintegration.NativeEndpoint{NativeRequest: &platformintegration.NativeRequestVariant{References: []platformintegration.NativeReferenceSlot{{Role: "reference_image", MaxItems: &maxRefs}}}}},
	}}
	profile, err := studioDramaVideoProfile(media, "fixture")
	if err != nil || profile.tailFrameMode() != protocol.DramaTailFrameReference || profile.tailFrameOperation(true) != "reference_to_video" || profile.tailFrameOperation(false) != "image_to_video" {
		t.Fatalf("separate variants were merged as unsupported first-frame plus references: mode=%s err=%v", profile.tailFrameMode(), err)
	}
	if video.referenceContract != nil {
		t.Fatal("profile mutated the frozen capability")
	}
	media.Variants[0].NativeRequest.References = append(media.Variants[0].NativeRequest.References, platformintegration.NativeReferenceSlot{Role: "reference_image", MaxItems: &maxRefs})
	profile, err = studioDramaVideoProfile(media, "fixture")
	if err != nil || profile.tailFrameMode() != protocol.DramaTailFrameOmni {
		t.Fatalf("explicit combined variant lost its first-frame role: %v", err)
	}
}

func TestDramaTypedCapacityWaitKeepsOriginalJobQueued(t *testing.T) {
	s, fake := newDramaTestService(t)
	project := createTestDrama(t, s, DramaReviewAuto).Project.ID
	s.dramaTaskHook = func(string, CreateTaskRequest, *renderProject) (*model.Task, error) {
		return nil, fmt.Errorf("capacity: %w", repository.ErrActiveTaskLimit)
	}
	runDramaTicks(t, s, project, 2)
	jobs, err := s.repo.DramaJobsByStatus(project, model.DramaJobQueued, model.DramaJobFailed)
	if err != nil || len(jobs) != 1 || jobs[0].Status != model.DramaJobQueued || jobs[0].TaskID != "" || jobs[0].AttemptsJSON != "" {
		t.Fatalf("capacity must retain the queued job without a paid attempt: %+v %v", jobs, err)
	}
	id := jobs[0].ID
	s.dramaTaskHook = fake.submit
	runDramaTicks(t, s, project, 2)
	job, err := s.repo.DramaJob(project, id)
	if err != nil || job.Status != model.DramaJobSucceeded || fake.byKind["bible"] != 1 {
		t.Fatalf("original queued job did not resume once: %+v %v", job, err)
	}
}

func TestStudioBudgetMediaBindsOriginalCastState(t *testing.T) {
	s, fake := newDramaTestService(t)
	s.dataDir = t.TempDir()
	summary := createTestDrama(t, s, DramaReviewAuto)
	project := summary.Project.ID
	if err := fake.db.AutoMigrate(&model.StudioExecution{}); err != nil {
		t.Fatal(err)
	}
	cast := model.DramaCast{ID: newID(), ProjectID: project, Kind: "character", Name: "fixture", Appearance: "fixture"}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
		t.Fatal(err)
	}
	job := model.DramaJob{ID: newID(), ProjectID: project, CastID: cast.ID, Kind: model.DramaJobCastImage, Status: model.DramaJobQueued}
	if err := s.repo.CreateDramaJobs([]model.DramaJob{job}); err != nil {
		t.Fatal(err)
	}
	calls := 0
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/internal/products/v1/media-generations" {
			t.Errorf("unexpected provider operation: %s %s", r.Method, r.URL.Path)
		}
		var cmd platformclient.MediaCommand
		if err := json.NewDecoder(r.Body).Decode(&cmd); err != nil || cmd.ProjectID != project || cmd.ProductTaskID != project {
			t.Errorf("media origin and budget must bind to the same drama project: %v", err)
		}
		calls++
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	t.Cleanup(server.Close)
	s.studioPlatform = newDramaPreviewGateway(t, server.URL, model.ProjectHomeDrama)
	grant, err := s.encryptSettingSecret("exb_" + strings.Repeat("a", 48))
	if err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, s, project)
	run := dramaRun{s: s, project: &summary.Project, production: p, settings: parseDramaSettings(p.SettingsJSON), platformRun: &studioDramaAuthority{Product: model.ProjectHomeDrama, BudgetID: "fixture-pool", grant: grant}}
	selected := platformintegration.ModelSelection{Name: "fixture-image", Kind: "image", NativeEndpoint: platformintegration.NativeEndpoint{ID: "generate"}, Price: platformintegration.PublishedPrice{Version: "p1"}}
	req := CreateTaskRequest{ProjectID: project, Type: "canvas_image", Model: selected.Name, Prompt: "fixture", Input: map[string]any{"mode": "image", "config": map[string]any{"channelId": StudioPlatformChannelID, "model": selected.Name}}}
	task, err := run.persistAndSendDramaMedia(t.Context(), &job, req, selected, []byte(`{"prompt":"fixture"}`), studioDramaMediaModel{CapRevision: "c1", Connection: 1})
	if err != nil || task == nil || calls != 1 {
		t.Fatalf("submission: task=%+v calls=%d err=%v", task, calls, err)
	}
	stored, err := s.repo.DramaCast(project, cast.ID)
	if err != nil || stored.ImageStatus != model.DramaMediaRunning || job.Status != model.DramaJobRunning || job.TaskID != task.ID {
		t.Fatalf("managed submission skipped the native cast state: %+v %+v %v", stored, job, err)
	}
	resource := fake.resourceSized(summary.Project.UserID, "image", "image/png", 1600, 900)
	result, _ := json.Marshal(map[string]any{"mode": "image", "images": []any{map[string]any{"resourceId": resource}}})
	task.ResultJSON, task.Status = string(result), model.TaskStatusSucceeded
	if err := run.applyCastImage(&job, task); err != nil {
		t.Fatal(err)
	}
	stored, err = s.repo.DramaCast(project, cast.ID)
	if err != nil || stored.ImageStatus != model.DramaMediaReady || stored.ImageResourceID != resource || calls != 1 {
		t.Fatalf("original result was not adopted without another generation: %+v %v", stored, err)
	}
	policy, err := s.RuntimePolicy()
	if err != nil {
		t.Fatal(err)
	}
	for n := 1; n < policy.Task.ActiveTaskLimit; n++ {
		if err := fake.db.Create(&model.Task{ID: newID(), UserID: summary.Project.UserID, Type: "canvas_text", Status: model.TaskStatusQueued}).Error; err != nil {
			t.Fatal(err)
		}
	}
	secondCast := model.DramaCast{ID: newID(), ProjectID: project, Kind: "character", Name: "waiting", Appearance: "fixture"}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{secondCast}); err != nil {
		t.Fatal(err)
	}
	secondJob := model.DramaJob{ID: newID(), ProjectID: project, CastID: secondCast.ID, Kind: model.DramaJobCastImage, Status: model.DramaJobQueued}
	if err := s.repo.CreateDramaJobs([]model.DramaJob{secondJob}); err != nil {
		t.Fatal(err)
	}
	_, err = run.persistAndSendDramaMedia(t.Context(), &secondJob, req, selected, []byte(`{"prompt":"fixture"}`), studioDramaMediaModel{CapRevision: "c1", Connection: 1})
	if !errors.Is(err, repository.ErrActiveTaskLimit) || calls != 1 {
		t.Fatalf("full account must not submit media: calls=%d err=%v", calls, err)
	}
	waiting, err := s.repo.DramaJob(project, secondJob.ID)
	if err != nil || waiting.Status != model.DramaJobQueued || waiting.TaskID != "" {
		t.Fatalf("capacity rollback changed the original job: %+v %v", waiting, err)
	}
	stored, err = s.repo.DramaCast(project, secondCast.ID)
	if err != nil || stored.ImageStatus != "" {
		t.Fatalf("capacity rollback changed the cast slot: %+v %v", stored, err)
	}
}

func TestStudioPausedDispatchSkipsHeldJobsBeforeExplicitWork(t *testing.T) {
	t.Setenv("STUDIO_NATIVE_WORKSPACE_DRAFTS", "true")
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "true")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "true")
	s, fake := newDramaTestService(t)
	summary := createTestDrama(t, s, DramaReviewAuto)
	if err := s.repo.UpdateDramaProduction(summary.Project.ID, map[string]any{"status": model.DramaStatusWaiting}); err != nil {
		t.Fatal(err)
	}
	cast := model.DramaCast{ID: newID(), ProjectID: summary.Project.ID, Kind: "character", Name: "locked", Locked: true}
	if err := s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
		t.Fatal(err)
	}
	held := model.DramaJob{ID: newID(), ProjectID: summary.Project.ID, Kind: model.DramaJobBible, Status: model.DramaJobQueued, Priority: 100}
	explicit := model.DramaJob{ID: newID(), ProjectID: summary.Project.ID, Kind: model.DramaJobCastImage, CastID: cast.ID, Status: model.DramaJobQueued, Priority: 1, RunWhilePaused: true}
	// Legacy rows predate the explicit dispatch flag. New jobs are always permitted.
	if err := fake.db.Create(&[]model.DramaJob{held, explicit}).Error; err != nil {
		t.Fatal(err)
	}
	p := mustDramaProduction(t, s, summary.Project.ID)
	s.studioPlatform = &platformintegration.Gateway{}
	run := dramaRun{s: s, project: &summary.Project, production: p, settings: parseDramaSettings(p.SettingsJSON), running: map[string]int{}, active: map[string]bool{}, platformRun: &studioDramaAuthority{BudgetID: "fixture-pool"}}
	if err := run.dispatch(false); err != nil {
		t.Fatal(err)
	}
	got, err := s.repo.DramaJob(summary.Project.ID, explicit.ID)
	if err != nil || got.Status != model.DramaJobCanceled {
		t.Fatalf("held higher-priority work blocked the explicit job's native lock check: %+v %v", got, err)
	}
	got, err = s.repo.DramaJob(summary.Project.ID, held.ID)
	if err != nil || got.Status != model.DramaJobQueued || len(fake.requests) != 0 {
		t.Fatal("paused unrelated work must remain queued without generation")
	}
}
