package app

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
	"yingce/backend/internal/repository"
)

const dramaCanvasTextCatalog = `{"success":true,"data":{"items":[{"model_name":"candidate-text","model_type":"text","invocation_status":"published_text","supported_protocols":["openai-chat"],"price":{"status":"available","version":"p1"},"content":{"text_capability":{"context_window_tokens":64000,"max_output_tokens":16000,"max_images":0,"max_image_bytes":0}}}]}}`

func dramaCanvasMediaModel(t *testing.T, kind string) platformclient.Model {
	protocol := "openai.image.generate"
	if kind == "video" {
		protocol = "modelark.video"
	}
	m := studioNativeFixtureModel(t, protocol)
	m.IsDefault = true
	var profile map[string]any
	_ = json.Unmarshal(m.MediaGenerationProfile, &profile)
	profile["revision"], profile["connection_revision"] = strings.Repeat("a", 64), 7
	profile["variants"].([]any)[0].(map[string]any)["media_generation_v1"] = true
	m.MediaGenerationProfile, _ = json.Marshal(profile)
	return m
}

func prepareDramaCanvas(t *testing.T) promptCandidateFixture {
	t.Helper()
	f := newPromptCandidateFixtureForProduct(t, model.DramaStatusWaiting, model.ProjectHomeDrama)
	f.provider.catalog.Store(dramaCanvasTextCatalog)
	if err := f.db.Create(&model.CanvasProject{ID: "refine-canvas", UserID: "1", ProjectID: f.project, Revision: 1, PayloadJSON: `{"nodes":[],"connections":[]}`}).Error; err != nil {
		t.Fatal(err)
	}
	return f
}

func dramaCanvasTextRequest(command string) CreateTaskRequest {
	return CreateTaskRequest{CommandID: command, ProjectID: "refine-canvas", Type: "canvas_text", Operation: "text", Model: "candidate-text", Prompt: "只输出合成文本", Input: map[string]any{"mode": "text", "config": map[string]any{"channelId": StudioPlatformChannelID, "model": "candidate-text"}, "metadata": map[string]any{"source": "canvas"}}, Platform: &StudioTaskOptions{ExpectedUserID: "1", ExpectedPriceVersion: "p1"}}
}

func TestStudioDramaCanvasTextUsesOriginalPoolAndRecovers(t *testing.T) {
	f := prepareDramaCanvas(t)
	f.provider.textUnknown.Store(true)
	req := dramaCanvasTextRequest("canvas-text-original")
	task, _, err := f.s.StudioCreateTask(t.Context(), "1", f.session, req)
	if err != nil {
		t.Fatal(err)
	}
	ex, err := f.s.repo.StudioExecution("1", task.ID)
	if err != nil || ex.DramaProjectID != f.project || !ex.Released {
		t.Fatalf("child root=%+v %v", ex, err)
	}
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	f.s = &Service{repo: f.s.repo, dataDir: f.s.dataDir, studioPlatform: f.s.studioPlatform, coordinator: f.s.coordinator, disablePiRuntime: true, activeCancels: map[string]context.CancelFunc{}}
	if err = f.db.Model(&model.Task{}).Where("id = ?", task.ID).Update("next_poll_at", time.Now().Add(-time.Second)).Error; err != nil {
		t.Fatal(err)
	}
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	final, err := f.s.Task("1", task.ID)
	if err != nil || final.Status != model.TaskStatusSucceeded || f.provider.textPosts.Load() != 1 || f.provider.textReads.Load() != 1 || f.provider.issues.Load() != 0 || f.provider.releases.Load() != 0 {
		t.Fatalf("text chain task=%+v err=%v posts=%d reads=%d grants=%d releases=%d", final, err, f.provider.textPosts.Load(), f.provider.textReads.Load(), f.provider.issues.Load(), f.provider.releases.Load())
	}
	if err = f.db.Model(&model.CanvasProject{}).Where("id='refine-canvas'").Update("project_id", "").Error; err != nil {
		t.Fatal(err)
	}
	replay, _, err := f.s.StudioCreateTask(t.Context(), "1", f.session, req)
	if err != nil || replay.ID != task.ID {
		t.Fatalf("original replay after rebind: %+v %v", replay, err)
	}
}

func TestStudioDramaCanvasRefusesUntrustedOrEndedAssociation(t *testing.T) {
	f := prepareDramaCanvas(t)
	req := dramaCanvasTextRequest("ended-parent")
	if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", f.project).Updates(map[string]any{"state": "completed", "released": true}).Error; err != nil {
		t.Fatal(err)
	}
	_, _, err := f.s.StudioCreateTask(t.Context(), "1", f.session, req)
	assertDramaCommandReason(t, err, "drama_canvas_budget_unavailable")
	if err = f.db.Model(&model.CanvasProject{}).Where("id='refine-canvas'").Update("user_id", "2").Error; err != nil {
		t.Fatal(err)
	}
	_, err = f.s.studioDramaCanvasBudget(t.Context(), "2", "refine-canvas", nil)
	assertSkillRuntimeStatus(t, err, 403)
	if f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatal("guard leaked unbounded execution")
	}
	if err = f.db.Create(&model.CanvasProject{ID: "plain-canvas", UserID: "1", PayloadJSON: `{"nodes":[],"connections":[]}`}).Error; err != nil {
		t.Fatal(err)
	}
	plain, err := f.s.studioDramaCanvasBudget(t.Context(), "1", "plain-canvas", nil)
	if err != nil || plain != nil {
		t.Fatalf("ordinary canvas blocked: %+v %v", plain, err)
	}
}

func TestStudioDramaCanvasManagedImageAndVideoUseExecutionAuth(t *testing.T) {
	for _, kind := range []string{"image", "video", "image-success", "video-success"} {
		t.Run(kind, func(t *testing.T) {
			success := strings.HasSuffix(kind, "-success")
			kind = strings.TrimSuffix(kind, "-success")
			f := prepareDramaCanvas(t)
			f.provider.mediaSuccess.Store(success)
			m := dramaCanvasMediaModel(t, kind)
			catalog, _ := json.Marshal(map[string]any{"success": true, "data": map[string]any{"items": []platformclient.Model{m}}})
			f.provider.catalog.Store(string(catalog))
			f.provider.mediaKind.Store(kind)
			var source struct {
				Data struct {
					Items []platformclient.Model `json:"items"`
				} `json:"data"`
			}
			if err := json.Unmarshal(catalog, &source); err != nil {
				t.Fatal(err)
			}
			selected, err := platformintegration.SelectModel(source.Data.Items[0], "choice")
			if err != nil {
				t.Fatal(err)
			}
			a := f.authority
			a.Media["image-model"] = studioDramaMediaModel{Variants: []platformintegration.ModelSelection{selected}, CapRevision: strings.Repeat("a", 64), Connection: 7}
			encoded, err := f.s.encryptStudioValue(a)
			if err != nil {
				t.Fatal(err)
			}
			if err = f.db.Model(&model.StudioExecution{}).Where("task_id = ?", f.project).Update("envelope_encrypted", encoded).Error; err != nil {
				t.Fatal(err)
			}
			req := CreateTaskRequest{CommandID: "canvas-media-" + kind, ProjectID: "refine-canvas", Type: "canvas_" + kind, Operation: kind, Model: "image-model", Prompt: "test", Input: map[string]any{"mode": kind, "config": map[string]any{"channelId": StudioPlatformChannelID, "model": "image-model", "nativeVariantId": "choice", "nativeParameters": map[string]any{"/seed": 0}}}, Platform: &StudioTaskOptions{ExpectedUserID: "1", ExpectedPriceVersion: "price-1", VariantID: "choice", ExpectedCapabilityRevision: strings.Repeat("a", 64), ExpectedConnectionRevision: 7}}
			body, err := f.s.studioMediaBody(t.Context(), "1", req, selected)
			if err != nil {
				t.Fatal(err)
			}
			account, err := f.s.studioPreviewBinding("1", req.CommandID)
			if err != nil {
				t.Fatal(err)
			}
			selection, err := f.s.studioSelectionBinding("1", req, selected, body, "price-1", strings.Repeat("a", 64), 7)
			if err != nil {
				t.Fatal(err)
			}
			req.Platform.PreviewUserID = "1"
			req.Platform.PreviewBinding = account + "." + selection
			task, _, err := f.s.StudioCreateTask(t.Context(), "1", f.session, req)
			if err != nil {
				t.Fatal(err)
			}
			cmd := f.provider.mediaCommand.Load().(platformclient.MediaCommand)
			if cmd.ProductTaskID != f.project || cmd.Consumption.WalletMaxPoints != "" {
				t.Fatalf("wrong budget command: %+v", cmd)
			}
			f.s.recoverStudioDramaCanvasMedia(t.Context())
			final, err := f.s.Task("1", task.ID)
			want := model.TaskStatusFailed
			if success {
				want = model.TaskStatusSucceeded
			}
			if err != nil || final.Status != want || !strings.Contains(final.ResultJSON, `"settledPoints":"1"`) || f.provider.mediaPosts.Load() != 1 || f.provider.mediaReads.Load() != 1 || f.provider.issues.Load() != 0 {
				t.Fatalf("media original recovery task=%+v err=%v posts=%d reads=%d grants=%d", final, err, f.provider.mediaPosts.Load(), f.provider.mediaReads.Load(), f.provider.issues.Load())
			}
			if success {
				assertDramaCanvasMediaResult(t, f, final, kind)
			}
		})
	}
}

func TestStudioDramaCanvasAgentTextSharesRootWithoutRelease(t *testing.T) {
	f := prepareDramaCanvas(t)
	f.s.legacyCloudAgentRootTask = false
	req := CloudAgentRequest{CanvasID: "refine-canvas", Prompt: "合成精修", Model: "candidate-text", ChannelModelKey: "candidate-text", ChannelID: StudioPlatformChannelID, IdempotencyKey: "refine-agent", PermissionMode: "auto", ContextScope: []string{"canvas"}}
	view, _, err := f.s.CreateStudioCloudAgentRun(t.Context(), "1", f.session, req, "")
	if err != nil {
		t.Fatal(err)
	}
	root, err := f.s.repo.StudioExecution("1", view.ID)
	if err != nil || root.DramaProjectID != f.project || root.State != "agent" {
		t.Fatalf("agent root=%+v %v", root, err)
	}
	run, err := f.s.repo.CloudAgent("1", view.ID)
	if err != nil {
		t.Fatal(err)
	}
	state, err := cloudAgentDecode(run)
	if err != nil {
		t.Fatal(err)
	}
	step := dramaCanvasTextRequest("")
	step.ProjectID = "refine-canvas"
	if err = f.s.enqueueStudioAgentTask(run, &state, step, nil); err != nil {
		t.Fatal(err)
	}
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	task, err := f.s.repo.Task(state.ActiveTaskID)
	if err != nil || task.Status != model.TaskStatusSucceeded || f.provider.textPosts.Load() != 1 || f.provider.issues.Load() != 0 {
		t.Fatalf("agent child=%+v %v posts=%d issues=%d", task, err, f.provider.textPosts.Load(), f.provider.issues.Load())
	}
	if err = f.db.Model(&model.StudioExecution{}).Where("task_id = ?", view.ID).Update("state", "completed").Error; err != nil {
		t.Fatal(err)
	}
	f.s.releaseCompletedStudioExecutions(t.Context())
	if f.provider.releases.Load() != 0 {
		t.Fatal("agent released shared EXB")
	}
	parent, _ := f.s.repo.StudioExecution("1", f.project)
	if parent.State != "drama" || parent.Released {
		t.Fatalf("agent completion changed parent: %+v", parent)
	}
}

func TestStudioDramaCanvasAgentManagedMediaSharesRoot(t *testing.T) {
	for _, kind := range []string{"image", "video", "image-approved", "video-approved"} {
		t.Run(kind, func(t *testing.T) {
			approved := strings.HasSuffix(kind, "-approved")
			kind = strings.TrimSuffix(kind, "-approved")
			f := prepareDramaCanvas(t)
			f.provider.mediaSuccess.Store(true)
			f.s.legacyCloudAgentRootTask = false
			m := dramaCanvasMediaModel(t, kind)
			var texts struct {
				Data struct {
					Items []platformclient.Model `json:"items"`
				} `json:"data"`
			}
			_ = json.Unmarshal([]byte(dramaCanvasTextCatalog), &texts)
			catalog, _ := json.Marshal(map[string]any{"success": true, "data": map[string]any{"items": []platformclient.Model{texts.Data.Items[0], m}}})
			f.provider.catalog.Store(string(catalog))
			f.provider.mediaKind.Store(kind)
			req := CloudAgentRequest{CanvasID: "refine-canvas", Prompt: "合成精修", Model: "candidate-text", ChannelModelKey: "candidate-text", ChannelID: StudioPlatformChannelID, IdempotencyKey: "refine-agent", PermissionMode: "auto", ContextScope: []string{"canvas"}}
			if approved {
				req.PermissionMode = "request_approval"
			}
			view, _, err := f.s.CreateStudioCloudAgentRun(t.Context(), "1", f.session, req, "")
			if err != nil {
				t.Fatal(err)
			}
			run, _ := f.s.repo.CloudAgent("1", view.ID)
			state, _ := cloudAgentDecode(run)
			args := cloudAgentMediaArgs{Mode: kind, Prompt: "合成素材", ChannelID: StudioPlatformChannelID, ChannelModelKey: "image-model", NativeVariantID: "choice", NativeParameters: `{"/seed":0}`, NodeID: "media-node", Title: "精修素材"}
			state.Calls = []cloudAgentCall{agentMediaCall(args)}
			if err = f.s.repo.MutateCloudAgent("1", run.ID, run.Revision, func(current *model.CloudAgentExecution, _ *repository.Repository) error {
				return cloudAgentSave(current, &state)
			}); err != nil {
				t.Fatal(err)
			}
			run, _ = f.s.repo.CloudAgent("1", view.ID)
			if err = f.s.advanceCloudAgentTool(run, &state); err != nil {
				t.Fatal(err)
			}
			run, _ = f.s.repo.CloudAgent("1", view.ID)
			state, _ = cloudAgentDecode(run)
			if approved {
				if state.Approval == nil {
					t.Fatalf("missing approval: %s", run.Status)
				}
				quote, _, err := f.s.QuoteStudioAgentMedia(t.Context(), "1", f.session, run.ID, state.Approval.ID, true)
				if err != nil {
					t.Fatal(err)
				}
				f.s.approvedMediaClosed = true
				if err = f.s.DecideStudioAgentMedia("1", run.ID, state.Approval.ID, "approve", "", quote.ID, nil); err != nil {
					t.Fatal(err)
				}
				run, _ = f.s.repo.CloudAgent("1", view.ID)
				state, _ = cloudAgentDecode(run)
			}
			if state.MediaTaskID == "" {
				t.Fatalf("no media task: status=%s", run.Status)
			}
			command := f.provider.mediaCommand.Load().(platformclient.MediaCommand)
			if command.ProductTaskID != f.project || f.provider.mediaPosts.Load() != 1 || f.provider.issues.Load() != 0 {
				t.Fatalf("wrong inherited media cmd=%+v posts=%d newgrant=%d", command, f.provider.mediaPosts.Load(), f.provider.issues.Load())
			}
			child, _ := f.s.repo.StudioExecution("1", state.MediaTaskID)
			if child.DramaProjectID != f.project || !child.Released {
				t.Fatalf("media inherited ownership missing: %+v", child)
			}
			f.s.recoverStudioDramaCanvasMedia(t.Context())
			result, err := f.s.Task("1", state.MediaTaskID)
			if err != nil || result.Status != model.TaskStatusSucceeded {
				t.Fatalf("agent material projection status=%s %v", result.Status, err)
			}
			assertDramaCanvasMediaResult(t, f, result, kind)
			if err = f.s.settleCloudAgentMedia("1", run.ID); err != nil {
				t.Fatal(err)
			}
			canvas, err := f.s.repo.CanvasProjectForUser("1", "refine-canvas")
			if err != nil {
				t.Fatal(err)
			}
			doc, err := creationDocument(canvas.PayloadJSON)
			if err != nil {
				t.Fatal(err)
			}
			nodes, err := creationObjects(doc["nodes"])
			if err != nil {
				t.Fatal(err)
			}
			meta, _ := nodes["media-node"]["metadata"].(map[string]any)
			if meta["status"] != "success" || !strings.HasPrefix(stringValue(meta["storageKey"]), "resource:") {
				t.Fatalf("Agent did not persist successful media node: %+v", meta)
			}
			latest, err := f.s.repo.CloudAgent("1", run.ID)
			if err != nil {
				t.Fatal(err)
			}
			latestState, err := cloudAgentDecode(latest)
			if err != nil || latestState.MediaTaskID != "" {
				t.Fatal("Agent successful media checkpoint not settled")
			}
		})
	}
}

func assertDramaCanvasMediaResult(t *testing.T, f promptCandidateFixture, task *model.Task, kind string) {
	t.Helper()
	if kind == "video" {
		stored, err := f.s.repo.DramaTakeTasks("1", []string{task.ID}, true)
		if err != nil {
			t.Fatal(err)
		}
		if images := dramaTakeImages(stored[task.ID].InputJSON); images == nil || len(*images) != 0 {
			t.Fatal("text-only video lost its explicit empty image snapshot")
		}
		if strings.Contains(task.InputJSON, "referenceImages") {
			t.Fatal("raw input leaked into the public task response")
		}
	}
	asset := platformclient.Asset{AssetID: "result-" + kind, Version: platformclient.AssetVersion{VersionID: "version-" + kind}}
	id := studioMaterialResourceID("1", asset)
	resource, err := f.s.StudioResource(t.Context(), "1", id)
	if err != nil || resource.Status != model.ResourceStatusReady || resource.Kind != kind || resource.Width != 1280 || resource.Height != 720 || kind == "video" && resource.DurationMs != 4000 {
		t.Fatalf("successful original not ready: %+v %v", resource, err)
	}
	if task.ProjectID != "refine-canvas" || !strings.Contains(task.ResultJSON, id) || f.provider.bindings.Load() != 1 || f.provider.confirmBindings.Load() != 1 {
		t.Fatalf("wrong canvas result or repeated adoption: project=%s binds=%d confirms=%d", task.ProjectID, f.provider.bindings.Load(), f.provider.confirmBindings.Load())
	}
	if _, _, err = f.s.StudioReadGeneration(t.Context(), task, f.session); err != nil {
		t.Fatal(err)
	}
	f.s.recoverStudioDramaCanvasMedia(t.Context())
	if f.provider.mediaPosts.Load() != 1 || f.provider.bindings.Load() != 1 {
		t.Fatal("terminal read regenerated or adopted twice")
	}
	if _, err = f.s.StudioResource(t.Context(), "2", id); err == nil {
		t.Fatal("foreign account read projected resource")
	}
}

func TestStudioDramaCanvasRebindingStopsUnsentText(t *testing.T) {
	f := prepareDramaCanvas(t)
	task, _, err := f.s.StudioCreateTask(t.Context(), "1", f.session, dramaCanvasTextRequest("rebound-text"))
	if err != nil {
		t.Fatal(err)
	}
	if err = f.db.Model(&model.CanvasProject{}).Where("id='refine-canvas'").Update("project_id", "").Error; err != nil {
		t.Fatal(err)
	}
	if err = f.s.ProcessNextTask(); err != nil {
		t.Fatal(err)
	}
	final, err := f.s.repo.Task(task.ID)
	if err != nil || final.Status != model.TaskStatusFailed || f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatalf("rebound input dispatched: %+v %v", final, err)
	}
}

func TestDramaAttemptShowsOnlyPlatformFinalSettlement(t *testing.T) {
	for _, tc := range []struct{ provider, state, points, want string }{{"platform", "settled", "0", "0"}, {"platform", "settled", "12.345", "12.345"}, {"platform", "reserved", "12.345", ""}, {"local", "settled", "12.345", ""}} {
		raw, _ := json.Marshal(map[string]string{"fundsState": tc.state, "settledPoints": tc.points})
		view := dramaJobTaskView(&model.Task{Provider: tc.provider, ResultJSON: string(raw)}, nil)
		if view.SettledPoints != tc.want {
			t.Fatalf("%+v produced %+v", tc, view)
		}
	}
}
