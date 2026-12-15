package app

import (
	"encoding/json"
	"reflect"
	"strings"
	"testing"

	"yingce/backend/internal/model"
	"yingce/backend/internal/production"
	"yingce/backend/internal/protocol"
)

func TestDramaReferenceAllocation(t *testing.T) {
	video := dramaVideoFixture()
	video.References.MaxImages = 5
	video.referenceContract = &protocol.VideoReferenceContract{DramaTailFrame: protocol.DramaTailFrameReference}
	casts := map[string]model.DramaCast{
		"crowd": {Name: "客人", Kind: "character", Role: "群众"},
		"lead":  {Name: "小林", Kind: "character", Role: "主角"},
		"look":  {Name: "小林", Kind: "character", ParentID: "lead", LookName: "大衣"},
		"guest": {Name: "老板", Kind: "character", Role: "配角"},
		"cup":   {Name: "茶杯", Kind: "prop"},
		"key":   {Name: "钥匙", Kind: "prop"},
		"room":  {Name: "咖啡馆", Kind: "scene"},
	}
	for id, cast := range casts {
		cast.ID, cast.ImageStatus, cast.ImageResourceID = id, model.DramaMediaReady, "img-"+id
		casts[id] = cast
	}
	prepare := dramaSegmentPreparation{
		videoProfile: func(DramaModelChoice) (dramaVideoProfile, error) {
			return dramaProfileFromCapability(&ModelCapabilityConfig{Video: &video}, "test")
		},
		resource: func(id string) (*model.Resource, error) {
			return &model.Resource{ID: id, Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png"}, nil
		},
		speakerIndex: dramaSpeakerIndex(casts),
	}
	settings := DramaSettings{VideoContinuity: DramaContinuityScene}.normalized()
	settings.AspectRatio = "9:16"
	shots := []model.DramaShot{{SegmentIndex: 0, Scene: "咖啡馆", SceneCastID: "room", DurationMs: 5000}, {SegmentIndex: 1, Scene: "咖啡馆", SceneCastID: "room", CastIDsJSON: encodeStringList([]string{"crowd", "lead", "guest"}), LookCastIDsJSON: encodeStringList([]string{"look"}), PropIDsJSON: encodeStringList([]string{"cup", "key"}), Speaker: "老板", Dialogue: "进来。", Action: "老板转动钥匙", DurationMs: 5000}}
	prev := &model.DramaSegment{}
	row := model.DramaSegment{SegmentIndex: 1}
	plan := func(t *testing.T, want ...string) DramaSegmentRequest {
		t.Helper()
		draft := buildDramaSegmentDrafts(settings, dramaBibleMeta{}, shots, casts, []model.DramaSegment{row})[1]
		request, images, _, err := prepare.prepare(settings, draft, row, prev, casts)
		if err != nil {
			t.Fatal(err)
		}
		var got []string
		for i, ref := range request.References {
			if ref.Label != draft.view.Request.References[i].Label {
				t.Fatalf("editor labels reordered: %+v", request.References)
			}
			if ref.Sent {
				got = append(got, ref.CastID)
			}
		}
		if !reflect.DeepEqual(got, want) || len(images) > video.References.MaxImages || len(request.References) != 6 {
			t.Fatalf("sent %v want %v, images %d", got, want, len(images))
		}
		return request
	}
	pending := plan(t, "look", "guest", "key", "room")
	agent := cloudAgentDramaVideoInput(DramaSegmentView{Request: pending})
	if !reflect.DeepEqual(agent["textOnlyReferences"], []string{"客人", "茶杯"}) || !reflect.DeepEqual(agent["referencePlan"], pending.referencePlan()) {
		t.Fatal(agent)
	}
	if plan := pending.referencePlan(); plan["attachedImageCount"] != 4 || plan["reservedImageCount"] != 1 || plan["textOnlyCount"] != 2 {
		t.Fatal(plan)
	}
	if !pending.FirstFramePending || pending.ReferenceCapacity != 4 {
		t.Fatalf("wrong reservation: %+v", pending)
	}
	draft := buildDramaSegmentDrafts(settings, dramaBibleMeta{}, shots, casts, nil)[1]
	writer := production.SegmentWriterPrompt(segmentPromptInputWithAvailableReferences(draft.input, pending), "", nil)
	if strings.Contains(writer, "参考图1") || strings.Contains(writer, "参考图4") || !strings.Contains(writer, "参考图6") || !strings.Contains(writer, "茶杯") {
		t.Fatal(writer)
	}
	prev.VideoStatus, prev.TailFrameResourceID = model.DramaMediaReady, "tail"
	ready := plan(t, "look", "guest", "key", "room")
	if !reflect.DeepEqual(pending.References, ready.References) {
		t.Fatal("tail readiness changed selection")
	}
	if plan := ready.referencePlan(); plan["attachedImageCount"] != 5 || plan["reservedImageCount"] != 0 || plan["textOnlyCount"] != 2 {
		t.Fatal(plan)
	}
	numbered := model.DramaSegment{VideoPromptOverride: "参考图2在参考图6里拿起参考图5。老板：进来。"}
	request, images, _, err := prepare.prepare(settings, draft, numbered, prev, casts)
	if err != nil {
		t.Fatal(err)
	}
	metadata := map[string]any{}
	text := request.submissionPrompt(numbered, metadata)
	raw, _ := json.Marshal(map[string]any{"referenceImages": images, "metadata": metadata})
	var input canvasGenerationInput
	if err := json.Unmarshal(raw, &input); err != nil {
		t.Fatal(err)
	}
	compiled, err := studioNativeDramaPrompt(text, input)
	if err != nil || !strings.Contains(compiled, "参考图2在参考图5里拿起参考图4。") || !strings.Contains(compiled, "参考图1作为本段的开场参考") {
		t.Fatalf("native attachment order: %v %s", err, compiled)
	}
	settings.ReferenceLimit = 3
	plan(t, "look", "guest", "room")
	row.VideoPromptOverride = "参考图4中的茶杯。老板：进来。"
	plan(t, "look", "guest", "cup")
	row.VideoPromptOverride = ""
	row.ReferenceCastIDsJSON = encodeStringList([]string{"cup", "crowd", "room", "look", "guest", "key"})
	plan(t, "cup", "crowd", "room", "look")
	row.ReferenceCastIDsJSON = ""
	settings.ReferenceLimit = 0
	video.References.MaxImages = 4
	plan(t, "look", "guest", "room")
	shots[1].Transition = production.TransitionBlack
	plan(t, "look", "guest", "key", "room")
	shots[1].Transition = production.TransitionCut
	settings.VideoContinuity = DramaContinuityParallel
	plan(t, "look", "guest", "key", "room")
	cup := casts["cup"]
	cup.ImageStatus = model.DramaMediaFailed
	casts["cup"] = cup
	row.VideoPromptOverride = "参考图4中的茶杯。老板：进来。"
	_, _, _, err = prepare.prepare(settings, draft, row, prev, casts)
	if err == nil || !strings.Contains(err.Error(), "参考图4") {
		t.Fatalf("cannot send an absent binding: %v", err)
	}
}

func TestDramaImagePlanModesAndWriter(t *testing.T) {
	video := dramaVideoFixture()
	video.References.MaxImages = 12
	capacity := 9
	video.referenceContract = &protocol.VideoReferenceContract{DramaTailFrame: protocol.DramaTailFrameReference, MaxImagesByOperation: map[string]*int{"reference_to_video": &capacity}}
	p := dramaVideoProfile{video: &video, Operations: video.Operations}
	settings := DramaSettings{VideoContinuity: DramaContinuityScene}.normalized()
	limits := p.scriptReferenceLimits(settings)
	if limits.Independent != 9 || limits.WithTail != 8 || limits.AcrossScenes || !limits.Continue {
		t.Fatal(limits)
	}
	guide := production.ScriptPrompt(production.ScriptContext{ReferenceLimits: limits})
	for _, part := range []string{"上限为 9 张", "尾帧预留 1 张", "最多再附 8 张素材图", "关键道具"} {
		if !strings.Contains(guide, part) {
			t.Fatal(part)
		}
	}
	settings.ReferenceLimit = 3
	if p.scriptReferenceLimits(settings).WithTail != 3 || p.imagePlan(settings, true, true, true).capacity != 8 {
		t.Fatal("custom selection and automatic cap cannot share the project limit")
	}
	video.referenceContract = nil
	if got := p.scriptReferenceLimits(settings); got.WithTail != 0 || got.TailMax != 1 {
		t.Fatal(got)
	}
	settings.VideoContinuity = DramaContinuityParallel
	if p.scriptReferenceLimits(settings).Continue {
		t.Fatal("parallel must not reserve")
	}
	labels := []string{"参考图1", "参考图10"}
	frozen := dramaRevisionPayload{PromptLabels: &labels}
	if frozen.referenceIssue("参考图10走向参考图1") != "" || !strings.Contains(frozen.referenceIssue("@图片 2"), "参考图2") || (dramaRevisionPayload{}).referenceIssue("参考图2") != "" {
		t.Fatal("validate exact IDs only for new drafts")
	}
}

func TestDramaImagePlanManualUpload(t *testing.T) {
	casts := map[string]model.DramaCast{"c": {ID: "c", Name: "角色", Kind: "character"}}
	shots := []model.DramaShot{{CastIDsJSON: encodeStringList([]string{"c"})}}
	manual := model.DramaSegment{ReferenceCastIDsJSON: shots[0].CastIDsJSON, ReferenceImagesJSON: `[{"resourceId":"img","name":"手绘","position":1}]`}
	draft := buildDramaSegmentDrafts(DramaSettings{}, dramaBibleMeta{}, shots, casts, []model.DramaSegment{manual})[0]
	if draft.view.Request.References[0].ResourceID != "img" || draft.input.References[0].Label != "参考图1" || draft.input.References[1].Name != "角色" {
		t.Fatal(draft.input.References)
	}
	manual.ReferenceCastIDsJSON = ""
	automatic := buildDramaSegmentDrafts(DramaSettings{}, dramaBibleMeta{}, shots, casts, []model.DramaSegment{manual})[0]
	prompt, err := remapDramaSegmentPromptReferences("参考图1配参考图2", draft.view.Request.References, automatic.view.Request.References, casts)
	if err != nil || prompt != "参考图2配参考图1" {
		t.Fatal(prompt, err)
	}
}

func TestDramaImagePlanManualRoundTrip(t *testing.T) {
	s, db, _, provider, _ := newDramaPreviewFixture(t)
	const project, episode, id = "preview-project", "preview-episode-0", "preview-segment-0"
	upload := model.Resource{ID: "upload", UserID: "1", Kind: "image", Status: model.ResourceStatusReady, MimeType: "image/png"}
	if err := db.Create(&upload).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Model(&model.DramaShot{}).Where("episode_id = ?", episode).Update("cast_ids_json", encodeStringList([]string{"preview-cast"})).Error; err != nil {
		t.Fatal(err)
	}
	prompt := "参考图1走向参考图2，保留手写内容"
	if err := db.Model(&model.DramaSegment{}).Where("id = ?", id).Updates(map[string]any{
		"video_prompt_override": prompt, "reference_images_json": `[{"resourceId":"upload","name":"手稿"}]`,
	}).Error; err != nil {
		t.Fatal(err)
	}
	revision := int64(7)
	ids := []string{"preview-cast"}
	images := []model.DramaReferenceImage{{ResourceID: "upload", Name: "手稿", Position: 1}}
	change := UpdateDramaSegmentRequest{ReferenceCastIDs: &ids, ReferenceImages: &images, ExpectedSegmentID: id, ExpectedRevision: &revision}
	save := func(req UpdateDramaSegmentRequest) error { return s.UpdateDramaSegment("1", project, episode, 0, req) }
	if err := save(change); err != nil {
		t.Fatal(err)
	}
	updated, err := s.repo.DramaSegment(project, id)
	if err != nil || updated.Revision <= revision || updated.VideoPromptOverride != "参考图2走向参考图1，保留手写内容" || !strings.Contains(updated.ReferenceImagesJSON, `"position":1`) {
		t.Fatalf("save: %+v %v", updated, err)
	}
	if err := save(change); err == nil {
		t.Fatal("expected revision conflict")
	}
	if err := save(UpdateDramaSegmentRequest{AutoReferences: true, ExpectedSegmentID: id, ExpectedRevision: &updated.Revision}); err != nil {
		t.Fatal(err)
	}
	reset, err := s.repo.DramaSegment(project, id)
	if err != nil || reset.VideoPromptOverride != prompt || reset.ReferenceCastIDsJSON != "" || !strings.Contains(reset.ReferenceImagesJSON, "upload") || strings.Contains(reset.ReferenceImagesJSON, "position") {
		t.Fatalf("auto: %+v %v", reset, err)
	}
	if provider.otherWrites.Load() != 0 || provider.quotes.Load() != 0 {
		t.Fatal("editing must not dispatch or quote")
	}
	for _, entity := range []any{&model.DramaJob{}, &model.Task{}} {
		var count int64
		if err := db.Model(entity).Where("project_id = ?", project).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("unexpected tasks for %T: %d %v", entity, count, err)
		}
	}
}

func TestDramaImagePlanRejectsUnboundWriterNumber(t *testing.T) {
	s, _, _, provider, _ := newDramaPreviewFixture(t)
	const project = "preview-project"
	run := dramaRun{s: s, project: &model.Project{ID: project}}
	labels := []string{"参考图2"}
	payload, _ := json.Marshal(dramaRevisionPayload{Revision: 7, PromptLabels: &labels})
	job := &model.DramaJob{ProjectID: project, EpisodeID: "preview-episode-0", ShotID: "preview-segment-0", PayloadJSON: string(payload)}
	prompt := "参考图1走向房门。" + strings.Repeat("房间里没有声音。", 8)
	result, _ := json.Marshal(map[string]string{"text": prompt})
	if err := run.applySegmentPrompt(job, &model.Task{ResultJSON: string(result)}); err != nil {
		t.Fatal(err)
	}
	row, err := s.repo.DramaSegment(project, job.ShotID)
	if err != nil || row.PromptStatus != model.DramaPromptConflict || row.VideoPrompt != prompt || !strings.Contains(row.PromptError, "参考图1") || provider.otherWrites.Load() != 0 {
		t.Fatalf("should keep the draft for review: %+v %v", row, err)
	}
}
