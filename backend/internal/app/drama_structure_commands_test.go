package app

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platform"
	"yingce/backend/internal/testdb"
)

func structureCommandFixture(t *testing.T, status string) promptCandidateFixture {
	t.Helper()
	f := newPromptCandidateFixture(t, status)
	testdb.UseRedis(t)
	coordinator, err := platform.NewCoordinator()
	if err != nil {
		t.Fatal(err)
	}
	f.s.coordinator = coordinator
	if err := f.db.Model(&model.DramaProduction{}).Where("project_id = ?", f.project).UpdateColumn("plan_done", true).Error; err != nil {
		t.Fatal(err)
	}
	return f
}

func TestStudioDramaEpisodeStructureCommandsKeepOriginalIDsAfterDeletion(t *testing.T) {
	f := structureCommandFixture(t, model.DramaStatusCompleted)
	p, _ := f.s.repo.DramaProduction(f.project)
	anchor, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	req := DramaAddEpisodeCommandRequest{CommandID: "add-episode", AddDramaEpisodeRequest: AddDramaEpisodeRequest{Text: "甲停下脚步，望向窗外。", Title: "新的一集", SourceFormat: "script", ExpectedProductionRevision: &p.Revision, AnchorEpisodeID: anchor.ID, AnchorEpisodeRevision: &anchor.Revision, Position: "before"}}
	added, err := f.s.AddStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil || len(added.EpisodeIDs) != 1 || len(added.ChapterIDs) != 1 {
		t.Fatalf("add=%+v %v", added, err)
	}
	replay, err := f.s.AddStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil || !replay.Command.Replayed || replay.ObjectID != added.ObjectID {
		t.Fatalf("replay=%+v %v", replay, err)
	}
	p, _ = f.s.repo.DramaProduction(f.project)
	created, _ := f.s.repo.DramaEpisode(f.project, added.ObjectID)
	original, _ := f.s.repo.DramaEpisode(f.project, anchor.ID)
	if created.Number != 1 || original.Number != 2 || p.Status != model.DramaStatusWaiting || p.PauseReason != dramaLocalEditPauseReason {
		t.Fatalf("directory/local status mismatch: %+v %+v %+v", created, original, p)
	}
	deleteReq := DramaDeleteEpisodeCommandRequest{CommandID: "delete-episode", DramaDeleteEditRequest: DramaDeleteEditRequest{ExpectedProductionRevision: &p.Revision, ExpectedRevision: &created.Revision}}
	deleted, err := f.s.DeleteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, created.ID, deleteReq)
	if err != nil || !deleted.Deleted || deleted.ObjectID != created.ID {
		t.Fatalf("delete=%+v %v", deleted, err)
	}
	if _, err := f.s.repo.DramaEpisode(f.project, created.ID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("episode not deleted: %v", err)
	}
	replayedDelete, err := f.s.DeleteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, created.ID, deleteReq)
	if err != nil || !replayedDelete.Command.Replayed || replayedDelete.ProductionRevision != deleted.ProductionRevision {
		t.Fatalf("deleted object cannot replay: %+v %v", replayedDelete, err)
	}
	chapter, _ := f.s.repo.ProjectUnit(f.project, added.ChapterIDs[0])
	originalSegment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if chapter.Status != model.ProjectUnitStatusReserved || chapter.SourceText != req.Text || originalSegment.VideoResourceID != f.segment.VideoResourceID {
		t.Fatal("deletion lost source or another episode's result")
	}
	var jobs int64
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
	if jobs != 0 || f.provider.textPosts.Load() != 0 || f.provider.issues.Load() != 0 {
		t.Fatal("structure edit dispatched generation or new budget")
	}
}

func TestStudioDramaEpisodeDeleteRequiresConfirmationAndKeepsResources(t *testing.T) {
	f := structureCommandFixture(t, model.DramaStatusWaiting)
	resource := model.Resource{ID: f.segment.VideoResourceID, UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4"}
	for _, row := range []any{&resource} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	p, _ := f.s.repo.DramaProduction(f.project)
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	req := DramaDeleteEpisodeCommandRequest{CommandID: "delete-unconfirmed", DramaDeleteEditRequest: DramaDeleteEditRequest{ExpectedProductionRevision: &p.Revision, ExpectedRevision: &episode.Revision}}
	_, err := f.s.DeleteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, episode.ID, req)
	assertDramaCommandReason(t, err, ReasonDramaEpisodeConfirmRequired)
	want := model.DramaEpisodeDefaultTitle(episode.Number)
	if err.(*AppError).Details["confirmText"] != want || err.(*AppError).Details["admitted"] != false {
		t.Fatalf("confirmation metadata lost: %+v", err.(*AppError).Details)
	}
	req.CommandID, req.Confirm = "delete-confirmed", want
	deleted, err := f.s.DeleteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, episode.ID, req)
	if err != nil || !deleted.Deleted {
		t.Fatalf("confirmed delete=%+v %v", deleted, err)
	}
	if _, err := f.s.repo.ResourceForUser("1", resource.ID); err != nil {
		t.Fatalf("delete removed resource: %v", err)
	}
}

func TestStudioDramaProduceChaptersCommandReplaysOriginalGroupedEpisodes(t *testing.T) {
	f := structureCommandFixture(t, model.DramaStatusCompleted)
	chapters := []model.ProjectUnit{
		{ID: "reserved-2", ProjectID: f.project, Kind: model.ProjectUnitKindChapter, Title: "二", SourceText: "甲走过街道。", WordCount: 6, Position: 1, Status: model.ProjectUnitStatusReserved, Revision: 2},
		{ID: "reserved-3", ProjectID: f.project, Kind: model.ProjectUnitKindChapter, Title: "三", SourceText: "乙在窗边等候。", WordCount: 7, Position: 2, Status: model.ProjectUnitStatusReserved, Revision: 3},
	}
	if err := f.db.Create(&chapters).Error; err != nil {
		t.Fatal(err)
	}
	p, _ := f.s.repo.DramaProduction(f.project)
	req := DramaProduceChaptersCommandRequest{CommandID: "produce-reserved", ProduceDramaChaptersRequest: ProduceDramaChaptersRequest{ExpectedProductionRevision: &p.Revision, ChapterIDs: []string{chapters[0].ID, chapters[1].ID}, ChaptersPerEpisode: 1, ExpectedChapters: []DramaChapterVersion{{ID: chapters[0].ID, Revision: chapters[0].Revision}, {ID: chapters[1].ID, Revision: chapters[1].Revision}}}}
	created, err := f.s.ProduceStudioDramaChaptersCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil || len(created.EpisodeIDs) != 2 {
		t.Fatalf("produce=%+v %v", created, err)
	}
	replayed, err := f.s.ProduceStudioDramaChaptersCommand(t.Context(), f.session, "1", f.project, req)
	if err != nil || !replayed.Command.Replayed || replayed.EpisodeIDs[0] != created.EpisodeIDs[0] || replayed.EpisodeIDs[1] != created.EpisodeIDs[1] {
		t.Fatalf("produce replay=%+v %v", replayed, err)
	}
	for _, chapter := range chapters {
		current, err := f.s.repo.ProjectUnit(f.project, chapter.ID)
		if err != nil || current.Status != model.ProjectUnitStatusReady || current.Revision != chapter.Revision+1 || current.SourceText != chapter.SourceText {
			t.Fatalf("chapter mutation repeated: %+v %v", current, err)
		}
	}
	p, _ = f.s.repo.DramaProduction(f.project)
	if p.Status != model.DramaStatusWaiting {
		t.Fatal("produce chapters resumed full production")
	}
}

func TestStudioDramaEpisodeDeleteRollbackReplaysSameCommand(t *testing.T) {
	f := structureCommandFixture(t, model.DramaStatusWaiting)
	p, _ := f.s.repo.DramaProduction(f.project)
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	req := DramaDeleteEpisodeCommandRequest{CommandID: "delete-rollback", Confirm: model.DramaEpisodeDefaultTitle(episode.Number), DramaDeleteEditRequest: DramaDeleteEditRequest{ExpectedProductionRevision: &p.Revision, ExpectedRevision: &episode.Revision}}
	callback := "dwp02:fail_episode_delete"
	if err := f.db.Callback().Delete().Before("gorm:delete").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "drama_episodes" {
			tx.AddError(errors.New("fixture rejects episode deletion"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.DeleteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, episode.ID, req); err == nil {
		t.Fatal("expected deletion failure")
	}
	if err := f.db.Callback().Delete().Remove(callback); err != nil {
		t.Fatal(err)
	}
	segment, err := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if err != nil || segment.VideoResourceID != f.segment.VideoResourceID {
		t.Fatal("rollback lost segment result")
	}
	deleted, err := f.s.DeleteStudioDramaEpisodeCommand(t.Context(), f.session, "1", f.project, episode.ID, req)
	if err != nil || !deleted.Deleted {
		t.Fatalf("same command cannot recover deletion: %+v %v", deleted, err)
	}
}
