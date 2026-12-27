package app

import (
	"encoding/json"
	"sync"
	"testing"

	"github.com/Oceanway-AI/oceanway-platform/platformclient"
	"yingce/backend/internal/model"
	"yingce/backend/internal/platformintegration"
)

func TestStudioDramaEditRejectionPersistsAndAllowsNewIntent(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	req := segmentEditCommandInput(f, "invalid-edit", "非法旧版本")
	old := int64(0)
	req.ExpectedRevision = &old
	_, err := f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	appErr := err.(*AppError)
	if appErr.Details["admitted"] != false || appErr.Details["commandState"] != model.DramaCommandRejected {
		t.Fatalf("no durable rejection metadata: %+v", appErr.Details)
	}
	read, err := f.s.GetStudioDramaCommand(t.Context(), f.session, "1", req.CommandID, f.project)
	if err != nil || read.State != model.DramaCommandRejected {
		t.Fatalf("rejected read=%+v %v", read, err)
	}
	_, err = f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, req)
	assertDramaCommandReason(t, err, "drama_revision_conflict")
	good := segmentEditCommandInput(f, "corrected-edit", "甲推门说：今天出发。")
	if _, err = f.s.UpdateStudioDramaSegmentCommand(t.Context(), f.session, "1", f.project, f.episode, 0, good); err != nil {
		t.Fatal(err)
	}
}

func TestStudioDramaCastCommandLockedNoopAndReplay(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	cast := model.DramaCast{ID: "edit-cast", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", Revision: 2, Locked: true, ImageResourceID: "old-image", ImageStatus: model.DramaMediaReady}
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
		t.Fatal(err)
	}
	name := "甲的新称呼"
	req := DramaCastEditCommandRequest{CommandID: "cast-original", UpdateDramaCastRequest: UpdateDramaCastRequest{ExpectedRevision: &cast.Revision, Name: &name}}
	result, err := f.s.UpdateStudioDramaCastCommand(t.Context(), f.session, "1", f.project, cast.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := f.s.UpdateStudioDramaCastCommand(t.Context(), f.session, "1", f.project, cast.ID, req)
	if err != nil || !replay.Command.Replayed || replay.Revision != result.Revision {
		t.Fatalf("replay=%+v %v", replay, err)
	}
	current, _ := f.s.repo.DramaCast(f.project, cast.ID)
	if !current.Locked || current.ImageResourceID != "old-image" || current.Name != name || current.Revision != 3 {
		t.Fatalf("locked image changed: %+v", current)
	}
	noop := req
	noop.CommandID = "cast-noop"
	noop.ExpectedRevision = &current.Revision
	noChange, err := f.s.UpdateStudioDramaCastCommand(t.Context(), f.session, "1", f.project, cast.ID, noop)
	if err != nil || noChange.Revision != current.Revision {
		t.Fatal("noop advanced cast revision")
	}
	bad := ""
	invalid := req
	invalid.CommandID = "cast-invalid"
	invalid.ExpectedRevision = &current.Revision
	invalid.Name = &bad
	_, err = f.s.UpdateStudioDramaCastCommand(t.Context(), f.session, "1", f.project, cast.ID, invalid)
	if err == nil || err.(*AppError).Details["admitted"] != false {
		t.Fatalf("invalid name not settled: %v", err)
	}
	var jobs int64
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
	if jobs != 0 {
		t.Fatal("cast save queued image")
	}
}

func TestStudioDramaSettingsCommandNoopReplayAndBudgetReject(t *testing.T) {
	s, db, session, provider, _ := newDramaPreviewFixture(t)
	p, err := s.repo.DramaProduction("preview-project")
	if err != nil {
		t.Fatal(err)
	}
	root, err := s.repo.StudioExecution("1", p.ProjectID)
	if err != nil {
		t.Fatal(err)
	}
	var authority studioDramaAuthority
	if err = s.decryptStudioValue(root.EnvelopeEncrypted, &authority); err != nil {
		t.Fatal(err)
	}
	text := platformintegration.ModelSelection{Name: "text-model", Kind: "text", TextProtocol: platformclient.ChatCompletions, TextCapability: &platformclient.TextCapability{ContextWindowTokens: 64000, MaxOutputTokens: 16000}}
	authority.Models = map[string]platformintegration.ModelSelection{text.Name: text}
	envelope, err := s.encryptStudioValue(authority)
	if err != nil {
		t.Fatal(err)
	}
	if err = db.Model(&model.StudioExecution{}).Where("task_id = ?", p.ProjectID).Update("envelope_encrypted", envelope).Error; err != nil {
		t.Fatal(err)
	}
	settings := parseDramaSettings(p.SettingsJSON)
	settings.Models.Text = DramaModelChoice{ChannelID: StudioPlatformChannelID, ModelKey: text.Name}
	encoded := encodeDramaSettings(settings)
	if err = db.Model(&model.DramaProduction{}).Where("project_id = ?", p.ProjectID).UpdateColumn("settings_json", encoded).Error; err != nil {
		t.Fatal(err)
	}
	req := DramaSettingsEditCommandRequest{CommandID: "settings-noop", UpdateDramaSettingsRequest: UpdateDramaSettingsRequest{ExpectedRevision: &p.Revision, Settings: &settings}}
	result, err := s.UpdateStudioDramaSettingsCommand(t.Context(), session, "1", p.ProjectID, req)
	if err != nil {
		t.Fatal(err)
	}
	if result.Revision != p.Revision {
		t.Fatal("settings noop advanced revision")
	}
	next := settings
	next.Concurrency = 8
	req.CommandID = "settings-original"
	req.Settings = &next
	result, err = s.UpdateStudioDramaSettingsCommand(t.Context(), session, "1", p.ProjectID, req)
	if err != nil || result.Revision != p.Revision+1 {
		t.Fatalf("save=%+v %v", result, err)
	}
	replay, err := s.UpdateStudioDramaSettingsCommand(t.Context(), session, "1", p.ProjectID, req)
	if err != nil || !replay.Command.Replayed || replay.Revision != result.Revision {
		t.Fatalf("replay=%+v %v", replay, err)
	}
	amount := int64(200)
	req.CommandID = "settings-budget"
	req.BudgetMicrocredits = &amount
	req.ExpectedRevision = &result.Revision
	_, err = s.UpdateStudioDramaSettingsCommand(t.Context(), session, "1", p.ProjectID, req)
	if err == nil || err.(*AppError).Details["admitted"] != false {
		t.Fatalf("budget not clearly rejected: %v", err)
	}
	current, _ := s.repo.DramaProduction(p.ProjectID)
	var decoded map[string]any
	_ = json.Unmarshal([]byte(current.SettingsJSON), &decoded)
	if decoded["concurrency"] != float64(8) {
		t.Fatal("settings lost saved value")
	}
	if provider.quotes.Load() != 0 || provider.otherWrites.Load() != 0 {
		t.Fatal("settings save dispatched or re-quoted")
	}
}

func TestStudioDramaCastCommandConcurrentReplayCommitsOnce(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	cast := model.DramaCast{ID: "parallel-cast", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", Revision: 2}
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
		t.Fatal(err)
	}
	name := "新的姓名"
	req := DramaCastEditCommandRequest{CommandID: "parallel-cast-edit", UpdateDramaCastRequest: UpdateDramaCastRequest{ExpectedRevision: &cast.Revision, Name: &name}}
	var group sync.WaitGroup
	results := make([]DramaEditCommandAccepted, 5)
	errs := make([]error, len(results))
	start := make(chan struct{})
	for i := range results {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results[i], errs[i] = f.s.UpdateStudioDramaCastCommand(t.Context(), f.session, "1", f.project, cast.ID, req)
		}()
	}
	close(start)
	group.Wait()
	for i, result := range results {
		if errs[i] != nil || result.Revision != 3 || result.Command.State != model.DramaCommandApplied {
			t.Fatalf("request %d returned %+v %v", i, result, errs[i])
		}
	}
	current, err := f.s.repo.DramaCast(f.project, cast.ID)
	if err != nil || current.Revision != 3 || current.Name != name {
		t.Fatalf("concurrent mutation repeated: %+v %v", current, err)
	}
}

func TestStudioDramaCastEditKeepsManualPromptAndCurrentVideo(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	cast := model.DramaCast{ID: "manual-source-cast", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", Revision: 2}
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Model(&model.DramaShot{}).Where("id = ?", "candidate-shot").UpdateColumn("cast_ids_json", `["manual-source-cast"]`).Error; err != nil {
		t.Fatal(err)
	}
	appearance := "青色外套"
	req := DramaCastEditCommandRequest{CommandID: "cast-keeps-manual", UpdateDramaCastRequest: UpdateDramaCastRequest{ExpectedRevision: &cast.Revision, Appearance: &appearance}}
	if _, err := f.s.UpdateStudioDramaCastCommand(t.Context(), f.session, "1", f.project, cast.ID, req); err != nil {
		t.Fatal(err)
	}
	current, err := f.s.repo.DramaSegment(f.project, f.segment.ID)
	if err != nil || current.VideoPromptOverride != f.segment.VideoPromptOverride || current.VideoPrompt != f.segment.VideoPrompt || current.VideoResourceID != f.segment.VideoResourceID || current.PromptStatus != model.DramaPromptConflict || current.Revision <= f.segment.Revision {
		t.Fatalf("asset edit lost effective draft or result: %+v %v", current, err)
	}
	var jobs int64
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
	if jobs != 0 {
		t.Fatal("cast edit automatically rewrote preserved prompt")
	}
}
