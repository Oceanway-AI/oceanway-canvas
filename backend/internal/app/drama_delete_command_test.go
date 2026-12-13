package app

import (
	"errors"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestStudioDramaDeleteCommandRecoversAfterProjectIsGone(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	created, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", dramaCommandDraftRequest("delete-fixture"))
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.repo.DramaProduction(created.Project.ID)
	if err != nil {
		t.Fatal(err)
	}
	resource := model.Resource{ID: "kept-result", UserID: "1", Kind: "video", Status: model.ResourceStatusReady, MimeType: "video/mp4"}
	if err := db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	req := DeleteDramaCommandRequest{CommandID: "delete-original", ExpectedProductionRevision: &p.Revision}
	first, err := s.DeleteStudioDramaCommand(t.Context(), session, "1", p.ProjectID, req)
	if err != nil || first.State != model.DramaCommandApplied || first.Replayed {
		t.Fatalf("delete=%+v %v", first, err)
	}
	if _, err := s.repo.DramaProduction(p.ProjectID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("production still exists: %v", err)
	}
	if _, err := s.repo.ProjectForUser("1", p.ProjectID); !errors.Is(err, gorm.ErrRecordNotFound) {
		t.Fatalf("project still exists: %v", err)
	}
	replay, err := s.DeleteStudioDramaCommand(t.Context(), session, "1", p.ProjectID, req)
	if err != nil || !replay.Replayed || string(replay.Result) != string(first.Result) {
		t.Fatalf("deleted object replay=%+v %v", replay, err)
	}
	read, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, p.ProjectID)
	if err != nil || read.State != model.DramaCommandApplied {
		t.Fatalf("deleted command lookup=%+v %v", read, err)
	}
	if _, err := s.repo.ResourceForUser("1", resource.ID); err != nil {
		t.Fatalf("independent resource lost: %v", err)
	}
	if _, err := s.GetStudioDramaCommand(t.Context(), session, "2", req.CommandID, p.ProjectID); err == nil {
		t.Fatal("other actor read deletion receipt")
	}
	if provider.issues.Load() != 0 || provider.mediaPosts.Load() != 0 || provider.textPosts.Load() != 0 {
		t.Fatal("deletion generated work")
	}
}

func TestStudioDramaDeleteCommandProtectsRunningAndUnknownChildren(t *testing.T) {
	for _, kind := range []string{"job", "child"} {
		t.Run(kind, func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
			p, _ := f.s.repo.DramaProduction(f.project)
			if kind == "job" {
				if err := f.db.Create(&model.DramaJob{ID: "in-flight", ProjectID: f.project, Kind: model.DramaJobSegmentVideo, Status: model.DramaJobRunning}).Error; err != nil {
					t.Fatal(err)
				}
			} else {
				if err := f.db.Create(&model.StudioExecution{TaskID: "unknown-child", UserID: "1", CommandID: "unknown-child", State: "authorizing", DramaProjectID: f.project}).Error; err != nil {
					t.Fatal(err)
				}
			}
			req := DeleteDramaCommandRequest{CommandID: "delete-blocked", ExpectedProductionRevision: &p.Revision}
			_, err := f.s.DeleteStudioDramaCommand(t.Context(), f.session, "1", f.project, req)
			if err == nil {
				t.Fatal("deleted with in-flight work")
			}
			read, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", req.CommandID, f.project)
			if err != nil || read.State != model.DramaCommandRejected {
				t.Fatalf("missing durable rejection: %+v %v", read, err)
			}
			if _, err := f.s.repo.DramaProduction(f.project); err != nil {
				t.Fatal("lost production after refusal")
			}
		})
	}
}

func TestStudioDramaDeleteCommandStaleRevisionCanBeCorrected(t *testing.T) {
	s, _, session, _ := newDramaCommandTestService(t)
	created, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", dramaCommandDraftRequest("delete-conflict"))
	if err != nil {
		t.Fatal(err)
	}
	p, _ := s.repo.DramaProduction(created.Project.ID)
	old := p.Revision + 1
	req := DeleteDramaCommandRequest{CommandID: "wrong-delete", ExpectedProductionRevision: &old}
	_, err = s.DeleteStudioDramaCommand(t.Context(), session, "1", p.ProjectID, req)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	read, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, p.ProjectID)
	if err != nil || read.State != model.DramaCommandRejected {
		t.Fatalf("rejection=%+v %v", read, err)
	}
	req.CommandID, req.ExpectedProductionRevision = "corrected-delete", &p.Revision
	if _, err := s.DeleteStudioDramaCommand(t.Context(), session, "1", p.ProjectID, req); err != nil {
		t.Fatal(err)
	}
}
