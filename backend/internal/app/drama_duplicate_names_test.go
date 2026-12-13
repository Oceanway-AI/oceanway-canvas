package app

import (
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"testing"
	"yingce/backend/internal/model"
)

func TestStudioDramaDuplicateNamesCreateSaveRenameAndStartByID(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	firstReq := dramaCommandDraftRequest("first-name-command")
	first, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", firstReq)
	if err != nil {
		t.Fatal(err)
	}
	secondReq := firstReq
	secondReq.CommandID = "second-name-command"
	second, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", secondReq)
	if err != nil {
		t.Fatal(err)
	}
	if first.Project.ID == second.Project.ID || first.Project.Name != second.Project.Name {
		t.Fatal("same name did not retain two IDs")
	}
	replay, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", secondReq)
	if err != nil || !replay.Command.Replayed || replay.Project.ID != second.Project.ID {
		t.Fatal("same command duplicated draft")
	}
	thirdReq := firstReq
	thirdReq.CommandID = "third-name-command"
	thirdReq.Name = "initial other title"
	third, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", "", thirdReq)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.UpdateProject("1", third.Project.ID, UpdateProjectRequest{Name: first.Project.Name}); err != nil {
		t.Fatal(err)
	}
	secondReq.CommandID = "save-same-title"
	secondReq.ExpectedRevision = &second.Production.Revision
	saved, err := s.SaveStudioDramaDraftCommand(t.Context(), session, "1", second.Project.ID, secondReq)
	if err != nil || saved.Project.ID != second.Project.ID {
		t.Fatalf("same-title save=%v", err)
	}
	// Resume the original budget admission without substituting the other same-name work.
	start := secondReq
	start.CommandID = "same-title-start"
	start.Start = true
	start.Draft = nil
	start.ExpectedRevision = &saved.Production.Revision
	raw, _ := json.Marshal(start)
	enc, err := s.encryptStudioValue(studioDramaAuthority{Payer: "1", Product: "studio", Workspace: "personal-1", StartID: start.CommandID, MaxPoints: "100"})
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&model.StudioExecution{TaskID: second.Project.ID, UserID: "1", CommandID: "drama:" + start.CommandID, IntentHash: fmt.Sprintf("%x", sha256.Sum256(raw)), State: "drama_admitting", EnvelopeEncrypted: enc}).Error; err != nil {
		t.Fatal(err)
	}
	started, err := s.StartStudioDramaCommand(t.Context(), session, "1", second.Project.ID, start)
	if err != nil || started.Project.ID != second.Project.ID {
		t.Fatalf("same-title start=%v", err)
	}
	replayed, err := s.StartStudioDramaCommand(t.Context(), session, "1", second.Project.ID, start)
	if err != nil || !replayed.Command.Replayed {
		t.Fatal("start did not replay")
	}
	if provider.issues.Load() != 1 || provider.releases.Load() != 0 {
		t.Fatal("same title caused extra authority actions")
	}
	unchanged, _ := s.DramaSummary("1", first.Project.ID)
	if unchanged.Production.Status != model.DramaStatusDraft {
		t.Fatal("starting same name changed another project")
	}
	if _, err := s.UpdateProject("2", first.Project.ID, UpdateProjectRequest{Name: "foreign change"}); err == nil {
		t.Fatal("foreign rename accepted")
	}
	if _, err := s.DramaSummary("2", first.Project.ID); err == nil {
		t.Fatal("foreign same-name lookup accepted")
	}
}

func TestStudioDramaNewAdmissionCanCommitAlongsideSameName(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	req := dramaCommandDraftRequest("new-same-title-start")
	req.Start = true
	req.Draft = nil
	id := studioTaskID("1", "drama:"+req.CommandID)
	raw, _ := json.Marshal(req)
	enc, err := s.encryptStudioValue(studioDramaAuthority{Payer: "1", Product: "studio", Workspace: "personal-1", StartID: req.CommandID, MaxPoints: "100"})
	if err != nil {
		t.Fatal(err)
	}
	for _, v := range []any{&model.Project{ID: "existing", UserID: "1", Name: req.Name, Type: model.ProjectTypeShortDrama}, &model.StudioExecution{TaskID: id, UserID: "1", CommandID: "drama:" + req.CommandID, IntentHash: fmt.Sprintf("%x", sha256.Sum256(raw)), State: "drama_admitting", EnvelopeEncrypted: enc}} {
		if err := db.Create(v).Error; err != nil {
			t.Fatal(err)
		}
	}
	started, err := s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	if err != nil || started.Project.ID != id {
		t.Fatalf("new same-title start=%v", err)
	}
	if provider.issues.Load() != 1 || provider.releases.Load() != 0 {
		t.Fatal("same title revoked original admission")
	}
}

func TestStudioDramaFreshDuplicateNameStartsUseNativeAdmission(t *testing.T) {
	for _, fromDraft := range []bool{false, true} {
		t.Run(fmt.Sprint(fromDraft), func(t *testing.T) {
			f := newFullDramaFixture(t)
			req := f.draft(t, DramaMediaManual, DramaReviewEvery)
			existing, err := f.s.SaveStudioDramaDraftCommand(t.Context(), f.session, "1", "", req)
			if err != nil {
				t.Fatal(err)
			}
			draftID := ""
			if fromDraft {
				req.CommandID = "new-same-name-draft"
				second, err := f.s.SaveStudioDramaDraftCommand(t.Context(), f.session, "1", "", req)
				if err != nil {
					t.Fatal(err)
				}
				draftID = second.Project.ID
				req.ExpectedRevision = &second.Production.Revision
			}
			req.Start, req.Draft, req.CommandID = true, nil, "new-same-name-start"
			started, err := f.s.StartStudioDramaCommand(t.Context(), f.session, "1", draftID, req)
			if err != nil {
				t.Fatal(err)
			}
			if started.Project.ID == existing.Project.ID || started.Project.Name != existing.Project.Name {
				t.Fatal("fresh admission selected by name")
			}
			replay, err := f.s.StartStudioDramaCommand(t.Context(), f.session, "1", draftID, req)
			if err != nil || !replay.Command.Replayed || replay.Project.ID != started.Project.ID {
				t.Fatal("fresh admission replay duplicated project")
			}
			if f.provider.admissionCount() != 1 || f.provider.modelTotal() != 0 {
				t.Fatal("duplicate name caused extra admission or model generation")
			}
		})
	}
}
