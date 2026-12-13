package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestStudioDramaAdoptionPreviewUsesExactSceneTailScopeReadOnly(t *testing.T) {
	f := newAdoptionCascadeFixture(t)
	p, _ := f.s.repo.DramaProduction("preview-project")
	settings := parseDramaSettings(p.SettingsJSON)
	settings.VideoContinuity = DramaContinuityScene
	if err := f.db.Model(&model.DramaProduction{}).Where("project_id = ?", p.ProjectID).UpdateColumn("settings_json", encodeDramaSettings(settings)).Error; err != nil {
		t.Fatal(err)
	}
	for id, scene := range map[string]string{"preview-shot-0": "房间", "cascade-shot-1": "房间", "cascade-shot-2": "街道"} {
		if err := f.db.Model(&model.DramaShot{}).Where("id = ?", id).UpdateColumn("scene", scene).Error; err != nil {
			t.Fatal(err)
		}
	}
	req := adoptionCommandPreviewRequest("preview-episode-0", 0, f.req)
	preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", p.ProjectID, req)
	if err != nil || !preview.Allowed || preview.Pricing.State != "partial" || preview.Pricing.QuotedPoints != nil || preview.CanAdmitAllAtOnce {
		t.Fatalf("cascade preview=%+v %v", preview, err)
	}
	affected, ok := preview.Effects["affectedSegments"].([]DramaActionSegmentVersion)
	if !ok || len(affected) != 1 || affected[0].ID != "cascade-1" || preview.Effects["cascadeThrough"] != 1 {
		t.Fatalf("wrong scene cascade=%+v", preview.Effects)
	}
	var commands, takes, jobs int64
	f.db.Model(&model.DramaCommand{}).Count(&commands)
	f.db.Model(&model.DramaTake{}).Count(&takes)
	f.db.Model(&model.DramaJob{}).Count(&jobs)
	if commands != 0 || takes != 0 || jobs != 0 || f.provider.quotes.Load() != 0 || f.provider.otherWrites.Load() != 0 {
		t.Fatal("preview mutated/dispatched or invented a full tail quote")
	}
	f.req.PreviewID, f.req.ExpectedSegments = preview.PreviewID, affected
	outsideBefore, _ := f.s.repo.DramaSegment(p.ProjectID, "cascade-2")
	accepted, err := f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", p.ProjectID, "preview-episode-0", 0, f.req)
	if err != nil || accepted.Requeued != 1 || len(accepted.AffectedSegments) != 1 {
		t.Fatalf("scene cascade=%+v %v", accepted, err)
	}
	outside, _ := f.s.repo.DramaSegment(p.ProjectID, "cascade-2")
	if outside.VideoStatus != model.DramaMediaReady || outside.Revision != outsideBefore.Revision || outside.VideoResourceID != "old-2" {
		t.Fatalf("crossed scene boundary: %+v", outside)
	}
}

func TestStudioDramaAdoptionPreviewNonGenerationIsZeroAndRejectsChangedSource(t *testing.T) {
	f := newAdoptionCascadeFixture(t)
	f.req.Cascade = false
	req := adoptionCommandPreviewRequest("preview-episode-0", 0, f.req)
	preview, err := f.s.PreviewStudioDramaAction(t.Context(), f.session, "1", "preview-project", req)
	if err != nil || !preview.Allowed || preview.Pricing.State != "available" || preview.Pricing.QuotedPoints == nil || *preview.Pricing.QuotedPoints != "0" || preview.Pricing.IncludesText {
		t.Fatalf("adopt-only preview=%+v %v", preview, err)
	}
	f.req.PreviewID, f.req.ExpectedSegments = preview.PreviewID, nil
	if err := f.db.Model(&model.Resource{}).Where("id = ?", f.req.ResourceID).UpdateColumn("duration_ms", 8000).Error; err != nil {
		t.Fatal(err)
	}
	_, err = f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", "preview-project", "preview-episode-0", 0, f.req)
	assertDramaCommandReason(t, err, "drama_preview_stale")
	var takes, jobs int64
	f.db.Model(&model.DramaTake{}).Count(&takes)
	f.db.Model(&model.DramaJob{}).Count(&jobs)
	if takes != 0 || jobs != 0 {
		t.Fatal("stale source adopted or dispatched")
	}
}

func TestStudioDramaAdoptionCascadeRequiresPreviewButReplayOutlivesIt(t *testing.T) {
	f := newAdoptionCascadeFixture(t)
	valid := f.req
	f.req.PreviewID = ""
	_, err := f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", "preview-project", "preview-episode-0", 0, f.req)
	assertDramaCommandReason(t, err, "drama_preview_stale")
	valid.CommandID = "confirmed-cascade"
	accepted, err := f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", "preview-project", "preview-episode-0", 0, valid)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.StudioExecution{}).Where("task_id = ?", "preview-project").UpdateColumn("state", "completed").Error; err != nil {
		t.Fatal(err)
	}
	replay, err := f.s.AdoptStudioDramaSegmentVideoCommand(t.Context(), f.session, "1", "preview-project", "preview-episode-0", 0, valid)
	if err != nil || !replay.Command.Replayed || len(replay.JobIDs) != len(accepted.JobIDs) || replay.JobIDs[0] != accepted.JobIDs[0] {
		t.Fatalf("replay re-admitted: %+v %v", replay, err)
	}
}
