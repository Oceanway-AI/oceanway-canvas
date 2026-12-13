package app

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

// These checkpoints predate duplicate-title support. New naming rules never
// reactivate the original released grants or discard their rejection history.
func seedHistoricalDramaNameRejection(t *testing.T, s *Service, req CreateDramaRequest, state string) string {
	t.Helper()
	id := studioTaskID("1", "drama:"+req.CommandID)
	raw, _ := json.Marshal(req)
	envelope, err := s.encryptStudioValue(studioDramaAuthority{Payer: "1", Product: "studio", Workspace: "personal-1", StartID: req.CommandID, MaxPoints: "100"})
	if err != nil {
		t.Fatal(err)
	}
	auth, err := s.encryptSettingSecret("exb_" + strings.Repeat("a", 48))
	if err != nil {
		t.Fatal(err)
	}
	response, err := s.encryptStudioValue(dramaCommandRejection{Status: 409, Reason: ReasonProjectNameConflict, Message: "已有同名作品，请换一个名称"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.repo.CreateStudioExecution(model.StudioExecution{TaskID: id, UserID: "1", CommandID: "drama:" + req.CommandID, IntentHash: fmt.Sprintf("%x", sha256.Sum256(raw)), State: state, EnvelopeEncrypted: envelope, AuthorizationEncrypted: auth, ResponseEncrypted: response, Released: state == "drama_rejected"}); err != nil {
		t.Fatal(err)
	}
	return id
}

func TestStudioDramaHistoricalRejectedNameDoesNotRevive(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	req := dramaCommandDraftRequest("historical-rejected")
	req.Start, req.Draft = true, nil
	id := seedHistoricalDramaNameRejection(t, s, req, "drama_rejected")
	for range 2 {
		_, err := s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
		assertDramaCommandReason(t, err, ReasonProjectNameConflict)
		receipt, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, id)
		if err != nil || receipt.State != model.DramaCommandRejected || receipt.ProjectID != id {
			t.Fatalf("historical receipt=%+v %v", receipt, err)
		}
	}
	var projects, tasks int64
	db.Model(&model.Project{}).Count(&projects)
	db.Model(&model.Task{}).Count(&tasks)
	if projects != 0 || tasks != 0 || provider.issues.Load() != 0 || provider.releases.Load() != 0 {
		t.Fatal("old rejected start was revived")
	}
	if _, err := s.GetStudioDramaCommand(t.Context(), session, "2", req.CommandID, id); err == nil {
		t.Fatal("foreign rejection lookup accepted")
	}
}

func TestStudioDramaHistoricalNameCleanupResumesOnlyOriginalRelease(t *testing.T) {
	s, _, session, provider := newDramaCommandTestService(t)
	req := dramaCommandDraftRequest("historical-cleanup")
	req.Start, req.Draft = true, nil
	id := seedHistoricalDramaNameRejection(t, s, req, "drama_rejecting")
	provider.releaseFails.Store(true)
	_, err := s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	assertDramaCommandReason(t, err, "drama_start_cleanup_pending")
	receipt, err := s.GetStudioDramaCommand(t.Context(), session, "1", req.CommandID, id)
	if err != nil || receipt.State != model.DramaCommandAdmitting {
		t.Fatalf("cleanup receipt=%+v %v", receipt, err)
	}
	changed := req
	changed.Name = "different input"
	_, err = s.StartStudioDramaCommand(t.Context(), session, "1", "", changed)
	assertSkillRuntimeStatus(t, err, 409)
	provider.releaseFails.Store(false)
	s = &Service{repo: s.repo, dataDir: s.dataDir, studioPlatform: s.studioPlatform, coordinator: s.coordinator, disablePiRuntime: true}
	_, err = s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	assertDramaCommandReason(t, err, ReasonProjectNameConflict)
	_, err = s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	assertDramaCommandReason(t, err, ReasonProjectNameConflict)
	root, _ := s.repo.StudioExecution("1", id)
	if root.State != "drama_rejected" || !root.Released || provider.issues.Load() != 0 || provider.releases.Load() != 2 {
		t.Fatal("historical cleanup lost terminal or reissued budget")
	}
}

func TestStudioDramaAdmissionCleanupCannotRevokeAcceptedProject(t *testing.T) {
	for _, state := range []string{"drama", "drama_admitting"} {
		t.Run(state, func(t *testing.T) {
			s, db, _, provider := newDramaCommandTestService(t)
			for _, value := range []any{&model.Project{ID: "accepted", UserID: "1", Name: "same title", Type: model.ProjectTypeShortDrama}, &model.StudioExecution{TaskID: "accepted", UserID: "1", State: state, IntentHash: "accepted-hash"}} {
				if err := db.Create(value).Error; err != nil {
					t.Fatal(err)
				}
			}
			_, err := s.rejectStudioDramaNameAdmission(t.Context(), "1", "accepted", "accepted-hash", studioDramaAuthority{}, "exb_fixture", nil)
			if err == nil || provider.releases.Load() != 0 {
				t.Fatal("accepted project grant was revoked")
			}
		})
	}
}

func TestStudioDramaHistoricalReleaseSurvivesReceiptCommitFailure(t *testing.T) {
	s, db, session, provider := newDramaCommandTestService(t)
	req := dramaCommandDraftRequest("historical-release-commit")
	req.Start, req.Draft = true, nil
	id := seedHistoricalDramaNameRejection(t, s, req, "drama_rejecting")
	callback := "historical-rejection-commit-failure"
	if err := db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
		values, ok := tx.Statement.Dest.(map[string]any)
		if ok && tx.Statement.Table == "studio_executions" && values["state"] == "drama_rejected" {
			tx.AddError(errors.New("synthetic commit failure"))
		}
	}); err != nil {
		t.Fatal(err)
	}
	_, err := s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	if err == nil {
		t.Fatal("expected release receipt commit failure")
	}
	if err := db.Callback().Update().Remove(callback); err != nil {
		t.Fatal(err)
	}
	root, _ := s.repo.StudioExecution("1", id)
	if root.State != "drama_rejecting" || root.Released || provider.releases.Load() != 1 {
		t.Fatal("lost release checkpoint")
	}
	_, err = s.StartStudioDramaCommand(t.Context(), session, "1", "", req)
	assertDramaCommandReason(t, err, ReasonProjectNameConflict)
	root, _ = s.repo.StudioExecution("1", id)
	if root.State != "drama_rejected" || !root.Released || provider.releases.Load() != 2 || provider.issues.Load() != 0 {
		t.Fatal("release recovery lost original authority")
	}
}
