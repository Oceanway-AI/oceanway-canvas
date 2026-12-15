package app

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
)

func TestDramaTakeNativeVideoSnapshot(t *testing.T) {
	input := map[string]any{
		"config": map[string]any{"channelId": StudioPlatformChannelID},
		"referenceImages": []providerMedia{
			{ID: "first-frame", StorageKey: "resource:z-tail", Role: "reference_image"},
			{ID: "cast:look", StorageKey: "resource:b-look", Name: "private-name", URL: "private-url"},
			{ID: "private-node", StorageKey: "resource:b-look"},
		},
		"referenceAudios": []providerMedia{{StorageKey: "resource:a-audio"}},
		"metadata": map[string]any{"source": "drama_production", dramaReferenceBindingsKey: []dramaReferenceBinding{
			{MediaID: "cast:look", Label: "参考图4"}, {MediaID: "first-frame", Label: dramaTailReferenceLabel},
		}},
	}
	raw, err := studioPublicTaskInput("video", CreateTaskRequest{Input: input})
	if err != nil || strings.Contains(raw, "private") || !strings.Contains(raw, `"referenceResourceIds":["a-audio","b-look","z-tail"]`) {
		t.Fatalf("public data leaked or lost the protection index: %v", err)
	}
	images := dramaTakeImages(raw)
	if images == nil || len(*images) != 3 || (*images)[0] != (DramaTakeImage{ResourceID: "z-tail", Tail: true, Label: "开场参考"}) ||
		(*images)[1] != (DramaTakeImage{ResourceID: "b-look", CastID: "look", Label: "参考图4"}) || (*images)[2].ResourceID != "b-look" {
		t.Fatalf("lost order, binding, duplicate or opening frame: %v", images)
	}
	input["metadata"] = map[string]any{"videoStartFrameNodeId": "same", "videoEndFrameNodeId": "same"}
	input["referenceImages"] = []providerMedia{{ID: "same", StorageKey: "resource:frame"}}
	raw, err = studioPublicTaskInput("video", CreateTaskRequest{Input: input})
	if pair := dramaTakeImages(raw); err != nil || pair == nil || len(*pair) != 2 || (*pair)[0].Label != "首帧" || (*pair)[1].Label != "尾帧" {
		t.Fatal("native frame role resolution must precede the snapshot")
	}
	delete(input, "metadata")
	delete(input, "referenceImages")
	raw, err = studioPublicTaskInput("video", CreateTaskRequest{Input: input})
	if got := dramaTakeImages(raw); err != nil || got == nil || len(*got) != 0 {
		t.Fatal("explicit zero image input not retained")
	}
}

func TestDramaTakeNativeLegacyVideoHistory(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	for _, id := range []string{"alpha", "zulu", "audio", "foreign"} {
		user, kind := "1", "image"
		if id == "audio" {
			kind = "audio"
		}
		if id == "foreign" {
			user = "2"
		}
		mime := map[string]string{"audio": "audio/wav", "image": "image/png"}[kind]
		err := f.s.repo.CreateStudioMaterialResource(
			model.StudioMaterialReference{ResourceID: id, UserID: user, AssetID: "pin-" + id, VersionID: "v1", BindingID: "binding-" + id},
			model.Resource{ID: id, UserID: user, Provider: "platform", Kind: kind, MimeType: mime, Status: model.ResourceStatusReady})
		if err != nil {
			t.Fatal(err)
		}
	}
	task := model.Task{ID: "old-video-task", ProjectID: f.project, UserID: "1", Type: "canvas_video", PlatformGenerationRequest: "studio-old-video-task", Provider: "platform", Model: "native-video", Status: model.TaskStatusSucceeded, InputJSON: `{"mode":"video","metadata":{"source":"drama_production"},"referenceResourceIds":["alpha","audio","zulu"]}`}
	cmd := platformclient.MediaCommand{RequestID: task.PlatformGenerationRequest, ProductTaskID: f.project, Model: task.Model, NativeRequest: json.RawMessage(`{"content":[{"type":"text","text":"private-text"},{"type":"image_url","role":"reference_image","image_url":{"url":"material://pin-zulu/v1"}},{"type":"audio_url","audio_url":{"url":"material://pin-audio/v1"}},{"type":"image_url","role":"reference_image","image_url":{"url":"material://pin-alpha/v1"}}]}`)}
	frozen, err := f.s.encryptStudioValue(cmd)
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{&task, &model.DramaTake{ID: "v1", ProjectID: f.project, OwnerID: f.segment.ID, Kind: "video", ResourceID: f.segment.VideoResourceID, TaskID: task.ID, Version: 1}, &model.StudioExecution{UserID: task.UserID, TaskID: task.ID, CommandID: cmd.RequestID, State: "generation_v1", EnvelopeEncrypted: frozen}} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	read := func() *[]DramaTakeImage {
		history, err := f.s.DramaTakes("1", f.project, f.segment.ID, "video")
		if err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(history)
		if strings.Contains(string(raw), "material://") || strings.Contains(string(raw), "private-text") {
			t.Fatal("native data exposed")
		}
		return history["takes"].([]DramaTakeView)[0].ReferenceImages
	}
	if images := read(); images == nil || len(*images) != 2 || (*images)[0].ResourceID != "zulu" || (*images)[1].ResourceID != "alpha" || (*images)[0].Label != "参考图1" {
		t.Fatalf("missing native input order: %v", images)
	}
	if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", task.ID).Update("envelope_encrypted", "invalid").Error; err != nil {
		t.Fatal(err)
	}
	if images := read(); images == nil || len(*images) != 2 || (*images)[0].Label != "参考图" {
		t.Fatal("unordered known images must not invent numbers")
	}
	if err := f.db.Model(&task).Update("input_json", `{"mode":"video","referenceResourceIds":["alpha","foreign"]}`).Error; err != nil {
		t.Fatal(err)
	}
	if read() != nil {
		t.Fatal("partial or foreign image set displayed")
	}
}

func TestDramaSegmentLookEditKeepsOriginalVideoInputs(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	casts := []model.DramaCast{{ID: "hero", ProjectID: f.project, Kind: "character", Name: "甲", ImageResourceID: "new-base-image"}, {ID: "look", ProjectID: f.project, ParentID: "hero", Kind: "character", Name: "甲", LookName: "晚装", ImageResourceID: "new-look-image"}}
	if err := f.s.repo.CreateDramaCasts(casts); err != nil {
		t.Fatal(err)
	}
	const manual = "参考图1穿过街道。"
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).Updates(map[string]any{"reference_cast_ids_json": `["hero"]`, "video_prompt_override": manual}).Error; err != nil {
		t.Fatal(err)
	}
	task := model.Task{ID: "history-task", UserID: "1", ProjectID: f.project, Model: "fixture-video", Type: "canvas_video", Status: model.TaskStatusSucceeded, InputJSON: `{"referenceImages":[{"id":"cast:hero","storageKey":"resource:original-image"}]}`}
	take := model.DramaTake{ID: "history-take", ProjectID: f.project, OwnerID: f.segment.ID, Kind: "video", ResourceID: f.segment.VideoResourceID, TaskID: task.ID, Version: 1}
	if err := f.db.Create(&task).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&take).Error; err != nil {
		t.Fatal(err)
	}
	ids := []string{"look"}
	fields := UpdateDramaSegmentRequest{ReferenceCastIDs: &ids, ExpectedRevision: &f.segment.Revision, ExpectedSegmentID: f.segment.ID}
	if _, err := f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, DramaSegmentEditCommandRequest{UpdateDramaSegmentRequest: fields, CommandID: "use-look"}); err != nil {
		t.Fatal(err)
	}
	seg, err := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if err != nil || seg.VideoPromptOverride != manual || seg.ReferenceCastIDsJSON != `["look"]` || seg.VideoResourceID != take.ResourceID {
		t.Fatalf("segment edit lost content: %v", err)
	}
	history, err := f.s.DramaTakes("1", f.project, f.segment.ID, "video")
	if err != nil {
		t.Fatal(err)
	}
	views := history["takes"].([]DramaTakeView)
	if len(views) != 1 || views[0].ReferenceImages == nil || len(*views[0].ReferenceImages) != 1 || (*views[0].ReferenceImages)[0].ResourceID != "original-image" || (*views[0].ReferenceImages)[0].CastID != "hero" {
		t.Fatal("take no longer identifies its actual image")
	}
	var tasks, jobs int64
	if err := f.db.Model(&model.Task{}).Count(&tasks).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaJob{}).Count(&jobs).Error; err != nil {
		t.Fatal(err)
	}
	if tasks != 1 || jobs != 0 {
		t.Fatalf("unexpected work: tasks=%d jobs=%d", tasks, jobs)
	}
}

func TestDramaTakeReferenceImagesAreFixedToTask(t *testing.T) {
	original := dramaTakeImages(`{"referenceImages":[{"id":"first-frame","storageKey":"resource:tail-a"},{"id":"cast:look-a","storageKey":"resource:old-image","url":"private"}],"metadata":{"dramaReferenceBindings":[{"label":"参考图1","mediaId":"cast:look-a"}]}}`)
	if original == nil || len(*original) != 2 || !(*original)[0].Tail || (*original)[1] != (DramaTakeImage{CastID: "look-a", ResourceID: "old-image", Label: "参考图1"}) {
		t.Fatalf("unexpected snapshot %#v", original)
	}
	zero := dramaTakeImages(`{"referenceImages":[]}`)
	if zero == nil || len(*zero) != 0 {
		t.Fatal("explicitly empty input lost")
	}
	for _, raw := range []string{"{}", `{"referenceImages":null}`, `{"referenceImages":[{"url":"https://example.invalid/image"}]}`, `{"referenceImages":[{"storageKey":"resource:x","resourceId":"y"}]}`} {
		if dramaTakeImages(raw) != nil {
			t.Fatal("incomplete input presented as known")
		}
	}
}
