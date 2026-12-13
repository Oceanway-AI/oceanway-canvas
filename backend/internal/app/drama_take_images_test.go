package app

import (
	"testing"
	"yingce/backend/internal/model"
)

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
