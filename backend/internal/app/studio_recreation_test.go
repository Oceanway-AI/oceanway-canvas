package app

import (
	"context"
	"testing"
	"time"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	agenttool "yingce/backend/internal/agent/tool"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
)

func TestRecreationOtherWorkerOnlyResumesAfterRelease(t *testing.T) {
	dir := t.TempDir()
	s := &Service{coordinator: platform.NewCoordinatorWithRedis(nil, "recreation")}
	row := model.StudioRecreation{Intent: `{}`, Payload: `{"status":"running","stage":"生成视频"}`}
	ctx := context.Background()
	lease, ok, err := s.coordinator.AcquireLease(ctx, recreationLeaseScope(dir), 1, time.Minute)
	if err != nil || !ok {
		t.Fatal(err)
	}
	if status, err := s.recreationSnapshot(dir, row); err != nil || status.Status != "running" {
		t.Fatal("misreported another worker", status, err)
	}
	if _, ok, err := s.coordinator.AcquireLease(ctx, recreationLeaseScope(dir), 1, time.Minute); err != nil || ok {
		t.Fatal("allowed duplicate worker", err)
	}
	lease.Release()
	if status, err := s.recreationSnapshot(dir, row); err != nil || status.Status != "interrupted" {
		t.Fatal("lost resume after release", status, err)
	}
}

func TestRecreationRouteRequiresExactFailure(t *testing.T) {
	prior := RecreationRun{Status: "failed", VideoFailed: []string{"latest"}}
	var next RecreationRun
	const mini = "seedance-2.0-mini-ch04"
	for _, id := range []string{"", "already-retried", "paid"} {
		if next.continueVideo(prior, mini, []string{id}) == nil {
			t.Fatal("accepted unrelated receipt", id)
		}
	}
	if next.continueVideo(prior, "seedance-2.5-ch04", prior.VideoFailed) == nil {
		t.Fatal("unsupported model")
	}
	if err := next.continueVideo(prior, mini, prior.VideoFailed); err != nil || next.activeVideo("") != mini || len(prior.VideoRetries) != 0 {
		t.Fatal(err, next)
	}
	next.Status = "running"
	var duplicate RecreationRun
	if duplicate.continueVideo(next, mini, prior.VideoFailed) == nil {
		t.Fatal("replayed continuation")
	}
	if err := duplicate.continueVideo(next, "", nil); err != nil || duplicate.activeVideo("original") != mini {
		t.Fatal("lost route on restart")
	}
}

func TestRecreationCaptureNeedsExplicitMatchingResumeAndTwoReceipts(t *testing.T) {
	failure := &platformclient.MediaFailure{Code: "result_capture_failed", Category: "platform", Stage: "result_capture",
		Recovery: platformclient.MediaRecoveryAction{Action: "none", Availability: "unavailable"}}
	_, diagnostic := studioMediaFailureDiagnostic("missing", failure, true)
	task := taskForOutput(model.Task{Provider: "platform", Type: "canvas_image", ID: "missing", Status: model.TaskStatusFailed,
		ProviderRequestID: "upstream", PlatformGenerationRequest: "original", PlatformRevision: 2,
		ExecutionDiagnosticJSON: diagnostic, ResultJSON: `{"executionState":"failed","fundsState":"released","outputs":[]}`})
	g := platformclient.MediaGeneration{RequestID: "original", TaskID: "upstream", Revision: 2, ExecutionState: "failed", FundsState: "released", Error: failure}
	job := recreationJob{input: RecreationInput{CommandID: "run"}}
	if job.captureDisposition(context.Background(), task) != "confirm" || !sameLostCapture(task, g) || studioMediaFailureAllowsNewRequest(task) {
		t.Fatal("lost capture must be eligible only for an explicit Studio continuation")
	}
	job.resumed = &RecreationRun{ID: "run", Status: "failed", Detail: "生成未完成 bld_x missing 平台服务：原结果获取或暂存失败"}
	if !job.resumedCapture("missing") || job.resumedCapture("other") {
		t.Fatal("wrong pilot recovery target")
	}
	job.resumed.CaptureFailed = []string{"new"}
	if job.resumedCapture("missing") || !job.resumedCapture("new") {
		t.Fatal("did not use the current recorded failure")
	}
	for _, alter := range []func(*model.Task){
		func(v *model.Task) { v.MediaRecoveryJSON = "pending" },
		func(v *model.Task) { v.PlatformProjectionPending = true },
		func(v *model.Task) {
			v.ResultJSON = `{"executionState":"failed","fundsState":"released","outputs":[{}]}`
		},
		func(v *model.Task) {
			v.ResultJSON = `{"executionState":"failed","fundsState":"released","outputs":[],"settledPoints":"25"}`
		},
		func(v *model.Task) { v.Status = model.TaskStatusRunning },
	} {
		v := *task
		alter(&v)
		if recreationCaptureReleased(&v) {
			t.Fatal("unsafe local retry", v.ResultJSON)
		}
	}
	for _, alter := range []func(*platformclient.MediaGeneration){
		func(v *platformclient.MediaGeneration) { v.RequestID = "unrelated" },
		func(v *platformclient.MediaGeneration) { v.TaskID = "unrelated" },
		func(v *platformclient.MediaGeneration) { v.Revision = 1 },
		func(v *platformclient.MediaGeneration) { v.FundsState = "reserved" },
		func(v *platformclient.MediaGeneration) { v.SettledPoints = "25" },
		func(v *platformclient.MediaGeneration) { v.Outputs = []platformclient.MediaGenerationOutput{{}} },
		func(v *platformclient.MediaGeneration) { v.Error.Recovery.Availability = "available" },
	} {
		v, f := g, *failure
		v.Error = &f
		alter(&v)
		if sameLostCapture(task, v) {
			t.Fatal("unsafe platform retry", v)
		}
	}
}

func TestRecreationKeepsEvidenceWhenDirectionIsCheckpointed(t *testing.T) {
	state := cloudAgentRuntime{Request: CloudAgentRequest{
		ChannelID: StudioPlatformChannelID, VisionEnabled: true, Recreation: &RecreationContext{Stage: "views"},
		PlatformImageInputPolicy: &platformclient.AgentImagePolicy{MaxImageObservationsPerRun: 16},
	}}
	for i := 0; i < cloudAgentImageRetentionRounds+1; i++ {
		state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "assistant", "tool_calls": []any{map[string]any{"id": "test", "type": "function", "function": map[string]any{"name": "canvas_inspect_image", "arguments": "{}"}}}})
		if i == 0 {
			state.Canonical.Messages = append(state.Canonical.Messages, map[string]any{"role": "user", "content": cloudAgentImageContentParts(cloudAgentImageInspection{Receipt: map[string]any{"nodeId": "base"}, ImageURL: "resource:look"})})
		}
	}
	if changed, _ := state.pruneStepImages(); changed {
		t.Fatal("lost the shared reference while preparing camera views")
	}
	state.Request.Recreation = nil
	if changed, n := state.pruneStepImages(); !changed || n != 1 {
		t.Fatalf("ordinary conversation retention changed: %t %d", changed, n)
	}
}

func TestRecreationDirectionEvidenceIsNotAFileName(t *testing.T) {
	ms := int64(100)
	r := &RecreationContext{Stage: "views", Source: "s", Look: "u"}
	d := recreationDirection{Frames: []int64{ms}, Images: []string{"u"}}
	keys := map[string]string{"s": "resource:original", "u": "resource:updated"}
	view := creationHash(keys["u"])[:24]
	source := creationHash(keys["s"])[:24]
	seen := []cloudAgentViewRecord{{NodeID: "s", SourceVersion: source, Version: "full", At: &ms}, {NodeID: "u", Version: view}}
	active := map[string]bool{"full": true, view: true}
	if _, err := d.bindViews(r, seen, keys, active); err != nil {
		t.Fatal(err)
	}
	sampled := int64(83)
	seen[0].SampledAt = &sampled
	d.Frames = []int64{sampled}
	if _, err := d.bindViews(r, seen, keys, active); err != nil {
		t.Fatal("rejected the actual sampled frame", err)
	}
	d.Frames = []int64{sampled + 1}
	if _, err := d.bindViews(r, seen, keys, active); err == nil {
		t.Fatal("accepted a nearby but unseen frame")
	}
	d.Frames = []int64{ms}
	delete(active, "full")
	if _, err := d.bindViews(r, seen, keys, active); err == nil {
		t.Fatal("used evicted frame")
	}
	active["full"] = true
	keys["u"] = "resource:changed"
	if _, err := d.bindViews(r, seen, keys, active); err == nil {
		t.Fatal("used stale look")
	}
}

func TestRecreationReviewRequiresCorrespondingOriginalPixels(t *testing.T) {
	source, take := int64(29000), int64(5500)
	r := &RecreationContext{Stage: "edit", Source: "returned", Views: []string{"source"}, ReviewPairs: []recreationReviewPair{{source, take}}}
	keys := map[string]string{"source": "resource:real"}
	seen := []cloudAgentViewRecord{{NodeID: "source", At: &source, Version: "original", SourceVersion: creationHash(keys["source"])[:24]}}
	active := map[string]bool{"original": true}
	d := recreationDirection{Action: "select", Frames: []int64{take}}
	if _, err := d.bindReview(r, seen, keys, active); err != nil {
		t.Fatal(err)
	}
	for _, test := range []string{"overview only", "different frame", "wrong version", "pruned", "missing take"} {
		record := seen[0]
		call := d
		switch test {
		case "overview only":
			record.At = nil
			record.Overview = true
		case "different frame":
			record.At = &take
		case "wrong version":
			record.SourceVersion = "obsolete"
		case "pruned":
			record.Version = "old"
		case "missing take":
			call.Frames = []int64{0}
		}
		if _, err := call.bindReview(r, []cloudAgentViewRecord{record}, keys, active); err == nil {
			t.Fatal(test)
		}
	}
}

func TestRecreationWhiteImageInputs(t *testing.T) {
	r := &RecreationContext{Stage: "look", Source: "source", Identity: "person"}
	d := recreationDirection{Key: "hero", Action: "look", Frames: []int64{350}, Images: []string{"person"},
		Prompt: "@image1 站姿，@image2 人物，纯白背景", Evidence: "正面全身"}
	if err := d.validate(r); err != nil {
		t.Fatal(err)
	}
	d.Prompt = "@image1 站姿，@image2 人物，广场背景"
	if d.validate(r) == nil {
		t.Fatal("uniform look must use a white background")
	}
	r.Look = "locked"
	r.Stage, d.Action = "views", "view"
	d.Images = []string{"locked"}
	d.Prompt = "以 @image1 原帧为底图，保留广场、路人和遮挡，按 @image2 统一造型换装"
	if err := d.validate(r); err != nil {
		t.Fatal(err)
	}
	r.Stage = "direct"
	if d.validate(r) == nil {
		t.Fatal("final direction cannot order another image")
	}
}

func TestRecreationDirectBindsResourcesWithoutInspection(t *testing.T) {
	d := recreationDirection{Images: []string{"look", "profile", "back"}}
	keys := map[string]string{"look": "resource:shared", "profile": "resource:a", "back": "resource:b", "source": "resource:original"}
	versions, err := d.inputVersions("source", keys)
	if err != nil || len(versions) != 4 {
		t.Fatalf("bindings: %v %v", versions, err)
	}
	for i, id := range []string{"look", "profile", "back", "source"} {
		if versions[i].NodeID != id || versions[i].Version != creationHash(keys[id])[:24] {
			t.Fatal("incorrect reference order or version", versions)
		}
	}
	delete(keys, "back")
	if _, err := d.inputVersions("source", keys); err == nil {
		t.Fatal("accepted a missing camera resource")
	}
}

func TestRecreationBridgeCannotReplaceOrDisplaceTheScene(t *testing.T) {
	r := &RecreationContext{Stage: "direct", Source: "source", Look: "look", Views: []string{"side"}, Bridge: "prior", MaxImages: 3}
	start, end, visible := int64(0), int64(3200), true
	d := recreationDirection{Key: "next", Action: "take", From: &start, Until: &end, RefFrom: &start, RefUntil: &end, Target: &visible,
		Images: []string{"look", "side", "prior"}, Persons: []bool{true, true, true, true}, Evidence: "转身接续",
		Prompt: "@image1 造型，@image2 侧身构图，@image3 接上段动作，@video1 运镜与声音", Continuity: "保持服装"}
	if err := d.validate(r); err != nil {
		t.Fatal(err)
	}
	for _, images := range [][]string{{"look", "prior"}, {"look", "prior", "side"}, {"look", "side", "side"}} {
		bad := d
		bad.Images, bad.Persons = images, d.Persons[:len(images)+1]
		if len(images) == 2 {
			bad.Prompt = "@image1 外观，@image2 接续，@video1 动作"
		}
		if bad.validate(r) == nil {
			t.Fatal("accepted misbound reference", images)
		}
	}
	r.MaxImages = 2
	if d.validate(r) == nil {
		t.Fatal("accepted over channel limit")
	}
}

func TestRecreationMontageMayIncludeInsertsAndUseLongerHandles(t *testing.T) {
	r := &RecreationContext{Stage: "direct", Source: "source", Look: "look", Views: []string{"dining"},
		FPS: 30, MinRef: 2000, MaxRef: 15000, SourceDuration: 45000, Shots: []recreationShot{
			{From: 6800, Until: 7533, Target: true}, {From: 7533, Until: 8500, Target: true},
			{From: 8500, Until: 9333}, {From: 9333, Until: 11100, Target: true}, {From: 11100, Until: 12367},
		}}
	visible := true
	from, until, lo, hi := int64(9333), int64(11100), int64(9333), int64(11333)
	d := recreationDirection{Key: "dining", Action: "take", From: &from, Until: &until, RefFrom: &lo, RefUntil: &hi, Target: &visible,
		Frames: []int64{10000}, Images: []string{"look", "dining"}, Persons: []bool{true, true, true},
		Evidence: "从举碗到举勺，餐桌低头视角", Prompt: "@video1 举碗及原景，白底图仅参考外观，@image1 卷发圆镜，@image2 低头角度", Continuity: "全程维持新形象"}
	if err := d.validate(r); err != nil {
		t.Fatal(err)
	}
	prevStart, prevEnd := int64(6800), int64(11100)
	mark := RecreationIssue{Segment: "mixed", SegmentFrom: &prevStart, SegmentUntil: &prevEnd, From: 10175, Until: 10842}
	mark.limitRedoToAppearance(r.Shots)
	if *mark.SegmentFrom != 9333 || *mark.SegmentUntil != 11100 || prevStart != 6800 {
		t.Fatal("a single reentry must not regenerate walking, pottery or the insert")
	}
	lo, hi = 6800, 11100
	if err := d.validate(r); err != nil {
		t.Fatal("the original reference may include context before the intended take", err)
	}
	from = 6800
	d.Frames = []int64{7033, 8033, 10000}
	if err := d.validate(r); err != nil {
		t.Fatal("a montage can be generated with its insert intact", err)
	}
	keep := d
	noTarget := false
	keep.Action, keep.Target, keep.Images, keep.Prompt, keep.Continuity = "keep", &noTarget, nil, "@video1", ""
	if keep.validate(r) == nil {
		t.Fatal("kept the original person inside a montage")
	}
	r.Shots[2].Occlusion = true
	if err := d.validate(r); err != nil {
		t.Fatal("same continuous action under temporary occlusion", err)
	}
	d.Frames = nil
	if err := d.validate(r); err != nil {
		t.Fatal("final direction required fresh inspection", err)
	}
}

func TestRecreationAudioChoiceIsBoundToFailedTasks(t *testing.T) {
	s := RecreationRun{RetryAudio: []string{"failed-b", "failed-c"}}
	for _, keys := range [][]string{nil, {"failed-b"}, {"failed-b", "success-a"}, {"failed-b", "failed-b"}} {
		if err := s.resumeAudio(keys); err == nil || s.Muted || len(s.ApprovedAudio) != 0 {
			t.Fatal("unconfirmed or stale failure set accepted")
		}
	}
	if err := s.resumeAudio([]string{"failed-b", "failed-c"}); err != nil || !s.Muted || len(s.RetryAudio) != 0 || len(s.ApprovedAudio) != 2 {
		t.Fatal("explicit audio choice lost", err)
	}
	if s.resumeAudio(nil) != nil || s.resumeAudio([]string{"success-a"}) == nil {
		t.Fatal("ordinary resume should keep prior choice without broadening it")
	}
}

func TestRecreationProposalOnlyInEnabledStudioConversations(t *testing.T) {
	req := CloudAgentRequest{ChannelID: StudioPlatformChannelID, PermissionMode: "auto", CanvasID: "c1", ContextScope: []string{"canvas"}, RecreationEnabled: true}
	for name, change := range map[string]func(*CloudAgentRequest){
		"studio":        func(r *CloudAgentRequest) {},
		"disabled":      func(r *CloudAgentRequest) { r.RecreationEnabled = false },
		"no canvas":     func(r *CloudAgentRequest) { r.CanvasID = "" },
		"read only":     func(r *CloudAgentRequest) { r.PermissionMode = "read_only" },
		"other channel": func(r *CloudAgentRequest) { r.ChannelID = "other" },
		"drama":         func(r *CloudAgentRequest) { r.DramaLinked = true },
		"production":    func(r *CloudAgentRequest) { r.Recreation = &RecreationContext{Stage: "look"} },
	} {
		r := req
		change(&r)
		shown := false
		for _, tool := range cloudAgentTools(r) {
			if tool["function"].(map[string]any)["name"] == agenttool.RecreateVideo {
				shown = true
			}
		}
		if shown != (name == "studio") || shown != cloudAgentToolAllowed(r, agenttool.RecreateVideo) {
			t.Errorf("unexpected proposal availability for %s", name)
		}
	}
}

func TestRecreationToolScope(t *testing.T) {
	req := CloudAgentRequest{ChannelID: StudioPlatformChannelID, PermissionMode: "auto", SkillsEnabled: true, VisionEnabled: true, ContextScope: []string{"canvas"}}
	if cloudAgentToolAllowed(req, agenttool.HypitDirect) {
		t.Fatal("leaked to ordinary assistant")
	}
	req.Recreation = &RecreationContext{Stage: "views"}
	if !cloudAgentToolAllowed(req, agenttool.HypitDirect) || cloudAgentToolAllowed(req, agenttool.GenerateMedia) {
		t.Fatal("expected only production preparation")
	}
	req.Recreation.Stage = "direct"
	if cloudAgentToolAllowed(req, agenttool.CanvasInspectImage) || !cloudAgentToolAllowed(req, agenttool.HypitDirect) {
		t.Fatal("direct must only bind the planned media")
	}
	for _, tt := range cloudAgentTools(req) {
		fn := tt["function"].(map[string]any)
		if fn["name"] == agenttool.CanvasInspectImage {
			t.Fatal("inspection advertised for final prompt")
		}
		if fn["name"] == agenttool.HypitDirect {
			props := fn["parameters"].(map[string]any)["properties"].(map[string]any)
			if actions := props["action"].(map[string]any)["enum"].([]string); len(actions) != 2 || actions[0] != "take" || actions[1] != "keep" {
				t.Fatal(actions)
			}
		}
	}
	req.Recreation.Stage = "edit"
	if !cloudAgentToolAllowed(req, agenttool.CanvasInspectImage) {
		t.Fatal("lost post-video comparison")
	}
	req.Recreation.Stage = "final"
	if !cloudAgentToolAllowed(req, agenttool.CanvasInspectImage) || cloudAgentToolAllowed(req, agenttool.HypitDirect) || cloudAgentToolAllowed(req, agenttool.GenerateMedia) {
		t.Fatal("final inspection must be observational")
	}
	req.Recreation.Stage = "edit"
	req.PermissionMode = "read_only"
	if cloudAgentToolAllowed(req, agenttool.HypitDirect) {
		t.Fatal("allowed read-only direction")
	}
}

func TestRecreationDirectionRequiresCurrentCameraAndConsistentReferences(t *testing.T) {
	start, end, t0 := int64(2000), int64(7700), int64(4500)
	visible := true
	r := &RecreationContext{Stage: "direct", Source: "source", Identity: "person", Look: "look", Views: []string{"side", "front"}}
	d := recreationDirection{Action: "take", Key: "turn", From: &start, Until: &end, RefFrom: &start, RefUntil: &end, Persons: []bool{true, true, true}, Frames: []int64{t0}, Images: []string{"look", "side"}, Target: &visible,
		Prompt: "@video1 跟随原动作和背景，白底图仅供外观，@image1 决定蓝色外套，@image2 对应转身。", Evidence: "转身时只看得见背部", Continuity: "行人从前景经过后，主角仍穿同一件蓝色外套。"}
	if err := d.validate(r); err != nil {
		t.Fatal(err)
	}
	for name, change := range map[string]func(*recreationDirection){
		"missing view token":                 func(x *recreationDirection) { x.Prompt = "@video1 参考动作 @image1 白底造型" },
		"lost classification":                func(x *recreationDirection) { x.Persons = x.Persons[:2] },
		"reference misses beginning":         func(x *recreationDirection) { x.RefFrom = &t0 },
		"look only":                          func(x *recreationDirection) { x.Images = []string{"look"} },
		"previous take without current view": func(x *recreationDirection) { x.Images = []string{"look", "other"} },
		"identity in place of view":          func(x *recreationDirection) { x.Images = []string{"look", "person"} },
		"order":                              func(x *recreationDirection) { x.Images = []string{"side", "look"} },
		"empty continuity":                   func(x *recreationDirection) { x.Continuity = " " },
		"shot after the cut":                 func(x *recreationDirection) { x.Frames = []int64{end} },
		"stale prompt":                       func(x *recreationDirection) { x.Prompt += " @image3" },
		"no source":                          func(x *recreationDirection) { x.Prompt = "@image1 和 @image2" },
		"hero leaks into insert":             func(x *recreationDirection) { x.Target = new(bool) },
	} {
		x := d
		change(&x)
		if x.validate(r) == nil {
			t.Errorf("accepted %s", name)
		}
	}
	visible = false
	d.Persons = []bool{true}
	d.Prompt = "@video1 配角反打，保持原样"
	d.Images = nil
	d.Continuity = ""
	if err := d.validate(r); err != nil {
		t.Fatal(err)
	}
	d.Action = "keep"
	if err := d.validate(r); err != nil {
		t.Fatal(err)
	}
	visible = true
	d.Images = []string{"look", "side"}
	d.Prompt = "@video1 @image1 @image2"
	d.Continuity = "保持外观"
	if d.validate(r) == nil {
		t.Fatal("an edit must not be bypassed by keeping the original")
	}
}
