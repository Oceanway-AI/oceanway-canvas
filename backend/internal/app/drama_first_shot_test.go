package app

import (
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioDramaFirstManualShotUsesOriginalCommandAndNoExecution(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "false")
	draft, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", dramaCommandDraftRequest("manual-draft"))
	if err != nil {
		t.Fatal(err)
	}
	project := draft.Project.ID
	episode := draft.Episodes[0].ID
	p, _ := s.repo.DramaProduction(project)
	ep, _ := s.repo.DramaEpisode(project, episode)
	req := DramaFirstShotCommandRequest{CommandID: "first-manual", ExpectedProductionRevision: &p.Revision, ExpectedEpisodeRevision: &ep.Revision, Scene: "室内", Action: "整理资料", Dialogue: "今天开始。", ImagePrompt: "桌面前的人物静帧"}
	result, err := s.CreateStudioDramaFirstShotCommand(t.Context(), session, "1", project, episode, req)
	if err != nil || !result.Saved || result.ObjectID == "" || result.EpisodeRevision != ep.Revision+1 || result.ProductionRevision != p.Revision+1 {
		t.Fatalf("manual first shot=%+v err=%v", result, err)
	}
	replay, err := s.CreateStudioDramaFirstShotCommand(t.Context(), session, "1", project, episode, req)
	if err != nil || !replay.Command.Replayed || replay.ObjectID != result.ObjectID {
		t.Fatal("lost response did not recover original shot")
	}
	shots, _ := s.repo.DramaShots(episode)
	segments, _ := s.repo.DramaSegments(episode)
	if len(shots) != 1 || len(segments) != 1 || shots[0].Dialogue != req.Dialogue || shots[0].ImagePrompt != req.ImagePrompt || shots[0].StillAdoptionID != "" || segments[0].VideoResourceID != "" {
		t.Fatal("manual first shot changed media or input")
	}
	changed := req
	changed.Action = "Changed"
	if _, err = s.CreateStudioDramaFirstShotCommand(t.Context(), session, "1", project, episode, changed); err == nil {
		t.Fatal("same command changed content")
	}
	changed.CommandID = "second-manual"
	changed.ExpectedEpisodeRevision = &result.EpisodeRevision
	changed.ExpectedProductionRevision = &result.ProductionRevision
	if _, err = s.CreateStudioDramaFirstShotCommand(t.Context(), session, "1", project, episode, changed); err == nil {
		t.Fatal("non-empty episode accepted another first shot")
	}
	if _, err = s.CreateStudioDramaFirstShotCommand(t.Context(), session, "2", project, episode, req); err == nil {
		t.Fatal("foreign actor created source shot")
	}
	replacement := dramaCommandDraftRequest("replace-manual-source")
	replacement.ExpectedRevision = &result.ProductionRevision
	if _, err = s.SaveStudioDramaDraftCommand(t.Context(), session, "1", project, replacement); err == nil {
		t.Fatal("draft replacement orphaned the manual shot")
	}
	if _, err = s.repo.DramaEpisode(project, episode); err != nil {
		t.Fatal("original episode lost")
	}
	var jobs, tasks int64
	db.Model(&model.DramaJob{}).Count(&jobs)
	db.Model(&model.Task{}).Count(&tasks)
	p, _ = s.repo.DramaProduction(project)
	if jobs != 0 || tasks != 0 || p.Status != model.DramaStatusDraft || provider.issues.Load() != 0 || provider.textPosts.Load() != 0 || provider.mediaPosts.Load() != 0 {
		t.Fatal("manual editor scheduled execution or changed draft status")
	}
}

func TestStudioDramaFreeDraftInsertsSecondShotWithoutVideoAuthority(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	t.Setenv("STUDIO_NATIVE_PAID_GENERATION", "false")
	t.Setenv("STUDIO_DRAMA_RUN_BUDGET_ENABLED", "false")
	draft, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", dramaCommandDraftRequest("two-shot-draft"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.repo.DramaProduction(draft.Project.ID)
	ep, _ := s.repo.DramaEpisode(p.ProjectID, draft.Episodes[0].ID)
	first, err := s.CreateStudioDramaFirstShotCommand(t.Context(), session, "1", p.ProjectID, ep.ID, DramaFirstShotCommandRequest{CommandID: "two-shot-first", ExpectedProductionRevision: &p.Revision, ExpectedEpisodeRevision: &ep.Revision, Scene: "室内", Action: "原动作", Dialogue: "原对白"})
	if err != nil {
		t.Fatal(err)
	}
	segment, _ := s.repo.DramaSegment(p.ProjectID, first.SegmentID)
	req := DramaInsertShotCommandRequest{CommandID: "two-shot-insert", InsertDramaShotRequest: InsertDramaShotRequest{Position: "after", ExpectedEpisodeRevision: &first.EpisodeRevision, ExpectedSegmentRevision: &segment.Revision, ExpectedSegmentID: segment.ID}}
	second, err := s.InsertStudioDramaShotCommand(t.Context(), session, "1", p.ProjectID, first.ObjectID, req)
	if err != nil || second.ObjectID == "" {
		t.Fatalf("free insertion=%+v err=%v", second, err)
	}
	replay, err := s.InsertStudioDramaShotCommand(t.Context(), session, "1", p.ProjectID, first.ObjectID, req)
	if err != nil || replay.ObjectID != second.ObjectID || !replay.Command.Replayed {
		t.Fatal("insertion did not replay same shot")
	}
	shots, _ := s.repo.DramaShots(ep.ID)
	p, _ = s.repo.DramaProduction(p.ProjectID)
	if len(shots) != 2 || shots[0].Dialogue != "原对白" || p.Status != model.DramaStatusDraft {
		t.Fatal("free insertion changed original draft")
	}
	for _, row := range []any{&model.Task{}, &model.DramaJob{}, &model.StudioExecution{}} {
		var count int64
		if err := db.Model(row).Count(&count).Error; err != nil || count != 0 {
			t.Fatalf("execution row created: %T %d %v", row, count, err)
		}
	}
	if provider.issues.Load() != 0 || provider.textPosts.Load() != 0 || provider.mediaPosts.Load() != 0 {
		t.Fatal("free insertion contacted execution provider")
	}
	if err := db.Model(p).Update("status", model.DramaStatusWaiting).Error; err != nil {
		t.Fatal(err)
	}
	ep, _ = s.repo.DramaEpisode(p.ProjectID, ep.ID)
	segment, _ = s.repo.DramaSegment(p.ProjectID, segment.ID)
	req.CommandID, req.ExpectedEpisodeRevision, req.ExpectedSegmentRevision = "non-draft-still-needs-contract", &ep.Revision, &segment.Revision
	if _, err := s.InsertStudioDramaShotCommand(t.Context(), session, "1", p.ProjectID, first.ObjectID, req); err == nil {
		t.Fatal("non-draft insertion skipped original video contract")
	}
}
