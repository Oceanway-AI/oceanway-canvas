package app

import (
	"testing"

	"yingce/backend/internal/model"
)

func TestSharedProjectCandidateRequiresExplicitAdoption(t *testing.T) {
	s, db, intent := suiteSlotFixture(t, "drama")
	if err := db.AutoMigrate(&model.SuiteCandidate{}); err != nil {
		t.Fatal(err)
	}
	intent.Environment = suiteLocalScope
	intent.Target.Project.WorkspaceID = ""
	payload := SuiteCandidatePayload{Environment: suiteLocalScope, ID: intent.CandidateID, Version: 1, ActorID: intent.UserID, CanvasID: "canvas-a", CommandID: "save-a", Target: intent.Target, Baseline: intent.Baseline, Media: intent.Media}
	if !validSuiteCandidate(payload) {
		t.Fatal("personal project candidate rejected")
	}
	row := suiteCandidateRow(payload, intent.ResourceID, false)
	if _, err := s.repo.SaveSuiteCandidate(row, 0, suiteCandidateMediaCheck(row, payload)); err != nil {
		t.Fatal(err)
	}
	page, err := s.suiteCandidatePage(t.Context(), intent.UserID, intent.Target.Project)
	if err != nil || len(page.Items) != 1 || len(page.History) != 0 {
		t.Fatalf("shared candidate page: %+v %v", page, err)
	}
	if _, err := s.repo.SaveSuiteCandidate(row, 0, nil); err != nil {
		t.Fatalf("same save command: %v", err)
	}
	foreign, err := s.suiteCandidatePage(t.Context(), "202", intent.Target.Project)
	if err != nil || len(foreign.Items) != 0 {
		t.Fatalf("candidate leaked to another actor: %+v %v", foreign, err)
	}
	var shot model.DramaShot
	if err := db.First(&shot, "id = ?", intent.Target.ShotID).Error; err != nil {
		t.Fatal(err)
	}
	if shot.StillAdoptionID != "" {
		t.Fatal("saving a candidate adopted it")
	}
	adoption, _, err := s.commitSuiteSlot(t.Context(), intent)
	if err != nil || adoption == nil {
		t.Fatalf("explicit adoption failed: %v", err)
	}
	page, err = s.suiteCandidatePage(t.Context(), intent.UserID, intent.Target.Project)
	if err != nil || len(page.Items) != 1 || len(page.History) != 1 {
		t.Fatalf("shared adoption history: %+v %v", page, err)
	}
	stale := intent
	stale.CommandID = "another-adoption"
	if _, _, err = s.commitSuiteSlot(t.Context(), stale); err == nil {
		t.Fatal("stale candidate baseline adopted again")
	}
}
