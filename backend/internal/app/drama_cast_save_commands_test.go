package app

import (
	"errors"
	"sync"
	"testing"

	"gorm.io/gorm"
	"yingce/backend/internal/model"
)

func TestStudioDramaLookCommandsReplayKeepParentAndOriginalImage(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	parent := model.DramaCast{ID: "look-parent", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", Revision: 2, ImageResourceID: "parent-image", ImageStatus: model.DramaMediaReady, Locked: true}
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{parent}); err != nil {
		t.Fatal(err)
	}
	req := DramaCastLookCommandRequest{CommandID: "look-create", DramaCastLookRequest: DramaCastLookRequest{ParentRevision: &parent.Revision, LookName: "旅途", Appearance: "灰色外套", FromChapter: intPtr(5), ToChapter: intPtr(2)}}
	created, err := f.s.AddStudioDramaCastLookCommand(t.Context(), f.session, "1", f.project, parent.ID, req)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := f.s.AddStudioDramaCastLookCommand(t.Context(), f.session, "1", f.project, parent.ID, req)
	if err != nil || !replay.Command.Replayed || replay.ObjectID != created.ObjectID || replay.ParentRevision != 3 {
		t.Fatalf("look duplicate: %+v %v", replay, err)
	}
	look, err := f.s.repo.DramaCast(f.project, created.ObjectID)
	if err != nil || look.LookFromChapter != 2 || look.LookToChapter != 5 || look.ImageStatus != model.DramaMediaDraft {
		t.Fatalf("bad look: %+v %v", look, err)
	}
	image := "look-old-image"
	if err := f.s.repo.UpdateDramaCastFields(look.ID, map[string]any{"image_resource_id": image, "image_status": model.DramaMediaReady}); err != nil {
		t.Fatal(err)
	}
	look, err = f.s.repo.DramaCast(f.project, look.ID)
	if err != nil {
		t.Fatal(err)
	}
	edit := DramaCastLookCommandRequest{CommandID: "look-edit", DramaCastLookRequest: DramaCastLookRequest{ExpectedRevision: &look.Revision, Appearance: "灰色外套和围巾"}}
	saved, err := f.s.UpdateStudioDramaCastLookCommand(t.Context(), f.session, "1", f.project, look.ID, edit)
	if err != nil || saved.Revision != look.Revision+1 {
		t.Fatalf("look save=%+v %v", saved, err)
	}
	edit.CommandID, edit.ExpectedRevision = "look-noop", &saved.Revision
	noop, err := f.s.UpdateStudioDramaCastLookCommand(t.Context(), f.session, "1", f.project, look.ID, edit)
	if err != nil || noop.Revision != saved.Revision {
		t.Fatalf("look noop=%+v %v", noop, err)
	}
	current, _ := f.s.repo.DramaCast(f.project, look.ID)
	base, _ := f.s.repo.DramaCast(f.project, parent.ID)
	p, _ := f.s.repo.DramaProduction(f.project)
	if current.ImageResourceID != image || base.ImageResourceID != parent.ImageResourceID || !base.Locked || p.Status != model.DramaStatusWaiting || p.PauseReason != dramaLocalEditPauseReason {
		t.Fatal("look edit changed image or resumed production")
	}
	var jobs int64
	f.db.Model(&model.DramaJob{}).Where("project_id = ?", f.project).Count(&jobs)
	if jobs != 0 {
		t.Fatal("look save queued model work")
	}
	req.CommandID, req.ParentRevision, req.LookName = "look-invalid", &base.Revision, "基础造型"
	_, err = f.s.AddStudioDramaCastLookCommand(t.Context(), f.session, "1", f.project, parent.ID, req)
	if err == nil || err.(*AppError).Details["admitted"] != false {
		t.Fatalf("invalid look not durably rejected: %v", err)
	}
}

func TestStudioDramaCastSaveRollbackKeepsOriginalCommandRecoverable(t *testing.T) {
	for _, kind := range []string{"image", "voice"} {
		t.Run(kind, func(t *testing.T) {
			f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
			cast := model.DramaCast{ID: "rollback-cast", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", Revision: 2, ImageResourceID: "old-image", ImageStatus: model.DramaMediaReady}
			resource := model.Resource{ID: "new-resource", UserID: "1", Kind: "image", MimeType: "image/png", Status: model.ResourceStatusReady}
			if kind == "voice" {
				resource.Kind, resource.MimeType = "audio", "audio/wav"
			}
			if err := f.s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
				t.Fatal(err)
			}
			if err := f.db.Create(&resource).Error; err != nil {
				t.Fatal(err)
			}
			callback := "dwp02:reject_cast_update"
			if err := f.db.Callback().Update().Before("gorm:update").Register(callback, func(tx *gorm.DB) {
				if tx.Statement.Table == "drama_casts" {
					tx.AddError(errors.New("fixture rejects cast write"))
				}
			}); err != nil {
				t.Fatal(err)
			}
			apply := func() (DramaEditCommandAccepted, error) {
				if kind == "voice" {
					return f.s.SetStudioDramaCastVoiceCommand(t.Context(), f.session, "1", f.project, cast.ID, DramaCastVoiceCommandRequest{CommandID: "rollback-command", SetDramaCastVoiceRequest: SetDramaCastVoiceRequest{ExpectedRevision: &cast.Revision, SampleResourceID: resource.ID}}, false)
				}
				return f.s.SetStudioDramaCastImageCommand(t.Context(), f.session, "1", f.project, cast.ID, DramaCastImageCommandRequest{CommandID: "rollback-command", SetDramaCastImageRequest: SetDramaCastImageRequest{ExpectedRevision: &cast.Revision, ResourceID: resource.ID}})
			}
			if _, err := apply(); err == nil {
				t.Fatal("expected transaction failure")
			}
			if err := f.db.Callback().Update().Remove(callback); err != nil {
				t.Fatal(err)
			}
			for _, table := range []any{&model.DramaTake{}, &model.VoiceProfile{}} {
				var count int64
				if err := f.db.Model(table).Count(&count).Error; err != nil || count != 0 {
					t.Fatalf("failed transaction retained asset %T count=%d err=%v", table, count, err)
				}
			}
			current, _ := f.s.repo.DramaCast(f.project, cast.ID)
			if current.Revision != cast.Revision || current.ImageResourceID != cast.ImageResourceID || current.VoiceProfileID != "" {
				t.Fatal("failed save changed cast")
			}
			result, err := apply()
			if err != nil || result.Revision != cast.Revision+1 {
				t.Fatalf("same command cannot recover: %+v %v", result, err)
			}
		})
	}
}

func TestStudioDramaLookCreateConcurrentCommandCreatesOnce(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusWaiting)
	parent := model.DramaCast{ID: "look-parent", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", Revision: 2}
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{parent}); err != nil {
		t.Fatal(err)
	}
	req := DramaCastLookCommandRequest{CommandID: "look-create", DramaCastLookRequest: DramaCastLookRequest{ParentRevision: &parent.Revision, LookName: "旅途", Appearance: "灰色外套"}}
	var group sync.WaitGroup
	results := make([]DramaEditCommandAccepted, 4)
	errs := make([]error, len(results))
	start := make(chan struct{})
	for i := range results {
		group.Add(1)
		go func() {
			defer group.Done()
			<-start
			results[i], errs[i] = f.s.AddStudioDramaCastLookCommand(t.Context(), f.session, "1", f.project, parent.ID, req)
		}()
	}
	close(start)
	group.Wait()
	for i, result := range results {
		if errs[i] != nil || result.ObjectID == "" || result.ObjectID != results[0].ObjectID || result.ParentRevision != 3 {
			t.Fatalf("request %d returned %+v %v", i, result, errs[i])
		}
	}
	var count int64
	f.db.Model(&model.DramaCast{}).Where("project_id = ? AND parent_id = ?", f.project, parent.ID).Count(&count)
	if count != 1 {
		t.Fatalf("created %d looks", count)
	}
}

func TestStudioDramaVoiceCommandSampleAndClearAreAtomic(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	cast := model.DramaCast{ID: "voice-cast", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", Revision: 2}
	resource := model.Resource{ID: "voice-sample", UserID: "1", Kind: "audio", MimeType: "audio/wav", Status: model.ResourceStatusReady}
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
		t.Fatal(err)
	}
	if err := f.db.Create(&resource).Error; err != nil {
		t.Fatal(err)
	}
	req := DramaCastVoiceCommandRequest{CommandID: "voice-set", SetDramaCastVoiceRequest: SetDramaCastVoiceRequest{ExpectedRevision: &cast.Revision, SampleResourceID: resource.ID, VoiceName: "甲原声"}}
	result, err := f.s.SetStudioDramaCastVoiceCommand(t.Context(), f.session, "1", f.project, cast.ID, req, false)
	if err != nil || result.Revision != 3 {
		t.Fatalf("voice set=%+v %v", result, err)
	}
	replay, err := f.s.SetStudioDramaCastVoiceCommand(t.Context(), f.session, "1", f.project, cast.ID, req, false)
	if err != nil || !replay.Command.Replayed || replay.Revision != result.Revision {
		t.Fatalf("voice replay=%+v %v", replay, err)
	}
	var profiles []model.VoiceProfile
	f.db.Where("user_id = ? AND sample_resource_id = ?", "1", resource.ID).Find(&profiles)
	current, _ := f.s.repo.DramaCast(f.project, cast.ID)
	p, _ := f.s.repo.DramaProduction(f.project)
	if len(profiles) != 1 || profiles[0].Name != req.VoiceName || current.VoiceProfileID != profiles[0].ID || current.VoiceSampleResourceID != resource.ID || p.Status != model.DramaStatusWaiting {
		t.Fatalf("voice not atomic: %+v %+v %+v", profiles, current, p)
	}
	clear := DramaCastVoiceCommandRequest{CommandID: "voice-clear", SetDramaCastVoiceRequest: SetDramaCastVoiceRequest{ExpectedRevision: &current.Revision}}
	cleared, err := f.s.SetStudioDramaCastVoiceCommand(t.Context(), f.session, "1", f.project, cast.ID, clear, true)
	if err != nil || cleared.Revision != current.Revision+1 {
		t.Fatalf("clear=%+v %v", cleared, err)
	}
	current, _ = f.s.repo.DramaCast(f.project, cast.ID)
	clear.CommandID, clear.ExpectedRevision = "voice-clear-noop", &current.Revision
	noop, err := f.s.SetStudioDramaCastVoiceCommand(t.Context(), f.session, "1", f.project, cast.ID, clear, true)
	if err != nil || noop.Revision != current.Revision || current.VoiceProfileID != "" || current.VoiceSampleResourceID != "" {
		t.Fatalf("clear noop=%+v %v", noop, err)
	}
	req.CommandID, req.ExpectedRevision, req.SampleResourceID = "voice-invalid", &current.Revision, "missing-audio"
	_, err = f.s.SetStudioDramaCastVoiceCommand(t.Context(), f.session, "1", f.project, cast.ID, req, false)
	if err == nil || err.(*AppError).Details["admitted"] != false {
		t.Fatalf("voice failure not durably rejected: %v", err)
	}
}

func TestStudioDramaImageCommandTakeCancelAndLockCommitTogether(t *testing.T) {
	f := newPromptCandidateFixture(t, model.DramaStatusCompleted)
	cast := model.DramaCast{ID: "image-cast", ProjectID: f.project, Kind: "character", Name: "甲", Appearance: "黑衣", Revision: 2, ImageResourceID: "old-image", ImageStatus: model.DramaMediaQueued}
	resource := model.Resource{ID: "new-image", UserID: "1", Kind: "image", MimeType: "image/png", Status: model.ResourceStatusReady}
	job := model.DramaJob{ID: "queued-image", ProjectID: f.project, CastID: cast.ID, Kind: model.DramaJobCastImage, Status: model.DramaJobQueued}
	if err := f.s.repo.CreateDramaCasts([]model.DramaCast{cast}); err != nil {
		t.Fatal(err)
	}
	for _, row := range []any{&resource, &job} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	req := DramaCastImageCommandRequest{CommandID: "image-set", SetDramaCastImageRequest: SetDramaCastImageRequest{ExpectedRevision: &cast.Revision, ResourceID: resource.ID}}
	result, err := f.s.SetStudioDramaCastImageCommand(t.Context(), f.session, "1", f.project, cast.ID, req)
	if err != nil || result.Revision != 3 {
		t.Fatalf("image=%+v %v", result, err)
	}
	replay, err := f.s.SetStudioDramaCastImageCommand(t.Context(), f.session, "1", f.project, cast.ID, req)
	if err != nil || !replay.Command.Replayed || replay.Revision != 3 {
		t.Fatalf("image replay=%+v %v", replay, err)
	}
	current, _ := f.s.repo.DramaCast(f.project, cast.ID)
	p, _ := f.s.repo.DramaProduction(f.project)
	if current.ImageResourceID != resource.ID || current.ImageVersion != 1 || !current.Locked || p.Status != model.DramaStatusWaiting {
		t.Fatalf("image/lock/local pause mismatch: %+v %+v", current, p)
	}
	stored, err := f.s.repo.DramaJob(f.project, job.ID)
	if err != nil || stored.Status != model.DramaJobCanceled {
		t.Fatalf("queued job not canceled: %+v %v", stored, err)
	}
	req.CommandID, req.ExpectedRevision = "image-same-noop", &current.Revision
	noop, err := f.s.SetStudioDramaCastImageCommand(t.Context(), f.session, "1", f.project, cast.ID, req)
	if err != nil || noop.Revision != current.Revision {
		t.Fatalf("image noop=%+v %v", noop, err)
	}
	var takes int64
	f.db.Model(&model.DramaTake{}).Where("owner_id = ?", cast.ID).Count(&takes)
	if takes != 1 {
		t.Fatalf("duplicate takes=%d", takes)
	}
	req.CommandID, req.ResourceID = "image-invalid", "missing-image"
	_, err = f.s.SetStudioDramaCastImageCommand(t.Context(), f.session, "1", f.project, cast.ID, req)
	if err == nil || err.(*AppError).Details["admitted"] != false {
		t.Fatalf("missing image not durably rejected: %v", err)
	}
}
