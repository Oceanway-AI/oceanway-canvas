package app

import (
	"errors"
	"sync"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestStudioDramaShotStructureReplayPreservesPromptAndOtherResult(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	req := DramaInsertShotCommandRequest{CommandID: "insert-shot", InsertDramaShotRequest: InsertDramaShotRequest{ExpectedEpisodeRevision: &episode.Revision, ExpectedSegmentRevision: &f.segment.Revision, ExpectedSegmentID: f.segment.ID, Position: "after"}}
	inserted, err := f.s.InsertStudioDramaShotCommand(t.Context(), f.session, "1", f.project, "candidate-shot", req)
	if err != nil || inserted.ObjectID == "" {
		t.Fatalf("insert=%+v %v", inserted, err)
	}
	replay, err := f.s.InsertStudioDramaShotCommand(t.Context(), f.session, "1", f.project, "candidate-shot", req)
	if err != nil || !replay.Command.Replayed || replay.ObjectID != inserted.ObjectID {
		t.Fatalf("insert replay=%+v %v", replay, err)
	}
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	p, _ := f.s.repo.DramaProduction(f.project)
	if segment.VideoPromptOverride != f.segment.VideoPromptOverride || segment.VideoResourceID != f.segment.VideoResourceID || p.Status != model.DramaStatusWaiting {
		t.Fatal("structure edit lost old result/prompt or resumed full run")
	}
	deleteReq := DramaDeleteShotCommandRequest{CommandID: "delete-shot", DramaDeleteEditRequest: DramaDeleteEditRequest{ExpectedEpisodeRevision: &inserted.EpisodeRevision, ExpectedSegmentRevision: &inserted.SegmentRevision, ExpectedSegmentID: f.segment.ID}}
	deleted, err := f.s.DeleteStudioDramaShotCommand(t.Context(), f.session, "1", f.project, inserted.ObjectID, deleteReq)
	if err != nil || !deleted.Deleted {
		t.Fatalf("delete=%+v %v", deleted, err)
	}
	if _, err := f.s.repo.DramaShot(f.project, inserted.ObjectID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("shot not deleted: %v", err)
	}
	replayedDelete, err := f.s.DeleteStudioDramaShotCommand(t.Context(), f.session, "1", f.project, inserted.ObjectID, deleteReq)
	if err != nil || !replayedDelete.Command.Replayed || replayedDelete.SegmentRevision != deleted.SegmentRevision {
		t.Fatalf("deleted shot replay=%+v %v", replayedDelete, err)
	}
	deleteReq.CommandID, deleteReq.ExpectedEpisodeRevision, deleteReq.ExpectedSegmentRevision = "delete-last-shot", &deleted.EpisodeRevision, &deleted.SegmentRevision
	_, err = f.s.DeleteStudioDramaShotCommand(t.Context(), f.session, "1", f.project, "candidate-shot", deleteReq)
	if err == nil || err.(*AppError).Details["admitted"] != false {
		t.Fatalf("last shot not durably rejected: %v", err)
	}
}

func TestStudioDramaLookDeleteReplaysAndRestoresParentReference(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	parent := model.DramaCast{ID: "parent", ProjectID: f.project, Kind: "character", Name: "甲", Revision: 2, ImageResourceID: "parent-image", Locked: true}
	look := model.DramaCast{ID: "look", ProjectID: f.project, Kind: "character", ParentID: parent.ID, Name: parent.Name, LookName: "外套", Revision: 3, ImageResourceID: "look-image"}
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{parent, look}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaShot{}).Where("id = ?", "candidate-shot").UpdateColumn("look_cast_ids_json", `["look"]`).Error; err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).UpdateColumn("reference_cast_ids_json", `["look"]`).Error; err != nil {
		t.Fatal(err)
	}
	req := DramaDeleteLookCommandRequest{CommandID: "look-delete", ParentRevision: &parent.Revision, RestyleSegments: true, DramaDeleteEditRequest: DramaDeleteEditRequest{ExpectedRevision: &look.Revision}}
	deleted, err := f.s.DeleteStudioDramaCastLookCommand(t.Context(), f.session, "1", f.project, look.ID, req)
	if err != nil || !deleted.Deleted || deleted.ParentRevision != parent.Revision+1 {
		t.Fatalf("look delete=%+v %v", deleted, err)
	}
	replay, err := f.s.DeleteStudioDramaCastLookCommand(t.Context(), f.session, "1", f.project, look.ID, req)
	if err != nil || !replay.Command.Replayed || replay.ParentRevision != deleted.ParentRevision {
		t.Fatalf("look replay=%+v %v", replay, err)
	}
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	base, _ := f.s.repo.DramaCast(f.project, parent.ID)
	if segment.ReferenceCastIDsJSON != `["parent"]` || segment.VideoResourceID != f.segment.VideoResourceID || base.ImageResourceID != parent.ImageResourceID || !base.Locked {
		t.Fatal("look deletion did not retain existing media and base reference")
	}
}

func TestStudioDramaStructureLateCASFailureIsDurablyRejected(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	episode, _ := f.s.repo.DramaEpisode(f.project, f.episode)
	req := DramaInsertShotCommandRequest{CommandID: "late-cas", InsertDramaShotRequest: InsertDramaShotRequest{ExpectedEpisodeRevision: &episode.Revision, ExpectedSegmentRevision: &f.segment.Revision, ExpectedSegmentID: f.segment.ID, Position: "after"}}
	callback := "dwp02:race_before_structure_apply"
	var once sync.Once
	if err := f.db.Callback().Create().Before("gorm:create").Register(callback, func(tx *gorm.DB) {
		if tx.Statement.Table == "drama_commands" {
			once.Do(func() {
				if err := f.db.Model(&model.DramaSegment{}).Where("id = ?", f.segment.ID).UpdateColumn("revision", gorm.Expr("revision + 1")).Error; err != nil {
					tx.AddError(err)
				}
			})
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.InsertStudioDramaShotCommand(t.Context(), f.session, "1", f.project, "candidate-shot", req)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	if err.(*AppError).Details["admitted"] != false {
		t.Fatalf("late CAS not settled: %v", err)
	}
	if err := f.db.Callback().Create().Remove(callback); err != nil {
		t.Fatal(err)
	}
	read, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", req.CommandID, f.project)
	if err != nil || read.State != model.DramaCommandRejected {
		t.Fatalf("late CAS receipt=%+v %v", read, err)
	}
	segment, _ := f.s.repo.DramaSegment(f.project, f.segment.ID)
	req.CommandID, req.ExpectedSegmentRevision = "corrected-cas", &segment.Revision
	if _, err := f.s.InsertStudioDramaShotCommand(t.Context(), f.session, "1", f.project, "candidate-shot", req); err != nil {
		t.Fatalf("new corrected intent failed: %v", err)
	}
}
